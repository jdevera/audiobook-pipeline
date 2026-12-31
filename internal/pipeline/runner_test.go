package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/intake"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/transform"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/correct"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type fake struct {
	n     book.Stage
	calls int
	needs bool
	err   error
	onRun func(string)
}

func (f *fake) Number() book.Stage { return f.n }
func (f *fake) Inputs(d *book.Document) string {
	if f.n == 10 {
		return d.TitleGuess
	}
	return "fixed"
}
func (f *fake) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	f.calls++
	if f.onRun != nil {
		f.onRun(dir)
	}
	if f.err != nil {
		return book.Result{}, f.err
	}
	if f.needs && !approved {
		return book.Result{Outcome: book.NeedsYou, Message: "check"}, nil
	}
	return book.Result{Outcome: book.Done, Message: "ok"}, nil
}
func setup(t *testing.T) (*Runner, *fake, *fake) {
	root := t.TempDir()
	s, err := store.Open(root + "/db")
	if err != nil {
		t.Fatal(err)
	}
	a, b := &fake{n: 10}, &fake{n: 20}
	r := &Runner{Store: s, Root: root, Actor: "worker", Stages: []Stage{a, b}}
	t.Cleanup(func() { r.Store.Close() })
	return r, a, b
}
func add(t *testing.T, r *Runner, pause book.Stage) book.Book {
	p := t.TempDir() + "/book"
	os.WriteFile(p, []byte("x"), 0666)
	b, err := r.Add(t.Context(), p, false, pause, "me")
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func work(t *testing.T, r *Runner) {
	t.Helper()
	if err := r.Work(t.Context(), true); err != nil {
		t.Fatal(err)
	}
}
func state(t *testing.T, r *Runner, b book.Book, status book.Status) {
	got, err := r.Store.FindBook(t.Context(), b.ID)
	if err != nil || got.Status != status {
		t.Fatal(got, err)
	}
}

type stageProbe struct {
	n       book.Stage
	started chan string
	release chan struct{}
	calls   atomic.Int32
}

func (s *stageProbe) Number() book.Stage           { return s.n }
func (s *stageProbe) Inputs(*book.Document) string { return "fixed" }
func (s *stageProbe) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	s.calls.Add(1)
	s.started <- d.ID
	select {
	case <-ctx.Done():
		return book.Result{}, ctx.Err()
	case <-s.release:
		return book.Result{Outcome: book.Done}, nil
	}
}

func TestParallelBooks(t *testing.T) {
	r, _, _ := setup(t)
	r.Workers = 2
	probe := &stageProbe{n: book.Gather, started: make(chan string, 8), release: make(chan struct{})}
	r.Stages = []Stage{probe}
	books := []book.Book{add(t, r, 0), add(t, r, 0), add(t, r, 0)}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- r.Work(ctx, true) }()
	seen := map[string]bool{}
	for range 2 {
		select {
		case id := <-probe.started:
			seen[id] = true
		case <-ctx.Done():
			t.Fatal("two books did not run together")
		}
	}
	if !seen[books[0].ID] || !seen[books[1].ID] || probe.calls.Load() != 2 {
		t.Fatal(seen, probe.calls.Load())
	}
	state(t, r, books[2], book.Queued)
	close(probe.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, b := range books {
		state(t, r, b, book.Finished)
	}
	if probe.calls.Load() != 3 {
		t.Fatal(probe.calls.Load())
	}
}

func TestSingleConversionAndLibraryAccess(t *testing.T) {
	for _, number := range []book.Stage{book.Transform, book.Ready} {
		t.Run(number.Label(), func(t *testing.T) {
			r, _, _ := setup(t)
			r.Workers = 2
			probe := &stageProbe{n: number, started: make(chan string, 4), release: make(chan struct{})}
			r.Stages = []Stage{probe}
			add(t, r, 0)
			add(t, r, 0)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- r.Work(ctx, true) }()
			select {
			case <-probe.started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case <-probe.started:
				t.Fatal("overlapping stages")
			case <-time.After(100 * time.Millisecond):
			}
			if number == book.Transform {
				books, err := r.Store.ListBooks(ctx, false)
				if err != nil {
					t.Fatal(err)
				}
				waiting := 0
				for _, b := range books {
					line, err := r.Store.Progress(ctx, b.ID)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(line[book.Transform], "waiting for conversion slot") {
						waiting++
					}
				}
				if waiting != 1 {
					t.Fatal("expected one book waiting for conversion")
				}
			}
			close(probe.release)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if probe.calls.Load() != 2 {
				t.Fatal(probe.calls.Load())
			}
		})
	}
}

