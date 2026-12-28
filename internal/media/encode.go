package media

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Target struct {
	Encoder                        string
	BitrateK, SampleRate, Channels int
}

func (t Tools) ffmpeg() string {
	if t.FFmpeg != "" {
		return t.FFmpeg
	}
	return "ffmpeg"
}
func (t Tools) PickEncoder(ctx context.Context) (string, error) {
	data, err := run(ctx, t.ffmpeg(), "-hide_banner", "-encoders")
	if err != nil {
		return "", err
	}
	for _, name := range []string{"libfdk_aac", "aac_at", "aac"} {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 1 && fields[1] == name {
				if _, err := run(ctx, t.ffmpeg(), "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=mono:d=0.1", "-c:a", name, "-b:a", "64k", "-f", "null", "-"); err == nil {
					return name, nil
				}
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
			}
		}
	}
	return "", errors.New("no AAC encoder")
}

type counter int64

func (c *counter) Write(data []byte) (int, error) { *c += counter(len(data)); return len(data), nil }
func (t Tools) writeAudio(ctx context.Context, dest string, args ...string) error {
	tmp := dest + ".partial"
	args = append(args, "-map", "0:a:0", "-map_metadata", "-1", "-map_chapters", "-1", "-f", "mp4", tmp)
	if _, err := run(ctx, t.ffmpeg(), append([]string{"-v", "error", "-y"}, args...)...); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}
func (t Tools) JoinCopy(ctx context.Context, files []string, dest string) ([]float64, error) {
	starts, _, err := t.JoinCopyMeasured(ctx, files, dest, nil)
	return starts, err
}
func (t Tools) JoinCopyMeasured(ctx context.Context, files []string, dest string, report func(Progress)) (starts []float64, seconds float64, err error) {
	if len(files) == 0 {
		return nil, 0, errors.New("no audio files")
	}
	raw, err := os.CreateTemp(filepath.Dir(dest), "audio-*.partial")
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = os.Remove(raw.Name()) }()
	for i, file := range files {
		if report != nil {
			report(Progress{Track: i + 1, Seconds: seconds})
		}
		starts = append(starts, seconds)
		n, err := t.appendAAC(ctx, file, raw)
		if err != nil {
			return nil, 0, errors.Join(err, raw.Close())
		}
		seconds += n
	}
	if report != nil {
		report(Progress{Track: len(files), Seconds: seconds, Finalizing: true})
	}
	if err = raw.Close(); err != nil {
		return nil, 0, err
	}
	if err = t.writeAudio(ctx, dest, "-f", "aac", "-i", raw.Name(), "-c:a", "copy", "-bsf:a", "aac_adtstoasc"); err != nil {
		return nil, 0, err
	}
	return starts, seconds, nil
}
func (t Tools) appendAAC(ctx context.Context, file string, raw *os.File) (float64, error) {
	cmd := exec.CommandContext(ctx, t.ffmpeg(), "-v", "error", "-xerror", "-i", file, "-map", "0:a:0", "-c", "copy", "-f", "adts", "pipe:1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err = cmd.Start(); err != nil {
		return 0, err
	}
	n, err := copyPackets(bufio.NewReader(pipe), raw)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	// Killing ffmpeg after a copy error must not hide the cause.
	if err == nil {
		err = wait
	}
	if err != nil {
		if stderr.Len() > 0 {
			return 0, fmt.Errorf("%s: %w: %s", file, err, strings.TrimSpace(stderr.String()))
		}
		return 0, fmt.Errorf("%s: %w", file, err)
	}
	return n, nil
}
func copyPackets(r *bufio.Reader, out io.Writer) (float64, error) {
	rates := [16]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}
	var n float64
	for {
		header, err := r.Peek(7)
		if errors.Is(err, io.EOF) && len(header) == 0 && n > 0 {
			return n, nil
		}
		if err != nil {
			return 0, err
		}
		size := int(header[3]&3)<<11 | int(header[4])<<3 | int(header[5]>>5)
		if header[0] != 255 || header[1]&0xf0 != 0xf0 || size < 7 {
			return 0, errors.New("invalid AAC packet")
		}
		// CopyN can refill the reader and overwrite the slice returned by Peek.
		index := int(header[2] >> 2 & 15)
		if rates[index] == 0 {
			return 0, errors.New("invalid ADTS sample rate")
		}
		blocks := 1 + int(header[6]&3)
		if _, err = io.CopyN(out, r, int64(size)); err != nil {
			return 0, err
		}
		n += float64(1024*blocks) / float64(rates[index])
	}
}

type Decoding struct {
	Seconds  float64
	Messages []string
	Count    int
	pending  string
}

func (d *Decoding) Write(data []byte) (int, error) {
	lines := strings.Split(d.pending+string(data), "\n")
	d.pending = lines[len(lines)-1]
	for _, line := range lines[:len(lines)-1] {
		if line != "" {
			d.Count++
			if len(d.Messages) < 5 {
				d.Messages = append(d.Messages, line)
			}
		}
	}
	return len(data), nil
}
func (t Tools) DecodedSeconds(ctx context.Context, path string) (float64, error) {
	result, err := t.decode(ctx, path, true)
	return result.Seconds, err
}
func (t Tools) DecodeSource(ctx context.Context, path string) (Decoding, error) {
	return t.decode(ctx, path, false)
}
func (t Tools) decode(ctx context.Context, path string, strict bool) (Decoding, error) {
	var result Decoding
	info, err := t.Probe(ctx, path)
	if err != nil {
		return result, err
	}
	if info.SampleRate <= 0 || info.Channels <= 0 {
		return result, fmt.Errorf("invalid audio: %s", path)
	}
	args := []string{"-v", "error", "-loglevel", "repeat+error"}
	if strict {
		args = append(args, "-xerror", "-err_detect", "explode")
	}
	args = append(args, "-i", path, "-map", "0:a:0", "-f", "s16le", "pipe:1")
	cmd := exec.CommandContext(ctx, t.ffmpeg(), args...)
	var count counter
	cmd.Stdout = &count
	cmd.Stderr = &result
	err = cmd.Run()
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if result.pending != "" {
		_, _ = result.Write([]byte("\n"))
	}
	if err != nil {
		return result, fmt.Errorf("%s: %w: %s", path, err, strings.Join(result.Messages, "\n"))
	}
	if count == 0 || strict && result.Count != 0 {
		return result, fmt.Errorf("decode failed: %s: %s", path, strings.Join(result.Messages, "\n"))
	}
	result.Seconds = float64(count) / float64(2*info.Channels*info.SampleRate)
	return result, nil
}

func (t Tools) PacketHash(ctx context.Context, path string) (string, error) {
	data, err := run(ctx, t.ffmpeg(), "-v", "error", "-xerror", "-i", path, "-map", "0:a:0", "-c", "copy", "-f", "hash", "-hash", "sha256", "-")
	return strings.TrimSpace(string(data)), err
}
