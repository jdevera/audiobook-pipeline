package correct

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/book"
)

const Reset = "\x00"

var id = regexp.MustCompile(`^(B[0-9A-Z]{9}|[0-9]{9}[0-9X])$`)
var seriesEdition = regexp.MustCompile(`(?i)\s*\([\p{L}][\p{L} -]* edition\)\s*$`)

func mainSeries(series []book.Series) {
	first := -1
	for i := range series {
		series[i].Name = strings.TrimSpace(seriesEdition.ReplaceAllString(series[i].Name, ""))
		if first < 0 && strings.TrimSpace(series[i].Position) != "" {
			first = i
		}
	}
	if first > 0 {
		main := series[first]
		copy(series[1:first+1], series[:first])
		series[0] = main
	}
}

var fields = []string{"title", "subtitle", "sort_title", "series", "credits", "author", "narrator", "language", "publisher", "release_date", "original_year", "description", "genres", "tags", "abridged", "file_under", "cover"}
var roles = []string{"author", "narrator", "translator", "editor", "introduction", "foreword", "afterword", "illustrator", "contributor"}

func Set(d *book.Document, field, value, by string) (book.Stage, error) {
	owner := book.Match
	switch field {
	case "duplicate":
		owner = book.Ready
		if value != Reset && value != "keep" && value != "replace" {
			return 0, fmt.Errorf("duplicate must be keep or replace")
		}
	case "chapters":
		owner = book.ChaptersStage
	case "edition", "query":
		owner = book.Gather
	default:
		if !slices.Contains(fields, field) {
			return 0, fmt.Errorf("unknown field %q", field)
		}
	}
	if value == Reset {
		delete(d.Corrections, field)
		return owner, nil
	}
	if field == "edition" && value != "" && value != "none" {
		if link, ok := audible.EditionLink(value); ok {
			value = link
		} else if id.MatchString(strings.ToUpper(value)) {
			store := d.Source.Tags.Store
			if d.Details != nil && d.Details.Audible != nil {
				store = d.Details.Audible.Store
			}
			if store == "" {
				return 0, fmt.Errorf("include the store after the ID, for example %s:uk", value)
			}
			value = strings.ToUpper(value) + ":" + store
		}
		asin, store, ok := strings.Cut(value, ":")
		if !ok || !id.MatchString(asin) || !audible.ValidStore(store) {
			return 0, fmt.Errorf("invalid edition %q", value)
		}
	}
	if field == "edition" && (d.HasEdition(value) || value == "none") {
		owner = book.Match
	} else if owner == book.Match {
		if err := apply(&book.Details{}, field, value); err != nil {
			return 0, err
		}
	}
	if d.Corrections == nil {
		d.Corrections = map[string]book.Correction{}
	}
	d.Corrections[field] = book.Correction{Value: value, By: by}
	return owner, nil
}
func Apply(d *book.Document, s book.Stage) error {
	if s != book.Match || d.Details == nil {
		return nil
	}
	for _, field := range fields {
		if c, ok := d.Corrections[field]; ok {
			if err := apply(d.Details, field, c.Value); err != nil {
				return err
			}
		}
	}
	if _, corrected := d.Corrections["series"]; !corrected {
		mainSeries(d.Details.Series)
	}
	if strings.TrimSpace(d.Details.SortTitle) == "" {
		d.Details.SortTitle = d.Details.DefaultSortTitle()
	}
	return nil
}
func list(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ";") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}
func apply(v *book.Details, field, value string) error {
	switch field {
	case "title":
		v.Title = value
	case "subtitle":
		v.Subtitle = value
	case "sort_title":
		v.SortTitle = value
	case "language":
		v.Language = value
	case "publisher":
		v.Publisher = value
	case "description":
		v.Description = value
	case "file_under":
		v.FileUnder = value
	case "release_date":
		if value != "" {
			if _, err := time.Parse(time.DateOnly, value); err != nil {
				return err
			}
		}
		v.ReleaseDate = value
	case "original_year":
		v.OriginalYear = 0
		if value != "" {
			year, err := strconv.Atoi(value)
			if err != nil || year < 0 || year > 9999 {
				return fmt.Errorf("invalid original year %q", value)
			}
			v.OriginalYear = year
		}
	case "abridged":
		v.Abridged = false
		if value != "" {
			b, err := strconv.ParseBool(value)
			if err != nil {
				return err
			}
			v.Abridged = b
		}
	case "genres":
		v.Genres = list(value)
	case "tags":
		v.Tags = list(value)
	case "series":
		v.Series = nil
		for _, part := range list(value) {
			name, pos, _ := strings.Cut(part, " #")
			v.Series = append(v.Series, book.Series{Name: name, Position: pos})
		}
	case "credits", "author", "narrator":
		if field == "credits" {
			v.Credits = nil
		} else {
			v.Credits = slices.DeleteFunc(v.Credits, func(c book.Credit) bool { return c.Role == field })
		}
		for _, part := range list(value) {
			name, role := part, field
			if field == "credits" {
				var ok bool
				name, role, ok = strings.Cut(strings.TrimSuffix(part, ")"), " (")
				if !ok || !strings.HasSuffix(part, ")") || !slices.Contains(roles, role) || name == "" {
					return fmt.Errorf("invalid credit %q", part)
				}
			}
			v.Credits = append(v.Credits, book.Credit{Name: name, Role: role})
		}
		if field != "narrator" {
			v.FileUnder = ""
			for _, c := range v.Credits {
				if c.Role == "author" {
					v.FileUnder = c.Name
					break
				}
			}
		}
	case "cover":
		v.Cover = nil
		if value != "" {
			if !filepath.IsLocal(value) {
				return fmt.Errorf("invalid cover path %q", value)
			}
			v.Cover = &book.Cover{File: value}
		}
	}
	return nil
}
