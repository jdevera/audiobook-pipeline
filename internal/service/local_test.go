package service

import (
	"os"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/intake"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

func setup(t *testing.T) (Service, *pipeline.Runner) {
	dir := t.TempDir()
	s, err := store.Open(dir + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	r := &pipeline.Runner{Root: dir, Store: s, Stages: []pipeline.Stage{intake.Stage{}}}
	return NewLocal(r, "me"), r
}
func TestLiveProgress(t *testing.T) {
	s, r := setup(t)
	ctx := t.Context()
	b, err := s.Add(ctx, AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	b.Stage, b.Status = book.Transform, book.Running
	if err = r.Store.UpdateBook(ctx, b); err != nil {
		t.Fatal(err)
	}
	for _, msg := range []string{"track 1/45", "track 2/45"} {
		if err = r.Store.SetProgress(ctx, b.ID, b.Stage, msg); err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.List(ctx, false)
	if err != nil || len(items) != 1 || !strings.Contains(items[0].Progress, "track 2/45") || !strings.Contains(items[0].LastLine, "added") {
		t.Fatal(items, err)
	}
	d, err := s.Show(ctx, b.ID)
	if err != nil || !strings.Contains(d.Progress, "track 2/45") || len(d.Events) != 1 {
		t.Fatal(d, err)
	}
	data, err := os.ReadFile(b.WorkDir + "/pipeline.log")
	if err != nil || strings.Contains(string(data), "track") {
		t.Fatal(string(data), err)
	}
	b.Stage = book.ChaptersStage
	if err = r.Store.UpdateBook(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err = r.Store.SetProgress(ctx, b.ID, b.Stage, "checking 12/45 marks"); err != nil {
		t.Fatal(err)
	}
	items, err = s.List(ctx, false)
	if err != nil || len(items) != 1 || !strings.Contains(items[0].Progress, "050 CHAPTERS") || !strings.Contains(items[0].Progress, "checking 12/45") {
		t.Fatal(items, err)
	}
	b.Status = book.Finished
	if err = r.Store.UpdateBook(ctx, b); err != nil {
		t.Fatal(err)
	}
	d, err = s.Show(ctx, b.ID)
	if err != nil || d.Progress != "" {
		t.Fatal(d, err)
	}
}
func TestAddTwice(t *testing.T) {
	s, _ := setup(t)
	path := t.TempDir()
	b, err := s.Add(t.Context(), AddRequest{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Add(t.Context(), AddRequest{Path: path + "/"})
	if err == nil || !strings.Contains(err.Error(), b.ID) {
		t.Fatal(err)
	}
	list, err := s.List(t.Context(), true)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
}
func TestAddMove(t *testing.T) {
	for _, move := range []bool{false, true} {
		s, r := setup(t)
		path := mediatest.Tone(t, t.TempDir(), "a.mp3", mediatest.ToneOpts{})
		before, _ := os.ReadFile(path)
		b, err := s.Add(t.Context(), AddRequest{Path: path, Move: move})
		if err != nil {
			t.Fatal(err)
		}
		if err = r.Work(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		d, err := s.Show(t.Context(), b.ID)
		if err != nil || d.Book.Status != book.Finished {
			t.Fatal(d, err)
		}
		data, err := os.ReadFile(path)
		if move && !os.IsNotExist(err) || !move && (err != nil || string(data) != string(before)) {
			t.Fatal(err)
		}
	}
}
func TestAddMissingPath(t *testing.T) {
	s, _ := setup(t)
	_, err := s.Add(t.Context(), AddRequest{Path: t.TempDir() + "/missing"})
	if err == nil {
		t.Fatal("missing")
	}
	list, err := s.List(t.Context(), true)
	if err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}
func TestListMissingLog(t *testing.T) {
	s, _ := setup(t)
	item, err := s.Add(t.Context(), AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(item.WorkDir + "/pipeline.log")
	items, err := s.List(t.Context(), false)
	if err != nil || len(items) != 1 || !strings.Contains(items[0].LastLine, "added") {
		t.Fatal(items, err)
	}
}
