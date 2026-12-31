package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

type AlreadyAddedError struct{ ID string }

func (e *AlreadyAddedError) Error() string { return "already added: " + e.ID }
func (r *Runner) Add(ctx context.Context, path string, move bool, pauseAfter book.Stage, actor string) (book.Book, error) {
	var b book.Book
	path, err := filepath.Abs(path)
	if err != nil {
		return b, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return b, err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return b, fmt.Errorf("unsupported file: %s", path)
	}
	if old, ok, err := r.Store.BookForSource(ctx, path); err != nil {
		return b, err
	} else if ok {
		return b, &AlreadyAddedError{old.ID}
	}
	if move {
		if old, ok, err := r.Store.PendingMove(ctx, path); err != nil {
			return b, err
		} else if ok {
			return old, nil
		}
	}
	title := filepath.Base(path)
	if !info.IsDir() {
		title = strings.TrimSuffix(title, filepath.Ext(title))
	}
	id := book.NewID()
	dir := filepath.Join(r.Root, "working", book.FolderName(id, title))
	if err = os.MkdirAll(filepath.Dir(dir), 0777); err != nil {
		return b, err
	} // #nosec G301 -- Shared working folders use the umask.
	if err = os.Mkdir(dir, 0777); err != nil {
		return b, err
	} // #nosec G301 -- Shared working folders use the umask.
	mode := "copy"
	if move {
		mode = "move"
	}
	d := book.Document{Version: 1, ID: id, TitleGuess: title, Source: book.Source{Path: path, Mode: mode}}
	now := time.Now()
	b = book.Book{ID: id, TitleGuess: title, WorkDir: dir, Status: book.Queued, Stage: book.Intake, PauseAfter: pauseAfter, CreatedAt: now, UpdatedAt: now}
	if err = d.Save(filepath.Join(dir, "pipeline.json")); err == nil {
		err = r.Store.CreateBook(ctx, b, path, mode)
	}
	if err != nil {
		return book.Book{}, errors.Join(err, os.RemoveAll(dir))
	}
	return b, r.record(ctx, b, b.Status, actor, "note", "added "+path)
}
func (r *Runner) editable(ctx context.Context, id string) (book.Book, error) {
	b, err := r.Store.FindBook(ctx, id)
	if err != nil {
		return b, err
	}
	if b.ID != id {
		return b, errors.New("expected full book ID")
	}
	if b.Status == book.Imported || b.Status == book.Replaced || b.Status == book.Cancelled || b.Status == book.Cancelling || b.Status == book.CheckedOut {
		return b, fmt.Errorf("book is %s", b.Status)
	}
	return b, nil
}
func (r *Runner) Approve(ctx context.Context, id string, s book.Stage, actor string) error {
	b, err := r.editable(ctx, id)
	if err != nil {
		return err
	}
	if b.Status != book.NeedsApproval || b.Stage != s {
		return errors.New("book is not waiting for this approval")
	}
	events, err := r.Store.Events(ctx, b.ID)
	if err != nil {
		return err
	}
	msg := actor + " accepted"
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Stage == s && events[i].Kind == "NEEDS YOU" {
			msg += ": " + events[i].Message
			break
		}
	}
	b.Status = book.Queued
	return r.record(ctx, b, book.NeedsApproval, actor, "approved", msg)
}
func (r *Runner) PauseAfter(ctx context.Context, id string, s book.Stage, actor string) error {
	b, err := r.editable(ctx, id)
	if err != nil {
		return err
	}
	e := journal.Event{At: time.Now(), Stage: b.Stage, Kind: "note", Message: "pause after " + s.Number(), Actor: actor}
	if err = r.Store.Pause(ctx, b, s, e); err != nil {
		return err
	}
	appendLog(b.WorkDir, e)
	return nil
}
func (r *Runner) Resume(ctx context.Context, id, actor string) error {
	b, err := r.editable(ctx, id)
	if err != nil {
		return err
	}
	if b.Status != book.Paused {
		return errors.New("book is not paused")
	}
	b.Status = book.Queued
	return r.record(ctx, b, book.Paused, actor, "resumed", "")
}

