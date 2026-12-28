package library

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func safe(name string) string {
	name = norm.NFC.String(strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' {
			return '-'
		}
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, name))
	name = strings.TrimLeft(name, ". ")
	name = limit(name, 180)
	if name == "" {
		return "_"
	}
	return name
}

func limit(name string, n int) string {
	if len(name) > n {
		name = name[:n]
		for !utf8.ValidString(name) {
			name = name[:len(name)-1]
		}
	}
	return strings.TrimRight(name, ". ")
}

func narrators(d *book.Details) string {
	var names []string
	for _, credit := range d.Credits {
		if credit.Role == "narrator" {
			names = append(names, credit.Name)
		}
	}
	return strings.Join(names, "; ")
}

func paths(d *book.Details, alternate bool) (string, string) {
	folder := safe(d.FileUnder)
	var year string
	if d.OriginalYear > 0 {
		year = fmt.Sprint(d.OriginalYear)
	} else if len(d.ReleaseDate) >= 4 {
		year = d.ReleaseDate[:4]
	}
	prefix := ""
	if year != "" {
		prefix = safe(year) + " - "
	}
	suffix := ""
	if alternate {
		suffix = " (read by " + limit(safe(narrators(d)), 100) + ")"
	}
	title := safe(d.Title)
	name := limit(title, 176-len(suffix)) + suffix
	if len(prefix)+len(suffix) > 175 {
		prefix = limit(prefix, 175-len(suffix))
	}
	leaf := prefix + limit(title, 180-len(prefix)-len(suffix)) + suffix
	return filepath.Join(folder, leaf), name + ".m4b"
}
