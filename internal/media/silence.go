package media

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os/exec"
	"regexp"
	"strconv"
)

func (t Tools) Clip(ctx context.Context, audio string, at float64) ([]byte, error) {
	return run(ctx, t.ffmpeg(), "-v", "error", "-ss", fmt.Sprint(max(0, at-3)), "-i", audio,
		"-t", "8", "-map", "0:a:0", "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", "-f", "wav", "pipe:1")
}
func (t Tools) CutSpeech(ctx context.Context, audio, path string, start, seconds float64) error {
	_, err := run(ctx, t.ffmpeg(), "-v", "error", "-y", "-ss", fmt.Sprint(start), "-i", audio, "-t", fmt.Sprint(seconds+1.5), "-map", "0:a:0", "-af", "atrim=duration="+fmt.Sprint(seconds)+",apad=pad_dur=1.5", "-ar", "16000", "-ac", "1", "-c:a", "pcm_s16le", "-f", "wav", path)
	return err
}

type Pause struct{ Start, End float64 }

var silence = regexp.MustCompile(`silence_(start|end): ([0-9.]+)`)

func (t Tools) Pauses(ctx context.Context, audio string, from, to float64) ([]Pause, error) {
	from = max(0, from)
	if to <= from {
		return nil, nil
	}
	cmd := exec.CommandContext(ctx, t.ffmpeg(), "-hide_banner", "-nostats", "-ss", fmt.Sprint(from), "-i", audio, "-t", fmt.Sprint(to-from), "-map", "0:a:0", "-af", "silencedetect=noise=-30dB:d=0.25", "-f", "null", "-")
	var log bytes.Buffer
	cmd.Stderr = &log
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %s", audio, err, log.String())
	}
	var pauses []Pause
	start := from
	for _, m := range silence.FindAllStringSubmatch(log.String(), -1) {
		v, err := strconv.ParseFloat(m[2], 64)
		if err != nil {
			return nil, err
		}
		if m[1] == "start" {
			start = from + v
		} else if from+v < to-.001 {
			pauses = append(pauses, Pause{start, from + v})
		}
	}
	return pauses, nil
}

func (t Tools) Onset(ctx context.Context, audio string, around float64) (float64, bool, error) {
	if around <= 0 {
		return 0, false, nil
	}
	pauses, err := t.Pauses(ctx, audio, around-4, around+6)
	var best float64
	for i, p := range pauses {
		if i == 0 || math.Abs(p.End-around) < math.Abs(best-around) {
			best = p.End
		}
	}
	return best, len(pauses) > 0, err
}
