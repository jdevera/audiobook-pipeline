package pipeline

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/correct"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

func (r *Runner) Set(ctx context.Context, id, field, value, actor string) error {
	b, err := r.Store.FindBook(ctx, id)
	if err != nil {
		return err
	}
	if b.ID != id {
		return errors.New("expected full book ID")
	}
	pending, err := r.Store.Pending(ctx, id)
	if err != nil {
		return err
	}
	if b.Status == book.Imported || pending.Target == id {
		return r.change(ctx, b, field, value, actor)
	}
	b, err = r.editable(ctx, id)
	if err != nil {
		return err
	}
	if b.Status == book.Running || b.Status == book.CheckedOut {
		return fmt.Errorf("book is %s", b.Status)
	}
	path := filepath.Join(b.WorkDir, "audiobook.json")
	d, err := book.Load(path)
	if err != nil {
		return err
	}
	if d.ID != id {
		return errors.New("wrong book ID")
	}
	old := d.Corrections[field].Value
	if _, ok := d.Corrections[field]; !ok && field == "title" && d.Details != nil {
		old = d.Details.Title
	}
	owner, err := correct.Set(d, field, value, actor)
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("%s: %q → %q", field, old, value)
	if value == correct.Reset {
		msg = "reset " + field
	}
	expected := b.Status
	b.Status = book.Queued
	b.Stage = owner
	e := journal.Event{At: time.Now(), Stage: owner, Kind: "corrected", Message: msg, Actor: actor}
	if err = d.Save(path); err != nil {
		return err
	}
	if err = r.Store.Transition(ctx, b, expected, e, owner); err != nil {
		return err
	}
	appendLog(b.WorkDir, e)
	r.wake()
	return nil
}
