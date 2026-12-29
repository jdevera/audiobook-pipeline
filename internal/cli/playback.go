package cli

import (
	"errors"
	"fmt"
	"os/exec"
	"time"
)

func playbackPosition(mark float64, elapsed time.Duration) string {
	offset := elapsed.Seconds() - min(3, max(0, mark))
	if offset < -.05 {
		return fmt.Sprintf("%.1f s before the mark", -offset)
	}
	if offset < .15 {
		return "At the mark"
	}
	return fmt.Sprintf("%.1f s after the mark", offset)
}

func (t *reviewTerminal) play(cmd *exec.Cmd, mark float64) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	started := time.Now()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	style := terminalDisplay(t.out)
	var elapsed time.Duration
	for {
		position := playbackPosition(mark, elapsed)
		if position == "At the mark" {
			position = style.key(position)
		}
		if _, err := fmt.Fprintf(t.out, "\rPlaying  %-32s", position); err != nil {
			_ = cmd.Process.Kill()
			return errors.Join(err, <-done)
		}
		select {
		case err := <-done:
			_, writeErr := fmt.Fprintln(t.out)
			if err != nil {
				return err
			}
			return writeErr
		case now := <-ticker.C:
			elapsed = now.Sub(started)
		}
	}
}
