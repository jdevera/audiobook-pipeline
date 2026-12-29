package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/store"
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
func (r *Runner) withHooks(ctx context.Context, dir string, stage Stage, d *book.Document, approved, parallel bool, note func(string)) (book.Result, error) {
	run := func() (book.Result, error) {
		if live, ok := stage.(interface {
			RunWithProgress(context.Context, string, *book.Document, bool, func(string), func(string)) (book.Result, error)
		}); ok {
			return live.RunWithProgress(ctx, dir, d, approved, note, func(msg string) {
				if err := r.Store.SetProgress(ctx, d.ID, stage.Number(), msg); err != nil && ctx.Err() == nil {
					log.Printf("progress: %v", err)
				}
			})
		}
		return stage.Run(ctx, dir, d, approved, note)
	}
	if r.Hooks.Dir == "" || parallel {
		return run()
	}
	path := filepath.Join(dir, "pipeline.json")
	hook := func(when string) (book.Result, error) {
		old := owned(d, stage.Number())
		runner := r.Hooks
		if stage.Number() == book.Publish || stage.Number() == book.Import && when == "after" {
			id := d.ID
			if stage.Number() == book.Import {
				change, err := r.Store.Pending(ctx, id)
				if err != nil {
					return book.Result{}, err
				}
				if change.Target != "" {
					id = change.Target
				}
			}
			rec, err := r.Store.ImportRecord(ctx, id)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return book.Result{}, err
			}
			runner.LibraryDir = rec.Path
		}
		result, err := runner.Run(ctx, dir, stage.Number(), when, note)
		if err != nil {
			return result, err
		}
		updated, err := book.Load(path)
		if errors.Is(err, os.ErrNotExist) && stage.Number() == book.Publish {
			return result, nil
		}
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
	result, err = run()
	if err != nil {
		return result, err
	}
	if stage.Number() != book.Publish {
		if err = d.Save(path); err != nil {
			return book.Result{}, err
		}
	}
	after, err := hook("after")
	if err != nil || after.Outcome == book.NeedsYou {
		return after, err
	}
	return result, nil
}
