package publish

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/history"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type Stage struct {
	Store      *store.Store
	Servers    []Server
	Wait, Poll time.Duration
}

func (Stage) Number() book.Stage { return book.Publish }
func (s Stage) Inputs(d *book.Document) string {
	var names []string
	for _, v := range s.Servers {
		names = append(names, v.Name())
	}
	data, _ := json.Marshal(struct {
		Rules    int
		Details  *book.Details
		Chapters *book.FinalChapters
		Audio    *book.Audio
		Servers  []string
	}{4, d.Details, d.FinalChapters, d.Audio, names})
	return string(data)
}

func (s Stage) Start(_ context.Context, _ *book.Document, approved bool) (string, error) {
	if approved {
		return "recording the accepted differences and finishing the import", nil
	}
	var names []string
	for _, server := range s.Servers {
		names = append(names, server.Name())
	}
	if len(names) == 0 {
		return "no library servers configured", nil
	}
	return "checking what " + strings.Join(names, " and ") + " show after import", nil
}

func (s Stage) show(ctx context.Context, server Server, folder string, want *book.LibraryDocument, report, milestone func(string), differences *[]book.Difference) ([]string, error) {
	wait, poll := s.Wait, s.Poll
	if wait <= 0 {
		wait = 5 * time.Minute
	}
	if poll <= 0 {
		poll = 3 * time.Second
	}
	start := time.Now()
	report("scanning")
	milestone("requesting a library scan")
	if err := server.Scan(ctx, folder); err != nil {
		return nil, err
	}
	var id string
	var refreshed bool
	var pendingAudio int
	var issues, previous []string
	var stable int
	for {
		if id == "" {
			found, ok, err := server.Find(ctx, filepath.Join(folder, want.Audio.File))
			if err != nil {
				return nil, err
			}
			if ok {
				id = found
				milestone("found the book, refreshing its metadata")
				if err = server.Refresh(ctx, id); err != nil {
					return nil, err
				}
			}
		}
		if id != "" {
			if !refreshed && (time.Since(start) >= wait/2 || stable >= 2) {
				milestone("refreshing again to check the remaining differences")
				if err := server.Refresh(ctx, id); err != nil {
					return nil, err
				}
				refreshed = true
				stable = 0
			}
			got, err := server.Show(ctx, id)
			if err != nil {
				return nil, err
			}
			// The watcher can temporarily hide the audio during an item scan.
			if server.Name() == "Audiobookshelf" && got.Duration == 0 && !refreshed {
				pendingAudio++
				if pendingAudio == 5 {
					milestone("audio is still absent, requesting another scan")
					if err := server.Refresh(ctx, id); err != nil {
						return nil, err
					}
				}
			}
			*differences, issues = compareValues(want, got, server.Name())
			if len(issues) == 0 {
				return nil, nil
			}
			if previous == nil {
				milestone("first comparison: " + strings.Join(issues, "; "))
			}
			// A scan can expose a partial record before its audio and cover.
			complete := got.Duration > 0 && got.HasCover && got.Title != "" && len(got.Narrators) > 0 &&
				(server.Name() != "Audiobookshelf" || len(got.Chapters) > 0)
			if complete && slices.Equal(issues, previous) {
				stable++
			} else {
				stable = 0
			}
			previous = issues
			if refreshed && stable >= 3 && time.Since(start) >= min(15*time.Second, 5*poll) {
				return issues, nil
			}
		} else {
			issues = []string{server.Name() + ": book not found"}
		}
		report(strings.TrimPrefix(issues[0], server.Name()+": "))
		if time.Since(start) >= wait {
			return issues, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(poll, wait-time.Since(start))):
		}
	}
}

func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	return s.RunWithProgress(ctx, dir, d, approved, note, nil)
}

