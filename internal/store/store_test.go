package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

func setup(t *testing.T) (*Store, book.Book) {
	s, e := Open(t.TempDir() + "/db")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	b := book.Book{ID: "babcdefg", TitleGuess: "A book", Status: book.Queued, CreatedAt: time.Now()}
	if e = s.CreateBook(t.Context(), b, "x", "copy"); e != nil {
		t.Fatal(e)
	}
	return s, b
}
func TestFindBook(t *testing.T) {
	s, b := setup(t)
	ctx := t.Context()
	other := b
	other.ID = "babcxyzq"
	other.TitleGuess = "Other book"
	if e := s.CreateBook(ctx, other, "y", "move"); e != nil {
		t.Fatal(e)
	}
	got, e := s.FindBook(ctx, "babcd")
	if e != nil || got.ID != b.ID {
		t.Fatal(got, e)
	}
	_, e = s.FindBook(ctx, "book")
	if e == nil || !strings.Contains(e.Error(), b.ID) || !strings.Contains(e.Error(), other.ID) {
		t.Fatal(e)
	}
	if _, e = s.FindBook(ctx, "unknown"); !errors.Is(e, ErrNotFound) {
		t.Fatal(e)
	}
}
func save(t *testing.T, s *Store, b book.Book, stage book.Stage) {
	b.Stage = stage
	if e := s.SaveStage(t.Context(), b, &book.Document{Version: 1, ID: b.ID}, "old", journal.Event{Stage: stage, Kind: "done"}); e != nil {
		t.Fatal(e)
	}
}
func TestSaveStageIsAtomic(t *testing.T) {
	s, b := setup(t)
	save(t, s, b, 10)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b.Stage = 20
	if e := s.SaveStage(ctx, b, &book.Document{Version: 1, ID: "new"}, "new", journal.Event{Stage: 20}); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	var data string
	if e := s.db.QueryRow("select document from books").Scan(&data); e != nil || !strings.Contains(data, b.ID) {
		t.Fatal(data, e)
	}
	events, e := s.Events(t.Context(), b.ID)
	if e != nil || len(events) != 1 {
		t.Fatal(events, e)
	}
	m, e := s.StageInputs(t.Context(), b.ID)
	if e != nil || len(m) != 1 || m[10] != "old" {
		t.Fatal(m, e)
	}
}
func TestForgetFrom(t *testing.T) {
	s, b := setup(t)
	save(t, s, b, 10)
	save(t, s, b, 20)
	if e := s.ForgetFrom(t.Context(), b.ID, 20); e != nil {
		t.Fatal(e)
	}
	m, e := s.StageInputs(t.Context(), b.ID)
	if e != nil || len(m) != 1 || m[10] != "old" {
		t.Fatal(m, e)
	}
}
func TestReopen(t *testing.T) {
	s, b := setup(t)
	save(t, s, b, 10)
	path := s.path
	if e := s.Close(); e != nil {
		t.Fatal(e)
	}
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	got, ok, e := s.BookForSource(t.Context(), "x")
	if e != nil || !ok || got.Stage != 10 || !got.CreatedAt.Equal(b.CreatedAt) {
		t.Fatal(got, e)
	}
	events, e := s.Events(t.Context(), b.ID)
	if e != nil || len(events) != 1 || events[0].Kind != "done" {
		t.Fatal(events, e)
	}
}
func TestActiveFirst(t *testing.T) {
	s, b := setup(t)
	ctx := t.Context()
	b.Status = book.Cancelled
	s.UpdateBook(ctx, b)
	newBook := b
	newBook.ID = "bnew"
	newBook.Status = book.Queued
	s.CreateBook(ctx, newBook, "y", "copy")
	got, err := s.FindBook(ctx, "book")
	if err != nil || got.ID != newBook.ID {
		t.Fatal(got, err)
	}
	newBook.ID = "bother"
	s.CreateBook(ctx, newBook, "z", "copy")
	_, err = s.FindBook(ctx, "book")
	var ambiguous *AmbiguousError
	if !errors.As(err, &ambiguous) || len(ambiguous.Books) != 2 {
		t.Fatal(err)
	}
}
