package match

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

var decorations = regexp.MustCompile(`(?i)\[[^]]*\]|\((?:unabridged|abridged|mp3|m4b|m4a|audio(?:book)?|[^)]*(?:book|volume|vol\.?|part|libro|series)\s*\d+[^)]*)\)`)
var names = regexp.MustCompile(`(?i)\s*(?:[,;/&]|\s+(?:and|y)\s+)\s*`)

func normalized(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, norm.NFD.String(value))
}
func SameAuthor(a, b string) bool {
	return normalized(book.AuthorNames(a)) == normalized(book.AuthorNames(b))
}
func title(d *book.Document) string {
	name := d.TitleGuess
	if a, t, ok := strings.Cut(name, " - "); ok && SameAuthor(a, d.Source.Tags.Author) {
		name = t
	}
	return book.TitleClue(decorations.ReplaceAllString(name, ""))
}
func MainTitle(s string) string {
	s, _, _ = strings.Cut(s, ":")
	s, _, _ = strings.Cut(s, " - ")
	return strings.TrimSpace(s)
}
func sameName(s string, e book.Edition) bool {
	s = decorations.ReplaceAllString(s, "")
	title := decorations.ReplaceAllString(e.Title, "")
	return normalized(MainTitle(s)) == normalized(MainTitle(title)) || normalized(s) == normalized(title+e.Subtitle)
}
func common(value, role string, credits []book.Credit) bool {
	if role == "author" {
		value = book.AuthorNames(value)
	}
	for _, name := range names.Split(book.CreditNames(value), -1) {
		for _, c := range credits {
			other := book.CreditNames(c.Name)
			if role == "author" {
				other = book.AuthorNames(other)
			}
			if c.Role == role && normalized(name) == normalized(other) {
				return true
			}
		}
	}
	return false
}
func Score(d *book.Document, e book.Edition) (int, []string) {
	points, reasons, _ := score(d, e)
	return points, reasons
}

func sameLength(minutes float64, edition int) bool {
	return math.Abs(minutes-float64(edition)) <= max(2, minutes*.01)
}

func score(d *book.Document, e book.Edition) (points int, reasons []string, complete bool) {
	sameTitle := sameName(title(d), e) || d.Source.Tags.Title != "" && sameName(d.Source.Tags.Title, e)
	author := d.Source.Tags.Author
	source := "the file"
	if q, a, ok := d.Query(); ok {
		sameTitle = sameName(q, e)
		author = a
		source = "the query"
	}
	if sameTitle {
		points += 4
	} else {
		reasons = append(reasons, "the title differs")
	}
	if d.Audio != nil && d.Audio.Duration > 0 {
		length := d.Audio.Duration / 60
		if sameLength(length, e.Minutes) {
			points += 4
		} else {
			reasons = append(reasons, fmt.Sprintf("the length differs: %.1f minutes in the file, %d in the edition", length, e.Minutes))
			if !sameTitle {
				return -1, reasons, false
			}
		}
	}
	for _, v := range []struct{ value, role string }{{author, "author"}, {d.Source.Tags.Narrator, "narrator"}} {
		if v.value == "" {
			continue
		}
		if common(v.value, v.role, e.Credits) {
			points += 2
		} else {
			reason := "the " + v.role + " differs"
			if v.role == "author" {
				var authors []string
				for _, c := range e.Credits {
					if c.Role == "author" {
						authors = append(authors, c.Name)
					}
				}
				if len(authors) > 0 {
					reason += fmt.Sprintf(": %s in %s, %s in the edition", author, source, strings.Join(authors, "; "))
				}
			}
			reasons = append(reasons, reason)
		}
	}
	complete = sameTitle && e.Title != "" && author != "" && d.Source.Tags.Narrator != "" && d.Audio != nil && d.Audio.Duration > 0 && e.Minutes > 0 && len(reasons) == 0
	abridged := strings.Contains(strings.ToLower(d.TitleGuess), "(abridged)")
	if e.Abridged == abridged {
		points++
	} else {
		reasons = append(reasons, "the abridged version differs")
	}
	return points, reasons, complete
}

var seriesNumber = regexp.MustCompile(`,\s*\d+(?:\.\d+)?$`)

func sourceTitle(d *book.Document) string {
	name := title(d)
	if author, rest, ok := strings.Cut(name, ";"); ok && SameAuthor(author, d.Source.Tags.Author) {
		name = strings.TrimSpace(rest)
	}
	album := book.TitleClue(decorations.ReplaceAllString(d.Source.Tags.Title, ""))
	if normalized(album) == "" || strings.ContainsRune(album, '�') || seriesNumber.MatchString(album) {
		return name
	}
	if len(normalized(album)) < len(normalized(name)) && strings.HasPrefix(normalized(name), normalized(album)) {
		return name
	}
	return album
}
