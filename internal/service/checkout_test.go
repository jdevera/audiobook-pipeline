package service

import (
	"os"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func checked(t *testing.T) (Service, book.Book, string) {
	t.Helper()
	s, _ := setup(t)
	b, err := s.Add(t.Context(), AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(b.WorkDir+"/source", 0777)
	os.WriteFile(b.WorkDir+"/source/original", nil, 0666)
	os.MkdirAll(b.WorkDir+"/gathered/covers", 0777)
	os.WriteFile(b.WorkDir+"/gathered/covers/test", []byte("cover"), 0666)
	os.WriteFile(b.WorkDir+"/book.m4b", []byte("audio"), 0666)
	dir := t.TempDir() + "/copy"
	if err = s.Checkout(t.Context(), b.ID, dir); err != nil {
		t.Fatal(err)
	}
	return s, b, dir
}
func TestCheckoutRoundTrip(t *testing.T) {
	s, b, dir := checked(t)
	if _, err := os.Stat(dir + "/source"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(dir + "/book.m4b"); err != nil || string(data) != "audio" {
		t.Fatal(err)
	}
	got, err := s.Resolve(t.Context(), b.ID)
	if err != nil || got.Status != book.CheckedOut {
		t.Fatal(got, err)
	}
	if err = s.Set(t.Context(), b.ID, "title", "x"); err == nil {
		t.Fatal("editable")
	}
	if err = s.RunFrom(t.Context(), b.ID, 10); err == nil {
		t.Fatal("runnable")
	}
	if err = s.Pause(t.Context(), b.ID, 10); err == nil {
		t.Fatal("pausable")
	}
	if err = s.Checkin(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	got, err = s.Resolve(t.Context(), b.ID)
	if err != nil || got.Status != b.Status {
		t.Fatal(got, err)
	}
	if err = s.Checkout(t.Context(), b.ID, t.TempDir()+"/again"); err != nil {
		t.Fatal(err)
	}
	if err = s.Discard(t.Context(), b.ID); err != nil {
		t.Fatal(err)
	}
}
func TestCheckinRefusals(t *testing.T) {
	for _, field := range []string{"id", "source", "audio", "chapters", "editions", "schema", "link"} {
		s, b, dir := checked(t)
		p := dir + "/audiobook.json"
		d, _ := book.Load(p)
		switch field {
		case "id":
			d.ID = "other"
		case "source":
			d.Source.Path = "other"
		case "audio":
			d.Audio = &book.Audio{Duration: 3}
		case "chapters":
			d.Chapters = &book.Chapters{Origin: "none"}
		case "editions":
			d.Editions = []book.Edition{{Title: "other", FoundBy: "search"}}
		case "schema":
			d.Source.Mode = "wrong"
		case "link":
			os.Symlink(dir+"/book.m4b", dir+"/gathered/covers/link")
		}
		d.Save(p)
		before, _ := os.ReadFile(b.WorkDir + "/audiobook.json")
		if err := s.Checkin(t.Context(), dir); err == nil {
			t.Fatal(field)
		}
		after, _ := os.ReadFile(b.WorkDir + "/audiobook.json")
		if string(after) != string(before) {
			t.Fatal(field)
		}
	}
}
func TestEditedCheckin(t *testing.T) {
	s, b, dir := checked(t)
	p := dir + "/audiobook.json"
	d, _ := book.Load(p)
	d.Details = &book.Details{Title: "Spin", Credits: []book.Credit{{Name: "A", Role: "author"}}}
	d.FinalChapters = &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "First"}}}}
	d.Save(p)
	if err := s.Checkin(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	v, err := s.Show(t.Context(), b.ID)
	if err != nil || v.Document.Corrections["title"].Value != "Spin" || v.Document.Corrections["chapters"].Value != "00:00:00.000 First\n" || v.Book.Status != book.Queued {
		t.Fatal(v, err)
	}
}
func TestChangedCoverAtSamePath(t *testing.T) {
	s, _ := setup(t)
	b, err := s.Add(t.Context(), AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	p := b.WorkDir + "/audiobook.json"
	d, _ := book.Load(p)
	d.Details = &book.Details{Cover: &book.Cover{File: "gathered/covers/cover"}}
	d.Save(p)
	os.MkdirAll(b.WorkDir+"/gathered/covers", 0777)
	os.WriteFile(b.WorkDir+"/gathered/covers/cover", []byte("original"), 0666)
	dir := t.TempDir() + "/out"
	if err = s.Checkout(t.Context(), b.ID, dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(dir+"/gathered/covers/cover", []byte("new"), 0666)
	if err = s.Checkin(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	v, err := s.Show(t.Context(), b.ID)
	if err != nil || v.Document.Corrections["cover"].Value != d.Details.Cover.File || v.Book.Stage != book.Match {
		t.Fatal(v, err)
	}
}
