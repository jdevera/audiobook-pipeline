package ready

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/correct"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

func setup(t *testing.T) (Stage, string, *book.Document) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	mediatest.Tone(t, dir, "book.m4b", mediatest.ToneOpts{Seconds: 5})
	f, err := os.Create(filepath.Join(dir, "cover.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 20, 20))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	d := &book.Document{Version: 1, ID: "book", Audio: &book.Audio{File: "book.m4b", Duration: 5}, Details: &book.Details{Title: "Spin", SortTitle: "Spin", Language: "en", FileUnder: "A", Credits: []book.Credit{{Name: "A", Role: "author"}, {Name: "B", Role: "narrator"}}, Cover: &book.Cover{File: "cover.png"}, Audible: &book.Audible{ASIN: "B002V0Q3UI", Store: "us"}}, FinalChapters: &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "Start"}}, {Chapter: book.Chapter{Start: 2, Title: "End"}}}}}
	b := book.Book{ID: d.ID, Status: book.Queued}
	if err = db.CreateBook(t.Context(), b, "x", "copy"); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []book.Stage{book.Match, book.ChaptersStage} {
		if err = db.SaveStage(t.Context(), b, d, "ok", journal.Event{Kind: "done", Stage: stage}); err != nil {
			t.Fatal(err)
		}
	}
	return Stage{Store: db}, dir, d
}

func TestReady(t *testing.T) {
	s, dir, d := setup(t)
	check := func(wants ...string) {
		t.Helper()
		r, err := s.Run(t.Context(), dir, d, true, nil)
		if err != nil || len(wants) == 0 && r.Outcome != book.Done || len(wants) > 0 && r.Outcome != book.NeedsYou {
			t.Fatal(r, err)
		}
		for _, w := range wants {
			if !strings.Contains(r.Message, w) {
				t.Fatal(w, r)
			}
		}
	}
	check()
	d.Details.SortTitle = " "
	check("no sort title")
	d.Details.SortTitle = "Spin"
	d.Details.Language = ""
	cover := d.Details.Cover
	d.Details.Cover = nil
	check("not ready: no language; no cover (fix in 040 Match)")
	d.Details.Cover = cover
	d.Details.Language = "en"
	d.Details.Audible = nil
	check("edition")
	correct.Set(d, "edition", "none", "me")
	check()
	d.Details.FileUnder = "Other"
	check("file_under")
	correct.Set(d, "file_under", "Other", "me")
	check()
	d.FinalChapters.List[0].Start = 1
	d.FinalChapters.List[1].Start = 1
	check("start at 0", "increase")
	d.FinalChapters.List[1].Start = 5
	check("outside")
	d.FinalChapters = nil
	d.Details.Title = ""
	d.Details.Credits = nil
	os.WriteFile(filepath.Join(dir, "cover.png"), []byte("broken"), 0600)
	os.Remove(filepath.Join(dir, "book.m4b"))
	s.Store.ForgetFrom(t.Context(), d.ID, book.Match)
	check("book.m4b", "no author", "no narrator", "no title", "cover", "no chapters", "Match", "Chapters")
}

func TestDuplicateDuringPublish(t *testing.T) {
	s, dir, d := setup(t)
	old := *d
	old.ID = "earlier"
	b := book.Book{ID: old.ID, Status: book.Running, Stage: book.Publish}
	if err := s.Store.CreateBook(t.Context(), b, "x", "copy"); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SaveStage(t.Context(), b, &old, "ok", journal.Event{Kind: "done", Stage: book.Import}); err != nil {
		t.Fatal(err)
	}
	result, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || result.Outcome != book.NeedsYou || !strings.Contains(result.Message, old.ID) {
		t.Fatal(result, err)
	}
}

func TestDuplicate(t *testing.T) {
	s, dir, d := setup(t)
	old := *d
	old.ID = "b7k2m4qx"
	b := book.Book{ID: old.ID, Status: book.Imported}
	if err := s.Store.CreateBook(t.Context(), b, "x", "copy"); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SaveStage(t.Context(), b, &old, "ok", journal.Event{Kind: "done", Stage: book.Import}); err != nil {
		t.Fatal(err)
	}
	for _, answer := range []string{"", "keep", "replace"} {
		if answer != "" {
			owner, err := correct.Set(d, "duplicate", answer, "me")
			if err != nil || owner != book.Ready {
				t.Fatal(owner, err)
			}
		}
		r, err := s.Run(t.Context(), dir, d, true, nil)
		if err != nil || answer == "" && r.Message != "already in the library: b7k2m4qx Spin. Keep both recordings or replace the old one?" || answer != "" && r.Outcome != book.Done {
			t.Fatal(r, err)
		}
	}
	if _, err := correct.Set(d, "duplicate", "yes", "me"); err == nil {
		t.Fatal("invalid answer")
	}
	correct.Set(d, "duplicate", correct.Reset, "me")
	d.Details.Audible = nil
	correct.Set(d, "edition", "none", "me")
	d.Audio.Duration = 5.04
	r, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou {
		t.Fatal(r, err)
	}
	d.Audio.Duration = 5.1
	r, err = s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.Done {
		t.Fatal(r, err)
	}
}
