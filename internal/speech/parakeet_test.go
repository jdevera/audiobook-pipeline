package speech

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
)

func TestTimedWords(t *testing.T) {
	words := parseWords(`  [ 0] t0=  24 t1=  48 word_start=true "▁P"
  [ 1] t0=  48 t1=  80 word_start=false "art"
  [ 2] t0=  80 t1=  96 word_start=true "▁"
  [ 3] t0=  96 t1= 128 word_start=false "2"
  [ 4] t0= 128 t1= 128 word_start=false "."
  [ 5] t0= 616 t1= 632 word_start=true "▁Chapter"`, 10, 8)
	if len(words) != 3 || words[0].Text != "Part" || words[1].Text != "2." || words[2].Start != 16.16 || words[0].End != 10.8 {
		t.Fatal(words)
	}
}

func TestListen(t *testing.T) {
	dir := t.TempDir()
	model := dir + "/model"
	os.WriteFile(model, nil, 0600)
	program := dir + "/listen"
	path := mediatest.Tone(t, dir, "a.wav", mediatest.ToneOpts{Seconds: 10})
	for _, script := range []string{"test \"$1\" = -np && test \"$2\" = -m && test \"$3\" = " + model + " && test \"$4\" = -f && ffprobe -v error -show_entries stream=sample_rate,channels -of csv=p=0 \"$5\" && echo hello", "echo failed >&2; exit 1", "exec sleep 10"} {
		os.WriteFile(program, []byte("#!/bin/sh\n"+script), 0700)
		l, err := (Model{}).Open(t.Context(), program, model, media.Tools{}, nil)
		if err != nil {
			t.Fatal("missing")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		got, err := l.Listen(ctx, path, 1, 2)
		cancel()
		switch {
		case strings.Contains(script, "hello"):
			if got != "16000,1\nhello" || err != nil {
				t.Fatal(got, err)
			}
		case strings.Contains(script, "failed"):
			if err == nil || !strings.Contains(err.Error(), "failed") {
				t.Fatal(err)
			}
		default:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal(err)
			}
		}
	}
	if _, err := (Model{}).Open(t.Context(), "missing", model, media.Tools{}, nil); err == nil {
		t.Fatal("missing program")
	}
	if _, err := (Model{}).Open(t.Context(), program, dir+"/missing", media.Tools{}, nil); err == nil {
		t.Fatal("missing model")
	}
}

func TestPaddedCut(t *testing.T) {
	dir := t.TempDir()
	audio := mediatest.Tone(t, dir, "audio.wav", mediatest.ToneOpts{Seconds: 30})
	program := dir + "/listen"
	os.WriteFile(program, []byte("#!/bin/sh\nffprobe -v error -show_entries format=duration -of csv=p=0 \"$5\""), 0700)
	l, err := (Model{}).Open(t.Context(), program, audio, media.Tools{}, nil)
	if err != nil {
		t.Fatal("missing listener")
	}
	for _, seconds := range []float64{8, 25} {
		got, err := l.Listen(t.Context(), audio, 1, seconds)
		if err != nil || got != fmt.Sprintf("%.6f", seconds+1.5) {
			t.Fatal(got, err)
		}
	}
}
