package hooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type Runner struct {
	Dir     string
	Timeout time.Duration
}

func last(b *bytes.Buffer) string {
	s := strings.TrimSpace(b.String())
	return s[strings.LastIndexByte(s, '\n')+1:]
}
func (h Runner) Run(ctx context.Context, dir string, s book.Stage, when string, note func(string)) (book.Result, error) {
	done := book.Result{Outcome: book.Done}
	if h.Dir == "" {
		return done, nil
	}
	base, err := filepath.Abs(filepath.Join(h.Dir, s.Number()+"-"+strings.ToLower(s.Label()), when))
	if err != nil {
		return book.Result{}, err
	}
	files, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return done, nil
	}
	if err != nil {
		return book.Result{}, err
	}
	for _, f := range files {
		info, err := f.Info()
		if err != nil {
			return book.Result{}, err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			continue
		}
		r, err := h.run(ctx, dir, s, when, filepath.Join(base, f.Name()), note)
		if err != nil || r.Outcome == book.NeedsYou {
			return r, err
		}
	}
	return done, nil
}
func (h Runner) run(ctx context.Context, dir string, s book.Stage, when, path string, note func(string)) (book.Result, error) {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "ABP_BOOK_DIR="+dir, "ABP_STAGE="+s.Number(), "ABP_WHEN="+when)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return book.Result{}, ctx.Err()
	}
	msg := last(&out)
	if note != nil && msg != "" {
		note("hook " + filepath.Base(path) + ": " + msg)
	}
	if err == nil {
		return book.Result{Outcome: book.Done}, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 10 {
		return book.Result{Outcome: book.NeedsYou, Message: msg}, nil
	}
	return book.Result{}, fmt.Errorf("hook %s: %w: %s", filepath.Base(path), err, last(&stderr))
}
