package pipeline

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

type branch struct {
	stage  Stage
	key    string
	doc    book.Document
	result book.Result
	err    error
}

// Each branch owns its output fields. Only the coordinator writes the working document.
func (r *Runner) fork(ctx context.Context, b book.Book, d *book.Document, branches [2]branch, last bool) (book.Book, error) {
	for i := range branches {
		task := &branches[i]
		n := task.stage.Number()
		if err := r.Store.ForgetStage(ctx, b.ID, n); err != nil {
			return b, err
		}
		message, err := startMessage(ctx, task.stage, &task.doc, false)
		if err != nil {
			return b, err
		}
		expected := b.Status
		b.Stage, b.Status = n, book.Running
		if err := r.record(ctx, b, expected, r.Actor, "started", message); err != nil {
			return b, err
		}
	}
	done := make(chan *branch, 2)
	running := b
	var journalLock sync.Mutex
	for i := range branches {
		task := &branches[i]
		go func() {
			var noteErr error
			task.result, task.err = r.runStage(ctx, running, task.stage, &task.doc, false, true, func(msg string) {
				journalLock.Lock()
				defer journalLock.Unlock()
				if noteErr != nil {
					return
				}
				e := journal.Event{At: time.Now(), Stage: task.stage.Number(), Kind: "note", Message: msg, Actor: r.Actor}
				noteErr = r.Store.AddEvent(ctx, running.ID, e)
				if noteErr == nil {
					appendLog(running.WorkDir, e)
				}
			})
			if task.err == nil {
				task.err = noteErr
			}
			done <- task
		}()
	}
	var stop book.Book
	var saveErr error
	for i := range branches {
		task := <-done
		if saveErr != nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			saveErr = err
			continue
		}
		n := task.stage.Number()
		e := journal.Event{At: time.Now(), Stage: n, Kind: "done", Message: task.result.Message, Actor: r.Actor}
		if task.err != nil {
			e.Kind, e.Message = "failed", task.err.Error()
			stop.Stage, stop.Status = n, book.Failed
		} else {
			if n == book.Transform {
				d.Audio, d.Chapters = task.doc.Audio, task.doc.Chapters
			} else {
				d.Editions = task.doc.Editions
			}
			if task.result.Outcome == book.NeedsYou {
				e.Kind = "NEEDS YOU"
				if stop.Status != book.Failed {
					stop.Stage, stop.Status = n, book.NeedsApproval
				}
			}
		}
		if i == 0 {
			b.Stage = book.Transform
			if n == book.Transform {
				b.Stage = book.Gather
			}
		} else {
			b.Stage, b.Status = n, book.Queued
			if last {
				b.Status = book.Finished
			}
			if stop.Status != "" {
				b.Stage, b.Status = stop.Stage, stop.Status
			}
		}
		if saveErr = d.Save(filepath.Join(b.WorkDir, "pipeline.json")); saveErr != nil {
			continue
		}
		journalLock.Lock()
		b.Status, saveErr = r.Store.Finish(ctx, b, d, task.key, e)
		if saveErr == nil {
			appendLog(b.WorkDir, e)
			if b.Status == book.Paused {
				e.Kind, e.Message = "PAUSED", ""
				appendLog(b.WorkDir, e)
			}
		}
		journalLock.Unlock()
	}
	return b, saveErr
}
