package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type Progress struct {
	Track      int
	Seconds    float64
	Finalizing bool
}

type pcmProgress struct {
	io.Writer
	bytes, bytesPerSecond int64
	track                 int
	report                func(Progress)
}

func (w *pcmProgress) Write(data []byte) (int, error) {
	n, err := w.Writer.Write(data)
	w.bytes += int64(n)
	w.report(Progress{Track: w.track, Seconds: float64(w.bytes) / float64(w.bytesPerSecond)})
	return n, err
}

func (t Tools) JoinEncode(ctx context.Context, files []string, dest string, tg Target) ([]float64, error) {
	starts, _, err := t.Encode(ctx, files, dest, tg, nil)
	return starts, err
}
func (t Tools) Encode(ctx context.Context, files []string, dest string, tg Target, report func(Progress)) ([]float64, []Decoding, error) {
	if len(files) == 0 || tg.SampleRate <= 0 || tg.Channels <= 0 {
		return nil, nil, errors.New("invalid audio inputs")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	tmp := dest + ".partial"
	args := []string{"-v", "error", "-y", "-f", "s16le", "-ar", strconv.Itoa(tg.SampleRate), "-ac", strconv.Itoa(tg.Channels), "-i", "pipe:0", "-c:a", tg.Encoder, "-b:a", fmt.Sprintf("%dk", tg.BitrateK)}
	if tg.Encoder == "aac" {
		args = append(args, "-profile:a", "aac_low", "-aac_coder", "twoloop")
	}
	// Use the sample clock for exact edit lists, including AAC priming, across FFmpeg versions.
	args = append(args, "-movie_timescale", strconv.Itoa(tg.SampleRate), "-f", "mp4", tmp)
	cmd := exec.CommandContext(ctx, t.ffmpeg(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, nil, err
	}
	var samples int64
	starts := make([]float64, 0, len(files))
	decoded := make([]Decoding, 0, len(files))
	for i, file := range files {
		starts = append(starts, float64(samples)/float64(tg.SampleRate))
		var result Decoding
		var n int64
		var out io.Writer = pipe
		if report != nil {
			report(Progress{Track: i + 1, Seconds: starts[i]})
			frame := int64(2 * tg.Channels)
			out = &pcmProgress{Writer: pipe, bytes: samples * frame, bytesPerSecond: frame * int64(tg.SampleRate), track: i + 1, report: report}
		}
		n, result, err = t.stream(ctx, file, tg, out)
		if err != nil {
			break
		}
		samples += n
		decoded = append(decoded, result)
	}
	if err == nil && report != nil {
		report(Progress{Track: len(files), Seconds: float64(samples) / float64(tg.SampleRate), Finalizing: true})
	}
	closeErr := pipe.Close()
	if err != nil {
		cancel()
	}
	wait := cmd.Wait()
	if err == nil {
		err = errors.Join(closeErr, wait)
	}
	if err != nil {
		if stderr.Len() != 0 {
			return nil, nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
		}
		return nil, nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err = os.Rename(tmp, dest); err != nil {
		return nil, nil, err
	}
	return starts, decoded, nil
}
func (t Tools) stream(ctx context.Context, file string, tg Target, out io.Writer) (int64, Decoding, error) {
	var result Decoding
	cmd := exec.CommandContext(ctx, t.ffmpeg(), "-loglevel", "repeat+error", "-i", file, "-map", "0:a:0", "-ar", strconv.Itoa(tg.SampleRate), "-ac", strconv.Itoa(tg.Channels), "-f", "s16le", "pipe:1")
	cmd.Stderr = &result
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return 0, result, err
	}
	if err = cmd.Start(); err != nil {
		return 0, result, err
	}
	n, err := io.Copy(out, pipe)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if ctx.Err() != nil {
		return 0, result, ctx.Err()
	}
	if result.pending != "" {
		_, _ = result.Write([]byte("\n"))
	}
	if err == nil {
		err = wait
	}
	if err != nil {
		return 0, result, fmt.Errorf("%s: %w: %s", file, err, strings.Join(result.Messages, " | "))
	}
	frame := int64(2 * tg.Channels)
	if n == 0 || n%frame != 0 {
		return 0, result, fmt.Errorf("invalid PCM from %s", file)
	}
	samples := n / frame
	result.Seconds = float64(samples) / float64(tg.SampleRate)
	return samples, result, nil
}
