package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/correct"
	"github.com/jdevera/audiobook-pipeline/internal/intake"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/match"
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
	if field == "chapter_settings" && (b.Stage != book.ChaptersStage || b.Status != book.NeedsApproval || pending.Target == id) {
		return errors.New("the book must be waiting for chapter review")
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
	path := filepath.Join(b.WorkDir, "pipeline.json")
	d, err := book.Load(path)
	if err != nil {
		return err
	}
	if d.ID != id {
		return errors.New("wrong book ID")
	}
	if field == "order" {
		if b.Status != book.NeedsApproval || b.Stage != book.Intake {
			return errors.New("this book is not waiting for a file order")
		}
		order := filepath.Join(b.WorkDir, "order.txt")
		if _, err := os.Stat(order); err != nil {
			return err
		}
		files, err := intake.ParseOrder(d.Source.Files, value)
		if err != nil {
			return err
		}
		if err = book.WriteFile(order, []byte(intake.OrderText(files))); err != nil {
			return err
		}
		b.Status = book.Queued
		return r.record(ctx, b, book.NeedsApproval, actor, "approved", fmt.Sprintf("%s set the order of %d files", actor, len(files)))
	}
	editionApproval := field == "approved_edition"
	if editionApproval {
		if b.Status != book.NeedsApproval || b.Stage != book.Match {
			return errors.New("this book is not waiting for edition approval")
		}
		if !d.HasEdition(value) {
			return errors.New("choose an edition from this review")
		}
		for i, edition := range d.Editions {
			if edition.ASIN+":"+edition.Store == value {
				if d.Proposal(i+1) == nil {
					if err := match.Prepare(b.WorkDir, d); err != nil {
						return err
					}
				}
				d.Details = d.Proposal(i + 1)
				break
			}
		}
		if d.Details == nil {
			return errors.New("could not prepare this edition")
		}
		if d.Details.Cover == nil {
			return errors.New("add a cover before accepting this edition")
		}
		field = "edition"
	}
	confirmed := field == "approved_chapters"
	if confirmed {
		if b.Status != book.NeedsApproval || b.Stage != book.ChaptersStage {
			return errors.New("this book is not waiting for chapter approval")
		}
		var duration float64
		if d.Audio != nil {
			duration = d.Audio.Duration
		}
		marks, err := chapters.ValidateList(value, duration)
		if err != nil {
			return err
		}
		d.FinalChapters = &book.FinalChapters{Origin: "imported"}
		for _, mark := range marks {
			d.FinalChapters.List = append(d.FinalChapters.List, book.FinalChapter{Chapter: mark})
		}
		field, value = "chapters", chapters.Format(marks)
	}
	old := d.Corrections[field].Value
	if _, ok := d.Corrections[field]; !ok && field == "title" && d.Details != nil {
		old = d.Details.Title
	}
	var owner book.Stage
	if field == "chapter_settings" {
		owner = book.ChaptersStage
		d.ChapterOverride = nil
		if value != correct.Reset {
			var settings book.ChapterSettings
			if err = json.Unmarshal([]byte(value), &settings); err != nil {
				return err
			}
			if err = settings.Validate(); err != nil {
				return err
			}
			settings.RetrySeconds = 0
			d.ChapterOverride = &settings
		}
	} else {
		owner, err = correct.Set(d, field, value, actor)
		if err != nil {
			return err
		}
	}
	msg := fmt.Sprintf("%s: %q → %q", field, old, value)
	if value == correct.Reset {
		msg = "reset " + field
	}
	expected := b.Status
	b.Status = book.Queued
	b.Stage = owner
	e := journal.Event{At: time.Now(), Stage: owner, Kind: "corrected", Message: msg, Actor: actor}
	if field == "chapter_settings" {
		e.Kind = "rerun"
		e.Message = "rerunning Chapters with the instance defaults"
		if v := d.ChapterOverride; v != nil {
			e.Message = fmt.Sprintf("rerunning Chapters with %g s clips and a %g s title pause", v.ClipSeconds, v.TitlePauseSeconds)
		}
	}
	if confirmed {
		e.Kind = "approved"
		e.Message = fmt.Sprintf("%s applied and accepted the edited list of %d chapters", actor, len(d.FinalChapters.List))
	}
	if editionApproval {
		e.Kind = "approved"
		e.Message = fmt.Sprintf("%s accepted %s (%s)", actor, d.Details.Title, value)
	}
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
