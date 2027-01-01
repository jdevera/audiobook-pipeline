package match

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/correct"
)

type reply string

func (r reply) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(r)))}, nil
}
func editions(t *testing.T, name, store string) []book.Edition {
	t.Helper()
	data, err := os.ReadFile("../audible/testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	c := audible.Client{HTTP: &http.Client{Transport: reply(data)}}
	if strings.HasPrefix(name, "product") {
		e, ok, err := c.Product(t.Context(), store, "B002V0Q3UI")
		if err != nil || !ok {
			t.Fatal(err)
		}
		e.FoundBy = "tag"
		return []book.Edition{e}
	}
	list, err := c.Search(t.Context(), store, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range list {
		list[i].FoundBy = "search"
	}
	return list
}
func drawn(size int, kind string) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	yellow := image.NewUniform(color.RGBA{240, 200, 30, 255})
	scale := func(v int) int { return (v*size + 499) / 500 }
	switch kind {
	case "plain":
		draw.Draw(img, img.Bounds(), yellow, image.Point{}, draw.Src)
	case "corner":
		draw.Draw(img, image.Rect(scale(360), scale(360), size, size), yellow, image.Point{}, draw.Src)
	case "band":
		for y := range 140 {
			left, right := max(0, 84-y), min(140, 196-y)
			row := image.Rect(scale(360+left), scale(360+y), scale(360+right), scale(361+y))
			draw.Draw(img, row, yellow, image.Point{}, draw.Src)
		}
	}
	return img
}
func cover(t *testing.T, dir, name string, size int, kind string) *book.Cover {
	t.Helper()
	img := drawn(size, kind)
	f, err := os.Create(dir + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return &book.Cover{File: name, Width: size, Height: size}
}
func TestBanner(t *testing.T) {
	for _, size := range []int{500, 2400} {
		for _, kind := range []string{"plain", "corner", "band", "none"} {
			if HasBanner(drawn(size, kind)) != (kind == "band") {
				t.Fatal(kind, size)
			}
		}
	}
}
func TestSpinByID(t *testing.T) {
	dir := t.TempDir()
	ed := editions(t, "product-spin-us", "us")
	ed[0].Cover = cover(t, dir, "spin.png", 1200, "none")
	d := &book.Document{TitleGuess: "Spin", Audio: &book.Audio{Duration: 1048 * 60}, Editions: ed, Source: book.Source{Tags: book.Clues{Author: "Robert Charles Wilson", Narrator: "Scott Brick"}}}
	s := Stage{}
	r, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "Is this the right book?") || !strings.Contains(r.Message, "Spin (us B002V0Q3UI)") || !strings.Contains(r.Message, "auto-approval is off") || len(d.Details.Doubts) != 0 {
		t.Fatal(r, err, d.Details)
	}
	d.Details.Title = "edited"
	r, err = s.Run(t.Context(), dir, d, true, nil)
	if err != nil || r.Outcome != book.Done || d.Details.Title != "edited" {
		t.Fatal(r, err, d.Details)
	}
	s.AutoApprove = true
	r, err = s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.Done {
		t.Fatal(r, err)
	}
	ed[0].FoundBy = "search"
	r, err = s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.Done || len(d.Details.Doubts) != 0 {
		t.Fatal(r, err)
	}
}
func TestSpinBySearch(t *testing.T) {
	d := &book.Document{TitleGuess: "Spin", Audio: &book.Audio{Duration: 1048 * 60}, Editions: editions(t, "search-spin-us", "us")}
	r, err := (Stage{AutoApprove: true}).Run(t.Context(), t.TempDir(), d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "No Audible edition") || d.Details.Audible != nil || d.Details.Title != "Spin" {
		t.Fatal(r, err, d.Details)
	}
}
func TestAlienClay(t *testing.T) {
	dir := t.TempDir()
	ed := append(editions(t, "search-alien-us", "us"), editions(t, "search-alien-uk", "uk")...)
	ed[0].Cover = cover(t, dir, "a.png", 1000, "none")
	d := &book.Document{TitleGuess: "Alien Clay", Audio: &book.Audio{Duration: 836 * 60}, Editions: ed}
	r, err := (Stage{AutoApprove: true}).Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "these fit equally well: us (Orbit, 2024), uk (Tor, 2024)") {
		t.Fatal(r, err, d.Details)
	}
}
func TestJuramentada(t *testing.T) {
	d := &book.Document{TitleGuess: "Juramentada", Audio: &book.Audio{Duration: 3458 * 60}, Editions: editions(t, "search-juramentada-es", "es")}
	_, err := (Stage{}).Run(t.Context(), t.TempDir(), d, false, nil)
	if err != nil || d.Details.FileUnder != "Brandon Sanderson" || d.Details.Credits[1].Role != "translator" || d.Details.Series[0].Name != "El Archivo de las Tormentas" || d.Details.Series[0].Position != "3" {
		t.Fatal(err, d.Details)
	}
}
func TestCredentialMatching(t *testing.T) {
	d := &book.Document{TitleGuess: "Spin", Source: book.Source{Tags: book.Clues{Author: "KC Davis", Narrator: "Raquel Martin"}}}
	e := book.Edition{Title: "Spin", Credits: []book.Credit{{Role: "author", Name: "KC Davis LPC"}, {Role: "narrator", Name: "Dr. Dr. Raquel Martin"}}}
	if _, why := Score(d, e); len(why) != 0 {
		t.Fatal(why)
	}
	if got := proposal(d, &e, nil).Credits[0].Name; got != "KC Davis LPC" {
		t.Fatal(got)
	}
	d.Source.Tags.AuthorCredit = "KC Davis LPC"
	if got := proposal(d, nil, nil).Credits[0].Name; got != "KC Davis LPC" {
		t.Fatal(got)
	}
	d.Credentials = &book.Credentials{Prefixes: []string{}, Suffixes: []string{}}
	if _, why := Score(d, e); len(why) == 0 {
		t.Fatal("disabled credentials still match")
	}
}

