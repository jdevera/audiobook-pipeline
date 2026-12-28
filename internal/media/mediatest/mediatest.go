package mediatest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type ToneOpts struct {
	Seconds                      float64
	Hz, Rate, Channels, BitrateK int
	Tags                         map[string]string
	Chapters                     []book.Chapter
	Cover                        []byte
}

func Tone(t testing.TB, dir, name string, o ToneOpts) string {
	t.Helper()
	if o.Seconds == 0 {
		o.Seconds = 1
	}
	if o.Rate == 0 {
		o.Rate = 44100
	}
	if o.Hz == 0 {
		o.Hz = 440
	}
	if o.Channels == 0 {
		o.Channels = 1
	}
	if o.BitrateK == 0 {
		o.BitrateK = 64
	}
	p := filepath.Join(dir, name)
	args := []string{"-v", "error", "-y", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:sample_rate=%d:duration=%f", o.Hz, o.Rate, o.Seconds)}
	if len(o.Cover) > 0 {
		cover := filepath.Join(t.TempDir(), "cover.jpg")
		if err := os.WriteFile(cover, o.Cover, 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-i", cover, "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-disposition:v", "attached_pic")
	}
	if len(o.Chapters) > 0 {
		var meta strings.Builder
		meta.WriteString(";FFMETADATA1\n")
		for i, c := range o.Chapters {
			end := o.Seconds
			if i+1 < len(o.Chapters) {
				end = o.Chapters[i+1].Start
			}
			fmt.Fprintf(&meta, "[CHAPTER]\nTIMEBASE=1/1000\nSTART=%.0f\nEND=%.0f\ntitle=%s\n", c.Start*1000, end*1000, c.Title)
		}
		path := filepath.Join(t.TempDir(), "meta")
		if err := os.WriteFile(path, []byte(meta.String()), 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-f", "ffmetadata", "-i", path, "-map_chapters", "1")
		if len(o.Cover) > 0 {
			args[len(args)-1] = "2"
		}
	}
	for k, v := range o.Tags {
		args = append(args, "-metadata", k+"="+v)
	}
	args = append(args, "-ac", fmt.Sprint(o.Channels), "-b:a", fmt.Sprintf("%dk", o.BitrateK), p)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return p
}
