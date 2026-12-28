package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func owned(d *book.Document, n book.Stage) string {
	var value any
	switch n {
	case book.Intake:
		value = d.Source
	case book.Transform:
		value = []any{d.Audio, d.Chapters}
	case book.Gather:
		value = d.Editions
	case book.Match:
		value = d.Details
	case book.ChaptersStage:
		value = d.FinalChapters
	}
	data, _ := json.Marshal(value)
	return string(data)
}
func (r *Runner) withHooks(ctx context.Context, dir string, stage Stage, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	if r.Hooks.Dir == "" {
		return stage.Run(ctx, dir, d, approved, note)
	}
	path := filepath.Join(dir, "audiobook.json")
	hook := func(when string) (book.Result, error) {
		old := owned(d, stage.Number())
		result, err := r.Hooks.Run(ctx, dir, stage.Number(), when, note)
		if err != nil {
			return result, err
		}
		updated, err := book.Load(path)
		if err != nil {
			return book.Result{}, err
		}
		if updated.ID != d.ID {
			return book.Result{}, errors.New("hook changed the book ID")
		}
		*d = *updated
		if owned(d, stage.Number()) != old {
			return book.Result{Outcome: book.NeedsYou, Message: "hook changed the proposal"}, nil
		}
		if approved && result.Outcome == book.NeedsYou {
			return book.Result{Outcome: book.Done}, nil
		}
		return result, nil
	}
	result, err := hook("before")
	if err != nil || result.Outcome == book.NeedsYou {
		return result, err
	}
	result, err = stage.Run(ctx, dir, d, approved, note)
	if err != nil {
		return result, err
	}
	if err = d.Save(path); err != nil {
		return book.Result{}, err
	}
	after, err := hook("after")
	if err != nil || after.Outcome == book.NeedsYou {
		return after, err
	}
	return result, nil
}