func (r *Runner) RunFrom(ctx context.Context, id string, s book.Stage, actor string) error {
	b, err := r.editable(ctx, id)
	if err != nil {
		return err
	}
	if b.Status == book.Running {
		return errors.New("book is running")
	}
	expected := b.Status
	if s != 0 {
		if s > b.Stage {
			return errors.New("cannot start beyond the current stage")
		}
		b.Stage = s
	}
	b.Status = book.Queued
	e := journal.Event{At: time.Now(), Stage: b.Stage, Kind: "note", Message: "queued to run again", Actor: actor}
	if s != 0 {
		e.Kind = "rerun"
		e.Message = "queued to run again from " + s.Label()
	}
	if err = r.Store.Transition(ctx, b, expected, e, s); err != nil {
		return err
	}
	appendLog(b.WorkDir, e)
	r.wake()
	return nil
}
func (r *Runner) Cancel(ctx context.Context, id, actor string) error {
	b, err := r.Store.FindBook(ctx, id)
	if err == nil && (b.ID != id || b.Status == book.Changing || b.Status == book.Replaced || b.Status == book.Imported || b.Status == book.Cancelled || b.Status == book.Cancelling) {
		return errors.New("cannot cancel this book")
	}
	if err != nil {
		return err
	}
	if b.Status == book.Running {
		b.Status = book.Cancelling
		return r.record(ctx, b, book.Running, actor, "note", "cancel requested")
	}
	return r.cancel(ctx, b, actor)
}
func (r *Runner) cancel(ctx context.Context, b book.Book, actor string) error {
	dir := b.WorkDir
	if filepath.Dir(dir) != filepath.Join(r.Root, "working") || dir != filepath.Clean(dir) {
		return errors.New("unsafe working folder")
	}
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		e := journal.Event{At: time.Now(), Stage: b.Stage, Kind: "cancelled", Actor: actor}
		expected := b.Status
		b.Status = book.Cancelled
		return r.Store.Transition(ctx, b, expected, e, 0)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("unsafe working folder")
	}
	if !strings.HasPrefix(filepath.Base(dir), b.ID+" - ") {
		return errors.New("wrong book ID")
	}
	if d, err := book.Load(filepath.Join(dir, "pipeline.json")); err == nil && d.ID != b.ID {
		return errors.New("wrong book ID")
	}
	expected := b.Status
	if expected != book.Cancelling {
		b.Status = book.Cancelling
		if err = r.record(ctx, b, expected, actor, "note", "cancel requested"); err != nil {
			return err
		}
	}
	source, err := r.Store.Source(ctx, b.ID)
	if err != nil {
		return err
	}
	if source.Mode == "move" {
		src := filepath.Join(dir, "source")
		title := b.TitleGuess
		if _, err = os.Lstat(src); os.IsNotExist(err) {
			src = filepath.Join(dir, "source.partial")
			if _, err = os.Lstat(filepath.Join(src, filepath.Base(source.Path))); os.IsNotExist(err) {
				src = ""
				if filepath.Dir(source.Path) == filepath.Join(r.Root, "inbox") {
					src = source.Path
					title = filepath.Base(src)
				}
			}
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if src != "" {
			if err = r.returnFiles(src, title); err != nil {
				return err
			}
		}
	}
	b.Status = book.Cancelled
	if err = os.RemoveAll(dir); err != nil {
		return err
	}
	return r.Store.Transition(ctx, b, book.Cancelling, journal.Event{At: time.Now(), Stage: b.Stage, Kind: "cancelled", Actor: actor}, 0)
}
func (r *Runner) returnFiles(src, title string) error {
	dir := filepath.Join(r.Root, "returned")
	if err := os.MkdirAll(dir, 0777); err != nil {
		return err
	} // #nosec G301 -- Shared working folders use the umask.
	name := strings.TrimPrefix(book.FolderName("", title), " - ")
	if name == "" || name == "." || name == ".." {
		name = "book"
	}
	for i := 1; ; i++ {
		dest := filepath.Join(dir, name)
		if i > 1 {
			dest += fmt.Sprintf(" (%d)", i)
		}
		if _, err := os.Lstat(dest); os.IsNotExist(err) {
			return os.Rename(src, dest)
		} else if err != nil {
			return err
		}
	}
}
