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
	Dir        string
	LibraryDir string
	Timeout    time.Duration
}

func last(b *bytes.Buffer) string {
	s := strings.TrimSpace(b.String())
	return s[strings.LastIndexByte(s, '\n')+1:]
}
func (h Runner) programs(s book.Stage, when string) ([]string, error) {
	if h.Dir == "" {
		return nil, nil
	}
	base, err := filepath.Abs(filepath.Join(h.Dir, s.Number()+"-"+strings.ToLower(s.Label()), when))
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, f := range files {
		info, err := f.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
			continue
		}
		paths = append(paths, filepath.Join(base, f.Name()))
	}
	return paths, nil
}

func (h Runner) HasPrograms(stages ...book.Stage) (bool, error) {
	for _, stage := range stages {
		for _, when := range []string{"before", "after"} {
			paths, err := h.programs(stage, when)
			if err != nil || len(paths) > 0 {
				return len(paths) > 0, err
			}
		}
	}
	return false, nil
}

func (h Runner) Run(ctx context.Context, dir string, s book.Stage, when string, note func(string)) (book.Result, error) {
	paths, err := h.programs(s, when)
	if err != nil {
		return book.Result{}, err
	}
	for _, path := range paths {
		r, err := h.run(ctx, dir, s, when, path, note)
		if err != nil || r.Outcome == book.NeedsYou {
			return r, err
		}
	}
	return book.Result{Outcome: book.Done}, nil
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
	cmd.Env = append(cmd.Environ(), "ABP_BOOK_DIR="+dir, "ABP_STAGE="+s.Number(), "ABP_WHEN="+when, "ABP_LIBRARY_DIR="+h.LibraryDir)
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
