package embed

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/marks"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
	"github.com/jdevera/audiobook-pipeline/internal/mp4"
	"github.com/jdevera/audiobook-pipeline/internal/tags"
)

func tools(t *testing.T) Stage {
	t.Helper()
	get := func(key, program string) string {
		if v := os.Getenv(key); v != "" {
			program = v
		}
		if _, err := exec.LookPath(program); err != nil {
			if os.Getenv("ABP_REQUIRE_TOOLS") != "" {
				t.Fatal(err)
			}
			t.Skip(program + " missing")
		}
		return program
	}
	return Stage{Tags: tags.Writer{Program: get("ABP_ATOMICPARSLEY", "AtomicParsley")}, Marks: marks.Writer{Program: get("ABP_MP4CHAPS", "mp4chaps")}}
}

func sample(t *testing.T, n int) (string, *book.Document) {
	t.Helper()
	dir := t.TempDir()
	audio := mediatest.Tone(t, dir, "source.m4b", mediatest.ToneOpts{Seconds: float64(n) + 1, Chapters: []book.Chapter{{Title: "Old"}, {Start: 1, Title: "Other"}}})
	if err := os.Link(audio, filepath.Join(dir, "book.m4b")); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, "cover.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 1200, 1200))); err != nil {
		t.Fatal(err)
	}
	f.Close()
	d := &book.Document{ID: "book", Audio: &book.Audio{File: "book.m4b", Duration: float64(n) + 1}, Details: &book.Details{Title: "Élan", SortTitle: "Élan", Language: "en", FileUnder: "A", Credits: []book.Credit{{Role: "author", Name: "A"}, {Role: "narrator", Name: "B"}}, Cover: &book.Cover{File: "cover.png"}}, FinalChapters: &book.FinalChapters{}}
	for i := range n {
		d.FinalChapters.List = append(d.FinalChapters.List, book.FinalChapter{Chapter: book.Chapter{Start: float64(i) * 1.001, Title: fmt.Sprintf("Capítulo %d", i+1)}})
	}
	return dir, d
}

func TestEmbed(t *testing.T) {
	s := tools(t)
	dir, d := sample(t, 300)
	source := filepath.Join(dir, "source.m4b")
	before, _ := os.ReadFile(source)
	r, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.Done || !strings.Contains(r.Message, "300 chapters, cover 1000 px, audio unchanged") {
		t.Fatal(r, err)
	}
	after, _ := os.ReadFile(source)
	if !bytes.Equal(before, after) {
		t.Fatal("source changed")
	}
	path := filepath.Join(dir, "embedded.m4b")
	ref := filepath.Join(dir, "ref")
	os.WriteFile(ref, []byte("x"), 0666)
	want, _ := os.Stat(ref)
	got, err := os.Stat(path)
	if err != nil || got.Mode() != want.Mode() {
		t.Fatal(got, want, err)
	}
	_, cover, err := tags.Read(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	img, kind, err := image.DecodeConfig(bytes.NewReader(cover))
	if err != nil || kind != "jpeg" || img.Width != 1000 {
		t.Fatal(img, kind, err)
	}
	f, err := os.Open(filepath.Join(dir, "cover.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, kind, err = image.DecodeConfig(f)
	if err != nil || kind != "jpeg" || img.Width != 1200 {
		t.Fatal(img, kind, err)
	}
}

type badTags struct{ tags.Writer }

func (w badTags) Write(ctx context.Context, path string, list []tags.Tag, cover string) error {
	return w.Writer.Write(ctx, path, list[1:], cover)
}

type badMarks struct {
	marks.Writer
	kind string
}

func (w badMarks) Write(ctx context.Context, path string, list []book.Chapter) error {
	if w.kind == "stop" {
		return context.Canceled
	}
	if w.kind == "shift" {
		list[1].Start += .1
	}
	if w.kind == "audio" {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		root := mp4.Box{File: f, Size: info.Size()}
		err = root.Walk(ctx, []string{"mdat"}, func(b mp4.Box) error {
			var data [1]byte
			at := b.Offset + 100
			if _, err := f.ReadAt(data[:], at); err != nil {
				return err
			}
			data[0] ^= 1
			_, err := f.WriteAt(data[:], at)
			return err
		})
		if err != nil {
			return err
		}
	}
	return w.Writer.Write(ctx, path, list)
}

func TestReject(t *testing.T) {
	for _, tc := range []struct{ kind, want string }{{"tag", "©nam"}, {"shift", "chapter 2"}, {"audio", "audio"}, {"stop", "canceled"}} {
		t.Run(tc.kind, func(t *testing.T) {
			s := tools(t)
			dir, d := sample(t, 3)
			if tc.kind == "tag" {
				s.Tags = badTags{s.Tags.(tags.Writer)}
			} else {
				s.Marks = badMarks{s.Marks.(marks.Writer), tc.kind}
			}
			_, err := s.Run(t.Context(), dir, d, false, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(dir, "embedded.m4b")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		})
	}
}

func TestLongPath(t *testing.T) {
	s := tools(t)
	dir, d := sample(t, 3)
	long := filepath.Join(t.TempDir(), strings.Repeat("a", 180), strings.Repeat("b", 180))
	if err := os.MkdirAll(filepath.Dir(long), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, long); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run(t.Context(), long, d, false, nil); err != nil {
		t.Fatal(err)
	}
}
