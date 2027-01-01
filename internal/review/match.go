package review

import (
	"fmt"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/match"
)

var fields = []string{"title", "subtitle", "sort_title", "author", "narrator", "series", "language", "publisher", "release_date", "original_year", "description", "genres", "tags", "abridged", "file_under", "credits", "cover"}

type Artwork struct {
	Value string     `json:"value"`
	Label string     `json:"label"`
	Cover book.Cover `json:"cover"`
}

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
	q.Choices = []Choice{{"y", "yes", "Accept this book and continue"}, {"c", "set", "Edit a field and review again"}, {"e", "edition", "Enter an Audible link or ID"}, {"n", "none", "Use book details without Audible"}}
	q.Fields = fields
	hasCover := v.Cover != nil
	for _, e := range d.Editions {
		hasCover = hasCover || e.Cover != nil
	}
	if hasCover {
		q.Choices = append(q.Choices, Choice{"o", "cover", "Open cover"})
	}
	if all {
		q.Choices = append(q.Choices, Choice{"a", "differences", "Show differences"})
	} else {
		q.Choices = append(q.Choices, Choice{"a", "all", "Show all fields and editions"})
	}
	q.editions(d)
	q.Notes = nil
	q.Recommendation = "Automatic approval would accept the proposed match."
	if len(v.Doubts) > 0 || v.Cover == nil || d.Corrections["cover"].Value != "" {
		q.Recommendation = "Automatic approval would stop here for review."
	}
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
	if len(edition) > 0 && len(q.Editions) == 0 {
		q.Notes = append(q.Notes, strings.Join(edition, ", "))
	}
	if v.Cover != nil && len(q.Editions) == 0 {
		q.Notes = append(q.Notes, fmt.Sprintf("Cover  %d × %d", v.Cover.Width, v.Cover.Height))
	}
	for _, series := range v.Series {
		q.Notes = append(q.Notes, strings.TrimSpace(series.Name+" "+series.Position))
	}
	compare := func(label, file, proposed string, same bool) {
		if len(q.Editions) > 0 && d.Corrections[strings.ToLower(label)].Value == "" {
			return
		}
		if file != "" && !same {
			q.Notes = append(q.Notes, fmt.Sprintf("%s  Files: %s  |  Proposal: %s", label, file, proposed))
		} else if len(q.Editions) == 0 && proposed != "" && label != "Title" && label != "Year" && label != "Language" {
			q.Notes = append(q.Notes, label+"  "+proposed)
		}
	}
	author, narrator := names(v.Credits, "author"), names(v.Credits, "narrator")
	compare("Title", tags.Title, v.Title, strings.EqualFold(tags.Title, v.Title))
	compare("Author", tags.Author, author, match.SameAuthor(d.Credentials, tags.Author, author))
	compare("Narrators", tags.Narrator, narrator, match.SameNarrators(d.Credentials, tags.Narrator, v.Credits))
	compare("Year", tags.Year, year, tags.Year == year)
	compare("Language", tags.Language, v.Language, book.LanguageCode(tags.Language) == book.LanguageCode(v.Language))
	if d.Audio != nil && len(q.Editions) == 0 {
		length := fmt.Sprintf("%.1f min", d.Audio.Duration/60)
		if e := match.SelectedEdition(d); e != nil && e.Minutes > 0 {
			compare("Length", length, fmt.Sprintf("%d min", e.Minutes), false)
		} else {
			q.Notes = append(q.Notes, "Length  "+length)
		}
	}
	for _, reason := range v.Doubts {
		if len(q.Editions) > 0 && strings.HasPrefix(reason, "these fit equally well:") {
			continue
		}
		if len(q.Editions) > 0 && reason == "found only by search, without an ID" {
			q.Notes = append(q.Notes, "The files have no Audible ID. Check the recording before accepting it.")
			continue
		}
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
				q.Editions = nil
				q.Fields = []string{missing.field}
				break
			}
		}
	}
	for i, c := range d.Source.Covers {
		q.Artwork = append(q.Artwork, Artwork{fmt.Sprintf("file:%d", i+1), c.From, c})
	}
	for i, e := range d.Editions {
		if e.Cover != nil {
			q.Artwork = append(q.Artwork, Artwork{fmt.Sprintf("edition:%d", i+1), "Audible " + strings.ToUpper(e.Store) + " " + e.ASIN, *e.Cover})
		}
	}
	if len(q.Artwork) > 0 {
		q.Choices = append(q.Choices, Choice{"b", "artwork", "Choose artwork and review again"})
	}
	if !hasCover && v.Title != "" && author != "" && len(d.Source.Covers) == 0 {
		q.Choices = append(q.Choices, Choice{"g", "generate", "Preview a generated cover"})
		for _, p := range palettes {
			q.Colors = append(q.Colors, p.name)
		}
	}
}
