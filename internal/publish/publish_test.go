package publish

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type fake struct {
	name                    string
	finds, refreshes, shows int
	fail, wrong             bool
}

func (f *fake) Name() string { return f.name }
func (f *fake) Scan(context.Context, string) error {
	if f.fail {
		return errors.New("offline")
	}
	return nil
}
func (f *fake) Find(context.Context, string) (string, bool, error) {
	f.finds++
	return "abc", f.finds > 1, nil
}
func (f *fake) Refresh(context.Context, string) error { f.refreshes++; return nil }
func (f *fake) Show(context.Context, string) (Shown, error) {
	f.shows++
	v := Shown{SortTitle: "Short Walk", Title: "A Short Walk", Author: "Alex Stone", Authors: []string{"Alex Stone"}, Narrators: []string{"Sam Bell"}, Year: 2020, Duration: 120, HasCover: true, Description: "A walk through\nthe city.", Chapters: []book.Chapter{{Title: "Morning"}, {Title: "Evening", Start: 60}}}
	if f.wrong || f.shows < 3 {
		v.Title = "Wrong"
	}
	return v, nil
}

func setup(t *testing.T) (*pipeline.Runner, *Stage, book.Book, string) {
	t.Helper()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	data, err := os.ReadFile("../book/testdata/step-3.json")
	if err != nil {
		t.Fatal(err)
	}
	d, err := book.Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "working", book.FolderName(d.ID, d.Details.Title))
	folder := filepath.Join(root, "library", "Alex Stone", "Book")
	for _, dir := range []string{work, folder} {
		os.MkdirAll(dir, 0700)
		os.WriteFile(filepath.Join(dir, "pipeline.log"), []byte("log\n"), 0600)
		name := "audiobook.json"
		if dir == work {
			name = "pipeline.json"
		}
		os.WriteFile(filepath.Join(dir, name), data, 0600)
	}
	os.WriteFile(filepath.Join(folder, d.Audio.File), []byte("audio"), 0600)
	manifest := map[string]files.Digest{}
	for _, name := range []string{"pipeline.log", "audiobook.json", d.Audio.File} {
		v, err := files.Hash(t.Context(), filepath.Join(folder, name))
		if err != nil {
			t.Fatal(err)
		}
		manifest[name] = v
	}
	raw, _ := json.Marshal(manifest)
	b := book.Book{ID: d.ID, WorkDir: work, Stage: book.Publish, Status: book.Queued}
	if err = db.CreateBook(t.Context(), b, "x", "copy"); err != nil {
		t.Fatal(err)
	}
	if err = db.PlanImport(t.Context(), b.ID, store.ImportRecord{Path: folder, Document: data, Manifest: raw}); err != nil {
		t.Fatal(err)
	}
	if err = db.SaveStage(t.Context(), b, d, "ok", journal.Event{Stage: book.Import, Kind: "done"}); err != nil {
		t.Fatal(err)
	}
	st := &Stage{Store: db, Wait: 2 * time.Second, Poll: time.Millisecond}
	r := &pipeline.Runner{Root: root, Store: db, Stages: []pipeline.Stage{st}}
	return r, st, b, folder
}

