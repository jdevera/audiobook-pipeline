package publish

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/servers"
)

type Shown = servers.Shown
type Server = servers.Server

func Compare(want *book.LibraryDocument, got Shown, server string) []string {
	_, messages := compareValues(want, got, server)
	return messages
}

func compareValues(want *book.LibraryDocument, got Shown, server string) ([]book.Difference, []string) {
	var differences []book.Difference
	var problems []string
	source := strings.ToLower(server)
	if server == "Audiobookshelf" {
		source = "abs"
	}
	compare := func(field string, actual, expected any) {
		differences = append(differences, book.Difference{Source: source, Field: strings.ToLower(strings.ReplaceAll(field, " ", "_")), Expected: expected, Actual: actual})
		display := func(value any) string {
			switch v := value.(type) {
			case []string:
				return strings.Join(v, ", ")
			default:
				return fmt.Sprint(v)
			}
		}
		shown, approved := display(actual), display(expected)
		if shown == "" {
			shown = "(missing)"
		}
		if approved == "" {
			approved = "(empty)"
		}
		problems = append(problems, server+": "+fmt.Sprintf("%s: shows %q and approved %q", field, shown, approved))
	}
	details := want.Details
	var authors, narrators []string
	for _, credit := range details.Credits {
		switch credit.Role {
		case "author":
			authors = append(authors, credit.Name)
		case "narrator":
			narrators = append(narrators, credit.Name)
		}
	}
	sameTitle := got.Title == details.Title
	if server == "Plex" && !sameTitle && details.Title != "" {
		if rest, ok := strings.CutPrefix(got.Title, details.Title); ok {
			r, _ := utf8.DecodeRuneInString(rest)
			sameTitle = unicode.IsSpace(r) || unicode.IsPunct(r)
		}
	}
	if !sameTitle {
		compare("Title", got.Title, details.Title)
	}
	if server == "Plex" {
		if got.SortTitle != details.SortTitle {
			compare("Sort title", got.SortTitle, details.SortTitle)
		}
		if len(authors) > 0 && authors[0] != got.Author {
			compare("Author", got.Author, authors[0])
		}
	} else if !slices.Equal(authors, got.Authors) {
		compare("Authors", got.Authors, authors)
	}
	sameNarrator := func(a, b string) bool {
		if server == "Audiobookshelf" {
			return book.WithoutDoctorTitle(a) == book.WithoutDoctorTitle(b)
		}
		return a == b
	}
	if !slices.EqualFunc(narrators, got.Narrators, sameNarrator) {
		compare("Narrators", got.Narrators, narrators)
	}
	year := details.OriginalYear
	if year == 0 && len(details.ReleaseDate) >= 4 {
		year, _ = strconv.Atoi(details.ReleaseDate[:4])
	}
	if year != got.Year {
		compare("Year", got.Year, year)
	}
	if details.Publisher != got.Publisher {
		compare("Publisher", got.Publisher, details.Publisher)
	}
	if !slices.Equal(details.Genres, got.Genres) {
		compare("Genres", got.Genres, details.Genres)
	}
	strip := func(text string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, text)
	}
	if strip(details.Description) != strip(got.Description) {
		shown, approved := []rune(strip(got.Description)), []rune(strip(details.Description))
		i := 0
		for i < min(len(shown), len(approved)) && shown[i] == approved[i] {
			i++
		}
		excerpt := func(text []rune) string {
			if i == len(text) {
				return "(end of description)"
			}
			return string(text[i:min(len(text), i+48)])
		}
		compare("Description near the first difference", excerpt(shown), excerpt(approved))
	}
	if math.Abs(want.Audio.Duration-got.Duration) > 2 {
		compare("Duration", fmt.Sprintf("%.1f s", got.Duration), fmt.Sprintf("%.1f s", want.Audio.Duration))
	}
	if !got.HasCover {
		compare("Cover", "", "Cover image")
	}
	if server == "Audiobookshelf" {
		marks := want.FinalChapters.List
		if len(marks) != len(got.Chapters) {
			compare("Chapter count", len(got.Chapters), len(marks))
		}
		for i := range min(len(marks), len(got.Chapters)) {
			if marks[i].Title != got.Chapters[i].Title {
				compare(fmt.Sprintf("Chapter %d title", i+1), got.Chapters[i].Title, marks[i].Title)
			}
			if math.Abs(marks[i].Start-got.Chapters[i].Start) > .1+1e-9 {
				compare(fmt.Sprintf("Chapter %d start", i+1), fmt.Sprintf("%.3f s", got.Chapters[i].Start), fmt.Sprintf("%.3f s", marks[i].Start))
			}
		}
	}
	return differences, problems
}
