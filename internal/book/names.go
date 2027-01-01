package book

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

var trackPrefix = regexp.MustCompile(`^0[0-9]{1,2}\s+(?:[-–—]\s*)?(.+)$`)

type Credentials struct {
	Prefixes []string `json:"prefixes" toml:"prefixes"`
	Suffixes []string `json:"suffixes" toml:"suffixes"`
}

func DefaultCredentials() *Credentials {
	return &Credentials{Prefixes: []string{"Dr"}, Suffixes: []string{"LPC", "LCSW", "PhD", "PsyD", "MD"}}
}

func credential(token string, list []string) bool {
	token = strings.ReplaceAll(token, ".", "")
	for _, item := range list {
		if strings.EqualFold(token, strings.ReplaceAll(item, ".", "")) {
			return true
		}
	}
	return false
}

func withoutPrefixes(name string, prefixes []string) string {
	for {
		first, rest, ok := strings.Cut(name, " ")
		if !ok || !credential(first, prefixes) {
			return name
		}
		name = strings.TrimSpace(rest)
	}
}

func (c *Credentials) withoutSuffixes(name string) string {
	for {
		i := strings.LastIndexAny(name, " ,")
		if i < 0 || !credential(name[i+1:], c.Suffixes) {
			return name
		}
		name = strings.TrimRight(name[:i], ", ")
	}
}

var trailingTitle = regexp.MustCompile(`\s+\([^()]+\)\s*$`)

func TitleClue(value string) string {
	return trackPrefix.ReplaceAllString(strings.TrimSpace(value), "$1")
}

func WithoutDoctorTitle(name string) string {
	return withoutPrefixes(name, []string{"Dr"})
}

var creditParts = regexp.MustCompile(`[^,;]+`)

func (c *Credentials) CreditNames(value string) string {
	if c == nil {
		c = DefaultCredentials()
	}
	value = strings.TrimSpace(value)
	parts := creditParts.FindAllString(value, -1)
	hasSuffix := false
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if credential(part, c.Suffixes) || c.withoutSuffixes(part) != part {
			hasSuffix = true
			break
		}
	}
	if !hasSuffix {
		return creditParts.ReplaceAllStringFunc(value, func(part string) string {
			trimmed := strings.TrimLeft(part, " ")
			return part[:len(part)-len(trimmed)] + withoutPrefixes(trimmed, c.Prefixes)
		})
	}
	var names []string
	for credit := range strings.SplitSeq(value, ";") {
		var person string
		for part := range strings.SplitSeq(credit, ",") {
			part = strings.TrimSpace(part)
			if credential(part, c.Suffixes) {
				if person != "" {
					names = append(names, person)
					person = ""
				}
				continue
			}
			part = withoutPrefixes(c.withoutSuffixes(part), c.Prefixes)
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

func (c *Credentials) AuthorNames(raw string) string {
	names := strings.Split(c.CreditNames(raw), ";")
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

func (c *Credentials) LookupName(name string) string {
	if c == nil {
		c = DefaultCredentials()
	}
	return withoutPrefixes(c.withoutSuffixes(strings.TrimSpace(name)), c.Prefixes)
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
