package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/history"
	"github.com/jdevera/audiobook-pipeline/internal/hooks"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type Stage interface {
	Number() book.Stage
	Inputs(*book.Document) string
	Run(context.Context, string, *book.Document, bool, func(string)) (book.Result, error)
}
type Runner struct {
	Store       *store.Store
	Stages      []Stage
	Root, Actor string
	Wake        chan struct{}
	Hooks       hooks.Runner
	Workers     int
	conversion  chan struct{}
	library     sync.Mutex
}

func (r *Runner) WorkerActive() (bool, error) {
	f, err := os.Open(r.Store.Path() + ".lock")
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = unix.Flock(int(f.Fd()), unix.LOCK_SH|unix.LOCK_NB) // #nosec G115 -- A file descriptor fits in int.
	if errors.Is(err, unix.EWOULDBLOCK) {
		return true, f.Close()
	}
	return false, errors.Join(err, f.Close())
}
func (r *Runner) lock(run func() error) error {
	f, err := os.OpenFile(r.Store.Path()+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil { // #nosec G115 -- A file descriptor fits in int.
		return errors.Join(fmt.Errorf("another worker is running: %w", err), f.Close())
	}
	r.conversion = make(chan struct{}, 1)
	return errors.Join(run(), f.Close())
}
func (r *Runner) Work(ctx context.Context, once bool) error {
	return r.lock(func() error {
		items, err := r.Store.ListBooks(ctx, false)
		if err != nil {
			return err
		}
		for _, b := range items {
			if b.Status == book.Cancelling {
				if err = r.finishCancel(ctx, b); err != nil {
					return err
				}
				continue
			}
			if b.Status == book.Running {
				b.Status = book.Queued
				if err = r.record(ctx, b, book.Running, r.Actor, "note", "restarted after an interruption"); err != nil {
					return err
				}
			}
		}
		return r.workQueue(ctx, once)
	})
}

func (r *Runner) workQueue(ctx context.Context, once bool) error {
	ctx, cancel := context.WithCancel(ctx)
	type outcome struct {
		id  string
		err error
	}
	done := make(chan outcome)
	// Books briefly return to queued between phases. Reserve their IDs until the entire run yields.
	busy := make(map[string]bool)
	defer func() {
		cancel()
		for range busy {
			<-done
		}
	}()
	limit := max(1, r.Workers)
	var nextCleanup time.Time
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if now := time.Now(); !now.Before(nextCleanup) {
			if err := history.Expire(r.Root, now); err != nil {
				log.Printf("history cleanup: %v", err)
			}
			nextCleanup = now.Add(time.Hour)
		}
		if len(busy) < limit {
			b, ok, err := r.Store.NextQueued(ctx, busy)
			if err != nil {
				return err
			}
			if ok {
				busy[b.ID] = true
				go func() { done <- outcome{b.ID, r.run(ctx, b)} }()
				continue
			}
		}
		if once && len(busy) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case result := <-done:
			delete(busy, result.id)
			if result.err != nil {
				return result.err
			}
		case <-r.Wake:
		case <-time.After(5 * time.Second):
		}
	}
}

