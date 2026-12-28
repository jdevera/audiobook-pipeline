package chapters

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

var generic = regexp.MustCompile(`(?i)^(?:(?:track|chapter|cap[ií]tulo)\s*)?\d+$`)

func genericNames(list []book.Chapter, files []book.SourceFile, title string) bool {
	names := map[string]bool{}
	for _, f := range files {
		base := filepath.Base(f.Path)
		names[base] = true
		names[strings.TrimSuffix(base, filepath.Ext(base))] = true
	}
	for _, c := range list {
		if !generic.MatchString(strings.TrimSpace(c.Title)) && !names[c.Title] && !titleNumber(c.Title, title) {
			return false
		}
	}
	return true
}
func clean(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return ' '
	}, norm.NFD.String(s))), " ")
}

var english = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen"}
var spanish = []string{"cero", "uno", "dos", "tres", "cuatro", "cinco", "seis", "siete", "ocho", "nueve", "diez", "once", "doce", "trece", "catorce", "quince", "dieciseis", "diecisiete", "dieciocho", "diecinueve", "veinte", "veintiuno", "veintidos", "veintitres", "veinticuatro", "veinticinco", "veintiseis", "veintisiete", "veintiocho", "veintinueve"}

func numbers(n int) []string {
	out := []string{strconv.Itoa(n)}
	if n < 20 {
		out = append(out, english[n])
	} else if n < 100 {
		word := []string{"", "", "twenty", "thirty", "forty", "fifty", "sixty", "seventy", "eighty", "ninety"}[n/10]
		if n%10 > 0 {
			word += " " + english[n%10]
		}
		out = append(out, word)
	}
	if n < 30 {
		out = append(out, spanish[n])
	} else if n < 100 {
		word := []string{"", "", "", "treinta", "cuarenta", "cincuenta", "sesenta", "setenta", "ochenta", "noventa"}[n/10]
		if n%10 > 0 {
			word += " y " + spanish[n%10]
		}
		out = append(out, word)
	}
	return out
}

func bookTitle(d *book.Document) string {
	if d.Details != nil && d.Details.Title != "" {
		return d.Details.Title
	}
	return d.TitleGuess
}

func titleNumber(name, title string) bool {
	prefix := clean(title)
	if prefix == "" {
		return false
	}
	rest, ok := strings.CutPrefix(clean(name), prefix+" ")
	if !ok {
		return false
	}
	tokens := strings.Fields(rest)
	if len(tokens) > 0 && announcement(tokens[0]) {
		tokens = tokens[1:]
	}
	if len(tokens) != 1 {
		return false
	}
	_, err := strconv.Atoi(tokens[0])
	return err == nil
}

func announcedNumber(text string) string {
	tokens := strings.Fields(clean(text))
	if len(tokens) < 2 || !announcement(tokens[0]) {
		return ""
	}
	n, _ := announcedAt(tokens[1:])
	if n == 0 {
		return ""
	}
	word := tokens[0]
	if word == clean("capítulo") {
		word = "capítulo"
	}
	return strings.ToUpper(word[:1]) + word[1:] + " " + strconv.Itoa(n)
}

func placeholderName(ch book.Chapter, d *book.Document) bool {
	title := strings.TrimSpace(ch.Title)
	if generic.MatchString(title) && strings.HasPrefix(clean(title), "chapter ") {
		return false
	}
	return genericNames([]book.Chapter{ch}, d.Source.Files, bookTitle(d))
}
