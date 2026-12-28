package media

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
)

func TestProbe(t *testing.T) {
	for name, codec := range map[string]string{"a.mp3": "mp3", "a.m4b": "aac"} {
		p := mediatest.Tone(t, t.TempDir(), name, mediatest.ToneOpts{Seconds: 2, Rate: 44100, Channels: 1, BitrateK: 64, Tags: map[string]string{"title": "Title", "album": "Album", "track": "2/3", "disc": "1/2"}, Chapters: []book.Chapter{{Title: "One"}, {Start: 1, Title: "Two"}}})
		i, e := (Tools{}).Probe(t.Context(), p)
		if e != nil || i.Codec != codec || i.SampleRate != 44100 || i.Channels != 1 || i.BitrateK < 60 || i.BitrateK > 68 || i.Title != "Title" || i.Album != "Album" || i.Track != 2 || i.Disc != 1 || len(i.Chapters) != 2 || i.Chapters[1].Title != "Two" || i.Chapters[1].Start != 1 {
			t.Fatal(i, e)
		}
	}
}
func TestProbeAwkwardNames(t *testing.T) {
	p := mediatest.Tone(t, t.TempDir(), "It's 1꞉ Ñandú\n2.MP3", mediatest.ToneOpts{})
	if _, e := (Tools{}).Probe(t.Context(), p); e != nil {
		t.Fatal(e)
	}
}
func TestProbeRejects(t *testing.T) {
	p := t.TempDir() + "/a.mp3"
	for _, v := range []string{"", "plain text"} {
		os.WriteFile(p, []byte(v), 0600)
		if _, e := (Tools{}).Probe(t.Context(), p); !errors.Is(e, ErrNotAudio) {
			t.Fatal(e)
		}
	}
}
func TestRepairImage(t *testing.T) {
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 9, 7)), nil)
	data := buf.Bytes()
	got, w, h, _, e := RepairImage(append([]byte("Album cover\x00"), data...))
	if e != nil || w != 9 || h != 7 || !bytes.Equal(got, data) {
		t.Fatal(w, h, e)
	}
	for _, b := range [][]byte{data[:len(data)/2], []byte("random bytes")} {
		if _, _, _, _, e = RepairImage(b); e == nil {
			t.Fatal("accepted bad image")
		}
	}
}
func TestParseCue(t *testing.T) {
	c, e := ParseCue([]byte("TRACK 01 AUDIO\r\n TITLE \"Caf\xe9\"\r\n INDEX 01 11:08:48\r\nTRACK 02 AUDIO\r\n INDEX 01 49:38:17\r\n INDEX 01 100:49:9\r\n INDEX 01 1:2:3"))
	if e != nil || len(c) != 4 || c[0].Title != "Café" || c[0].Start != 668.64 || c[1].Start != 2978+17.0/75 || c[2].Start != 6049.12 || c[3].Start != 62.04 {
		t.Fatal(c, e)
	}
	if _, e = ParseCue([]byte("INDEX 00 0:0:0")); e == nil {
		t.Fatal("missing index")
	}
}
func TestCleanTitle(t *testing.T) {
	if CleanTitle(" The Reverse Centaur&apos;s Guide ") != "The Reverse Centaur's Guide" {
		t.Fatal("title")
	}
}
func TestNoCover(t *testing.T) {
	p := mediatest.Tone(t, t.TempDir(), "a.mp3", mediatest.ToneOpts{})
	_, ok, err := (Tools{}).ExtractCover(t.Context(), p, t.TempDir()+"/cover")
	if err != nil || ok {
		t.Fatal(ok, err)
	}
}