func TestAuthorInitials(t *testing.T) {
	e := book.Edition{Title: "Spin", Credits: []book.Credit{{Role: "author", Name: "KC Davis"}}}
	d := &book.Document{TitleGuess: "K C Davis - Spin", Source: book.Source{Tags: book.Clues{Author: "K. C. Davis"}}}
	if _, why := Score(d, e); len(why) != 0 {
		t.Fatal(why)
	}
	d.Source.Tags.Author = "K D Davis"
	if _, why := Score(d, e); !slices.Contains(why, "the author differs: K D Davis in the file, KC Davis in the edition") {
		t.Fatal(why)
	}
}
func TestScore(t *testing.T) {
	d := &book.Document{TitleGuess: "Á Book: extra [B002V0Q3UI] (Unabridged)", Audio: &book.Audio{Duration: 600 * 60}, Source: book.Source{Tags: book.Clues{Author: "A", Narrator: "B"}}}
	e := book.Edition{Title: "A-book", Minutes: 606, Credits: []book.Credit{{Role: "author", Name: "A"}, {Role: "narrator", Name: "B"}}}
	points, reasons := Score(d, e)
	if points <= 0 || len(reasons) > 0 {
		t.Fatal(points, reasons)
	}
	e.Minutes = 607
	e.Title = "different"
	if points, _ = Score(d, e); points >= 0 {
		t.Fatal(points)
	}
}
func TestPrepareAllProposals(t *testing.T) {
	dir := t.TempDir()
	d := &book.Document{TitleGuess: "Spin", Audio: &book.Audio{Duration: 3600}, Editions: []book.Edition{
		{Title: "Spin", ASIN: "B002V0Q3UI", Store: "us", Minutes: 60, Language: "en", Cover: cover(t, dir, "us.png", 1000, "none")},
		{Title: "Spin", ASIN: "B002V0Q3UI", Store: "uk", Minutes: 60, Language: "en", Cover: cover(t, dir, "uk.png", 800, "none")},
	}, Corrections: map[string]book.Correction{"author": {Value: "Corrected author"}}}
	s := Stage{}
	key := s.Inputs(d)
	if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(d.Proposals) != 2 || d.Proposals[1].Cover.File != "uk.png" || d.Proposals[1].FileUnder != "Corrected author" || !slices.Contains(d.Proposals[1].Doubts, "the cover is under 1000 px") || key != s.Inputs(d) {
		t.Fatal(d.Proposals)
	}
}

