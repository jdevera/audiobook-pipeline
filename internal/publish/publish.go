package publish

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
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
	}{1, d.Details, d.FinalChapters, d.Audio, names})
	return string(data)
}

func (s Stage) show(ctx context.Context, server Server, folder string, want *book.LibraryDocument) ([]string, error) {
	wait, poll := s.Wait, s.Poll
	if wait <= 0 {
		wait = 5 * time.Minute
	}
	if poll <= 0 {
		poll = 3 * time.Second
	}
	start := time.Now()
	if err := server.Scan(ctx, folder); err != nil {
		return nil, err
	}
	var id string
	var refreshed bool
	var pendingAudio int
	var issues []string
	for {
		if id == "" {
			found, ok, err := server.Find(ctx, filepath.Join(folder, want.Audio.File))
			if err != nil {
				return nil, err
			}
			if ok {
				id = found
				if err = server.Refresh(ctx, id); err != nil {
					return nil, err
				}
			}
		}
		if id != "" {
			if !refreshed && time.Since(start) >= wait/2 {
				if err := server.Refresh(ctx, id); err != nil {
					return nil, err
				}
				refreshed = true
			}
			got, err := server.Show(ctx, id)
			if err != nil {
				return nil, err
			}
			// The watcher can temporarily hide the audio during an item scan.
			if server.Name() == "Audiobookshelf" && got.Duration == 0 && !refreshed {
				pendingAudio++
				if pendingAudio == 5 {
					if err := server.Refresh(ctx, id); err != nil {
						return nil, err
					}
				}
			}
			issues = Compare(want, got, server.Name())
			if len(issues) == 0 {
				return nil, nil
			}
		} else {
			issues = []string{server.Name() + ": book not found"}
		}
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
	rec, err := s.Store.ImportRecord(ctx, d.ID)
	if err != nil {
		return book.Result{}, err
	}
	if err = s.Store.CheckImport(ctx, d.ID); err != nil {
		return book.Result{Outcome: book.NeedsYou, Message: "library file changed: " + err.Error()}, nil
	}
	var want book.LibraryDocument
	if err = json.Unmarshal(rec.Document, &want); err != nil {
		return book.Result{}, err
	}
	var issues, names, skipped []string
	for _, server := range s.Servers {
		names = append(names, server.Name())
		diff, err := s.show(ctx, server, rec.Path, &want)
		if ctx.Err() != nil {
			return book.Result{}, ctx.Err()
		}
		if err != nil {
			return book.Result{Outcome: book.NeedsYou, Message: "can't reach " + server.Name()}, nil
		}
		issues = append(issues, diff...)
	}
	for _, name := range []string{"Plex", "Audiobookshelf"} {
		if !slices.Contains(names, name) {
			skipped = append(skipped, name+" skipped")
		}
	}
	if len(issues) > 0 {
		if slices.ContainsFunc(issues, func(msg string) bool { return strings.HasSuffix(msg, ": book not found") }) {
			return book.Result{Outcome: book.NeedsYou, Message: strings.Join(issues, "; ")}, nil
		}
		msg := strings.Join(issues, "; ")
		if !approved {
			return book.Result{Outcome: book.NeedsYou, Message: msg}, nil
		}
		if err = s.Store.Accept(ctx, d.ID, issues); err != nil {
			return book.Result{}, err
		}
		return book.Result{Outcome: book.Done, Message: "accepted: " + msg}, nil
	}
	if err = s.Store.Accept(ctx, d.ID, nil); err != nil {
		return book.Result{}, err
	}
	if len(names) == 0 {
		return book.Result{Outcome: book.Done, Message: strings.Join(skipped, "; ")}, nil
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
	if len(s.Servers) == 0 {
		return nil
	}
	if filepath.Dir(b.WorkDir) != filepath.Join(root, "working") || !strings.HasPrefix(filepath.Base(b.WorkDir), b.ID+" - ") {
		return fmt.Errorf("unsafe working folder")
	}
	return os.RemoveAll(b.WorkDir)
}
