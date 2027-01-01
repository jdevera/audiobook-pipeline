package correct

import (
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func TestChooseSavedEdition(t *testing.T) {
	d := &book.Document{Editions: []book.Edition{{Store: "uk", ASIN: "B002V0Q3UI"}}}
	if owner, err := Set(d, "edition", "B002V0Q3UI:uk", "me"); err != nil || owner != book.Match {
		t.Fatal(owner, err)
	}
}
func TestEditionLinks(t *testing.T) {
	for _, input := range []string{"https://www.audible.co.uk/pd/Some-Title/B002V0Q3UI?ref=abc", "https://audible.co.uk/pd/B002V0Q3UI", "B002V0Q3UI:uk"} {
		d := &book.Document{}
		if _, err := Set(d, "edition", input, "me"); err != nil || d.Corrections["edition"].Value != "B002V0Q3UI:uk" {
			t.Fatal(input, err, d.Corrections)
		}
	}
	for _, input := range []string{"https://audible.co.uk.example.org/pd/B002V0Q3UI", "https://audible.com/author/B002V0Q3UI"} {
		if _, err := Set(&book.Document{}, "edition", input, "me"); err == nil {
			t.Fatal(input)
		}
	}
}
func TestFields(t *testing.T) {
	for field, value := range map[string]string{"title": "Spin", "subtitle": "A", "sort_title": "B", "series": "Name #1; Other #3", "author": "A; B", "narrator": "C; D", "credits": "Alice (translator); Bob (editor)", "language": "en", "publisher": "P", "release_date": "2008-03-05", "original_year": "2005", "description": "text", "genres": "a; b", "tags": "c; d", "abridged": "true", "file_under": "B", "cover": "gathered/covers/3", "edition": "B002V0Q3UI:uk", "query": "Spin | Wilson"} {
		d := &book.Document{Details: &book.Details{}}
		owner, err := Set(d, field, value, "me")
		if err != nil || d.Corrections[field].By != "me" {
			t.Fatal(field, err)
		}
		if field == "edition" || field == "query" {
			if owner != book.Gather {
				t.Fatal(owner)
			}
		} else if owner != book.Match {
			t.Fatal(owner)
		}
		if err = Apply(d, owner); err != nil {
			t.Fatal(field, err)
		}
		if _, err = Set(d, field, "", "me"); err != nil {
			t.Fatal(field, err)
		}
		if err = Apply(d, owner); err != nil {
			t.Fatal(field, err)
		}
		if _, err = Set(d, field, Reset, "me"); err != nil || len(d.Corrections) != 0 {
			t.Fatal(field, err)
		}
	}
}
func TestCorrectionSurvivesRerun(t *testing.T) {
	d := &book.Document{Details: &book.Details{Title: "Spinn"}}
	for field, value := range map[string]string{"title": "Spin", "series": "Name #1; Other #3", "author": "A; B", "narrator": "C", "description": "", "original_year": "2005"} {
		if _, err := Set(d, field, value, "me"); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		d.Details = &book.Details{Title: "Spinn", Description: "original", Credits: []book.Credit{{Name: "T", Role: "translator"}}}
		if err := Apply(d, book.Match); err != nil {
			t.Fatal(err)
		}
		v := d.Details
		if v.Title != "Spin" || v.Description != "" || len(v.Series) != 2 || v.Series[1].Position != "3" || len(v.Credits) != 4 || v.FileUnder != "A" || v.OriginalYear != 2005 {
			t.Fatal(v)
		}
	}
}
func TestInvalidCorrection(t *testing.T) {
	d := &book.Document{}
	for field, value := range map[string]string{"bad": "x", "original_year": "y", "abridged": "maybe", "credits": "A (unknown)", "edition": "bad", "release_date": "x", "cover": "../secret"} {
		if _, err := Set(d, field, value, "me"); err == nil {
			t.Fatal(field)
		}
	}
	if len(d.Corrections) != 0 {
		t.Fatal(d.Corrections)
	}
}

func TestSeriesCorrectionOrder(t *testing.T) {
	d := &book.Document{Details: &book.Details{}}
	for _, name := range []string{"Mine", "Mine (English Edition)"} {
		if _, err := Set(d, "series", name+"; Other #3", "me"); err != nil {
			t.Fatal(err)
		}
		if err := Apply(d, book.Match); err != nil {
			t.Fatal(err)
		}
		if got := d.Details.Series; len(got) != 2 || got[0].Name != name || got[1] != (book.Series{Name: "Other", Position: "3"}) {
			t.Fatal(got)
		}
	}
}

func TestSortTitleAfterCorrections(t *testing.T) {
	for _, tc := range []struct{ lang, title, subtitle, series, want string }{
		{"en", "The Walk", "A guide", "", "Walk: A guide"},
		{"es-MX", "La sombra", "", "", "sombra"},
		{"fr", "L’Étranger", "", "", "Étranger"},
		{"it", "L'amica", "", "", "amica"},
		{"de", "Der Weg", "", "", "Weg"},
		{"", "The Walk", "", "", "The Walk"},
		{"es", "A casa", "", "", "A casa"},
		{"en", "The Walk", "A guide", "The Roads #10", "Roads 010 - Walk"},
		{"en", "An Island", "", "The Roads", "Roads - Island"},
		{"en", "Theatre", "", "", "Theatre"},
	} {
		d := &book.Document{Details: &book.Details{Title: "Old", Language: tc.lang, Subtitle: tc.subtitle}}
		for k, v := range map[string]string{"title": tc.title, "series": tc.series} {
			if _, err := Set(d, k, v, "me"); err != nil {
				t.Fatal(err)
			}
		}
		if err := Apply(d, book.Match); err != nil || d.Details.SortTitle != tc.want {
			t.Fatal(tc, d.Details.SortTitle, err)
		}
		if _, err := Set(d, "sort_title", "My order", "me"); err != nil {
			t.Fatal(err)
		}
		if err := Apply(d, book.Match); err != nil || d.Details.SortTitle != "My order" {
			t.Fatal(d.Details, err)
		}
	}
}
