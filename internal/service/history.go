package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/history"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type Artifacts interface {
	History(context.Context, Detail, string) (Files, error)
	HistoryCover(context.Context, string, string, int) ([]byte, error)
	KeepRun(context.Context, string, string, bool) error
}
type Files struct {
	Runs    []history.Run
	Run     string
	Record  history.Record
	Heard   json.RawMessage
	Library json.RawMessage
}

func (l *local) History(ctx context.Context, d Detail, run string) (Files, error) {
	var f Files
	id := d.Book.ID
	var err error
	f.Runs, err = history.List(l.r.Root, id, time.Now())
	if err != nil {
		return f, err
	}
	if run == "" && d.Book.Status == book.Imported && len(f.Runs) > 0 {
		run = f.Runs[0].ID
	}
	if run != "" {
		f.Record, err = history.Read(l.r.Root, id, run)
		if err != nil {
			return f, err
		}
	} else if d.Document != nil {
		doc := d.Document
		if d.Book.Stage == book.Publish && d.Book.Status != book.Imported {
			saved, err := book.Load(filepath.Join(d.Book.WorkDir, "pipeline.json"))
			if err == nil && saved.ID == id {
				doc = saved
			}
		}
		f.Record = history.Build(doc, d.Events, d.Differences)
		if d.Book.Status != book.Imported {
			f.Record.Covers, err = history.Covers(d.Book.WorkDir)
			if err != nil {
				return f, err
			}
		}
	}
	f.Run = run
	if run != "" || d.Book.Status != book.Imported {
		raw, err := history.File(l.r.Root, id, run, d.Book.WorkDir, -1)
		if err == nil && json.Valid(raw) {
			f.Heard = raw
		}
		if err != nil && !os.IsNotExist(err) {
			return f, err
		}
	}
	if d.Book.Stage >= book.Import || d.Book.Status == book.Imported {
		rec, err := l.r.Store.ImportRecord(ctx, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return f, err
		}
		if json.Valid(rec.Document) {
			f.Library = rec.Document
		}
	}
	return f, nil
}

func (l *local) HistoryCover(ctx context.Context, id, run string, index int) ([]byte, error) {
	b, err := l.Resolve(ctx, id)
	if err != nil {
		return nil, err
	}
	if index < 0 || b.ID != id {
		return nil, store.ErrNotFound
	}
	return history.File(l.r.Root, id, run, b.WorkDir, index)
}

func (l *local) KeepRun(ctx context.Context, id, run string, keep bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return translate(history.Keep(l.r.Root, id, run, keep), "refused")
}
