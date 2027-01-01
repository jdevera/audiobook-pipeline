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
func SameAuthor(rules *book.Credentials, a, b string) bool {
	return normalized(rules.AuthorNames(a)) == normalized(rules.AuthorNames(b))
}
func title(d *book.Document) string {
	name := d.TitleGuess
	if a, t, ok := strings.Cut(name, " - "); ok && SameAuthor(d.Credentials, a, d.Source.Tags.Author) {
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
func common(rules *book.Credentials, value, role string, credits []book.Credit) bool {
	if role == "author" {
		value = rules.AuthorNames(value)
	}
	for _, name := range names.Split(rules.CreditNames(value), -1) {
		for _, c := range credits {
			other := rules.CreditNames(c.Name)
			if role == "author" {
				other = rules.AuthorNames(other)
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
	return evaluate(d, e, nil)
}

const (
	titlePoints   = 4
	lengthPoints  = 4
	creditPoints  = 2
	versionPoints = 1
	MaxPoints     = titlePoints + lengthPoints + 2*creditPoints + versionPoints
)

type Evidence struct {
	Earned  int    `json:"earned"`
	Weight  int    `json:"weight,omitempty"`
	Field   string `json:"field"`
	Files   string `json:"files"`
	Edition string `json:"edition"`
	Result  string `json:"result"`
}

func Assess(d *book.Document, e book.Edition) (int, []Evidence) {
	var evidence []Evidence
	points, _, _ := evaluate(d, e, &evidence)
	return points, evidence
}

func evaluate(d *book.Document, e book.Edition, evidence *[]Evidence) (points int, reasons []string, complete bool) {
	record := func(field, files, edition string, agrees bool) {
		if evidence == nil {
			return
		}
		result := "Differs"
		if agrees {
			result = "Agrees"
		}
		if files == "" || edition == "" {
			result = "Unknown"
		}
		weight := map[string]int{"Title": titlePoints, "Length": lengthPoints, "Author": creditPoints, "Narrator": creditPoints, "Version": versionPoints}[field]
		earned := 0
		if agrees {
			earned = weight
		}
		*evidence = append(*evidence, Evidence{Weight: weight, Earned: earned, Field: field, Files: files, Edition: edition, Result: result})
	}
	fileTitle := title(d)
	sameTitle := sameName(fileTitle, e)
	if d.Source.Tags.Title != "" && (sameName(d.Source.Tags.Title, e) || !sameTitle) {
		fileTitle = d.Source.Tags.Title
		sameTitle = sameName(fileTitle, e)
	}
	author := d.Source.Tags.Author
	source := "the file"
	if q, a, ok := d.Query(); ok {
		sameTitle = sameName(q, e)
		fileTitle = q
		author = a
		source = "the query"
	}
	if evidence != nil {
		if source == "the query" {
			fileTitle += " (search)"
		}
		editionTitle := e.Title
		if e.Subtitle != "" {
			editionTitle += ": " + e.Subtitle
		}
		record("Title", fileTitle, editionTitle, sameTitle)
	}
	if sameTitle {
		points += titlePoints
	} else {
		reasons = append(reasons, "the title differs")
	}
	rejected := false
	if evidence != nil && (d.Audio == nil || d.Audio.Duration <= 0) {
		var duration string
		if e.Minutes > 0 {
			duration = fmt.Sprintf("%d min", e.Minutes)
		}
		record("Length", "", duration, false)
	}
	if d.Audio != nil && d.Audio.Duration > 0 {
		length := d.Audio.Duration / 60
		if evidence != nil {
			var duration string
			if e.Minutes > 0 {
				duration = fmt.Sprintf("%d min", e.Minutes)
			}
			record("Length", fmt.Sprintf("%.1f min", length), duration, sameLength(length, e.Minutes))
		}
		if sameLength(length, e.Minutes) {
			points += lengthPoints
		} else {
			reasons = append(reasons, fmt.Sprintf("the length differs: %.1f minutes in the file, %d in the edition", length, e.Minutes))
			if !sameTitle {
				if evidence == nil {
					return -1, reasons, false
				}
				rejected = true
			}
		}
	}
	for _, v := range []struct{ value, role string }{{author, "author"}, {d.Source.Tags.Narrator, "narrator"}} {
		agrees := common(d.Credentials, v.value, v.role, e.Credits)
		if evidence != nil {
			field := "Author"
			if v.role == "narrator" {
				field = "Narrator"
			}
			value := v.value
			if v.role == "author" && source == "the query" && value != "" {
				value += " (search)"
			}
			record(field, value, strings.Join(creditNames(e.Credits, v.role), "; "), agrees)
			if agrees && v.role == "narrator" && !SameNarrators(d.Credentials, v.value, e.Credits) {
				(*evidence)[len(*evidence)-1].Result = "Partial match"
			}
		}
		if v.value == "" {
			continue
		}
		if agrees {
			points += creditPoints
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
	if evidence != nil {
		kind := func(short bool) string {
			if short {
				return "Abridged"
			}
			return "Unabridged"
		}
		record("Version", kind(abridged), kind(e.Abridged), abridged == e.Abridged)
		tags := d.Source.Tags
		if tags.Year != "" {
			year, _, _ := strings.Cut(e.ReleaseDate, "-")
			record("Year", tags.Year, year, year == tags.Year)
		}
		if tags.Language != "" {
			record("Language", tags.Language, e.Language, book.LanguageCode(tags.Language) == book.LanguageCode(e.Language))
		}
		if tags.ASIN != "" {
			record("Audible ID", tags.ASIN, e.ASIN, tags.ASIN == e.ASIN)
		}
	}
	if e.Abridged == abridged {
		points += versionPoints
	} else {
		reasons = append(reasons, "the abridged version differs")
	}
	if rejected {
		return -1, reasons, false
	}
	return points, reasons, complete
}

var seriesNumber = regexp.MustCompile(`,\s*\d+(?:\.\d+)?$`)

func sourceTitle(d *book.Document) string {
	name := title(d)
	if author, rest, ok := strings.Cut(name, ";"); ok && SameAuthor(d.Credentials, author, d.Source.Tags.Author) {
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
