package hooks

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func fixture(t *testing.T, body string) (Runner, string) {
	dir := t.TempDir()
	h := Runner{Dir: t.TempDir(), Timeout: time.Second}
	path := h.Dir + "/040-match/after"
	os.MkdirAll(path, 0777)
	os.WriteFile(path+"/20", []byte("#!/bin/sh\n"+body), 0700)
	return h, dir
}
func TestHookOrder(t *testing.T) {
	h, dir := fixture(t, "echo second")
	os.WriteFile(h.Dir+"/040-match/after/10", []byte("#!/bin/sh\ntest \"$PWD\" -ef \"$ABP_BOOK_DIR\" && test \"$ABP_STAGE\" = 040 && test \"$ABP_WHEN\" = after && echo first"), 0700)
	os.WriteFile(h.Dir+"/040-match/after/00", []byte("ignored"), 0600)
	var notes []string
	r, err := h.Run(t.Context(), dir, book.Match, "after", func(msg string) { notes = append(notes, msg) })
	if err != nil || r.Outcome != book.Done || len(notes) != 2 || !strings.Contains(notes[0], "first") || !strings.Contains(notes[1], "second") {
		t.Fatal(r, err, notes)
	}
}
func TestSilentHook(t *testing.T) {
	h, dir := fixture(t, "echo '  '")
	_, err := h.Run(t.Context(), dir, book.Match, "after", func(msg string) { t.Error(msg) })
	if err != nil {
		t.Fatal(err)
	}
}
func TestHookExits(t *testing.T) {
	for _, v := range []struct {
		script string
		want   book.Outcome
		msg    string
	}{{"exit 0", book.Done, ""}, {"echo first; echo ask; exit 10", book.NeedsYou, "ask"}, {"echo first >&2; echo failed >&2; exit 1", "", "failed"}} {
		h, dir := fixture(t, v.script)
		r, err := h.Run(t.Context(), dir, book.Match, "after", nil)
		if v.want == "" {
			if err == nil || !strings.Contains(err.Error(), v.msg) {
				t.Fatal(err)
			}
		} else if err != nil || r.Outcome != v.want || r.Message != v.msg {
			t.Fatal(r, err)
		}
	}
}
func TestHookStops(t *testing.T) {
	for _, stop := range []bool{false, true} {
		h, dir := fixture(t, "sleep 10 & wait")
		h.Timeout = 100 * time.Millisecond
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		want := context.DeadlineExceeded
		if stop {
			h.Timeout = time.Second
			time.AfterFunc(100*time.Millisecond, cancel)
			want = context.Canceled
		}
		start := time.Now()
		_, err := h.Run(ctx, dir, book.Match, "after", nil)
		if !errors.Is(err, want) || time.Since(start) > 2*time.Second {
			t.Fatal(err)
		}
	}
}
