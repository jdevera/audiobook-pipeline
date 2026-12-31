package api

import (
	"bytes"
	"os"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func TestRemoteReview(t *testing.T) {
	r, factory := setup(t)
	s := client(t, NewServer(factory))
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	d, err := book.Load(b.WorkDir + "/pipeline.json")
	if err != nil {
		t.Fatal(err)
	}
	d.Source.Files = []book.SourceFile{{Path: "a.mp3"}, {Path: "b.mp3"}}
	d.Audio = &book.Audio{File: "book.m4b", Duration: 12}
	d.FinalChapters = &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "One"}}, {Chapter: book.Chapter{Start: 6, Title: "Two"}}}}
	if err = d.Save(b.WorkDir + "/pipeline.json"); err != nil {
		t.Fatal(err)
	}
	mediatest.Tone(t, b.WorkDir, "book.m4b", mediatest.ToneOpts{Seconds: 12})
	b.Status, b.Stage = book.NeedsApproval, book.ChaptersStage
	if err = r.Store.UpdateBook(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	clip, err := s.Clip(t.Context(), b.ID, 2)
	if err != nil || !bytes.HasPrefix(clip, []byte("RIFF")) || len(clip) > 400000 {
		t.Fatal(len(clip), err)
	}
	if _, err = s.Clip(t.Context(), b.ID, 3); err == nil {
		t.Fatal("accepted invalid chapter")
	}
	if _, err = s.ClipAt(t.Context(), b.ID, 12); err == nil {
		t.Fatal("accepted time past the last sample")
	}
	if clip, err = s.ClipAt(t.Context(), b.ID, 4.5); err != nil || !bytes.HasPrefix(clip, []byte("RIFF")) {
		t.Fatal(len(clip), err)
	}
	b.Stage = book.Intake
	if err = r.Store.UpdateBook(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	if err = book.WriteFile(b.WorkDir+"/order.txt", []byte("a.mp3\nb.mp3\n")); err != nil {
		t.Fatal(err)
	}
	if err = s.Set(t.Context(), b.ID, "order", "a.mp3\n"); err == nil {
		t.Fatal("accepted incomplete order")
	}
	if err = s.Set(t.Context(), b.ID, "order", "b.mp3\na.mp3\n"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(b.WorkDir + "/order.txt")
	if err != nil || string(data) != "b.mp3\na.mp3\n" {
		t.Fatal(string(data), err)
	}
}
