package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/correct"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

func (r *Runner) change(ctx context.Context, b book.Book, field, value, actor string) error {
	if b.Status == book.Running || b.Status == book.CheckedOut || b.Status == book.Cancelling || b.Status == book.Replaced || b.Status == book.Cancelled {
		return fmt.Errorf("book is %s", b.Status)
	}
	d, err := r.Store.Document(ctx, b.ID)
	if err != nil {
		return err
	}
	if value == correct.Reset {
		return errors.New("give a new value for an imported book")
	}
	owner, err := correct.Set(d, field, value, actor)
	if err != nil {
		return err
	}
	switch owner {
	case book.Match:
		if err = correct.Apply(d, owner); err != nil {
			return err
		}
		if field == "cover" {
			if !filepath.IsLocal(value) || d.Details.Cover == nil {
				return errors.New("missing cover")
			}
			raw, err := os.ReadFile(filepath.Join(b.WorkDir, value))
			if err != nil {
				return err
			}
			_, w, h, _, err := media.RepairImage(raw)
			if err != nil {
				return err
			}
			d.Details.Cover.Width = w
			d.Details.Cover.Height = h
		}
	case book.ChaptersStage:
		list, err := chapters.ParseFile([]byte(value))
		if err != nil {
			return err
		}
		d.FinalChapters = &book.FinalChapters{Origin: "imported"}
		for _, mark := range list {
			d.FinalChapters.List = append(d.FinalChapters.List, book.FinalChapter{Chapter: mark})
		}
	default:
		return fmt.Errorf("cannot change %s in the library", field)
	}
	d.Corrections = nil
	event := journal.Event{At: time.Now(), Stage: book.Ready, Kind: "corrected", Actor: actor, Message: fmt.Sprintf("changed %s", field)}
	if err = files.MkdirAll(b.WorkDir); err != nil {
		return err
	}
	if err = r.Store.QueueChange(ctx, b, d, event); err != nil {
		return err
	}
	appendLog(b.WorkDir, event)
	r.wake()
	return nil
}

type preparer interface {
	Prepare(context.Context, string, *book.Document) (book.Result, error)
}
