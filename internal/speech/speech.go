package speech

import (
	"context"
	"fmt"
	"os"
	"os/exec"

	"github.com/jdevera/audiobook-pipeline/internal/media"
)

type Listener interface {
	Listen(context.Context, string, float64, float64) (string, error)
}

// Open is called only when a transcript is missing.
func (m Model) Open(ctx context.Context, program, override string, tools media.Tools, note func(string)) (Listener, error) {
	path, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("can't find the speech program %q. Install it, or set ABP_SPEECH=off to work without listening", program)
	}
	model, err := m.Resolve(ctx, override, note)
	if err != nil {
		return nil, err
	}
	return parakeet{path, model, tools}, nil
}

func (m Model) Resolve(ctx context.Context, override string, note func(string)) (string, error) {
	if override == "" {
		path, err := m.Download(ctx, note)
		if err != nil {
			return "", fmt.Errorf("cannot download speech model: %w", err)
		}
		return path, nil
	}
	info, err := os.Stat(override)
	if err != nil {
		return "", fmt.Errorf("cannot use speech model: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("not a regular speech model file: %s", override)
	}
	return override, nil
}
