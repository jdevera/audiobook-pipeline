package book

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var trackPrefix = regexp.MustCompile(`^0[0-9]{1,2}\s+(?:[-–—]\s*)?(.+)$`)
var credentials = regexp.MustCompile(`(?i)(?:,\s*|\s+)(?:lcsw|ph\.?d\.?|psy\.?d\.?|m\.?d\.?)$`)
var credentialList = regexp.MustCompile(strings.TrimSuffix(credentials.String(), "$") + "[,;]")
var trailingTitle = regexp.MustCompile(`\s+\([^()]+\)\s*$`)

func TitleClue(value string) string {
	return trackPrefix.ReplaceAllString(strings.TrimSpace(value), "$1")
}

func WithoutDoctorTitle(name string) string {
	for {
		first, rest, ok := strings.Cut(name, " ")
		if !ok || !strings.EqualFold(strings.TrimSuffix(first, "."), "Dr") {
			return name
		}
		name = strings.TrimSpace(rest)
	}
}
func CreditNames(value string) string {
	if !credentials.MatchString(strings.TrimSpace(value)) && !credentialList.MatchString(value) {
		return strings.TrimSpace(value)
	}
	var names []string
	for credit := range strings.SplitSeq(value, ";") {
		var person string
		for part := range strings.SplitSeq(credit, ",") {
			part = strings.TrimSpace(part)
			if credentials.ReplaceAllString(" "+part, "") == "" {
				if person != "" {
					names = append(names, person)
					person = ""
				}
				continue
			}
			part = credentials.ReplaceAllString(part, "")
			if person != "" {
				if len(strings.Fields(person)) == 1 || strings.EqualFold(strings.TrimSuffix(part, "."), "Jr") {
					person += ", " + part
					continue
				}
				names = append(names, person)
			}
			person = part
		}
		if person != "" {
			names = append(names, person)
		}
	}
	return strings.Join(names, "; ")
}

func AuthorNames(raw string) string {
	names := strings.Split(CreditNames(raw), ";")
	for i, name := range names {
		name = strings.TrimSpace(trailingTitle.ReplaceAllString(name, ""))
		if surname, first, ok := strings.Cut(name, ", "); ok && !strings.Contains(first, ",") && len(strings.Fields(surname)) == 1 && strings.TrimSpace(first) != "" {
			name = strings.TrimSpace(first) + " " + strings.TrimSpace(surname)
		}
		words := strings.Fields(name)
		for j, word := range words {
			if strings.IndexFunc(word, unicode.IsLower) < 0 && strings.IndexFunc(word, unicode.IsUpper) >= 0 {
				words[j] = cases.Title(language.Und).String(word)
			}
		}
		names[i] = strings.Join(words, " ")
	}
	return strings.Join(names, "; ")
}

func LanguageCode(value string) string {
	code := strings.ToLower(strings.TrimSpace(value))
	names := map[string]string{"english": "en", "spanish": "es", "german": "de", "french": "fr", "italian": "it", "japanese": "ja", "portuguese": "pt", "hindi": "hi", "dutch": "nl", "chinese": "zh"}
	if short := names[code]; short != "" {
		return short
	}
	return code
}

func (d *Document) Query() (string, string, bool) {
	c, ok := d.Corrections["query"]
	title, author, _ := strings.Cut(c.Value, "|")
	return strings.TrimSpace(title), strings.TrimSpace(author), ok
}
