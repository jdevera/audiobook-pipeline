package service

import (
	"context"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/check"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

type AddRequest struct {
	Path       string
	Move       bool
	PauseAfter book.Stage
}
type Summary struct {
	Title    string
	Book     book.Book
	LastLine string
	Progress string                `json:",omitempty"`
	Live     map[book.Stage]string `json:",omitempty"`
}
type Detail struct {
	ChapterDefaults *book.ChapterSettings `json:"chapter_defaults,omitempty"`
	CanSuggest      bool                  `json:"can_suggest,omitempty"`
	Book            book.Book
	Document        *book.Document
	Events          []journal.Event
	Differences     []book.Difference     `json:"differences,omitempty"`
	Progress        string                `json:",omitempty"`
	Live            map[book.Stage]string `json:",omitempty"`
}

func (d Detail) Title() string {
	if d.Document != nil && d.Document.Details != nil && d.Document.Details.Title != "" {
		return d.Document.Details.Title
	}
	return d.Book.TitleGuess
}

type Service interface {
	Check(context.Context, string, bool) (check.Report, error)
	LastCheck(context.Context) (check.Report, error)
	Library(context.Context) ([]LibraryBook, error)
	LibraryJSON(context.Context, string) ([]byte, error)
	Authors(context.Context) ([]book.Author, error)
	Author(context.Context, string) (book.Author, error)
	SetAuthor(context.Context, string, string, string, []byte) error
	Add(context.Context, AddRequest) (book.Book, error)
	List(context.Context, bool) ([]Summary, error)
	WorkerActive(context.Context) (bool, error)
	Show(context.Context, string) (Detail, error)
	Resolve(context.Context, string) (book.Book, error)
	Approve(context.Context, string, book.Stage) error
	Pause(context.Context, string, book.Stage) error
	Resume(context.Context, string) error
	RunFrom(context.Context, string, book.Stage) error
	Cancel(context.Context, string) error
	Set(context.Context, string, string, string) error
	Chapters(context.Context, string) (string, error)
	SetChapters(context.Context, string, string) error
	Checkout(context.Context, string, string) error
	Checkin(context.Context, string) error
	Discard(context.Context, string) error
	SetCover(context.Context, string, []byte) error
	Cover(context.Context, string) ([]byte, error)
	EditionCover(context.Context, string, int) ([]byte, error)
	Clip(context.Context, string, int) ([]byte, error)
	ClipAt(context.Context, string, float64) ([]byte, error)
	SuggestChapters(context.Context, string, chapters.Feedback) (chapters.Advice, error)
}
type Error struct{ Code, Message string }

func (e *Error) Error() string { return e.Message }
