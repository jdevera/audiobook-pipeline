package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/tags"
)

type Stage struct {
	Tools media.Tools
	Tags  interface {
		Write(context.Context, string, []tags.Tag, string) error
	}
	Marks interface {
		Write(context.Context, string, []book.Chapter) error
		Read(context.Context, string, string) ([]book.Chapter, error)
	}
	Library string
}

func (Stage) Number() book.Stage { return book.Embed }
func (s Stage) Inputs(d *book.Document) string {
	data, _ := json.Marshal(struct {
		Rules    int
		Audio    *book.Audio
		Tags     []tags.Tag
		Cover    *book.Cover
		Chapters *book.FinalChapters
		Library  bool
	}{2, d.Audio, tags.For(d), d.Details.Cover, d.FinalChapters, s.Library != ""})
	return string(data)
}

func verifyTags(ctx context.Context, path string, want []tags.Tag, cover []byte) error {
	got, image, err := tags.Read(ctx, path)
	if err != nil {
		return err
	}
	for _, t := range want {
		key := t.Key()
		if !slices.Equal(got[key], []string{t.Value}) {
			return fmt.Errorf("%s: expected %q, got %q", key, t.Value, got[key])
		}
		delete(got, key)
	}
	for key, values := range got {
		return fmt.Errorf("%s: expected absent, got %q", key, values)
	}
	if !bytes.Equal(image, cover) {
		return fmt.Errorf("cover differs: expected %d bytes, got %d", len(cover), len(image))
	}
	return nil
}

func (s Stage) verify(ctx context.Context, src, path string, expected []tags.Tag, cover []byte, list []book.Chapter) error {
	if err := verifyTags(ctx, path, expected, cover); err != nil {
		return err
	}
	for _, format := range []string{"QuickTime", "Nero"} {
		got, err := s.Marks.Read(ctx, path, format)
		if err != nil {
			return err
		}
		if len(got) != len(list) {
			return fmt.Errorf("%s chapters: expected %d, got %d", format, len(list), len(got))
		}
		for i, ch := range list {
			if math.Abs(got[i].Start-ch.Start) > .001+1e-9 || got[i].Title != ch.Title {
				return fmt.Errorf("%s chapter %d: expected %.3f %q, got %.3f %q", format, i+1, ch.Start, ch.Title, got[i].Start, got[i].Title)
			}
		}
	}
	a, err := s.Tools.Probe(ctx, src)
	if err != nil {
		return err
	}
	b, err := s.Tools.Probe(ctx, path)
	if err != nil {
		return err
	}
	if math.Abs(a.Duration-b.Duration) > .001 {
		return fmt.Errorf("audio duration: expected %.6f, got %.6f", a.Duration, b.Duration)
	}
	before, err := s.Tools.PacketHash(ctx, src)
	if err != nil {
		return err
	}
	after, err := s.Tools.PacketHash(ctx, path)
	if err != nil {
		return err
	}
	if before == "" || before != after {
		return fmt.Errorf("audio packets: expected %s, got %s", before, after)
	}
	return nil
}

func (s Stage) Start(_ context.Context, d *book.Document, _ bool) (string, error) {
	if d.FinalChapters == nil {
		return "", nil
	}
	return fmt.Sprintf("writing tags, cover and %d chapters, then checking the audio and metadata", len(d.FinalChapters.List)), nil
}
func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	if d.Details == nil || d.Details.Cover == nil || !filepath.IsLocal(d.Details.Cover.File) || d.FinalChapters == nil {
		return book.Result{}, errors.New("missing cover or chapters")
	}
	if strings.TrimSpace(d.Details.SortTitle) == "" {
		return book.Result{}, errors.New("missing sort title")
	}
	tmp, err := os.MkdirTemp(dir, ".embed-")
	if err != nil {
		return book.Result{}, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	src := filepath.Join(dir, "book.m4b")
	path := filepath.Join(tmp, "embedded.m4b.partial")
	if _, err = files.Copy(ctx, src, path); err != nil {
		return book.Result{}, err
	}
	image, size, err := cover(filepath.Join(dir, d.Details.Cover.File), tmp)
	if err != nil {
		return book.Result{}, err
	}
	small := filepath.Join(tmp, "small.jpg")
	if err = book.WriteFile(small, image); err != nil {
		return book.Result{}, err
	}
	if d.Source.EditNote == "" {
		old, _, err := tags.Read(ctx, src)
		if err != nil {
			return book.Result{}, err
		}
		if values := old["EDIT_NOTE"]; len(values) > 0 {
			copyDoc := *d
			copyDoc.Source.EditNote = values[0]
			d = &copyDoc
		}
	}
	expected := tags.WithNotes(d, note)
	if err = s.Tags.Write(ctx, path, slices.Clone(expected), small); err != nil {
		return book.Result{}, err
	}
	var list []book.Chapter
	for _, c := range d.FinalChapters.List {
		list = append(list, c.Chapter)
	}
	if err = s.Marks.Write(ctx, path, slices.Clone(list)); err != nil {
		return book.Result{}, err
	}
	if err = s.verify(ctx, src, path, expected, image, list); err != nil {
		return book.Result{}, err
	}
	if err = ctx.Err(); err != nil {
		return book.Result{}, err
	}
	if err = os.Rename(filepath.Join(tmp, "cover.jpg"), filepath.Join(dir, "cover.jpg")); err != nil {
		return book.Result{}, err
	}
	if err = os.Rename(path, filepath.Join(dir, "embedded.m4b")); err != nil {
		return book.Result{}, err
	}
	msg := fmt.Sprintf("%d tags, %d chapters, cover %d px, audio unchanged", len(expected), len(list), size)
	if s.Library == "" {
		msg += "; no library is set"
	}
	return book.Result{Outcome: book.Done, Message: msg}, nil
}
