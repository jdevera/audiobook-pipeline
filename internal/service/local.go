package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type local struct {
	r     *pipeline.Runner
	actor string
}

func NewLocal(r *pipeline.Runner, actor string) Service { return &local{r, actor} }
func translate(err error, code string) error {
	if err == nil {
		return nil
	}
	var ambiguous *store.AmbiguousError
	var added *pipeline.AlreadyAddedError
	switch {
	case errors.Is(err, store.ErrNotFound):
		code = "not_found"
	case errors.As(err, &ambiguous):
		code = "ambiguous"
	case errors.As(err, &added):
		code = "already_added"
	case os.IsNotExist(err) && code == "refused":
		code = "no_such_path"
	}
	return &Error{code, err.Error()}
}
func (l *local) Add(ctx context.Context, r AddRequest) (book.Book, error) {
	b, err := l.r.Add(ctx, r.Path, r.Move, r.PauseAfter, l.name())
	return b, translate(err, "refused")
}
func (l *local) Resolve(ctx context.Context, ref string) (book.Book, error) {
	b, err := l.r.Store.FindBook(ctx, ref)
	return b, translate(err, "internal")
}
func (l *local) WorkerActive(ctx context.Context) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return l.r.WorkerActive()
}
func (l *local) List(ctx context.Context, all bool) ([]Summary, error) {
	books, err := l.r.Store.ListBooks(ctx, all)
	if err != nil {
		return nil, translate(err, "internal")
	}
	out := make([]Summary, 0, len(books))
	for _, b := range books {
		line, err := l.r.Store.LastLine(ctx, b.ID)
		if err != nil {
			return nil, translate(err, "internal")
		}
		var live map[book.Stage]string
		if b.Status == book.Running {
			live, err = l.r.Store.Progress(ctx, b.ID)
			if err != nil {
				return nil, translate(err, "internal")
			}
		}
		title, err := l.r.Store.DisplayTitle(ctx, b.ID)
		if err != nil {
			return nil, translate(err, "internal")
		}
		out = append(out, Summary{Book: b, Title: title, LastLine: line, Progress: progressText(live), Live: live})
	}
	return out, nil
}
func progressText(live map[book.Stage]string) string {
	var lines []string
	for n := book.Intake; n <= book.Publish; n += 10 {
		if line := live[n]; line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}
func (l *local) Show(ctx context.Context, ref string) (Detail, error) {
	b, err := l.Resolve(ctx, ref)
	if err != nil {
		return Detail{}, err
	}
	events, err := l.r.Store.Events(ctx, b.ID)
	if err != nil {
		return Detail{}, translate(err, "internal")
	}
	d := Detail{Book: b, Events: events}
	d.CanSuggest = b.Stage == book.ChaptersStage && b.Status == book.NeedsApproval && l.advisor().Enabled()
	if b.Stage == book.ChaptersStage && b.Status == book.NeedsApproval {
		for _, stage := range l.r.Stages {
			if s, ok := stage.(chapters.Stage); ok && (s.Open != nil || s.Listener != nil) {
				defaults := s.Defaults()
				d.ChapterDefaults = &defaults
			}
		}
	}
	if b.Stage == book.Publish || b.Status == book.Imported {
		d.Differences, err = l.r.Store.Differences(ctx, b.ID)
		if err != nil {
			return d, translate(err, "internal")
		}
	}
	if b.Status == book.Running {
		d.Live, err = l.r.Store.Progress(ctx, b.ID)
		d.Progress = progressText(d.Live)
		if err != nil {
			return d, translate(err, "internal")
		}
	}
	pending, err := l.r.Store.Pending(ctx, b.ID)
	if err != nil {
		return d, translate(err, "internal")
	}
	if b.Status == book.Imported || b.Stage == book.Publish || pending.Target == b.ID {
		d.Document, err = l.r.Store.Document(ctx, b.ID)
	} else if b.Status != book.Cancelled {
		d.Document, err = book.Load(filepath.Join(b.WorkDir, "pipeline.json"))
	}
	return d, translate(err, "internal")
}
func (l *local) Approve(ctx context.Context, id string, s book.Stage) error {
	return translate(l.r.Approve(ctx, id, s, l.name()), "refused")
}
func (l *local) Pause(ctx context.Context, id string, s book.Stage) error {
	return translate(l.r.PauseAfter(ctx, id, s, l.name()), "refused")
}
func (l *local) Resume(ctx context.Context, id string) error {
	return translate(l.r.Resume(ctx, id, l.name()), "refused")
}
func (l *local) RunFrom(ctx context.Context, id string, s book.Stage) error {
	return translate(l.r.RunFrom(ctx, id, s, l.name()), "refused")
}
func (l *local) Cancel(ctx context.Context, id string) error {
	return translate(l.r.Cancel(ctx, id, l.name()), "refused")
}
func (l *local) name() string {
	if l.actor != "" {
		return l.actor
	}
	return l.r.Actor
}
func (l *local) Set(ctx context.Context, id, field, value string) error {
	return translate(l.r.Set(ctx, id, field, value, l.name()), "refused")
}
func (l *local) advisor() chapters.Advisor {
	for _, stage := range l.r.Stages {
		if s, ok := stage.(chapters.Stage); ok {
			return s.Advisor
		}
	}
	return chapters.Advisor{}
}

func (l *local) SuggestChapters(ctx context.Context, id string, feedback chapters.Feedback) (chapters.Advice, error) {
	d, err := l.Show(ctx, id)
	if err != nil {
		return chapters.Advice{}, err
	}
	if d.Book.ID != id || !d.CanSuggest || d.Document == nil {
		return chapters.Advice{}, &Error{"refused", "chapter suggestions are unavailable for this book"}
	}
	result, err := l.advisor().Suggest(ctx, d.Document, feedback)
	return result, translate(err, "refused")
}

func (l *local) Clip(ctx context.Context, id string, mark int) ([]byte, error) {
	return l.clip(ctx, id, mark, nil)
}
func (l *local) ClipAt(ctx context.Context, id string, at float64) ([]byte, error) {
	return l.clip(ctx, id, 0, &at)
}
func (l *local) clip(ctx context.Context, id string, mark int, position *float64) ([]byte, error) {
	d, err := l.Show(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Book.ID != id || d.Book.Status != book.NeedsApproval || d.Book.Stage != book.ChaptersStage ||
		d.Document == nil || d.Document.FinalChapters == nil {
		return nil, &Error{"refused", "no such chapter waiting for review"}
	}
	var at float64
	switch {
	case position != nil:
		at = *position
	case mark >= 1 && mark <= len(d.Document.FinalChapters.List):
		at = d.Document.FinalChapters.List[mark-1].Start
	default:
		return nil, &Error{"refused", "no such chapter waiting for review"}
	}
	if d.Document.Audio == nil || !(at >= 0 && at < d.Document.Audio.Duration) {
		return nil, &Error{"refused", "choose a time within the audio"}
	}
	var tools media.Tools
	for _, stage := range l.r.Stages {
		if s, ok := stage.(chapters.Stage); ok {
			tools = s.Tools
		}
	}
	return tools.Clip(ctx, filepath.Join(d.Book.WorkDir, "book.m4b"), at)
}
func (l *local) Chapters(ctx context.Context, id string) (string, error) {
	d, err := l.Show(ctx, id)
	if err != nil {
		return "", err
	}
	if d.Document == nil {
		return "", &Error{"refused", "no chapter list"}
	}
	if c, ok := d.Document.Corrections["chapters"]; ok {
		return c.Value, nil
	}
	if d.Document.FinalChapters == nil {
		return "", &Error{"refused", "no chapter list"}
	}
	var marks []book.Chapter
	for _, c := range d.Document.FinalChapters.List {
		marks = append(marks, c.Chapter)
	}
	return chapters.Format(marks), nil
}
func (l *local) SetChapters(ctx context.Context, id, text string) error {
	list, err := chapters.ParseFile([]byte(text))
	if err != nil {
		return translate(err, "refused")
	}
	return l.Set(ctx, id, "chapters", chapters.Format(list))
}

func (l *local) LibraryJSON(ctx context.Context, id string) ([]byte, error) {
	rec, err := l.r.Store.ImportRecord(ctx, id)
	if err != nil {
		return nil, translate(err, "internal")
	}
	if len(rec.Document) == 0 {
		return nil, &Error{"not_found", "no library metadata"}
	}
	return rec.Document, nil
}

type LibraryBook struct {
	Authors                                  []book.Credit
	ID, Title, Path                          string
	SortTitle, Author, Narrator, ReleaseDate string
	Duration                                 float64
}

func (l *local) Library(ctx context.Context) ([]LibraryBook, error) {
	list, err := l.r.Store.Imported(ctx)
	if err != nil {
		return nil, translate(err, "internal")
	}
	out := make([]LibraryBook, 0, len(list))
	for _, d := range list {
		rec, err := l.r.Store.ImportRecord(ctx, d.ID)
		if err != nil {
			return nil, translate(err, "internal")
		}
		item := LibraryBook{ID: d.ID, Title: d.Details.Title, Path: rec.Path, SortTitle: d.Details.SortTitle, ReleaseDate: d.Details.ReleaseDate}
		var authors, narrators []string
		for _, credit := range d.Details.Credits {
			switch credit.Role {
			case "author":
				item.Authors = append(item.Authors, credit)
				authors = append(authors, credit.Name)
			case "narrator":
				narrators = append(narrators, credit.Name)
			}
		}
		item.Author = strings.Join(authors, ", ")
		item.Narrator = strings.Join(narrators, ", ")
		if d.Audio != nil {
			item.Duration = d.Audio.Duration
		}
		out = append(out, item)
	}
	return out, nil
}
