package speech

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/media"
)

type parakeet struct {
	program, model string
	tools          media.Tools
}

func (p parakeet) Listen(ctx context.Context, audio string, start, seconds float64) (string, error) {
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
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("%w: %s", err, exit.Stderr)
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
