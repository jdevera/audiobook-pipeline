package cli

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/intake"

	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/service"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

func setup(t *testing.T) (service.Service, func(...string) (string, error)) {
	dir := t.TempDir()
	db, err := store.Open(dir + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := &pipeline.Runner{Root: dir, Store: db}
	s := service.NewLocal(r, "me")
	return s, func(args ...string) (string, error) {
		var out bytes.Buffer
		cmd := commands(s, r, &intake.Stage{})
		cmd.SetIn(strings.NewReader("y\n"))
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(t.Context())
		return out.String(), err
	}
}
func TestAmbiguousBook(t *testing.T) {
	s, run := setup(t)
	var ids []string
	for _, title := range []string{"Book one", "Book two"} {
		p := t.TempDir() + "/" + title
		os.Mkdir(p, 0777)
		b, err := s.Add(t.Context(), service.AddRequest{Path: p})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, b.ID)
	}
	_, err := run("cancel", "Book", "--yes")
	if err == nil || !strings.Contains(err.Error(), ids[0]) || !strings.Contains(err.Error(), ids[1]) {
		t.Fatal(err)
	}
	list, err := s.List(t.Context(), false)
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
}
func TestCancelAsks(t *testing.T) {
	s, run := setup(t)
	p := t.TempDir() + "/Example"
	os.Mkdir(p, 0777)
	b, err := s.Add(t.Context(), service.AddRequest{Path: p})
	if err != nil {
		t.Fatal(err)
	}
	out, err := run("cancel", b.ID)
	if err == nil || !strings.Contains(out, "Cancel \"Example\"? [y/N]") {
		t.Fatal(out, err)
	}
	if _, err = run("cancel", b.ID, "--yes"); err != nil {
		t.Fatal(err)
	}
}
func TestSetReset(t *testing.T) {
	s, run := setup(t)
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, arg := range []string{"Spin", ""} {
		if _, err = run("set", b.ID, "title", arg); err != nil {
			t.Fatal(err)
		}
		d, err := s.Show(t.Context(), b.ID)
		if _, ok := d.Document.Corrections["title"]; err != nil || !ok || d.Document.Corrections["title"].Value != arg {
			t.Fatal(d, err)
		}
	}
	if _, err = run("set", b.ID, "title", "--reset"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Show(t.Context(), b.ID)
	if err != nil || len(d.Document.Corrections) != 0 {
		t.Fatal(d, err)
	}
}
func TestChaptersImport(t *testing.T) {
	s, run := setup(t)
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	file := t.TempDir() + "/marks"
	text := "00:00:00.000 A\n00:01:00.000 B\n"
	os.WriteFile(file, []byte(text), 0666)
	if _, err = run("chapters", b.ID, "--import", file); err != nil {
		t.Fatal(err)
	}
	if out, err := run("chapters", b.ID); err != nil || out != text {
		t.Fatal(out, err)
	}
}
func TestCheckoutCommands(t *testing.T) {
	s, run := setup(t)
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir() + "/copy"
	if _, err = run("checkout", b.ID, dir); err != nil {
		t.Fatal(err)
	}
	if _, err = run("checkin", dir); err != nil {
		t.Fatal(err)
	}
	if _, err = run("checkout", b.ID, dir+"2"); err != nil {
		t.Fatal(err)
	}
	if _, err = run("checkin", "--discard", b.ID); err != nil {
		t.Fatal(err)
	}
}
func TestCoverCommands(t *testing.T) {
	s, run := setup(t)
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 500, 500))
	for y := range 140 {
		for x := range 140 {
			if x+y >= 84 && x+y < 196 {
				img.Set(360+x, 360+y, color.RGBA{240, 200, 30, 255})
			}
		}
	}
	p := t.TempDir() + "/banner.png"
	f, _ := os.Create(p)
	png.Encode(f, img)
	f.Close()
	if _, err = run("set", b.ID, "cover", p); err != nil {
		t.Fatal(err)
	}
	d, err := s.Show(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	file := d.Document.Corrections["cover"].Value
	if !strings.HasPrefix(file, "gathered/covers/") || !strings.HasSuffix(file, ".png") {
		t.Fatal(file)
	}
	d.Document.Details = &book.Details{Title: "Spin", Doubts: []string{"check the title"}, Cover: &book.Cover{File: file, Width: 500, Height: 500}}
	d.Document.FinalChapters = &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "Opening"}}}}
	d.Document.Save(b.WorkDir + "/audiobook.json")
	if _, err = run("cover", "check", b.WorkDir); err == nil || err.Error() != "the cover has Audible's banner: replace it with abp set BOOK cover FILE" {
		t.Fatal(err)
	}
	out, err := run("show", b.ID)
	if err != nil || !strings.Contains(out, "500×500") || !strings.Contains(out, "00:00:00.000 Opening") || strings.Index(out, "check the title") > strings.Index(out, "Spin") {
		t.Fatal(out, err)
	}
	if _, err = run("show", b.ID, "--json"); err != nil {
		t.Fatal(err)
	}
	big := t.TempDir() + "/big"
	f, _ = os.Create(big)
	f.Truncate(20<<20 + 1)
	f.Close()
	if _, err = run("set", b.ID, "cover", big); err == nil {
		t.Fatal("oversized cover")
	}
}

func TestAuthors(t *testing.T) {
	_, run := setup(t)
	if _, err := run("author", "ls"); err != nil {
		t.Fatal(err)
	}
	if _, err := run("author", "show", "Missing"); err == nil {
		t.Fatal("missing author")
	}
}

func TestProposalLabels(t *testing.T) {
	text := proposalText(&book.Document{Details: &book.Details{Title: "Spin", FileUnder: "Same", Credits: []book.Credit{{Role: "author", Name: "Same"}, {Role: "narrator", Name: "Same"}}}})
	for _, want := range []string{"Title: Spin", "Author: Same", "Narrator: Same", "File under: Same"} {
		if !strings.Contains(text, want) {
			t.Error(text)
		}
	}
	if strings.Contains(text, "Subtitle:") {
		t.Fatal(text)
	}
}
