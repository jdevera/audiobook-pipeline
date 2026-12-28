package audible

import (
	"html"
	"regexp"
	"strings"
)

var roles = map[string]string{"author": "author", "autor": "author", "autora": "author", "narrator": "narrator", "narrador": "narrator", "narradora": "narrator", "translator": "translator", "traductor": "translator", "traductora": "translator", "traducción": "translator", "editor": "editor", "editora": "editor", "introduction": "introduction", "introducción": "introduction", "foreword": "foreword", "prólogo": "foreword", "afterword": "afterword", "epílogo": "afterword", "illustrator": "illustrator", "ilustrador": "illustrator", "ilustradora": "illustrator", "contributor": "contributor", "colaborador": "contributor", "colaboradora": "contributor"} //nolint:misspell // Spanish credit names.

func ParseCredit(name string) (string, string) {
	name = strings.TrimSpace(name)
	for _, sep := range []string{" - ", " – ", " — "} {
		if i := strings.LastIndex(name, sep); i > 0 {
			if role := roles[strings.ToLower(strings.TrimSpace(name[i+len(sep):]))]; role != "" {
				return strings.TrimSpace(name[:i]), role
			}
		}
	}
	return name, "author"
}

var markup = regexp.MustCompile(`(?i)<[^>]*>`)

func PlainText(input string) string {
	text := markup.ReplaceAllStringFunc(input, func(tag string) string {
		switch strings.ToLower(strings.TrimSpace(tag[1 : len(tag)-1])) {
		case "p", "/p":
			return "\n\n"
		case "br", "br/", "br /", "/li":
			return "\n"
		}
		return ""
	})
	var lines []string
	for _, line := range strings.Split(html.UnescapeString(text), "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line != "" || len(lines) > 0 && lines[len(lines)-1] != "" {
			lines = append(lines, line)
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
