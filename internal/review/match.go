package review

import (
	"fmt"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/match"
)

var fields = []string{"title", "subtitle", "sort_title", "author", "narrator", "series", "language", "publisher", "release_date", "original_year", "description", "genres", "tags", "abridged", "file_under", "credits", "cover"}

func names(credits []book.Credit, role string) string {
	var list []string
	for _, c := range credits {
		if c.Role == role {
			list = append(list, c.Name)
		}
	}
	return strings.Join(list, "; ")
}

func (q *Question) match(d *book.Document, all bool) {
	v, tags := d.Details, d.Source.Tags
	q.Question = "Is this the right book?"
	q.Choices = []Choice{{"y", "yes", "Accept this book and continue"}, {"c", "set", "Edit a field and review again"}, {"e", "edition", "Choose another edition"}, {"n", "none", "Use book details without Audible"}}
	q.Fields = fields
	if v.Cover != nil {
		q.Choices = append(q.Choices, Choice{"o", "cover", "Open cover"})
	}
	if all {
		q.Choices = append(q.Choices, Choice{"a", "differences", "Show differences"})
	} else {
		q.Choices = append(q.Choices, Choice{"a", "all", "Show all fields"})
	}
	q.editions(d)
	q.Notes = nil
	year, _, _ := strings.Cut(v.ReleaseDate, "-")
	var edition []string
	for _, value := range []string{v.Publisher, year} {
		if value != "" {
			edition = append(edition, value)
		}
	}
	if v.Audible != nil {
		edition = append(edition, "Audible "+strings.ToUpper(v.Audible.Store))
	}
	if len(edition) > 0 {
		q.Notes = append(q.Notes, strings.Join(edition, " · "))
	}
	if v.Cover != nil {
		q.Notes = append(q.Notes, fmt.Sprintf("Cover  %d × %d", v.Cover.Width, v.Cover.Height))
	}
	for _, series := range v.Series {
		q.Notes = append(q.Notes, strings.TrimSpace(series.Name+" "+series.Position))
	}
	compare := func(label, file, proposed string, same bool) {
		if file != "" && !same {
			q.Notes = append(q.Notes, fmt.Sprintf("%s  Files: %s  |  Proposal: %s", label, file, proposed))
		} else if proposed != "" && label != "Title" && label != "Year" && label != "Language" {
			q.Notes = append(q.Notes, label+"  "+proposed)
		}
	}
	author, narrator := names(v.Credits, "author"), names(v.Credits, "narrator")
	compare("Title", tags.Title, v.Title, strings.EqualFold(tags.Title, v.Title))
	compare("Author", tags.Author, author, match.SameAuthor(tags.Author, author))
	compare("Narrators", tags.Narrator, narrator, match.SameNarrators(tags.Narrator, v.Credits))
	compare("Year", tags.Year, year, tags.Year == year)
	compare("Language", tags.Language, v.Language, strings.EqualFold(tags.Language, v.Language))
	if d.Audio != nil {
		length := fmt.Sprintf("%.1f min", d.Audio.Duration/60)
		if e := match.SelectedEdition(d); e != nil && e.Minutes > 0 {
			compare("Length", length, fmt.Sprintf("%d min", e.Minutes), false)
		} else {
			q.Notes = append(q.Notes, "Length  "+length)
		}
	}
	for _, reason := range v.Doubts {
		q.Notes = append(q.Notes, match.Explain(d, reason))
	}
	if all {
		q.Notes = strings.Split(strings.TrimSpace(ProposalText(d)), "\n")
	}
	if d.Corrections["edition"].Value == "none" {
		for _, missing := range []struct{ field, value string }{{"title", v.Title}, {"author", author}, {"narrator", narrator}, {"language", v.Language}, {"cover", ""}} {
			if missing.value == "" && (missing.field != "cover" || v.Cover == nil) {
				q.Question = "What is the " + missing.field + "?"
				if missing.field == "cover" {
					q.Question = "Which image should be the cover?"
				}
				q.Choices = []Choice{{"c", "set", "Add " + missing.field}}
				q.Fields = []string{missing.field}
				break
			}
		}
	}
}

func (q *Question) editions(d *book.Document) {
	selected := match.SelectedEdition(d)
	if selected != nil {
		q.Selection = match.SelectionReason(d, selected)
	}
	for i := range d.Editions {
		e := &d.Editions[i]
		label := fmt.Sprintf("%d. %s %s", i+1, strings.ToUpper(e.Store), e.ASIN)
		if e == selected {
			q.Selected = i + 1
			label += " · Selected"
		}
		var values []string
		add := func(field, value, previous string) {
			if selected == nil || e == selected || value != previous {
				if value == "" {
					value = "unknown"
				}
				values = append(values, field+" "+value)
			}
		}
		base := selected
		if base == nil {
			base = e
		}
		add("Title", e.Title, base.Title)
		add("Author", names(e.Credits, "author"), names(base.Credits, "author"))
		add("Narrator", names(e.Credits, "narrator"), names(base.Credits, "narrator"))
		add("Publisher", e.Publisher, base.Publisher)
		year, _, _ := strings.Cut(e.ReleaseDate, "-")
		baseYear, _, _ := strings.Cut(base.ReleaseDate, "-")
		add("Year", year, baseYear)
		add("Language", e.Language, base.Language)
		if e.Minutes > 0 && (e == selected || selected == nil || e.Minutes != base.Minutes) {
			values = append(values, fmt.Sprintf("%d min", e.Minutes))
		} else if e.Minutes == 0 && base.Minutes > 0 {
			values = append(values, "Length unknown")
		}
		if e.Abridged != base.Abridged {
			if e.Abridged {
				values = append(values, "Abridged")
			} else {
				values = append(values, "Unabridged")
			}
		}
		if len(values) == 0 {
			values = append(values, "Same details as selected")
		}
		q.Editions = append(q.Editions, label+" · "+strings.Join(values, " · "))
	}
}