func (r *Runner) RunBook(ctx context.Context, id string) error {
	return r.lock(func() error {
		b, err := r.Store.FindBook(ctx, id)
		if err != nil {
			return err
		}
		if b.Status == book.Imported || b.Status == book.Replaced || b.Status == book.CheckedOut || b.Status == book.Cancelled || b.Status == book.Paused || b.Status == book.NeedsApproval {
			return fmt.Errorf("book is %s", b.Status)
		}
		if err = r.run(ctx, b); err != nil {
			return err
		}
		updated, err := r.Store.FindBook(ctx, b.ID)
		if err != nil {
			return err
		}
		if updated.Status == book.Failed {
			msg, err := r.Store.LastLine(ctx, b.ID)
			if err != nil {
				return err
			}
			return errors.New(msg)
		}
		return nil
	})
}
func (r *Runner) record(ctx context.Context, b book.Book, expected book.Status, actor, kind, msg string) error {
	e := journal.Event{At: time.Now(), Stage: b.Stage, Kind: kind, Message: msg, Actor: actor}
	if err := r.Store.Transition(ctx, b, expected, e, 0); err != nil {
		return err
	}
	if kind != "started" || b.Stage == book.Transform || b.Stage == book.Gather || b.Stage == book.ChaptersStage || b.Stage == book.Embed || b.Stage == book.Publish {
		appendLog(b.WorkDir, e)
	}
	if b.Status == book.Changing || b.Status == book.Queued {
		r.wake()
	}
	return nil
}
func (r *Runner) run(ctx context.Context, b book.Book) error {
	err := r.runStages(ctx, b)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	status, readErr := r.Store.Status(ctx, b.ID)
	if readErr != nil {
		return readErr
	}
	if status == book.Cancelling {
		b.Status = status
		return r.finishCancel(ctx, b)
	}
	if errors.Is(err, store.ErrChanged) {
		return nil
	}
	if err != nil {
		current, readErr := r.Store.FindBook(ctx, b.ID)
		if readErr != nil {
			return readErr
		}
		current.Status = book.Failed
		return r.record(ctx, current, status, r.Actor, "failed", err.Error())
	}
	return nil
}
func (r *Runner) runStages(ctx context.Context, b book.Book) error {
	inputs, err := r.Store.StageInputs(ctx, b.ID)
	if err != nil {
		return err
	}
	events, err := r.Store.Events(ctx, b.ID)
	if err != nil {
		return err
	}
	var approved, from book.Stage
	for _, e := range events {
		switch e.Kind {
		case "rerun":
			from = e.Stage
			approved = 0
		case "note":
			if e.Message == "queued to run again" {
				from = 0
				approved = 0
			}
		case "corrected":
			from = 0
			approved = 0
		case "approved":
			from = 0
			approved = e.Stage
		case "done", "NEEDS YOU", "failed", "resumed":
			from = 0
			if e.Stage == approved {
				approved = 0
			}
		}
	}
	pending, err := r.Store.Pending(ctx, b.ID)
	if err != nil {
		return err
	}
	editing := pending.Target == b.ID
	work := b.WorkDir
	if editing {
		work = filepath.Join(work, ".change")
	}
	path := filepath.Join(work, "pipeline.json")
	if b.Stage == book.Publish {
		if err = files.MkdirAll(b.WorkDir); err != nil {
			return err
		}
		if _, err = os.Stat(filepath.Join(b.WorkDir, "pipeline.log")); os.IsNotExist(err) {
			rec, err := r.Store.ImportRecord(ctx, b.ID)
			if err != nil {
				return err
			}
			if _, err = files.Copy(ctx, filepath.Join(rec.Path, "pipeline.log"), filepath.Join(b.WorkDir, "pipeline.log")); err != nil {
				return err
			}
		}
	}
	if _, err = os.Stat(filepath.Join(b.WorkDir, "pipeline.log")); err != nil {
		return err
	}
	changed := false
	// Keep duplicate detection and installation together, including preparation of replacements.
	libraryLocked := false
	defer func() {
		if libraryLocked {
			r.library.Unlock()
		}
	}()
	for i := 0; i < len(r.Stages); i++ {
		stage := r.Stages[i]
		if stage.Number() < from {
			continue
		}
		if stage.Number() == book.Publish && libraryLocked {
			r.library.Unlock()
			libraryLocked = false
		}
		if editing && stage.Number() < book.Ready || b.Stage == book.Publish && stage.Number() < book.Publish {
			continue
		}
		var d *book.Document
		if editing || stage.Number() == book.Publish {
			d, err = r.Store.Document(ctx, b.ID)
		} else {
			d, err = book.Load(path)
		}
		if err != nil {
			return err
		}
		if d.ID != b.ID {
			return errors.New("wrong book ID")
		}
		number := stage.Number()
		if !libraryLocked && (number == book.Ready || number == book.Import) {
			r.library.Lock()
			libraryLocked = true
			if err = ctx.Err(); err != nil {
				return err
			}
		}
		if editing {
			if d.Details.Audible == nil {
				d.Corrections = map[string]book.Correction{"edition": {Value: "none"}}
			}
			d.Audio.File = "book.m4b"
		}
		if number == book.Embed {
			target, err := r.Store.Pending(ctx, b.ID)
			if err != nil {
				return err
			}
			if target.Target != "" {
				d.ID = target.Target
			}
		}
		key := stage.Inputs(d)
		if number == book.Transform && i+1 < len(r.Stages) && r.Stages[i+1].Number() == book.Gather &&
			approved == 0 && b.PauseAfter != book.Transform && b.PauseAfter != book.Gather {
			gather := r.Stages[i+1]
			gatherKey := gather.Inputs(d)
			if inputs[number] != key && inputs[book.Gather] != gatherKey {
				hooked, err := r.Hooks.HasPrograms(book.Transform, book.Gather)
				if err != nil {
					return err
				}
				if !hooked {
					branches := [2]branch{
						{stage: stage, key: key, doc: *d},
						{stage: gather, key: gatherKey, doc: *d},
					}
					b, err = r.fork(ctx, b, d, branches, i+2 == len(r.Stages))
					if err != nil || b.Status != book.Queued {
						return err
					}
					changed = true
					i++
					continue
				}
			}
		}
		if prev, ok := inputs[number]; ok {
			same := prev == key
			if same && (!changed || number == book.Gather || strings.HasPrefix(key, `{"Rules":`)) {
				continue
			}
			if err = r.Store.ForgetStage(ctx, b.ID, number); err != nil {
				return err
			}
			if approved == number {
				approved = 0
			}
		}
		changed = true
		expected := b.Status
		start, err := startMessage(ctx, stage, d, approved == number)
		if err != nil {
			return err
		}
		b.Stage = number
		b.Status = book.Running
		kind := "started"
		if number == book.Publish && approved == number {
			kind = "finalizing"
		} else if number == book.Publish && slices.ContainsFunc(events, func(e journal.Event) bool {
			return e.Stage == book.Publish && e.Kind == "started"
		}) {
			kind = "rechecking"
		}
		if err = r.record(ctx, b, expected, r.Actor, kind, start); err != nil {
			return err
		}
		var noteErr error
		var result book.Result
		if editing && number == book.Ready {
			for _, next := range r.Stages {
				if p, ok := next.(preparer); ok {
					result, err = p.Prepare(ctx, b.WorkDir, d)
					break
				}
			}
		}
		if err == nil && result.Outcome != book.NeedsYou {
			running := b
			running.WorkDir = work
			result, err = r.runStage(ctx, running, stage, d, approved == number, false, func(msg string) {
				if noteErr == nil {
					noteErr = r.record(ctx, b, book.Running, r.Actor, "note", msg)
				}
			})
		}
		if err != nil {
			return err
		}
		if noteErr != nil {
			return noteErr
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		d.ID = b.ID
		if !editing && number != book.Publish {
			if err = d.Save(path); err != nil {
				return err
			}
		}
		kind = "done"
		b.Status = book.Queued
		if i == len(r.Stages)-1 {
			b.Status = book.Finished
		}
		if result.Outcome == book.NeedsYou {
			kind = "NEEDS YOU"
			b.Status = book.NeedsApproval
		}
		e := journal.Event{At: time.Now(), Stage: number, Kind: kind, Message: result.Message, Actor: r.Actor}
		b.Status, err = r.Store.Finish(ctx, b, d, key, e)
		if err != nil {
			return err
		}
		appendLog(b.WorkDir, e)
		if number == book.Publish && kind == "done" {
			if f, ok := stage.(interface {
				Finalize(context.Context, string, book.Book, journal.Event) error
			}); ok {
				return f.Finalize(ctx, r.Root, b, e)
			}
		}
		if b.Status == book.Paused {
			e.Kind = "PAUSED"
			e.Message = ""
			appendLog(b.WorkDir, e)
			return nil
		}
		if b.Status != book.Queued {
			return nil
		}
	}
	if b.Status == book.Finished {
		return nil
	}
	expected := b.Status
	b.Status = book.Finished
	return r.record(ctx, b, expected, r.Actor, "done", "already up to date")
}
func startMessage(ctx context.Context, stage Stage, d *book.Document, approved bool) (string, error) {
	if s, ok := stage.(interface {
		Start(context.Context, *book.Document, bool) (string, error)
	}); ok {
		return s.Start(ctx, d, approved)
	}
	return "", nil
}

func (r *Runner) runStage(ctx context.Context, b book.Book, stage Stage, d *book.Document, approved, parallel bool, note func(string)) (book.Result, error) {
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-child.Done():
				done <- nil
				return
			case <-ticker.C:
				status, err := r.Store.Status(child, b.ID)
				if err != nil || status == book.Cancelling {
					cancel()
					done <- err
					return
				}
			}
		}
	}()
	run := func() (book.Result, error) {
		if stage.Number() == book.Transform {
			if err := r.acquireConversion(child, b.ID); err != nil {
				return book.Result{}, err
			}
			defer func() { <-r.conversion }()
			if err := r.Store.SetProgress(child, b.ID, book.Transform, "preparing audio"); err != nil {
				return book.Result{}, err
			}
		}
		return r.withHooks(child, b.WorkDir, stage, d, approved, parallel, note)
	}
	result, err := run()
	cancel()
	monitorErr := <-done
	if monitorErr != nil && !errors.Is(monitorErr, context.Canceled) {
		return result, monitorErr
	}
	return result, err
}
func (r *Runner) acquireConversion(ctx context.Context, id string) error {
	select {
	case r.conversion <- struct{}{}:
		return nil
	default:
	}
	if err := r.Store.SetProgress(ctx, id, book.Transform, "waiting for conversion slot"); err != nil {
		return err
	}
	select {
	case r.conversion <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func appendLog(dir string, e journal.Event) {
	if err := journal.Append(filepath.Join(dir, "pipeline.log"), e); err != nil {
		log.Printf("pipeline.log: %v", err)
	}
}
func (r *Runner) finishCancel(ctx context.Context, b book.Book) error {
	if err := r.cancel(ctx, b, r.Actor); err != nil {
		b.Status = book.Failed
		return r.record(ctx, b, book.Cancelling, r.Actor, "failed", err.Error())
	}
	return nil
}
func (r *Runner) wake() {
	select {
	case r.Wake <- struct{}{}:
	default:
	}
}