func (s Stage) RunWithProgress(ctx context.Context, dir string, d *book.Document, approved bool, note, live func(string)) (book.Result, error) {
	rec, err := s.Store.ImportRecord(ctx, d.ID)
	if err != nil {
		return book.Result{}, err
	}
	if err = s.Store.CheckImport(ctx, d.ID); err != nil {
		return book.Result{Outcome: book.NeedsYou, Message: "library file changed: " + err.Error()}, nil
	}
	if approved {
		events, err := s.Store.Events(ctx, d.ID)
		if err != nil {
			return book.Result{}, err
		}
		for i := len(events) - 1; i >= 0; i-- {
			e := events[i]
			if e.Stage != book.Publish || e.Kind != "NEEDS YOU" {
				continue
			}
			if strings.Contains(e.Message, "can't reach ") || strings.Contains(e.Message, ": book not found") || strings.HasPrefix(e.Message, "library file changed:") {
				return book.Result{Outcome: book.NeedsYou, Message: e.Message}, nil
			}
			if err = s.Store.Accept(ctx, d.ID, strings.Split(e.Message, "\n")); err != nil {
				return book.Result{}, err
			}
			return book.Result{Outcome: book.Done, Message: "import complete"}, nil
		}
		return book.Result{}, fmt.Errorf("no server differences to accept")
	}
	if len(s.Servers) == 0 {
		if err = s.Store.RecordDifferences(ctx, d.ID, nil); err != nil {
			return book.Result{}, err
		}
		if err = s.Store.Accept(ctx, d.ID, nil); err != nil {
			return book.Result{}, err
		}
		return book.Result{Outcome: book.Done, Message: "import complete"}, nil
	}
	var want book.LibraryDocument
	if err = json.Unmarshal(rec.Document, &want); err != nil {
		return book.Result{}, err
	}
	var issues, names, skipped []string
	start := time.Now()
	results := make([][]string, len(s.Servers))
	values := make([][]book.Difference, len(s.Servers))
	status := make([]string, len(s.Servers))
	for i, server := range s.Servers {
		names = append(names, server.Name())
		status[i] = server.Name() + ": waiting"
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, server := range s.Servers {
		wg.Go(func() {
			report := func(msg string) {
				if live == nil {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				status[i] = names[i] + ": " + msg
				live(fmt.Sprintf("%s · %s elapsed", strings.Join(status, " · "), time.Since(start).Round(time.Second)))
			}
			milestone := func(msg string) {
				if note == nil {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				note(fmt.Sprintf("%s: %s · %s elapsed", names[i], msg, time.Since(start).Round(time.Millisecond)))
			}
			diff, err := s.show(ctx, server, rec.Path, &want, report, milestone, &values[i])
			switch {
			case err != nil:
				diff = []string{"can't reach " + names[i]}
				report("unreachable")
				milestone("could not finish the check: " + err.Error())
			case len(diff) == 0:
				report("checked")
				milestone("metadata matches")
			default:
				report(strings.TrimPrefix(diff[0], names[i]+": "))
				milestone("finished checking: " + strings.Join(diff, "; "))
			}
			results[i] = diff
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return book.Result{}, ctx.Err()
	}
	for _, diff := range results {
		issues = append(issues, diff...)
	}
	for _, name := range []string{"Plex", "Audiobookshelf"} {
		if !slices.Contains(names, name) {
			skipped = append(skipped, name+" skipped")
		}
	}
	var differences []book.Difference
	for _, group := range values {
		differences = append(differences, group...)
	}
	if err = s.Store.RecordDifferences(ctx, d.ID, differences); err != nil {
		return book.Result{}, err
	}
	if slices.ContainsFunc(issues, func(msg string) bool {
		return strings.HasPrefix(msg, "can't reach ") || strings.HasSuffix(msg, ": book not found")
	}) {
		return book.Result{Outcome: book.NeedsYou, Message: strings.Join(issues, "\n")}, nil
	}
	if len(differences) > 0 {
		return book.Result{Outcome: book.Done, Message: fmt.Sprintf("import complete · %d differences recorded", len(differences))}, nil
	}
	if err = s.Store.Accept(ctx, d.ID, nil); err != nil {
		return book.Result{}, err
	}
	msg := strings.Join(names, " and ") + " show it correctly"
	if len(skipped) > 0 {
		msg += "; " + strings.Join(skipped, "; ")
	}
	return book.Result{Outcome: book.Done, Message: msg}, nil
}

func (s Stage) Finalize(ctx context.Context, root string, b book.Book, e journal.Event) error {
	rec, err := s.Store.ImportRecord(ctx, b.ID)
	if err != nil {
		return err
	}
	var hashes map[string]files.Digest
	if err = json.Unmarshal(rec.Manifest, &hashes); err != nil {
		return err
	}
	if err = files.Verify(ctx, rec.Path, hashes); err != nil {
		return err
	}
	log, err := os.ReadFile(filepath.Join(b.WorkDir, "pipeline.log"))
	if err != nil {
		return err
	}
	path := filepath.Join(rec.Path, "pipeline.log")
	if err = book.WriteFile(path, log); err != nil {
		return err
	}
	hashes["pipeline.log"], err = files.Hash(ctx, path)
	if err != nil {
		return err
	}
	rec.Manifest, err = json.Marshal(hashes)
	if err != nil {
		return err
	}
	if err = s.Store.PlanImport(ctx, b.ID, rec); err != nil {
		return err
	}
	if err = files.Verify(ctx, rec.Path, hashes); err != nil {
		return err
	}
	if filepath.Dir(b.WorkDir) != filepath.Join(root, "working") || !strings.HasPrefix(filepath.Base(b.WorkDir), b.ID+" - ") {
		return fmt.Errorf("unsafe working folder")
	}
	doc, err := book.Load(filepath.Join(b.WorkDir, "pipeline.json"))
	if os.IsNotExist(err) {
		doc, err = s.Store.Document(ctx, b.ID)
	}
	if err != nil {
		return err
	}
	if doc.ID != b.ID {
		return fmt.Errorf("wrong book ID")
	}
	events, err := s.Store.Events(ctx, b.ID)
	if err != nil {
		return err
	}
	diffs, err := s.Store.Differences(ctx, b.ID)
	if err != nil {
		return err
	}
	record := history.Build(doc, events, diffs)
	if err = history.Save(ctx, root, b.WorkDir, record, e.At); err != nil {
		return err
	}
	return os.RemoveAll(b.WorkDir)
}
