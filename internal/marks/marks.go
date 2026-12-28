package marks

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
)

type Writer struct{ Program string }

func (w Writer) run(ctx context.Context, path string, args ...string) (string, error) {
	program := w.Program
	if program == "" {
		program = "mp4chaps"
	}
	cmd := exec.CommandContext(ctx, program, append(args, filepath.Base(path))...)
	cmd.Dir = filepath.Dir(path)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", program, err, out)
	}
	return string(out), nil
}

func (w Writer) Write(ctx context.Context, path string, list []book.Chapter) error {
	name := strings.TrimSuffix(path, filepath.Ext(path)) + ".chapters.txt"
	if err := book.WriteFile(name, []byte(chapters.Format(list))); err != nil {
		return err
	}
	_, err := w.run(ctx, path, "-A", "-i")
	return err
}

func (w Writer) Read(ctx context.Context, path, format string) ([]book.Chapter, error) {
	flag := "-Q"
	if format == "Nero" {
		flag = "-N"
	}
	out, err := w.run(ctx, path, flag, "-l")
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Chapter #") {
			continue
		}
		_, rest, ok := strings.Cut(line, " - ")
		time, title, found := strings.Cut(rest, " - ")
		if !ok || !found || len(title) < 2 || title[0] != '"' || title[len(title)-1] != '"' {
			return nil, fmt.Errorf("invalid %s chapter %q", format, line)
		}
		fmt.Fprintf(&text, "%s %s\n", time, title[1:len(title)-1])
	}
	if text.Len() == 0 {
		return nil, fmt.Errorf("no %s chapters", format)
	}
	return chapters.ParseFile([]byte(text.String()))
}
