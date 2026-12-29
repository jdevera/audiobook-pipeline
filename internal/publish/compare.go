package publish

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/servers"
)

type Shown = servers.Shown
type Server = servers.Server

func Compare(want *book.LibraryDocument, got Shown, server string) []string {
	var problems []string
	add := func(reason string) { problems = append(problems, server+": "+reason) }
	compare := func(field, shown, expected string) {
		if shown == "" {
			shown = "(missing)"
		}
		if expected == "" {
			expected = "(empty)"
		}
		add(fmt.Sprintf("%s — shows %q · approved %q", field, shown, expected))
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
	withSubtitle := server == "Plex" && details.Subtitle != "" && got.Title == details.Title+": "+details.Subtitle
	if details.Title != got.Title && !withSubtitle {
		compare("Title", got.Title, details.Title)
	}
	if server == "Plex" {
		if len(authors) > 0 && authors[0] != got.Author {
			compare("Author", got.Author, authors[0])
		}
	} else if !slices.Equal(authors, got.Authors) {
		compare("Authors", strings.Join(got.Authors, ", "), strings.Join(authors, ", "))
	}
	sameNarrator := func(a, b string) bool {
		if server == "Audiobookshelf" {
			return book.WithoutDoctorTitle(a) == book.WithoutDoctorTitle(b)
		}
		return a == b
	}
	if !slices.EqualFunc(narrators, got.Narrators, sameNarrator) {
		compare("Narrators", strings.Join(got.Narrators, ", "), strings.Join(narrators, ", "))
	}
	year := details.OriginalYear
	if year == 0 && len(details.ReleaseDate) >= 4 {
		year, _ = strconv.Atoi(details.ReleaseDate[:4])
	}
	if year != got.Year {
		compare("Year", strconv.Itoa(got.Year), strconv.Itoa(year))
	}
	if details.Publisher != got.Publisher {
		compare("Publisher", got.Publisher, details.Publisher)
	}
	if !slices.Equal(details.Genres, got.Genres) {
		compare("Genres", strings.Join(got.Genres, ", "), strings.Join(details.Genres, ", "))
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
			compare("Chapter count", strconv.Itoa(len(got.Chapters)), strconv.Itoa(len(marks)))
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
	return problems
}
