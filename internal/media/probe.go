package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type Tools struct{ FFmpeg, FFprobe string }
type Info struct {
	Tags                                        map[string]string
	Profile                                     string
	Codec, Title, Album                         string
	BitrateK, SampleRate, Channels, Disc, Track int
	Duration                                    float64
	Chapters                                    []book.Chapter
	HasPicture                                  bool
	Picture                                     int // stream index of the first picture
	Pictures                                    []int
}

var ErrNotAudio = errors.New("not audio")

func run(ctx context.Context, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil, fmt.Errorf("%s: %w: %s", program, err, exit.Stderr)
	}
	return out, err
}
func number(s string) int { n, _ := strconv.Atoi(strings.SplitN(s, "/", 2)[0]); return n }
func (t Tools) Probe(ctx context.Context, path string) (Info, error) {
	var info Info
	program := t.FFprobe
	if program == "" {
		program = "ffprobe"
	}
	data, err := run(ctx, program, "-v", "error", "-show_streams", "-show_format", "-show_chapters", "-of", "json", "-i", path)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return info, fmt.Errorf("%w: %s: %v", ErrNotAudio, path, err)
		}
		return info, err
	}
	var result struct {
		Streams []struct {
			Codec       string `json:"codec_name"`
			Profile     string
			Type        string `json:"codec_type"`
			Rate        string `json:"sample_rate"`
			Bitrate     string `json:"bit_rate"`
			Channels    int
			Duration    string
			Tags        map[string]string
			Disposition struct {
				Picture int `json:"attached_pic"`
			}
		}
		Format struct {
			Duration string
			Tags     map[string]string
		}
		Chapters []struct {
			Start string `json:"start_time"`
			Tags  map[string]string
		}
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return info, err
	}
	tags := map[string]string{}
	for i, s := range result.Streams {
		if s.Disposition.Picture == 1 {
			info.Pictures = append(info.Pictures, i)
			if !info.HasPicture {
				info.HasPicture, info.Picture = true, i
			}
		}
		if s.Type != "audio" || info.Codec != "" {
			continue
		}
		info.Codec = s.Codec
		info.Profile = s.Profile
		info.Channels = s.Channels
		info.SampleRate = number(s.Rate)
		info.BitrateK = (number(s.Bitrate) + 500) / 1000
		info.Duration, _ = strconv.ParseFloat(s.Duration, 64)
		for k, v := range s.Tags {
			tags[strings.ToLower(k)] = v
		}
	}
	if info.Codec == "" {
		return info, fmt.Errorf("%w: %s", ErrNotAudio, path)
	}
	if info.Duration == 0 {
		info.Duration, _ = strconv.ParseFloat(result.Format.Duration, 64)
	}
	for k, v := range result.Format.Tags {
		tags[strings.ToLower(k)] = v
	}
	info.Tags = tags
	info.Title = CleanTitle(tags["title"])
	info.Album = CleanTitle(tags["album"])
	info.Disc = number(tags["disc"])
	info.Track = number(tags["track"])
	for _, c := range result.Chapters {
		start, err := strconv.ParseFloat(c.Start, 64)
		if err != nil {
			return info, err
		}
		info.Chapters = append(info.Chapters, chapter(start, c.Tags["title"]))
	}
	return info, nil
}
