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
