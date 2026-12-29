package transform

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
)

func TestMakePlan(t *testing.T) {
	l := Limits{64, 96, 64, 128, .90}
	var files []book.SourceFile
	for range 148 {
		files = append(files, book.SourceFile{Codec: "mp3", Channels: 1, BitrateK: 64, Duration: 58.3 * 3600 / 148, SampleRate: 44100})
	}
	for range 2 {
		files = append(files, book.SourceFile{Codec: "mp3", Channels: 2, BitrateK: 128, Duration: 1.6 * 3600 / 2, SampleRate: 48000})
	}
	if p := MakePlan(files, l); p.Kind != "encode" || p.Target.Channels != 1 || p.Target.BitrateK != 64 || p.Target.SampleRate != 44100 {
		t.Fatal(p)
	}
	for i := range 23 {
		files[i] = book.SourceFile{Codec: "mp3", Channels: 2, BitrateK: 320, Duration: 1, SampleRate: 48000}
	}
	if p := MakePlan(files[:23], l); p.Kind != "encode" || p.Target.Channels != 2 || p.Target.BitrateK != 128 {
		t.Fatal(p)
	}
	files[0].Channels = 1
	files[0].BitrateK = 32
	if p := MakePlan(files[:1], l); p.Target.BitrateK != 64 {
		t.Fatal(p)
	}
	for i := range 43 {
		files[i] = book.SourceFile{Codec: "aac", Profile: "LC", Channels: 1, SampleRate: 44100, Duration: 1}
	}
	if p := MakePlan(files[:1], l); p.Kind != "keep" {
		t.Fatal(p)
	}
	if p := MakePlan(files[:43], l); p.Kind != "copy" {
		t.Fatal(p)
	}
	files[3].SampleRate = 48000
	if p := MakePlan(files[:43], l); p.Kind != "encode" {
		t.Fatal(p)
	}
}
func TestStartMessage(t *testing.T) {
	d := &book.Document{Source: book.Source{Files: []book.SourceFile{
		{Path: "a.mp3", Codec: "mp3", Channels: 1, BitrateK: 48, Duration: 9700, SampleRate: 44100},
		{Path: "b.mp3", Codec: "mp3", Channels: 2, BitrateK: 128, Duration: 300, SampleRate: 44100},
		{Path: "ignored.wav", Ignored: "duplicate"},
	}}}
	s := Stage{}
	msg, err := s.Start(t.Context(), d, false)
	if err != nil {
		t.Fatal(err)
	}
	encoder, err := s.Tools.PickEncoder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"2 MP3s", "2.8 h", "48–128 kbit/s", "mono and stereo", "M4B", "64 kbit/s mono", "97%", "Long books", encoder} {
		if !strings.Contains(msg, part) {
			t.Errorf("missing %q in %q", part, msg)
		}
	}
}
func TestSourceChapters(t *testing.T) {
	chapters := []book.Chapter{{Title: "One"}, {Start: 2, Title: "Two"}}
	files := []book.SourceFile{{Path: "a.mp3", Title: "X", Chapters: chapters}, {Path: "b.mp3", Title: "X", Chapters: chapters}}
	cue := []book.Chapter{{Title: "Cue"}}
	c := SourceChapters(files, []float64{0, 5}, cue)
	if c.Origin != "embedded" || len(c.List) != 4 || c.List[3].Start != 7 || chapters[1].Start != 2 {
		t.Fatal(c)
	}
	files[0].Chapters = nil
	files[1].Chapters = nil
	c = SourceChapters(files[:1], []float64{0}, cue)
	if c.Origin != "cue" || c.List[0].Title != "Cue" {
		t.Fatal(c)
	}
	c = SourceChapters(files, []float64{0, 5}, cue)
	if c.Origin != "file_joins" || c.List[0].Title != "a" || c.List[1].Title != "b" {
		t.Fatal(c)
	}
}
func TestIsRegular(t *testing.T) {
	c := []book.Chapter{{}, {Start: 600}, {Start: 1200}, {Start: 1800}, {Start: 2400}}
	if !IsRegular(c) || IsRegular(c[:3]) {
		t.Fatal(c)
	}
	c[2].Start = 1400
	if IsRegular(c) {
		t.Fatal(c)
	}
}
func fixture(t *testing.T, ext string, n int) (string, *book.Document) {
	dir := t.TempDir()
	os.Mkdir(dir+"/source", 0777)
	d := &book.Document{Version: 1}
	for i := range n {
		name := fmt.Sprintf("%d.%s", i, ext)
		path := mediatest.Tone(t, dir+"/source", name, mediatest.ToneOpts{Hz: 440 + i})
		info, err := (media.Tools{}).Probe(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		d.Source.Files = append(d.Source.Files, book.SourceFile{Path: name, Codec: info.Codec, Profile: info.Profile, SampleRate: info.SampleRate, Channels: info.Channels, BitrateK: info.BitrateK, Duration: 1000})
	}
	return dir, d
}
func TestTransformStage(t *testing.T) {
	for _, c := range []struct {
		ext    string
		n      int
		encode bool
	}{{"m4b", 1, false}, {"m4b", 3, false}, {"mp3", 3, true}} {
		dir, d := fixture(t, c.ext, c.n)
		r, err := (Stage{}).Run(t.Context(), dir, d, false, nil)
		if err != nil || r.Outcome != book.Done || d.Audio == nil || d.Audio.Reencoded != c.encode || d.Audio.Duration > float64(c.n)+.2 || d.Chapters == nil {
			t.Fatal(r, err, d.Audio)
		}
		if _, err = os.Stat(dir + "/book.m4b"); err != nil {
			t.Fatal(err)
		}
		if c.n > 1 && (d.Chapters.Origin != "file_joins" || len(d.Chapters.List) != c.n) {
			t.Fatal(d.Chapters)
		}
		if c.encode && (!strings.Contains(r.Message, "joined 3 MP3s, 64k mono, ") || !strings.Contains(r.Message, " in ") || !strings.Contains(r.Message, " KiB")) {
			t.Fatal(r)
		}
	}
}
func TestLiveTransform(t *testing.T) {
	dir, d := fixture(t, "mp3", 2)
	var live []string
	_, err := (Stage{}).RunWithProgress(t.Context(), dir, d, false, nil, func(msg string) { live = append(live, msg) })
	if err != nil || len(live) < 3 || !strings.Contains(live[0], "track 1/2") ||
		!strings.Contains(live[len(live)-2], "finalizing") || !strings.Contains(live[len(live)-1], "validating") {
		t.Fatal(live, err)
	}
}
func TestLengthMismatchFails(t *testing.T) {
	dir, d := fixture(t, "mp3", 2)
	s := Stage{encode: func(ctx context.Context, files []string, dest string, tg media.Target, report func(media.Progress)) ([]float64, []media.Decoding, error) {
		starts, lengths, err := (media.Tools{}).Encode(ctx, files[:1], dest, tg, report)
		return append(starts, 1), append(lengths, media.Decoding{Seconds: 1}), err
	}}
	_, err := s.Run(t.Context(), dir, d, false, nil)
	if err == nil || !strings.Contains(err.Error(), "length") {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir + "/book.m4b"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
func TestKeepNoDecode(t *testing.T) {
	dir, d := fixture(t, "m4b", 1)
	s := Stage{Tools: media.Tools{FFmpeg: "missing"}}
	r, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.Done || d.Audio.Duration > 1.1 {
		t.Fatal(r, err, d.Audio)
	}
}
func TestAACProfiles(t *testing.T) {
	for profile, want := range map[string]string{"LC": "copy", "HE-AAC": "copy", "Main": "encode", "": "encode", "SSR": "encode"} {
		file := book.SourceFile{Codec: "aac", Profile: profile, SampleRate: 44100, Channels: 1}
		if p := MakePlan([]book.SourceFile{file, file}, Limits{}); p.Kind != want {
			t.Fatal(profile, p)
		}
	}
}
func TestDamagedSourceApproval(t *testing.T) {
	dir, d := fixture(t, "mp3", 1)
	p := dir + "/source/0.mp3"
	data, _ := os.ReadFile(p)
	clear(data[len(data)/3 : len(data)/2])
	os.WriteFile(p, data, 0666)
	var notes string
	s := Stage{}
	r, err := s.Run(t.Context(), dir, d, false, func(msg string) { notes += msg })
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(notes, "0.mp3") {
		t.Fatal(r, err, notes)
	}
	if _, err = os.Stat(dir + "/book.m4b"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	pending, err := os.Stat(dir + "/book.m4b.partial")
	if err != nil {
		t.Fatal(err)
	}
	r, err = s.Run(t.Context(), dir, d, true, nil)
	if err != nil || r.Outcome != book.Done {
		t.Fatal(r, err)
	}
	final, err := os.Stat(dir + "/book.m4b")
	if err != nil || !os.SameFile(pending, final) {
		t.Fatal("encoded again", err)
	}
	d.Source.Files[0].Duration = 1
	r, err = s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.Done {
		t.Fatal(r, err)
	}
}
func TestAudioInputs(t *testing.T) {
	s := Stage{}
	d := &book.Document{Source: book.Source{Files: []book.SourceFile{{Path: "a", SHA256: "a", Codec: "mp3"}, {Path: "b", Ignored: "empty"}}}}
	key := s.Inputs(d)
	d.Source.Tags.Author = "a"
	d.Source.Covers = []book.Cover{{File: "cover"}}
	d.Source.Files[1].Path = "other"
	d.Source.Sides = []book.SideFile{{Kind: "pdf"}}
	if key != s.Inputs(d) {
		t.Fatal("unrelated inputs changed")
	}
	d.Source.Files[0].SHA256 = "b"
	if key == s.Inputs(d) {
		t.Fatal("checksum ignored")
	}
	d.Source.Files[0].SHA256 = "a"
	d.Source.Sides = append(d.Source.Sides, book.SideFile{Kind: "cue", Path: "x.cue"})
	if key == s.Inputs(d) {
		t.Fatal("cue ignored")
	}
}

func TestLinkFailure(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	os.WriteFile(src, []byte("data"), 0600)
	for _, code := range []error{syscall.EIO, syscall.ENOTSUP} {
		dest := filepath.Join(dir, code.Error())
		err := keepWith(t.Context(), src, dest, func(string, string) error { return code })
		if code == syscall.EIO {
			if !errors.Is(err, code) {
				t.Fatal(err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
}

func TestNativeAACDuration(t *testing.T) {
	dir, d := fixture(t, "mp3", 3)
	program := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nif [ \"$2\" = -encoders ]; then echo \" A....D aac\"; exit; fi\nexec ffmpeg \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	s := Stage{Tools: media.Tools{FFmpeg: program}}
	_, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	info, err := (media.Tools{}).Probe(t.Context(), dir+"/book.m4b")
	if err != nil || math.Abs(d.Audio.Duration-info.Duration) > 1e-6 {
		t.Fatal(err, d.Audio.Duration, info.Duration)
	}
}
