package intake

import (
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
)

func TestFindClues(t *testing.T) {
	for _, v := range []struct {
		tags []map[string]string
		path string
		want book.Clues
	}{
		{[]map[string]string{{"artist": "KC Davis LPC", "composer": "Dr. Raquel Martin"}}, "x", book.Clues{Author: "Kc Davis", Narrator: "Raquel Martin", AuthorCredit: "KC Davis LPC", NarratorCredit: "Dr. Raquel Martin"}},
		{nil, "Service Model [B0CMXTZZN2]", book.Clues{ASIN: "B0CMXTZZN2"}},
		{nil, "Alice - Book [B0CMXTZZN2].m4b", book.Clues{Author: "Alice", ASIN: "B0CMXTZZN2"}},
		{[]map[string]string{{"album_artist": "A", "artist": "B", "narrator": "N", "composer": "C", "date": "2020-01-02", "language": "en", "asin": "B002V0Q3UI", "wwwaudiofile": "https://www.audible.co.uk/pd/test"}, {"artist": "A", "composer": "N"}}, "Other - Book [B0CMXTZZN2]", book.Clues{Author: "A", Narrator: "N", Year: "2020", Language: "en", ASIN: "B002V0Q3UI", Store: "uk"}},
		{[]map[string]string{{"artist": "A", "composer": "N", "asin": "B002V0Q3UI"}, {"artist": "B", "narrator": "M", "cdek": "B0CMXTZZN2"}}, "Guess - Book [B0CMXTZZN2]", book.Clues{}},
		{[]map[string]string{{"audible_asin": "123456789X", "comment": "see https://www.audible.es/pd/X"}}, "x", book.Clues{ASIN: "123456789X", Store: "es"}},
		{[]map[string]string{{"catalognumber": "B123456789"}}, "x", book.Clues{ASIN: "B123456789"}},
		{[]map[string]string{{"asin": "Bbad", "cdek": "B0CMXTZZN2"}}, "x", book.Clues{ASIN: "B0CMXTZZN2"}},
		{[]map[string]string{{"asin": "B1234567890", "comment": "https://notaudible.com/"}}, "x", book.Clues{}},
	} {
		if got := (Stage{}).FindClues(v.tags, v.path); got != v.want {
			t.Fatal(v, got)
		}
	}
}
func TestIntakeTags(t *testing.T) {
	dir, d := setup(t, "copy")
	mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{Tags: map[string]string{"EDIT_NOTE": "Edited", "ARTIST": "Author", "COMPOSER": "Reader", "ASIN": "B002V0Q3UI"}})
	run(t, dir, d, false)
	if d.Source.EditNote != "Edited" || d.Source.Tags.Author != "Author" || d.Source.Tags.Narrator != "Reader" || d.Source.Tags.ASIN != "B002V0Q3UI" {
		t.Fatal(d.Source.Tags)
	}
}
func TestAlbumTitle(t *testing.T) {
	tags := []map[string]string{{"album": "The First 90 Days"}, {"album": "The First 90 Days"}, {}}
	if c := (Stage{}).FindClues(tags, "TheFirst90Days.m4b"); c.Title != "The First 90 Days" {
		t.Fatal(c)
	}
	tags[1]["album"] = "Other"
	if c := (Stage{}).FindClues(tags, "x"); c.Title != "" {
		t.Fatal(c)
	}
}

func TestLanguageCodes(t *testing.T) {
	for code, want := range map[string]string{"eng": "en", "spa": "es", "deu": "de", "fra": "fr", "und": "", "en": "en", "jpn": "ja", "ENG": "en"} {
		got := (Stage{}).FindClues([]map[string]string{{"language": code}}, "x").Language
		if got != want {
			t.Errorf("%s: %q", code, got)
		}
	}
	if got := (Stage{}).FindClues([]map[string]string{{"language": "eng"}, {"language": "en"}}, "x").Language; got != "en" {
		t.Fatal(got)
	}
}

func TestAuthorNames(t *testing.T) {
	for in, want := range map[string]string{"SANDERSON, Brandon": "Brandon Sanderson", "SMITH, JOHN; DOE, JANE": "John Smith; Jane Doe", "Smith, John; Doe, Jane": "John Smith; Jane Doe", "Frances Frei, Anne Morriss": "Frances Frei, Anne Morriss", "BRANDON SANDERSON": "Brandon Sanderson"} {
		got := (Stage{}).FindClues([]map[string]string{{"artist": in}}, "x").Author
		if got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}
func TestFileTitle(t *testing.T) {
	for tag, want := range map[string]string{"Cap�tulo": "Capítulo Un nombre completo", "Capítulo Un nombre": "Capítulo Un nombre completo", "The Other": "The Other"} {
		if got := fileTitle("dir/Capítulo Un nombre completo.mp3", tag); got != want {
			t.Error(got)
		}
	}
}

func TestTrackTitleAndCredits(t *testing.T) {
	c := (Stage{}).FindClues([]map[string]string{{"album": "01 Spin", "artist": "Robert Charles Wilson (Spin)", "composer": "Jeff Strong, Carol MacHendrie, Lcsw"}}, "01 Spin.mp3")
	if c.Title != "Spin" || c.Author != "Robert Charles Wilson" || c.Narrator != "Jeff Strong; Carol MacHendrie" {
		t.Fatal(c)
	}
	for _, title := range []string{"1984", "11/22/63", "The First 90 Days", "01"} {
		if got := (Stage{}).FindClues([]map[string]string{{"album": title}}, "x").Title; got != title {
			t.Fatal(got)
		}
	}
}

func TestCredentialedAuthors(t *testing.T) {
	for raw, want := range map[string]string{
		"A, PhD, LCSW":                    "A",
		"Ann Lee, PhD, Bob Ray":           "Ann Lee; Bob Ray",
		"Smith, John, PhD":                "John Smith",
		"Martin Luther King, Jr., PhD":    "Martin Luther King, Jr.",
		"Ann Lee, PhD, Bob Ray, MD":       "Ann Lee; Bob Ray",
		"Smith, John, PhD; Doe, Jane, MD": "John Smith; Jane Doe",
	} {
		if got := book.DefaultCredentials().AuthorNames(raw); got != want {
			t.Errorf("%s: %s", raw, got)
		}
	}
}