func TestRunsInOrderAndRecords(t *testing.T) {
	r, a, b := setup(t)
	item := add(t, r, 0)
	work(t, r)
	state(t, r, item, book.Finished)
	events, err := r.Store.Events(t.Context(), item.ID)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	var stages []book.Stage
	for _, e := range events {
		if e.Kind != "started" || e.Stage == book.Transform {
			lines = append(lines, e.Line())
		}
		if e.Kind == "done" {
			stages = append(stages, e.Stage)
		}
	}
	data, _ := os.ReadFile(item.WorkDir + "/pipeline.log")
	inputs, _ := r.Store.StageInputs(t.Context(), item.ID)
	if a.calls != 1 || b.calls != 1 || !reflect.DeepEqual(stages, []book.Stage{10, 20}) || len(inputs) != 2 || string(data) != strings.Join(lines, "\n")+"\n" {
		t.Fatal(events, inputs, string(data))
	}
}
func TestPauseAfter(t *testing.T) {
	r, a, b := setup(t)
	item := add(t, r, 10)
	work(t, r)
	state(t, r, item, book.Paused)
	r.Store.Close()
	r.Store, _ = store.Open(r.Root + "/db")
	work(t, r)
	if b.calls != 0 {
		t.Fatal("did not pause")
	}
	if err := r.Resume(t.Context(), item.ID, "me"); err != nil {
		t.Fatal(err)
	}
	work(t, r)
	if a.calls != 1 || b.calls != 1 {
		t.Fatal(a, b)
	}
}
func TestChapterOverride(t *testing.T) {
	r, _, transform := setup(t)
	c := &fake{n: book.ChaptersStage, needs: true}
	r.Stages = append(r.Stages, c)
	item := add(t, r, 0)
	work(t, r)
	ctx := t.Context()
	if err := r.Set(ctx, item.ID, "chapter_settings", `{"clip_seconds":60,"title_pause_seconds":1.8}`, "me"); err == nil {
		t.Fatal("accepted invalid length")
	}
	state(t, r, item, book.NeedsApproval)
	if err := r.Store.ForgetStage(ctx, item.ID, book.Transform); err != nil {
		t.Fatal(err)
	}
	if err := r.Set(ctx, item.ID, "chapter_settings", `{"clip_seconds":15,"title_pause_seconds":1.8}`, "me"); err != nil {
		t.Fatal(err)
	}
	work(t, r)
	d, err := book.Load(filepath.Join(item.WorkDir, "pipeline.json"))
	if err != nil || d.ChapterOverride == nil || d.ChapterOverride.ClipSeconds != 15 || transform.calls != 1 || c.calls != 2 {
		t.Fatal(d, err, transform, c)
	}
	if err := r.Set(ctx, item.ID, "chapter_settings", correct.Reset, "me"); err != nil {
		t.Fatal(err)
	}
	d, err = book.Load(filepath.Join(item.WorkDir, "pipeline.json"))
	if err != nil || d.ChapterOverride != nil {
		t.Fatal(d, err)
	}
}

func TestRunFromChapters(t *testing.T) {
	r, a, b := setup(t)
	c := &fake{n: book.ChaptersStage}
	next := &fake{n: book.Ready, needs: true}
	r.Stages = append(r.Stages, c, next)
	item := add(t, r, 0)
	work(t, r)
	state(t, r, item, book.NeedsApproval)
	if err := r.Store.ForgetStage(t.Context(), item.ID, book.Transform); err != nil {
		t.Fatal(err)
	}
	if err := r.RunFrom(t.Context(), item.ID, book.ChaptersStage, "me"); err != nil {
		t.Fatal(err)
	}
	work(t, r)
	state(t, r, item, book.NeedsApproval)
	if a.calls != 1 || b.calls != 1 || c.calls != 2 || next.calls != 2 {
		t.Fatal(a, b, c, next)
	}
}

