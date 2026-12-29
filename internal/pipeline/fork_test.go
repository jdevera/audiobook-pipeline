package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type branchProbe struct {
	*fake
	ready   chan book.Stage
	release chan struct{}
}

func (p *branchProbe) RunWithProgress(ctx context.Context, dir string, d *book.Document, approved bool, note, live func(string)) (book.Result, error) {
	if p.n == book.Transform {
		d.Audio = &book.Audio{Duration: 600}
	} else {
		d.Editions = []book.Edition{{Title: "Spin"}}
	}
	live(p.n.Label() + " progress")
	p.ready <- p.n
	select {
	case <-ctx.Done():
		return book.Result{}, ctx.Err()
	case <-p.release:
		return p.Run(ctx, dir, d, approved, note)
	}
}

func TestForkRetryOnlyFailedStage(t *testing.T) {
	for _, n := range []book.Stage{book.Transform, book.Gather} {
		t.Run(n.Label(), func(t *testing.T) {
			r, intake, transform := setup(t)
			gather, match := &fake{n: book.Gather}, &fake{n: book.Match}
			r.Stages = []Stage{intake, transform, gather, match}
			failed := transform
			if n == book.Gather {
				failed = gather
			}
			failed.err = errors.New("interrupted")
			b := add(t, r, 0)
			work(t, r)
			state(t, r, b, book.Failed)
			if match.calls != 0 {
				t.Fatal("Match ran after failure")
			}
			failed.err = nil
			if err := r.RunFrom(t.Context(), b.ID, n, "me"); err != nil {
				t.Fatal(err)
			}
			work(t, r)
			state(t, r, b, book.Finished)
			if match.calls != 1 || failed.calls != 2 || gather.calls+transform.calls != 3 {
				t.Fatal(match.calls, gather.calls, transform.calls)
			}
		})
	}
}

func TestForkAndResume(t *testing.T) {
	for _, blocked := range []book.Stage{book.Transform, book.Gather} {
		t.Run(blocked.Label(), func(t *testing.T) {
			r, intake, transform := setup(t)
			gather, match := &fake{n: book.Gather}, &fake{n: book.Match}
			ready := make(chan book.Stage, 4)
			release := make(chan struct{})
			transform.needs = blocked == book.Transform
			gather.needs = blocked == book.Gather
			r.Stages = []Stage{intake, &branchProbe{transform, ready, release}, &branchProbe{gather, ready, release}, match}
			b := add(t, r, 0)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- r.Work(ctx, true) }()
			seen := map[book.Stage]bool{}
			for range 2 {
				select {
				case s := <-ready:
					seen[s] = true
				case <-ctx.Done():
					t.Fatal("branches did not overlap")
				}
			}
			progress, err := r.Store.Progress(ctx, b.ID)
			if err != nil || len(seen) != 2 || !strings.Contains(progress[book.Gather], "GATHER progress") || !strings.Contains(progress[book.Transform], "TRANSFORM progress") {
				t.Fatal(seen, progress, err)
			}
			close(release)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			state(t, r, b, book.NeedsApproval)
			if match.calls != 0 {
				t.Fatal("Match ran before approval")
			}
			d, err := book.Load(b.WorkDir + "/pipeline.json")
			if err != nil || d.Audio == nil || len(d.Editions) != 1 {
				t.Fatal(d, err)
			}
			if err := r.Approve(ctx, b.ID, blocked, "me"); err != nil {
				t.Fatal(err)
			}
			work(t, r)
			state(t, r, b, book.Finished)
			if match.calls != 1 || transform.calls+gather.calls != 3 || intake.calls != 1 {
				t.Fatal(transform.calls, gather.calls, match.calls)
			}
		})
	}
}
