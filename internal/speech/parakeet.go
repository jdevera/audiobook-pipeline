package speech

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/media"
)

type parakeet struct {
	program, model string
	tools          media.Tools
}

func (p parakeet) Listen(ctx context.Context, audio string, start, seconds float64) (string, error) {
	return p.listen(ctx, audio, start, seconds, nil)
}

type Word struct {
	Start, End float64
	Text       string
}

type TimedListener interface {
	ListenTimed(context.Context, string, float64, float64) ([]Word, error)
}

var tokenTiming = regexp.MustCompile(`t0=\s*(\d+) t1=\s*(\d+) word_start=(true|false) "(.*)"`)

func parseWords(raw string, start, seconds float64) []Word {
	var words []Word
	for _, token := range tokenTiming.FindAllStringSubmatch(raw, -1) {
		a, err := strconv.Atoi(token[1])
		if err != nil || float64(a)/100 >= seconds {
			continue
		}
		b, err := strconv.Atoi(token[2])
		if err != nil || b < a {
			continue
		}
		if token[3] == "true" || len(words) == 0 {
			words = append(words, Word{Start: start + float64(a)/100})
		}
		w := &words[len(words)-1]
		w.End = start + min(seconds, float64(b)/100)
		w.Text += strings.ReplaceAll(token[4], "▁", "")
	}
	return words
}

func (p parakeet) ListenTimed(ctx context.Context, audio string, start, seconds float64) ([]Word, error) {
	var log bytes.Buffer
	if _, err := p.listen(ctx, audio, start, seconds, &log); err != nil {
		return nil, err
	}
	return parseWords(log.String(), start, seconds), nil
}

func (p parakeet) listen(ctx context.Context, audio string, start, seconds float64, log *bytes.Buffer) (string, error) {
	dir, err := os.MkdirTemp("", "abp-speech-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	wav := filepath.Join(dir, "piece.wav")
	if err = p.tools.CutSpeech(ctx, audio, wav, start, seconds); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, p.program, "-np", "-m", p.model, "-f", wav)
	if log != nil {
		cmd.Args = append(cmd.Args, "-ps")
		cmd.Stderr = log
	}
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		if log != nil {
			return "", fmt.Errorf("%w: %s", err, log.String())
		}
		if exit, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("%w: %s", err, exit.Stderr)
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
