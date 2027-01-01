package intake

import (
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/text/language"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

var asin = regexp.MustCompile(`^(B[0-9A-Z]{9}|[0-9]{9}[0-9X])$`)
var nameID = regexp.MustCompile(`\[(B[0-9A-Z]{9}|[0-9]{9}[0-9X])\]`)
var year = regexp.MustCompile(`^\d{4}\b`)
var domain = regexp.MustCompile(`(?i)(?:^|[^a-z0-9.-])(?:www\.)?audible\.(com\.au|co\.uk|co\.jp|in|com|es|ca|de|fr|it)(?:[/?:#]|$)`)

func storeOf(s string) string {
	parts := domain.FindStringSubmatch(s)
	if parts == nil {
		return ""
	}
	switch strings.ToLower(parts[1]) {
	case "com":
		return "us"
	case "co.uk":
		return "uk"
	case "co.jp":
		return "jp"
	case "com.au":
		return "au"
	default:
		return strings.ToLower(parts[1])
	}
}
func (s Stage) FindClues(tags []map[string]string, path string) book.Clues {
	rules := s.Credentials
	agree := func(get func(map[string]string) string) (string, bool) {
		var value string
		for _, t := range tags {
			v := strings.TrimSpace(get(t))
			if v == "" {
				continue
			}
			if value != "" && value != v {
				return "", true
			}
			value = v
		}
		return value, value != ""
	}
	first := func(keys ...string) func(map[string]string) string {
		return func(t map[string]string) string {
			for _, k := range keys {
				if v := strings.TrimSpace(t[k]); v != "" {
					return v
				}
			}
			return ""
		}
	}
	var clues book.Clues
	clues.Title, _ = agree(func(t map[string]string) string {
		if strings.ContainsRune(t["album"], '�') {
			return ""
		}
		return book.TitleClue(t["album"])
	})
	name := filepath.Base(path)
	var has bool
	author := first("album_artist", "artist")
	narrator := first("narrator", "composer")
	clues.Author, has = agree(func(t map[string]string) string { return rules.AuthorNames(author(t)) })
	original, _ := agree(author)
	if !has {
		if a, title, ok := strings.Cut(name, " - "); ok && title != "" {
			original = strings.TrimSpace(a)
			clues.Author = rules.AuthorNames(original)
		}
	}
	if clues.Author != "" && rules.LookupName(original) != original {
		clues.AuthorCredit = original
	}
	clues.Narrator, _ = agree(func(t map[string]string) string { return rules.CreditNames(narrator(t)) })
	original, _ = agree(narrator)
	if clues.Narrator != "" && rules.LookupName(original) != original {
		clues.NarratorCredit = original
	}
	clues.Language, _ = agree(func(t map[string]string) string { return languageCode(t["language"]) })
	clues.Year, _ = agree(func(t map[string]string) string { return year.FindString(first("year", "date")(t)) })
	clues.ASIN, has = agree(func(t map[string]string) string {
		for _, key := range []string{"asin", "audible_asin", "cdek", "catalognumber"} {
			id := strings.TrimSpace(t[key])
			if asin.MatchString(id) {
				return id
			}
		}
		return ""
	})
	if !has {
		if match := nameID.FindStringSubmatch(name); match != nil {
			clues.ASIN = match[1]
		}
	}
	clues.Store, _ = agree(func(t map[string]string) string {
		if store := storeOf(t["wwwaudiofile"]); store != "" {
			return store
		}
		return storeOf(t["comment"])
	})
	return clues
}

func languageCode(raw string) string {
	code := strings.ToLower(strings.TrimSpace(raw))
	if code == "und" {
		return ""
	}
	if len(code) == 3 {
		if tag, err := language.Parse(code); err == nil {
			return tag.String()
		}
	}
	return code
}

func fileTitle(path, tag string) string {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.ContainsRune(tag, '�') || tag != "" && len(stem) > len(tag) && strings.HasPrefix(strings.ToLower(stem), strings.ToLower(tag)) {
		return stem
	}
	return tag
}
