package history

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

func TestRetention(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "working", "b1 - Book")
	covers := filepath.Join(work, "gathered", "covers")
	if err := os.MkdirAll(covers, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cover.png", "other.jpg"} {
		if err := os.WriteFile(filepath.Join(covers, name), []byte("image"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "book.m4b"), []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	d := &book.Document{ID: "b1", Version: 1, TitleGuess: "Book", Editions: []book.Edition{{ASIN: "test"}}}
	rec := Build(d, []journal.Event{{Stage: book.Gather, Kind: "started", At: t0}, {Stage: book.Gather, Kind: "done", At: t0.Add(3 * time.Second), Message: "one edition"}}, nil)
	if rec.Stages["gather"].Seconds != 3 || rec.Version != 1 {
		t.Fatal(rec)
	}
	if err := Save(t.Context(), root, work, rec, t0); err != nil {
		t.Fatal(err)
	}
	runs, err := List(root, d.ID, t0)
	if err != nil || len(runs) != 1 {
		t.Fatal(runs, err)
	}
	run := runs[0]
	if err = Keep(root, d.ID, run.ID, true); err != nil {
		t.Fatal(err)
	}
	if err = Expire(root, t0.Add(91*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	data, err := Read(root, d.ID, run.ID)
	if err != nil || len(data.Covers) != 2 || data.ID != d.ID {
		t.Fatal(data, err)
	}
	if _, err = os.Stat(filepath.Join(root, "history", d.ID, run.ID, "book.m4b")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err = Keep(root, d.ID, run.ID, false); err != nil {
		t.Fatal(err)
	}
	if err = Expire(root, t0.Add(91*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err = Read(root, d.ID, run.ID); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err = Keep(root, d.ID, "../", true); err == nil {
		t.Fatal("invalid run")
	}
}
