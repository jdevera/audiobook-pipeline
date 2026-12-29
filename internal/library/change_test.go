package library

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/embed"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/marks"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/ready"
	"github.com/jdevera/audiobook-pipeline/internal/service"
	"github.com/jdevera/audiobook-pipeline/internal/tags"
)

func changeFixture(t *testing.T) (*pipeline.Runner, service.Service, *book.Document, string) {
	t.Helper()
	s, dir, d := setup(t)
	tool := func(key, program string) string {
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
	embedder := embed.Stage{Tags: tags.Writer{Program: tool("ABP_ATOMICPARSLEY", "AtomicParsley")}, Marks: marks.Writer{Program: tool("ABP_MP4CHAPS", "mp4chaps")}, Library: s.Root}
	r := &pipeline.Runner{Store: s.Store, Root: filepath.Dir(dir), Stages: []pipeline.Stage{ready.Stage{Store: s.Store}, embedder, &s}}
	d.Details.Audible = &book.Audible{ASIN: "B002V0Q3UI", Store: "us"}
	d.Details.Cover = &book.Cover{File: "cover.jpg", Width: 20, Height: 20}
	d.FinalChapters.List = append(d.FinalChapters.List, book.FinalChapter{Chapter: book.Chapter{Title: "Two", Start: 2}})
	os.WriteFile(filepath.Join(dir, "cover.jpg"), picture(t, 20), 0600)
	os.Rename(filepath.Join(dir, "embedded.m4b"), filepath.Join(dir, "book.m4b"))
	if err := d.Save(filepath.Join(dir, "audiobook.json")); err != nil {
		t.Fatal(err)
	}
	b, err := r.Store.FindBook(t.Context(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, stage := range []book.Stage{book.Match, book.ChaptersStage} {
		if err = r.Store.SaveStage(t.Context(), b, d, "ok", journal.Event{Kind: "done", Stage: stage}); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.RunBook(t.Context(), d.ID); err != nil {
		t.Fatal(err)
	}
	record, err := r.Store.ImportRecord(t.Context(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	return r, service.NewLocal(r, "me"), d, record.Path
}
func picture(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
func TestChange(t *testing.T) {
	r, s, d, path := changeFixture(t)
	ctx := t.Context()
	file := filepath.Join(path, "Spin.m4b")
	hash, err := (media.Tools{}).PacketHash(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Set(ctx, d.ID, "narrator", "New reader"); err != nil {
		t.Fatal(err)
	}
	if err = s.SetChapters(ctx, d.ID, "00:00:00.000 One\n00:00:02.500 Changed\n"); err != nil {
		t.Fatal(err)
	}
	if err = s.SetCover(ctx, d.ID, picture(t, 30)); err != nil {
		t.Fatal(err)
	}
	b, err := s.Resolve(ctx, d.ID)
	if err != nil || b.Status != book.Changing {
		t.Fatal(b, err)
	}
	if err = r.Work(ctx, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.Show(ctx, d.ID)
	if err != nil || got.Book.Status != book.Imported || got.Document.Details.Credits[1].Name != "New reader" || got.Document.FinalChapters.List[1].Title != "Changed" || got.Document.Details.Cover.Width != 30 {
		t.Fatal(got, err)
	}
	after, err := (media.Tools{}).PacketHash(ctx, file)
	if err != nil || hash != after {
		t.Fatal(hash, after, err)
	}
	data, _, err := tags.Read(ctx, file)
	if err != nil || data["©wrt"][0] != "New reader" || data["ABP_ID"][0] != d.ID {
		t.Fatal(data, err)
	}
	if err = s.Set(ctx, d.ID, "title", "New Title"); err != nil {
		t.Fatal(err)
	}
	if err = r.Work(ctx, true); err != nil {
		t.Fatal(err)
	}
	b, err = s.Resolve(ctx, d.ID)
	line, _ := r.Store.LastLine(ctx, d.ID)
	if err != nil || b.Status != book.NeedsApproval || !strings.Contains(line, "this would rename the folder:") {
		t.Fatal(b, line, err)
	}
	if err = s.Approve(ctx, d.ID, b.Stage); err != nil {
		t.Fatal(err)
	}
	if err = r.Work(ctx, true); err != nil {
		t.Fatal(err)
	}
	got, err = s.Show(ctx, d.ID)
	if err != nil || got.Document.Audio.File != "Spin.m4b" || got.Document.Details.Title != "New Title" {
		t.Fatalf("edited book: %+v, %v", got.Document, err)
	}
	if _, err = os.Stat(file); err != nil {
		t.Fatal(err)
	}
}
func TestChangedByHand(t *testing.T) {
	r, s, d, path := changeFixture(t)
	if err := os.WriteFile(filepath.Join(path, "Spin.m4b"), []byte("manual"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(t.Context(), d.ID, "narrator", "New"); err != nil {
		t.Fatal(err)
	}
	if err := r.Work(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	b, err := s.Resolve(t.Context(), d.ID)
	if err != nil || b.Status != book.NeedsApproval {
		t.Fatal(b, err)
	}
	data, _ := os.ReadFile(filepath.Join(path, "Spin.m4b"))
	if string(data) != "manual" {
		t.Fatal("overwritten")
	}
}
func TestSwapRecovery(t *testing.T) {
	for _, step := range []string{"old", "new", "verified", "unlinked"} {
		t.Run(step, func(t *testing.T) {
			r, s, d, path := changeFixture(t)
			stage := r.Stages[2].(*Stage)
			stage.stop = func(at string) error {
				if at == step {
					return errors.New("stop")
				}
				return nil
			}
			if err := s.Set(t.Context(), d.ID, "narrator", "New"); err != nil {
				t.Fatal(err)
			}
			if err := r.Work(t.Context(), true); err != nil {
				t.Fatal(err)
			}
			b, err := s.Resolve(t.Context(), d.ID)
			if err != nil || b.Status != book.Failed {
				t.Fatal(b, err)
			}
			stage.stop = nil
			if err = r.RunBook(t.Context(), d.ID); err != nil {
				t.Fatal(err)
			}
			data, _, err := tags.Read(t.Context(), filepath.Join(path, "Spin.m4b"))
			if err != nil || data["©wrt"][0] != "New" {
				t.Fatal(data, err)
			}
			if _, err = os.Stat(filepath.Join(filepath.Dir(path), ".abp-"+d.ID+"-old")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if _, err = os.Stat(filepath.Join(b.WorkDir, ".change", "embedded.m4b")); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		})
	}
}

func TestReplace(t *testing.T) {
	r, s, d, path := changeFixture(t)
	ctx := t.Context()
	oldID := d.ID
	b, err := s.Add(ctx, service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	d.ID = b.ID
	d.Details.Title = "New recording"
	d.Source.Sides = nil
	d.Corrections = map[string]book.Correction{"duplicate": {Value: "replace"}}
	mediatest.Tone(t, b.WorkDir, "book.m4b", mediatest.ToneOpts{Seconds: 5, Hz: 770})
	os.WriteFile(filepath.Join(b.WorkDir, "cover.jpg"), picture(t, 20), 0600)
	if err = d.Save(filepath.Join(b.WorkDir, "audiobook.json")); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []book.Stage{book.Match, book.ChaptersStage} {
		if err = r.Store.SaveStage(ctx, b, d, "ok", journal.Event{Kind: "done", Stage: stage}); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.RunBook(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(b.WorkDir, "embedded.m4b")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	got, err := s.Show(ctx, oldID)
	if err != nil || got.Book.Status != book.Imported || got.Document.Details.Title != "New recording" || got.Document.ID != oldID {
		t.Fatal(got, err)
	}
	newBook, err := s.Resolve(ctx, b.ID)
	if err != nil || newBook.Status != book.Replaced {
		t.Fatal(newBook, err)
	}
	data, _, err := tags.Read(ctx, filepath.Join(path, "Spin.m4b"))
	if err != nil || data["ABP_ID"][0] != oldID {
		t.Fatal(data, err)
	}
	list, err := s.Library(ctx)
	if err != nil || len(list) != 1 || list[0].ID != oldID {
		t.Fatal(list, err)
	}
}

func TestReplaceHandEdit(t *testing.T) {
	r, s, d, path := changeFixture(t)
	ctx := t.Context()
	file := filepath.Join(path, "Spin.m4b")
	if err := os.WriteFile(file, []byte("manual"), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := s.Add(ctx, service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	d.ID = b.ID
	d.Source.Sides = nil
	d.Corrections = map[string]book.Correction{"duplicate": {Value: "replace"}}
	mediatest.Tone(t, b.WorkDir, "book.m4b", mediatest.ToneOpts{Seconds: 5, Hz: 770})
	os.WriteFile(filepath.Join(b.WorkDir, "cover.jpg"), picture(t, 20), 0600)
	if err = d.Save(filepath.Join(b.WorkDir, "audiobook.json")); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []book.Stage{book.Match, book.ChaptersStage} {
		if err = r.Store.SaveStage(ctx, b, d, "ok", journal.Event{Kind: "done", Stage: stage}); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.RunBook(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.Resolve(ctx, b.ID)
	if err != nil || got.Status != book.NeedsApproval || got.Stage != book.Ready {
		t.Fatal(got, err)
	}
	if err = s.Set(ctx, b.ID, "duplicate", "keep"); err != nil {
		t.Fatal(err)
	}
	if err = r.Work(ctx, true); err != nil {
		t.Fatal(err)
	}
	got, err = s.Resolve(ctx, b.ID)
	if err != nil || got.Status != book.Imported {
		t.Fatal(got, err)
	}
	if raw, err := os.ReadFile(file); err != nil || string(raw) != "manual" {
		t.Fatal(err)
	}
}

func TestCheck(t *testing.T) {
	r, s, d, path := changeFixture(t)
	ctx := t.Context()
	snapshot := func() map[string]files.Digest {
		t.Helper()
		all := map[string]files.Digest{}
		err := filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if !info.IsDir() {
				all[p], err = files.Hash(ctx, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	tree := snapshot()
	before, err := files.Hash(ctx, filepath.Join(path, "Spin.m4b"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := s.Check(ctx, d.ID, false)
	if err != nil || report.Books != 1 || report.Different != 0 {
		t.Fatal(report, err)
	}
	if !reflect.DeepEqual(tree, snapshot()) {
		t.Fatal("check changed the library")
	}
	after, err := files.Hash(ctx, filepath.Join(path, "Spin.m4b"))
	if err != nil || after != before {
		t.Fatal(after, err)
	}
	if err = os.WriteFile(filepath.Join(path, "reader.txt"), []byte("Other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(path, "audiobook.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err = s.Check(ctx, d.ID, false)
	if err != nil || report.Different != 1 || !strings.Contains(strings.Join(report.Items[0].Differences, " "), "reader.txt") || !strings.Contains(strings.Join(report.Items[0].Differences, " "), "audiobook.json") {
		t.Fatal(report, err)
	}
	report, err = s.Check(ctx, d.ID, true)
	if err != nil || report.Different != 1 || strings.Contains(strings.Join(report.Items[0].Differences, " "), "reader.txt") {
		t.Fatal(report, err)
	}
	if err = os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(path), "unknown")
	os.Mkdir(other, 0700)
	os.WriteFile(filepath.Join(other, "book.m4b"), nil, 0600)
	report, err = s.Check(ctx, "", false)
	if err != nil || report.Different != 1 || len(report.Unknown) != 1 {
		t.Fatal(report, err)
	}
	if r.Store == nil {
		t.Fatal("missing store")
	}
}

func TestSeriesChanges(t *testing.T) {
	r, s, d, path := changeFixture(t)
	ctx := t.Context()
	rec, err := r.Store.ImportRecord(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(filepath.Dir(path), "Series", "1 - 2005 - Spin")
	if err = os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(path, legacy); err != nil {
		t.Fatal(err)
	}
	rec.Path = legacy
	if err = r.Store.PlanImport(ctx, d.ID, rec); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value string
		want  []book.Series
	}{
		{"", nil},
		{"Discworld #8; Discworld: City Watch #1", []book.Series{{Name: "Discworld", Position: "8"}, {Name: "Discworld: City Watch", Position: "1"}}},
		{"Other #3", []book.Series{{Name: "Other", Position: "3"}}},
	} {
		if err = s.Set(ctx, d.ID, "series", tc.value); err != nil {
			t.Fatal(err)
		}
		if err = r.Work(ctx, true); err != nil {
			t.Fatal(err)
		}
		got, err := s.Show(ctx, d.ID)
		if err != nil || got.Book.Status != book.Imported || !slices.Equal(got.Document.Details.Series, tc.want) {
			t.Fatal(err, got)
		}
		rec, err = r.Store.ImportRecord(ctx, d.ID)
		if err != nil || rec.Path != legacy {
			t.Fatal(err, rec.Path)
		}
		saved, err := book.Load(filepath.Join(legacy, "audiobook.json"))
		if err != nil || !slices.Equal(saved.Details.Series, tc.want) {
			t.Fatal(err, saved)
		}
		data, _, err := tags.Read(ctx, filepath.Join(legacy, "Spin.m4b"))
		if err != nil {
			t.Fatal(err)
		}
		if len(tc.want) == 0 {
			if len(data["SERIES"]) != 0 || len(data["SERIES-PART"]) != 0 {
				t.Fatal(data)
			}
		} else if !slices.Equal(data["SERIES"], []string{tc.want[0].Name}) || !slices.Equal(data["SERIES-PART"], []string{tc.want[0].Position}) {
			t.Fatal(data)
		}
	}
}