func TestMissingEditionCoverNeedsConfirmation(t *testing.T) {
	dir := t.TempDir()
	ed := editions(t, "product-spin-us", "us")
	good := cover(t, dir, "good.png", 1000, "none")
	d := &book.Document{TitleGuess: "Spin", Audio: &book.Audio{Duration: 1048 * 60}, Editions: ed, Source: book.Source{Covers: []book.Cover{*good}}}
	r, err := (Stage{AutoApprove: true}).Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || d.Details.Cover.File != good.File {
		t.Fatal(r, err, d.Details)
	}
}

func TestEditionCoverWithBannerNeedsReview(t *testing.T) {
	dir := t.TempDir()
	ed := editions(t, "product-spin-us", "us")
	ed[0].Cover = cover(t, dir, "banner.png", 1200, "band")
	good := cover(t, dir, "good.png", 1000, "none")
	d := &book.Document{TitleGuess: "Spin", Audio: &book.Audio{Duration: 1048 * 60}, Editions: ed, Source: book.Source{Covers: []book.Cover{*good}}}
	r, err := (Stage{AutoApprove: true}).Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || d.Details.Cover.File != ed[0].Cover.File {
		t.Fatal(r, err, d.Details)
	}
	d.Source.Covers = nil
	r, err = (Stage{AutoApprove: true}).Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "banner") {
		t.Fatal(r, err)
	}
}
func TestCorrectionChangesProposal(t *testing.T) {
	dir := t.TempDir()
	ed := editions(t, "product-spin-us", "us")
	ed[0].Cover = cover(t, dir, "spin.png", 1200, "none")
	d := &book.Document{TitleGuess: "Spin", Audio: &book.Audio{Duration: 1048 * 60}, Editions: ed, Corrections: map[string]book.Correction{"title": {Value: "New title", By: "me"}, "author": {Value: "New author", By: "me"}}}
	s := Stage{}
	for range 2 {
		if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil {
			t.Fatal(err)
		}
		if d.Details.Title != "New title" || d.Details.FileUnder != "New author" || d.Editions[0].Credits[0].Name != "Robert Charles Wilson" {
			t.Fatal(d.Details)
		}
	}
	d.Corrections["edition"] = book.Correction{Value: "none", By: "me"}
	if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil || d.Details.Audible != nil {
		t.Fatal(err, d.Details)
	}
}
func TestAskedEdition(t *testing.T) {
	d := &book.Document{TitleGuess: "Other", Audio: &book.Audio{Duration: 100}, Editions: editions(t, "product-spin-us", "us"), Corrections: map[string]book.Correction{"edition": {Value: "B002V0Q3UI:us"}}}
	r, err := (Stage{}).Run(t.Context(), t.TempDir(), d, false, nil)
	if err != nil || d.Details.Audible == nil || r.Outcome != book.NeedsYou || len(d.Details.Doubts) < 2 {
		t.Fatal(r, err, d.Details)
	}
}
func TestNameLists(t *testing.T) {
	for _, sep := range []string{",", "/", "&", " and ", " y ", ";"} {
		d := &book.Document{TitleGuess: "Spin", Source: book.Source{Tags: book.Clues{Author: "A" + sep + "B", Narrator: "C" + sep + "D"}}}
		e := book.Edition{Title: "Spin", Credits: []book.Credit{{Name: "B", Role: "author"}, {Name: "C", Role: "narrator"}}}
		if _, why := Score(d, e); len(why) > 0 {
			t.Fatal(sep, why)
		}
	}
}
func TestEitherTitle(t *testing.T) {
	d := &book.Document{TitleGuess: "TheFirst90Days", Source: book.Source{Tags: book.Clues{Title: "The First 90 Days: A guide"}}}
	for _, name := range []string{"The First 90 Days", "TheFirst90Days"} {
		if _, why := Score(d, book.Edition{Title: name}); len(why) > 0 {
			t.Fatal(why)
		}
	}
}