func TestNeedsYouThenApprove(t *testing.T) {
	r, a, b := setup(t)
	a.needs = true
	item := add(t, r, 0)
	work(t, r)
	state(t, r, item, book.NeedsApproval)
	if err := r.Approve(t.Context(), item.ID, 10, "me"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(item.WorkDir, "pipeline.log"))
	if err != nil || !strings.Contains(string(data), "approved   me accepted") || !strings.Contains(string(data), "check") {
		t.Fatal(string(data), err)
	}
	work(t, r)
	if a.calls != 2 || b.calls != 1 {
		t.Fatal(a, b)
	}
}
func TestApprovedChapterEdit(t *testing.T) {
	r, a, _ := setup(t)
	a.n, a.needs = book.ChaptersStage, true
	r.Stages = []Stage{a}
	item := add(t, r, 0)
	work(t, r)
	if err := r.Set(t.Context(), item.ID, "approved_chapters", "00:00:00.000 First\n00:00:10.000 Second\n", "me"); err != nil {
		t.Fatal(err)
	}
	work(t, r)
	state(t, r, item, book.Finished)
	d, err := book.Load(filepath.Join(item.WorkDir, "pipeline.json"))
	if err != nil || len(d.FinalChapters.List) != 2 || d.FinalChapters.List[1].Start != 10 {
		t.Fatal(d, err)
	}
}
func TestChangedInputsRerunLaterStages(t *testing.T) {
	r, a, b := setup(t)
	item := add(t, r, 0)
	work(t, r)
	p := item.WorkDir + "/pipeline.json"
	d, _ := book.Load(p)
	d.TitleGuess = "new"
	d.Save(p)
	if err := r.RunBook(t.Context(), item.ID); err != nil {
		t.Fatal(err)
	}
	if a.calls != 2 || b.calls != 2 {
		t.Fatal(a, b)
	}
}
func TestUnchangedStagesSkipped(t *testing.T) {
	r, a, b := setup(t)
	item := add(t, r, 0)
	work(t, r)
	if err := r.RunBook(t.Context(), item.ID); err != nil {
		t.Fatal(err)
	}
	if a.calls != 1 || b.calls != 1 {
		t.Fatal(a, b)
	}
}
func TestRestart(t *testing.T) {
	r, _, b := setup(t)
	item := add(t, r, 0)
	item.Status = book.Running
	r.Store.UpdateBook(t.Context(), item)
	p := item.WorkDir + "/book.m4b.partial"
	os.WriteFile(p, []byte("partial"), 0666)
	b.onRun = func(string) {
		if _, err := os.Stat(p); err != nil {
			t.Fatal(err)
		}
		os.Remove(p)
	}
	work(t, r)
	state(t, r, item, book.Finished)
	data, _ := os.ReadFile(item.WorkDir + "/pipeline.log")
	if !strings.Contains(string(data), "restarted after an interruption") {
		t.Fatal(string(data))
	}
}
func TestFailureDoesNotStopOthers(t *testing.T) {
	for _, reason := range []string{"ffmpeg missing", "no space left on device"} {
		r, a, _ := setup(t)
		bad := add(t, r, 0)
		good := add(t, r, 0)
		a.onRun = func(dir string) {
			a.err = nil
			if dir == bad.WorkDir {
				a.err = errors.New(reason)
			}
		}
		work(t, r)
		state(t, r, bad, book.Failed)
		state(t, r, good, book.Finished)
		data, _ := os.ReadFile(bad.WorkDir + "/pipeline.log")
		if !strings.Contains(string(data), reason) {
			t.Fatal(string(data))
		}
	}
}
func TestWorkerActive(t *testing.T) {
	r, _, _ := setup(t)
	if err := r.lock(func() error {
		if active, err := r.WorkerActive(); err != nil || !active {
			t.Fatal(active, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if active, err := r.WorkerActive(); err != nil || active {
		t.Fatal(active, err)
	}
}
func TestSecondWorkerRefused(t *testing.T) {
	r, a, _ := setup(t)
	add(t, r, 0)
	a.onRun = func(string) {
		if r.Work(t.Context(), true) == nil {
			t.Fatal("second worker")
		}
	}
	work(t, r)
}
func TestCancelOnlyOwnFolder(t *testing.T) {
	r, _, _ := setup(t)
	item := add(t, r, 0)
	other := add(t, r, 0)
	for _, dir := range []string{other.WorkDir, t.TempDir()} {
		item.WorkDir = dir
		r.Store.UpdateBook(t.Context(), item)
		if r.Cancel(t.Context(), item.ID, "me") == nil {
			t.Fatal("unsafe cancel")
		}
		if _, err := os.Stat(dir); err != nil {
			t.Fatal(err)
		}
	}
}
func TestCancelReturnsMovedFiles(t *testing.T) {
	for _, move := range []bool{false, true} {
		r, _, _ := setup(t)
		p := t.TempDir() + "/book"
		os.WriteFile(p, []byte("x"), 0666)
		item, err := r.Add(t.Context(), p, move, 0, "me")
		if err != nil {
			t.Fatal(err)
		}
		os.Mkdir(item.WorkDir+"/source", 0777)
		if move {
			os.Rename(p, item.WorkDir+"/source/book")
		} else {
			os.WriteFile(item.WorkDir+"/source/book", []byte("x"), 0666)
		}
		if err = r.Cancel(t.Context(), item.ID, "me"); err != nil {
			t.Fatal(err)
		}
		state(t, r, item, book.Cancelled)
		returned := r.Root + "/returned/book/book"
		if move {
			p = returned
		} else if _, err = os.Stat(returned); !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(p); err != nil || string(data) != "x" {
			t.Fatal(err)
		}
	}
}
func TestPauseWhileRunning(t *testing.T) {
	r, a, b := setup(t)
	item := add(t, r, 0)
	other, err := store.Open(r.Store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	a.onRun = func(string) {
		if err := (&Runner{Store: other}).PauseAfter(t.Context(), item.ID, 10, "me"); err != nil {
			t.Fatal(err)
		}
	}
	work(t, r)
	state(t, r, item, book.Paused)
	if b.calls != 0 {
		t.Fatal(b.calls)
	}
	if err = r.PauseAfter(t.Context(), item.ID, 10, "me"); err == nil {
		t.Fatal("already finished")
	}
	if err = r.PauseAfter(t.Context(), item.ID, 20, "me"); err != nil {
		t.Fatal(err)
	}
	if err = r.Resume(t.Context(), item.ID, "me"); err != nil {
		t.Fatal(err)
	}
	work(t, r)
	state(t, r, item, book.Paused)
	if b.calls != 1 {
		t.Fatal(b.calls)
	}
}

type blocking struct{ started chan struct{} }

func (b blocking) Number() book.Stage           { return 10 }
func (b blocking) Inputs(*book.Document) string { return "x" }
func (b blocking) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	close(b.started)
	<-ctx.Done()
	return book.Result{}, ctx.Err()
}
func TestCancelWhileRunning(t *testing.T) {
	r, _, _ := setup(t)
	item := add(t, r, 0)
	stage := blocking{make(chan struct{})}
	r.Stages = []Stage{stage}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- r.Work(ctx, true) }()
	select {
	case <-stage.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	other, err := store.Open(r.Store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err = (&Runner{Store: other, Root: r.Root}).Cancel(ctx, item.ID, "me"); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	state(t, r, item, book.Cancelled)
	if _, err = os.Stat(item.WorkDir); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
func TestMissingWork(t *testing.T) {
	r, _, _ := setup(t)
	a := add(t, r, 0)
	b := add(t, r, 0)
	c := add(t, r, 0)
	os.RemoveAll(a.WorkDir)
	os.Remove(b.WorkDir + "/pipeline.log")
	work(t, r)
	state(t, r, a, book.Failed)
	state(t, r, b, book.Failed)
	state(t, r, c, book.Finished)
	if err := r.Cancel(t.Context(), a.ID, "me"); err != nil {
		t.Fatal(err)
	}
	state(t, r, a, book.Cancelled)
}
func TestReturnInboxName(t *testing.T) {
	r, _, _ := setup(t)
	os.Mkdir(r.Root+"/inbox", 0777)
	p := r.Root + "/inbox/a.mp3"
	os.WriteFile(p, []byte("x"), 0666)
	item, err := r.Add(t.Context(), p, true, 0, "me")
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Cancel(t.Context(), item.ID, "me"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(r.Root + "/returned/a.mp3"); err != nil {
		t.Fatal(err)
	}
}
func TestStartupLogFailure(t *testing.T) {
	r, _, _ := setup(t)
	bad := add(t, r, 0)
	good := add(t, r, 0)
	bad.Status = book.Running
	r.Store.UpdateBook(t.Context(), bad)
	os.RemoveAll(bad.WorkDir)
	work(t, r)
	state(t, r, bad, book.Failed)
	state(t, r, good, book.Finished)
}
func TestCancelFailureContinues(t *testing.T) {
	for _, startup := range []bool{true, false} {
		r, a, _ := setup(t)
		path := t.TempDir() + "/book"
		os.WriteFile(path, []byte("x"), 0666)
		bad, err := r.Add(t.Context(), path, true, 0, "me")
		if err != nil {
			t.Fatal(err)
		}
		good := add(t, r, 0)
		os.WriteFile(r.Root+"/returned", nil, 0666)
		os.Mkdir(bad.WorkDir+"/source", 0777)
		if startup {
			bad.Status = book.Cancelling
			r.Store.UpdateBook(t.Context(), bad)
		} else {
			a.onRun = func(dir string) {
				if dir == bad.WorkDir {
					if err := r.Cancel(t.Context(), bad.ID, "me"); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		work(t, r)
		state(t, r, bad, book.Failed)
		state(t, r, good, book.Finished)
		line, err := r.Store.LastLine(t.Context(), bad.ID)
		if err != nil || !strings.Contains(line, "returned") {
			t.Fatal(line, err)
		}
	}
}
func TestCancelDamagedDocument(t *testing.T) {
	r, _, _ := setup(t)
	os.Mkdir(r.Root+"/inbox", 0777)
	p := r.Root + "/inbox/a.mp3"
	os.WriteFile(p, []byte("x"), 0666)
	b, err := r.Add(t.Context(), p, true, 0, "me")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(b.WorkDir+"/pipeline.json", []byte("{"), 0666)
	if err = r.Cancel(t.Context(), b.ID, "me"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(r.Root + "/returned/a.mp3"); err != nil || string(data) != "x" {
		t.Fatal(err)
	}
}
func TestSetDropsApproval(t *testing.T) {
	r, _, b := setup(t)
	b.n = book.Match
	b.needs = true
	item := add(t, r, 0)
	work(t, r)
	if err := r.Approve(t.Context(), item.ID, book.Match, "me"); err != nil {
		t.Fatal(err)
	}
	if err := r.Set(t.Context(), item.ID, "title", "Spin", "me"); err != nil {
		t.Fatal(err)
	}
	work(t, r)
	state(t, r, item, book.NeedsApproval)
	d, err := book.Load(item.WorkDir + "/pipeline.json")
	if err != nil || d.Corrections["title"].Value != "Spin" {
		t.Fatal(d, err)
	}
	if err = r.Set(t.Context(), item.ID, "title", "Spinn", "me"); err != nil {
		t.Fatal(err)
	}
	if err = r.Set(t.Context(), item.ID, "title", "Spin", "me"); err != nil {
		t.Fatal(err)
	}
	line, _ := r.Store.LastLine(t.Context(), item.ID)
	if !strings.Contains(line, "title: \"Spinn\" → \"Spin\"") {
		t.Fatal(line)
	}
}
func TestBadHook(t *testing.T) {
	r, _, b := setup(t)
	b.n = book.Match
	item := add(t, r, 0)
	dir := t.TempDir()
	r.Hooks.Dir = dir
	os.MkdirAll(dir+"/040-match/after", 0777)
	os.WriteFile(dir+"/040-match/after/10", []byte("#!/bin/sh\necho '{' > pipeline.json"), 0700)
	work(t, r)
	state(t, r, item, book.Failed)
	line, _ := r.Store.LastLine(t.Context(), item.ID)
	if !strings.Contains(line, "pipeline.json") {
		t.Fatal(line)
	}
}
func TestHookChangesProposal(t *testing.T) {
	r, _, b := setup(t)
	b.n = book.Match
	item := add(t, r, 0)
	dir := t.TempDir()
	r.Hooks.Dir = dir
	os.MkdirAll(dir+"/040-match/after", 0777)
	script := "#!/bin/sh\nprintf '%s' '{\"version\":1,\"id\":\"" + item.ID + "\",\"details\":{\"title\":\"changed\"}}' > pipeline.json"
	os.WriteFile(dir+"/040-match/after/10", []byte(script), 0700)
	work(t, r)
	state(t, r, item, book.NeedsApproval)
	d, err := book.Load(item.WorkDir + "/pipeline.json")
	if err != nil || d.Details.Title != "changed" {
		t.Fatal(d, err)
	}
	if err = r.Approve(t.Context(), item.ID, book.Match, "me"); err != nil {
		t.Fatal(err)
	}
	work(t, r)
	state(t, r, item, book.Finished)
}

type refreshIntake struct {
	intake.Stage
	calls int
}

func (s *refreshIntake) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	s.calls++
	d.Source.Tags.Author = "new clue"
	return book.Result{Outcome: book.Done}, nil
}
func TestStepOneRerun(t *testing.T) {
	r, _, _ := setup(t)
	item := add(t, r, 0)
	d, err := book.Load("../book/testdata/step-1.json")
	if err != nil {
		t.Fatal(err)
	}
	d.ID = item.ID
	d.Save(item.WorkDir + "/pipeline.json")
	old := (transform.Stage{}).Inputs(d)
	for n, key := range map[book.Stage]string{10: `["/books/Emotional First Aid","copy"]`, 20: old} {
		item.Stage = n
		if err = r.Store.SaveStage(t.Context(), item, d, key, journal.Event{Stage: n, Kind: "done"}); err != nil {
			t.Fatal(err)
		}
	}
	s := &refreshIntake{}
	r.Stages = []Stage{s, transform.Stage{}}
	work(t, r)
	state(t, r, item, book.Finished)
	if s.calls != 1 {
		t.Fatal(s.calls)
	}
	events, _ := r.Store.Events(t.Context(), item.ID)
	for _, e := range events {
		if e.Stage == 20 && e.Kind == "started" {
			t.Fatal(e)
		}
	}
}
func TestApproveHookQuestion(t *testing.T) {
	r, _, b := setup(t)
	b.n = book.Match
	item := add(t, r, 0)
	dir := t.TempDir()
	r.Hooks.Dir = dir
	os.MkdirAll(dir+"/040-match/after", 0777)
	os.WriteFile(dir+"/040-match/after/10", []byte("#!/bin/sh\necho banner; exit 10"), 0700)
	work(t, r)
	state(t, r, item, book.NeedsApproval)
	if err := r.Approve(t.Context(), item.ID, book.Match, "me"); err != nil {
		t.Fatal(err)
	}
	work(t, r)
	state(t, r, item, book.Finished)
}
func TestArrowInNote(t *testing.T) {
	r, a, _ := setup(t)
	a.needs = true
	item := add(t, r, 0)
	work(t, r)
	r.Approve(t.Context(), item.ID, 10, "me")
	r.Store.AddEvent(t.Context(), item.ID, journal.Event{Kind: "note", Message: "hook A → B"})
	work(t, r)
	state(t, r, item, book.Finished)
}
func TestCorrectedEvent(t *testing.T) {
	r, _, _ := setup(t)
	item := add(t, r, 0)
	if err := r.Set(t.Context(), item.ID, "title", "Spin", "me"); err != nil {
		t.Fatal(err)
	}
	events, _ := r.Store.Events(t.Context(), item.ID)
	if events[len(events)-1].Kind != "corrected" {
		t.Fatal(events)
	}
}

func TestStartedLines(t *testing.T) {
	r, _, _ := setup(t)
	item := add(t, r, 0)
	work(t, r)
	data, err := os.ReadFile(filepath.Join(item.WorkDir, "pipeline.log"))
	if err != nil || strings.Count(string(data), "started") != 1 || !strings.Contains(string(data), "020 TRANSFORM") {
		t.Fatal(string(data), err)
	}
}