func TestPublishWithoutServers(t *testing.T) {
	r, _, b, folder := setup(t)
	ctx := t.Context()
	if err := r.Work(ctx, true); err != nil {
		t.Fatal(err)
	}
	got, err := r.Store.FindBook(ctx, b.ID)
	if err != nil || got.Status != book.Imported {
		t.Fatal(got, err)
	}
	if _, err = os.Stat(b.WorkDir); !os.IsNotExist(err) {
		t.Fatal("working folder still exists", err)
	}
	if err = r.Store.CheckImport(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(filepath.Join(folder, "pipeline.log"))
	if err != nil || !strings.Contains(string(log), "PUBLISH    done") {
		t.Fatal(string(log), err)
	}
}

func TestPublish(t *testing.T) {
	for _, mode := range []string{"slow", "wrong", "down", "changed"} {
		t.Run(mode, func(t *testing.T) {
			r, st, b, folder := setup(t)
			p := &fake{name: "Plex", wrong: mode == "wrong", fail: mode == "down"}
			a := &fake{name: "Audiobookshelf"}
			st.Servers = []Server{p, a}
			if mode == "changed" {
				os.WriteFile(filepath.Join(folder, "A Short Walk.m4b"), []byte("changed"), 0600)
			}
			if err := r.Work(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			got, err := r.Store.FindBook(t.Context(), b.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "wrong" {
				diff, err := r.Store.Differences(t.Context(), b.ID)
				if err != nil || got.Status != book.Imported || len(diff) != 1 || diff[0].Source != "plex" || diff[0].Field != "title" || diff[0].Expected != "A Short Walk" || diff[0].Actual != "Wrong" || p.refreshes != 2 {
					t.Fatal(diff, got, err)
				}
			}
			if mode != "slow" && mode != "wrong" {
				if got.Status != book.NeedsApproval {
					t.Fatal(got)
				}
				if _, err = os.Stat(b.WorkDir); err != nil {
					t.Fatal(err)
				}
				if mode == "down" {
					line, _ := r.Store.LastLine(t.Context(), b.ID)
					if !strings.Contains(line, "can't reach Plex") {
						t.Fatal(line)
					}
					p.fail = false
					if err = r.RunFrom(t.Context(), b.ID, 0, "me"); err != nil {
						t.Fatal(err)
					}
					if err = r.Work(t.Context(), true); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "changed" {
					return
				}
			}
			if _, err = os.Stat(b.WorkDir); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			log, err := os.ReadFile(filepath.Join(folder, "pipeline.log"))
			if err != nil || !strings.Contains(string(log), "090 PUBLISH") {
				t.Fatal(string(log), err)
			}
			if mode == "wrong" {
				last, err := r.Store.LastLine(t.Context(), b.ID)
				if err != nil || strings.Contains(last, "Wrong") || !strings.Contains(last, "done") ||
					!strings.Contains(string(log), "Wrong") || strings.Count(string(log), "PUBLISH    started") != 1 {
					t.Fatal(string(log), err)
				}
			}
			if err = r.Store.CheckImport(t.Context(), b.ID); err != nil {
				t.Fatal(err)
			}
			if mode == "slow" && (p.shows != 3 || a.shows != 3 || p.refreshes != 1) {
				t.Fatal(p, a)
			}
			if mode == "slow" {
				for _, want := range []string{"checking what Plex and Audiobookshelf show", "Plex: found the book", "Audiobookshelf: found the book", "Plex: metadata matches", "Audiobookshelf: metadata matches"} {
					if !strings.Contains(string(log), want) {
						t.Errorf("missing %q in %s", want, log)
					}
				}
			}
		})
	}
}

func TestServerPresentation(t *testing.T) {
	raw, _ := os.ReadFile("../book/testdata/step-3.json")
	var d book.LibraryDocument
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	d.Details.Subtitle = "A guide"
	d.Details.Credits[1].Name = "Dr. Dr. Sam Bell"
	got := Shown{SortTitle: "Short Walk", Title: "A Short Walk: A guide", Author: "Alex Stone", Authors: []string{"Alex Stone"}, Narrators: []string{"Dr. Dr. Sam Bell"}, Year: 2020, Duration: 120, HasCover: true, Description: d.Details.Description}
	for _, mark := range d.FinalChapters.List {
		got.Chapters = append(got.Chapters, mark.Chapter)
	}
	if diff := Compare(&d, got, "Plex"); len(diff) != 0 {
		t.Fatal(diff)
	}
	got.Title = "A Short Walk: A guide (Walks 2)"
	if diff := Compare(&d, got, "Plex"); len(diff) != 0 {
		t.Fatal(diff)
	}
	got.Title = "A Short Walker"
	got.SortTitle = "Wrong"
	if diff := Compare(&d, got, "Plex"); len(diff) != 2 || !strings.Contains(diff[1], "Sort title") {
		t.Fatal(diff)
	}
	got.Title, got.Narrators = d.Details.Title, []string{"Sam Bell"}
	if diff := Compare(&d, got, "Audiobookshelf"); len(diff) != 0 {
		t.Fatal(diff)
	}
	got.Narrators = []string{"Sam Brown"}
	if diff := Compare(&d, got, "Audiobookshelf"); len(diff) != 1 || !strings.Contains(diff[0], "Sam Brown") || !strings.Contains(diff[0], "Sam Bell") {
		t.Fatal(diff)
	}
	got.Narrators = []string{"Sam Bell"}
	got.Title, got.Publisher = "Other", "New Press"
	got.Chapters[0].Title = "First"
	diff := strings.Join(Compare(&d, got, "Audiobookshelf"), "\n")
	for _, want := range []string{"Other", "A Short Walk", "New Press", "First", "Morning", "approved"} {
		if !strings.Contains(diff, want) {
			t.Fatal(diff)
		}
	}
}

type gatedServer struct {
	fake
	started chan<- string
	release <-chan struct{}
}

func (s *gatedServer) Scan(ctx context.Context, _ string) error {
	s.started <- s.name
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.release:
		return nil
	}
}
func TestConcurrentPublish(t *testing.T) {
	_, st, b, _ := setup(t)
	started := make(chan string, 2)
	release := make(chan struct{})
	st.Servers = []Server{&gatedServer{fake: fake{name: "Plex", wrong: true}, started: started, release: release}, &gatedServer{fake: fake{name: "Audiobookshelf", wrong: true}, started: started, release: release}}
	st.Wait = time.Minute
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan book.Result, 1)
	var progress []string
	go func() {
		result, err := st.RunWithProgress(ctx, b.WorkDir, &book.Document{ID: b.ID}, false, nil, func(msg string) { progress = append(progress, msg) })
		if err != nil {
			t.Error(err)
		}
		done <- result
	}()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("scans did not overlap")
		}
	}
	close(release)
	select {
	case result := <-done:
		if result.Outcome != book.Done || !strings.Contains(result.Message, "2 differences") || !strings.Contains(strings.Join(progress, "\n"), "Wrong") || !strings.Contains(strings.Join(progress, "\n"), "elapsed") {
			t.Fatal(result, progress)
		}
	case <-ctx.Done():
		t.Fatal("stable differences waited for the full timeout")
	}
}
func TestCompare(t *testing.T) {
	raw, _ := os.ReadFile("../book/testdata/step-3.json")
	var d book.LibraryDocument
	json.Unmarshal(raw, &d)
	got := Shown{SortTitle: "Short Walk", Title: "A Short Walk", Author: "Alex Stone", Authors: []string{"Alex Stone"}, Narrators: []string{"Sam Bell"}, Year: 2020, Duration: 122, HasCover: true, Description: "A walk through the city.", Chapters: []book.Chapter{{Title: "Morning"}, {Title: "Evening", Start: 60.1}}}
	if diff := Compare(&d, got, "Audiobookshelf"); len(diff) > 0 {
		t.Fatal(diff)
	}
	got.Chapters[1].Start = 60.2
	got.Chapters[1].Title = "Other"
	got.Duration = 123
	got.HasCover = false
	if diff := Compare(&d, got, "Audiobookshelf"); len(diff) != 4 {
		t.Fatal(diff)
	}
	if diff := Compare(&d, got, "Plex"); len(diff) != 2 {
		t.Fatal(diff)
	}
}

func TestPublishAgain(t *testing.T) {
	r, st, b, _ := setup(t)
	st.Servers = []Server{&fake{name: "Plex"}}
	if err := r.Work(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if err := r.Set(t.Context(), b.ID, "narrator", "New", "me"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.WorkDir, "pipeline.log")); err != nil {
		t.Fatal(err)
	}
	got, err := r.Store.Document(t.Context(), b.ID)
	if err != nil || got.Details.Credits[1].Name != "New" {
		t.Fatal(got, err)
	}
}

type pendingAudio struct{ fake }

func (p *pendingAudio) Show(ctx context.Context, id string) (Shown, error) {
	v, err := p.fake.Show(ctx, id)
	if p.refreshes < 2 {
		v.Duration = 0
	}
	return v, err
}

func TestPendingAudioGetsEarlyRescan(t *testing.T) {
	r, st, b, _ := setup(t)
	p := &pendingAudio{fake{name: "Audiobookshelf"}}
	st.Servers = []Server{p}
	if err := r.Work(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	got, err := r.Store.FindBook(t.Context(), b.ID)
	if err != nil || got.Status != book.Imported || p.shows > 6 {
		t.Fatal(got, p.shows, err)
	}
}