func TestSubtitle(t *testing.T) {
	e := book.Edition{Title: "Sapiens", Subtitle: "A Brief History of Humankind"}
	for _, name := range []string{"Sapiens - A Brief History of Humankind", "Sapiens A Brief History of Humankind", "Sapiens: A Brief History of Humankind"} {
		if _, why := Score(&book.Document{TitleGuess: name}, e); len(why) != 0 {
			t.Fatal(name, why)
		}
	}
	d := &book.Document{TitleGuess: "Sapiens", Editions: []book.Edition{{Title: "Sapiens", Store: "us", Publisher: "HarperAudio", ReleaseDate: "2017-01-01"}, {Title: "Sapiens", Store: "uk", Publisher: "Vintage", ReleaseDate: "2015-02-01"}}}
	if _, why := best(d); len(why) != 1 || why[0] != "these fit equally well: us (HarperAudio, 2017), uk (Vintage, 2015)" {
		t.Fatal(why)
	}
}

func TestQueryScore(t *testing.T) {
	d := &book.Document{TitleGuess: "Wrong", Source: book.Source{Tags: book.Clues{Author: "Wrong", Title: "Wrong"}}, Audio: &book.Audio{Duration: 600}, Corrections: map[string]book.Correction{"query": {Value: "Juramentada | SANDERSON, Brandon"}}}
	e := book.Edition{Title: "Juramentada", Credits: []book.Credit{{Role: "author", Name: "Brandon Sanderson"}}, Minutes: 300}
	points, why := Score(d, e)
	if points < 0 || len(why) != 1 || !strings.Contains(why[0], "length") {
		t.Fatal(points, why)
	}
}

func TestLaterCorrectionsKeepMatch(t *testing.T) {
	stage := Stage{}
	d := &book.Document{}
	initial := stage.Inputs(d)
	for _, field := range []string{"chapters", "duplicate"} {
		if _, err := correct.Set(d, field, "replace", "me"); err != nil {
			t.Fatal(err)
		}
		if stage.Inputs(d) != initial {
			t.Fatalf("%s correction invalidated Match", field)
		}
	}
	d.Corrections["title"] = book.Correction{Value: "New title"}
	if stage.Inputs(d) == initial {
		t.Fatal("title correction did not invalidate Match")
	}
}

func TestPositionedSeriesFirst(t *testing.T) {
	d := &book.Document{TitleGuess: "Juramentada", Audio: &book.Audio{Duration: 3458 * 60}, Editions: editions(t, "search-juramentada-es", "es")}
	d.Editions[0].Series = []book.Series{{Name: "The Cosmere (Spanish Edition)"}, {Name: "El Archivo de las Tormentas (Spanish Edition)", Position: "3"}, {Name: "Another", Position: "1"}}
	_, err := (Stage{}).Run(t.Context(), t.TempDir(), d, false, nil)
	want := []book.Series{{Name: "El Archivo de las Tormentas", Position: "3"}, {Name: "The Cosmere"}, {Name: "Another", Position: "1"}}
	if err != nil || !slices.Equal(d.Details.Series, want) || d.Editions[0].Series[0].Name != "The Cosmere (Spanish Edition)" {
		t.Fatal(err, d.Details.Series)
	}
}

