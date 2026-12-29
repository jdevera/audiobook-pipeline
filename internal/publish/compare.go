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
		add(fmt.Sprintf("title is %q, expected %q", got.Title, details.Title))
	}
	if server == "Plex" {
		if len(authors) > 0 && authors[0] != got.Author {
			add("the author differs")
		}
	} else if !slices.Equal(authors, got.Authors) {
		add("the authors differ")
	}
	sameNarrator := func(a, b string) bool {
		if server == "Audiobookshelf" {
			return book.WithoutDoctorTitle(a) == book.WithoutDoctorTitle(b)
		}
		return a == b
	}
	if !slices.EqualFunc(narrators, got.Narrators, sameNarrator) {
		add(fmt.Sprintf("narrators are %q, expected %q", got.Narrators, narrators))
	}
	year := details.OriginalYear
	if year == 0 && len(details.ReleaseDate) >= 4 {
		year, _ = strconv.Atoi(details.ReleaseDate[:4])
	}
	if year != got.Year {
		add(fmt.Sprintf("year is %d, expected %d", got.Year, year))
	}
	if details.Publisher != got.Publisher {
		add("the publisher differs")
	}
	if !slices.Equal(details.Genres, got.Genres) {
		add("the genres differ")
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
		add("the description differs")
	}
	if math.Abs(want.Audio.Duration-got.Duration) > 2 {
		add(fmt.Sprintf("duration is %.1f s, expected %.1f s", got.Duration, want.Audio.Duration))
	}
	if !got.HasCover {
		add("no cover")
	}
	if server == "Audiobookshelf" {
		marks := want.FinalChapters.List
		if len(marks) != len(got.Chapters) {
			add(fmt.Sprintf("%d chapters, expected %d", len(got.Chapters), len(marks)))
		}
		for i := range min(len(marks), len(got.Chapters)) {
			if marks[i].Title != got.Chapters[i].Title {
				add(fmt.Sprintf("chapter %d has a different title", i+1))
			}
			if math.Abs(marks[i].Start-got.Chapters[i].Start) > .1+1e-9 {
				add(fmt.Sprintf("chapter %d starts at %.3f s, expected %.3f s", i+1, got.Chapters[i].Start, marks[i].Start))
			}
		}
	}
	return problems
}
