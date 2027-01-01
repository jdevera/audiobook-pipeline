package book

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/language"
)

var articles = map[string][]string{
	"en": {"a", "an", "the"},
	"es": {"el", "la", "lo", "los", "las", "un", "una", "unos", "unas"},
	"fr": {"le", "la", "les", "un", "une", "des", "l'", "l’"},
	"it": {"il", "lo", "la", "i", "gli", "le", "un", "uno", "una", "l'", "l’", "un'", "un’"},
	"de": {"der", "die", "das", "ein", "eine"},
	"pt": {"o", "a", "os", "as", "um", "uma", "uns", "umas"},
	"nl": {"de", "het", "een"},
}

func withoutArticle(title, lang string) string {
	title = strings.TrimSpace(title)
	for _, article := range articles[lang] {
		if len(title) <= len(article) || !strings.EqualFold(title[:len(article)], article) {
			continue
		}
		rest := title[len(article):]
		if strings.HasSuffix(article, "'") || strings.HasSuffix(article, "’") || strings.TrimLeftFunc(rest, unicode.IsSpace) != rest {
			return strings.TrimSpace(rest)
		}
	}
	return title
}

// DefaultSortTitle uses the primary series chosen by Match, if any.
func (v Details) DefaultSortTitle() string {
	lang := LanguageCode(v.Language)
	if tag, err := language.Parse(lang); err == nil {
		if base, confidence := tag.Base(); confidence == language.Exact {
			lang = base.String()
		}
	}
	title := withoutArticle(v.Title, lang)
	if len(v.Series) == 0 || strings.TrimSpace(v.Series[0].Name) == "" {
		if subtitle := strings.TrimSpace(v.Subtitle); subtitle != "" {
			return title + ": " + subtitle
		}
		return title
	}
	series := v.Series[0]
	position := strings.TrimSpace(series.Position)
	if n, err := strconv.Atoi(position); err == nil && n >= 0 {
		position = fmt.Sprintf("%03d", n)
	}
	return strings.TrimSpace(withoutArticle(series.Name, lang)+" "+position) + " - " + title
}