func TestSameEditionAcrossStores(t *testing.T) {
	e := book.Edition{Title: "Spin", Publisher: "Press", ReleaseDate: "2020-01-02", Language: "en", Store: "uk", Minutes: 60, Credits: []book.Credit{{Role: "narrator", Name: "Sam Bell"}}}
	other := e
	other.Store, other.ReleaseDate = "us", "2020-07-14"
	d := &book.Document{TitleGuess: "Spin", Audio: &book.Audio{Duration: 3600}, Editions: []book.Edition{e, other}}
	winner, reasons := best(d)
	if winner != &d.Editions[0] || len(reasons) != 0 {
		t.Fatal(winner, reasons)
	}
	for _, change := range []func(*book.Edition){
		func(e *book.Edition) { e.Publisher = "Other" },
		func(e *book.Edition) { e.ReleaseDate = "2021-01-01" },
		func(e *book.Edition) { e.Language = "es" },
		func(e *book.Edition) { e.Credits = []book.Credit{{Role: "narrator", Name: "Another"}} },
	} {
		d.Editions[1] = other
		change(&d.Editions[1])
		if _, reasons := best(d); len(reasons) == 0 {
			t.Fatal(d.Editions)
		}
	}
}

func TestPostNominals(t *testing.T) {
	for _, suffix := range []string{"LCSW", "PhD", "MD", "PsyD", "M.D."} {
		d := &book.Document{TitleGuess: "01 Spin", Source: book.Source{Tags: book.Clues{Author: "Robert Charles Wilson (Spin)", Narrator: "Carol MacHendrie " + suffix}}}
		e := book.Edition{Title: "Spin", Credits: []book.Credit{{Role: "author", Name: "Robert Charles Wilson"}, {Role: "narrator", Name: "Carol MacHendrie"}}}
		if _, why := Score(d, e); len(why) != 0 {
			t.Fatal(suffix, why)
		}
	}
}

func TestSearchNeedsAllClues(t *testing.T) {
	e := book.Edition{Title: "Spin", FoundBy: "search", Minutes: 60, Credits: []book.Credit{{Role: "author", Name: "Author"}, {Role: "narrator", Name: "Reader"}}}
	for _, tc := range []struct {
		title, author, narrator string
		duration                float64
	}{
		{"", "Author", "Reader", 3600}, {"Other", "Author", "Reader", 3600},
		{"Spin", "", "Reader", 3600}, {"Spin", "Other", "Reader", 3600},
		{"Spin", "Author", "", 3600}, {"Spin", "Author", "Other", 3600},
		{"Spin", "Author", "Reader", 0}, {"Spin", "Author", "Reader", 7200},
	} {
		d := &book.Document{TitleGuess: tc.title, Audio: &book.Audio{Duration: tc.duration}, Source: book.Source{Tags: book.Clues{Author: tc.author, Narrator: tc.narrator}}}
		_, why := Score(d, e)
		if !slices.Contains(proposal(d, &e, why).Doubts, "found only by search, without an ID") {
			t.Fatal(tc)
		}
	}
}

func TestSourceTitle(t *testing.T) {
	for _, tc := range []struct{ folder, album, want string }{
		{"Paul Ryan; The Art of Comedy", "The Art of Comedy", "The Art of Comedy"},
		{"Paul Ryan; The Art of Comedy", "The Art", "The Art of Comedy"},
		{"The Art of Comedy", "The Art of Com�dy", "The Art of Comedy"},
		{"Juramentada", "El archivo de las tormentas, 3", "Juramentada"},
		{"The Art of Comedy", "The Art of Comedy, 3", "The Art of Comedy"},
		{"Audio files", "The Art of Comedy", "The Art of Comedy"},
		{"1984", "1984", "1984"},
	} {
		d := &book.Document{TitleGuess: tc.folder, Source: book.Source{Tags: book.Clues{Author: "Paul Ryan", Title: tc.album}}}
		if got := proposal(d, nil, nil).Title; got != tc.want {
			t.Errorf("%s / %s: %s", tc.folder, tc.album, got)
		}
	}
}
