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
	"github.com/jdevera/audiobook-pipeline/internal/match"
	"github.com/jdevera/audiobook-pipeline/internal/review"

	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/service"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

func setup(t *testing.T) (service.Service, func(...string) (string, error)) {
	return setupStages(t, nil)
}
func setupStages(t *testing.T, stages []pipeline.Stage) (service.Service, func(...string) (string, error)) {
	s, _, run := setupRunner(t, stages)
	return s, run
}
func setupRunner(t *testing.T, stages []pipeline.Stage) (service.Service, *pipeline.Runner, func(...string) (string, error)) {
	dir := t.TempDir()
	db, err := store.Open(dir + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := &pipeline.Runner{Root: dir, Store: db, Stages: stages}
	s := service.NewLocal(r, "me")
	return s, r, func(args ...string) (string, error) {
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
func TestLibraryJSON(t *testing.T) {
	s, r, run := setupRunner(t, nil)
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("{\"version\":1,\"id\":\"" + b.ID + "\",\"extra\":true}\n")
	if err = r.Store.PlanImport(t.Context(), b.ID, store.ImportRecord{Document: raw, Manifest: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	out, err := run("show", b.ID, "--library-json")
	if err != nil || out != string(raw) {
		t.Fatal(out, err)
	}
}
func TestWorkerLimit(t *testing.T) {
	for _, tc := range []struct {
		env  string
		args []string
		want int
	}{
		{"", []string{"work"}, 1},
		{"2", []string{"work"}, 2},
		{"2", []string{"work", "--workers", "3"}, 3},
		{"0", []string{"work"}, 0},
		{"bad", []string{"work"}, 0},
		{"", []string{"work", "--workers", "-1"}, 0},
	} {
		t.Setenv("ABP_WORKERS", tc.env)
		_, r, run := setupRunner(t, nil)
		_, err := run(tc.args...)
		if (err != nil) != (tc.want == 0) || tc.want > 0 && r.Workers != tc.want {
			t.Fatal(tc, err, r.Workers)
		}
	}
}
func TestListStateAndLog(t *testing.T) {
	s, r, run := setupRunner(t, nil)
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	b.Status, b.Stage = book.Imported, book.Publish
	if err = r.Store.UpdateBook(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	out, err := run("ls", "--all")
	if err != nil || !strings.Contains(out, "imported") || strings.Contains(out, "added") {
		t.Fatal(out, err)
	}
	out, err = run("ls", "--all", "--log")
	if err != nil || !strings.Contains(out, "imported") || !strings.Contains(out, "added") {
		t.Fatal(out, err)
	}
	b.Status, b.Stage = book.Running, book.Transform
	if err = r.Store.UpdateBook(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	if err = r.Store.SetProgress(t.Context(), b.ID, b.Stage, "track 7/45"); err != nil {
		t.Fatal(err)
	}
	out, err = run("ls")
	if err != nil || !strings.Contains(out, "running") || !strings.Contains(out, "track 7/45") || strings.Contains(out, "added") {
		t.Fatal(out, err)
	}
}
func TestStatus(t *testing.T) {
	s, r, run := setupRunner(t, nil)
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	out, err := run("status")
	if err != nil || !strings.Contains(out, "abp work") || !strings.Contains(out, b.ID) {
		t.Fatal(out, err)
	}
	b.Status, b.Stage = book.NeedsApproval, book.Match
	if err = r.Store.UpdateBook(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	out, err = run("status", "--json")
	if err != nil || !strings.Contains(out, `"needs_you"`) || !strings.Contains(out, `"worker":false`) {
		t.Fatal(out, err)
	}
	out, err = run("status")
	if err != nil || !strings.Contains(out, "abp review") || !strings.Contains(out, b.ID) {
		t.Fatal(out, err)
	}
}
func TestChapterPreview(t *testing.T) {
	s, r, run := setupRunner(t, nil)
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Show(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	d.Document.FinalChapters = &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "Opening"}}}}
	if err = d.Document.Save(b.WorkDir + "/pipeline.json"); err != nil {
		t.Fatal(err)
	}
	b.Status, b.Stage = book.NeedsApproval, book.ChaptersStage
	if err = r.Store.UpdateBook(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	args := []string{"review", b.ID, "--action", "rename", "--mark", "1", "--value", "Start"}
	out, err := run(append(args, "--preview", "--json")...)
	if err != nil || !strings.Contains(out, "Opening") || !strings.Contains(out, "Start") {
		t.Fatal(out, err)
	}
	d, err = s.Show(t.Context(), b.ID)
	if err != nil || d.Book.Status != book.NeedsApproval || len(d.Document.Corrections) != 0 {
		t.Fatal(d, err)
	}
	if _, err = run(args...); err != nil {
		t.Fatal(err)
	}
	d, err = s.Show(t.Context(), b.ID)
	if err != nil || d.Book.Status != book.Queued || d.Document.FinalChapters.List[0].Title != "Start" {
		t.Fatal(d, err)
	}
}
func TestAcceptPausedEditionWithoutProposals(t *testing.T) {
	s, _, run := setupRunner(t, []pipeline.Stage{match.Stage{}})
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	path := b.WorkDir + "/pipeline.json"
	d, err := book.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	d.TitleGuess = "Spin"
	d.Editions = []book.Edition{{Title: "Spin", Store: "us", ASIN: "B002V0Q3UI"}, {Title: "Spin", Store: "uk", ASIN: "B002V0Q3UI", Publisher: "UK publisher"}}
	d.Corrections = map[string]book.Correction{"title": {Value: "Edited title"}}
	if err = d.Save(path); err != nil {
		t.Fatal(err)
	}
	var art bytes.Buffer
	if err = png.Encode(&art, image.NewRGBA(image.Rect(0, 0, 1000, 1000))); err != nil {
		t.Fatal(err)
	}
	if err = s.SetCover(t.Context(), b.ID, art.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, err = run("work"); err != nil {
		t.Fatal(err)
	}
	d, err = book.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	d.Proposals = nil
	if err = d.Save(path); err != nil {
		t.Fatal(err)
	}
	if _, err = run("review", b.ID, "--action", "yes", "--value", "B002V0Q3UI:uk", "--wait"); err != nil {
		t.Fatal(err)
	}
	result, err := s.Show(t.Context(), b.ID)
	if err != nil || result.Book.Status != book.Finished || result.Document.Details.Publisher != "UK publisher" || result.Document.Details.Title != "Edited title" || result.Document.Details.Cover == nil {
		t.Fatal(result, err)
	}
}

func TestAcceptPreparedEdition(t *testing.T) {
	s, r, run := setupRunner(t, []pipeline.Stage{match.Stage{}})
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	d, err := book.Load(b.WorkDir + "/pipeline.json")
	if err != nil {
		t.Fatal(err)
	}
	d.Editions = []book.Edition{{Title: "Spin", Store: "us", ASIN: "B002V0Q3UI"}, {Title: "Spin", Store: "uk", ASIN: "B002V0Q3UI"}}
	for i := range d.Editions {
		d.Editions[i].Credits = []book.Credit{{Role: "author", Name: "Robert Charles Wilson"}}
	}
	d.TitleGuess = "Spin"
	d.Corrections = map[string]book.Correction{"title": {Value: "Edited title"}}
	if err = d.Save(b.WorkDir + "/pipeline.json"); err != nil {
		t.Fatal(err)
	}
	if _, err = run("work"); err != nil {
		t.Fatal(err)
	}
	if _, err = run("review", b.ID, "--action", "yes", "--value", "B002V0Q3UI:uk"); err == nil {
		t.Fatal("approved an edition without a cover")
	}
	preview := t.TempDir() + "/preview.png"
	if _, err = run("review", b.ID, "--action", "generate", "--value", "2", "--preview", "--output", preview); err != nil {
		t.Fatal(err)
	}
	before, err := s.Show(t.Context(), b.ID)
	if err != nil || before.Book.Status != book.NeedsApproval || before.Document.Details.Cover != nil {
		t.Fatal(before, err)
	}
	if _, err = run("review", b.ID, "--action", "generate", "--value", "2", "--wait"); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(preview)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Cover(t.Context(), b.ID)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatal("saved cover differs from preview", err)
	}
	if _, err = run("review", b.ID, "--action", "yes", "--value", "B002V0Q3UI:uk", "--wait"); err != nil {
		t.Fatal(err)
	}
	result, err := s.Show(t.Context(), b.ID)
	if err != nil || result.Book.Status != book.Finished || result.Document.Details.Audible.Store != "uk" || result.Document.Details.Title != "Edited title" {
		t.Fatal(result, err)
	}
	events, err := r.Store.Events(t.Context(), b.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Kind == "approved" && strings.Contains(e.Message, "B002V0Q3UI:uk") {
			return
		}
	}
	t.Fatal(events)
}

func TestReviewReadOnlyAndAnswer(t *testing.T) {
	s, run := setupStages(t, []pipeline.Stage{match.Stage{}})
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = run("work"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"review"}, {"review", "--json"}} {
		out, err := run(args...)
		if err != nil || !strings.Contains(out, "Is this the right book?") || !strings.Contains(out, b.ID) {
			t.Fatal(args, out, err)
		}
	}
	for _, args := range [][]string{{"ls"}, {"show", b.ID}} {
		out, err := run(args...)
		if err != nil || !strings.HasSuffix(out, "1 book needs you. Run abp review.\n") {
			t.Fatal(args, out, err)
		}
	}
	if _, err = run("review", b.ID, "--action", "edition", "--value", "https://www.audible.co.uk/pd/Spin/B002V0Q3UI"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Show(t.Context(), b.ID)
	if err != nil || d.Book.Status != book.Queued || d.Document.Corrections["edition"].Value != "B002V0Q3UI:uk" {
		t.Fatal(d, err)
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
	d.Document.Save(b.WorkDir + "/pipeline.json")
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

func TestProposalComparison(t *testing.T) {
	e := book.Edition{Title: "Spin", Store: "uk", ASIN: "B123", Minutes: 182, ReleaseDate: "2022-04-28",
		Credits: []book.Credit{{Role: "author", Name: "KC Davis"}, {Role: "narrator", Name: "KC Davis"}, {Role: "narrator", Name: "Dr. Raquel Martin"}}}
	d := &book.Document{
		Source: book.Source{Tags: book.Clues{Title: "Spin", Author: "K D Davis", Narrator: "K C Davis, Raquel Martin", Year: "2022"}},
		Audio:  &book.Audio{Duration: 11010.64}, Editions: []book.Edition{e},
		Details: &book.Details{Title: e.Title, Credits: e.Credits, ReleaseDate: e.ReleaseDate, Audible: &book.Audible{Store: e.Store, ASIN: e.ASIN},
			Doubts: []string{"the author differs", "found only by search, without an ID"}},
	}
	text := review.ProposalText(d)
	for _, want := range []string{"'K D Davis'", "'KC Davis'", "probably a typo", "Title: Spin", "Files: K D Davis", "Files: K C Davis, Raquel Martin", "Files: 2022", "182 min", "183.5 min", "no Audible ID"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	d.Source.Tags.Narrator = "K C Davis, Another Reader"
	if strings.Contains(review.ProposalText(d), "probably a typo") {
		t.Fatal("only one narrator agrees")
	}
}
func TestProposalLabels(t *testing.T) {
	text := review.ProposalText(&book.Document{Details: &book.Details{Title: "Spin", FileUnder: "Same", Credits: []book.Credit{{Role: "author", Name: "Same"}, {Role: "narrator", Name: "Same"}}}})
	for _, want := range []string{"Title: Spin", "Author: Same", "Narrator: Same", "File under: Same"} {
		if !strings.Contains(text, want) {
			t.Error(text)
		}
	}
	if strings.Contains(text, "Subtitle:") {
		t.Fatal(text)
	}
}
