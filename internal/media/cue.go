package media

import (
	"errors"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func CleanTitle(s string) string { return strings.TrimSpace(html.UnescapeString(s)) }
func chapter(start float64, title string) book.Chapter {
	c := book.Chapter{Start: start, Title: CleanTitle(title)}
	if c.Title != title {
		c.SourceTitle = title
	}
	return c
}
func ParseCue(b []byte) ([]book.Chapter, error) {
	if !utf8.Valid(b) {
		var err error
		b, err = charmap.Windows1252.NewDecoder().Bytes(b)
		if err != nil {
			return nil, err
		}
	}
	var list []book.Chapter
	var title string
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "TRACK":
			title = ""
		case "TITLE":
			title = strings.Trim(strings.TrimSpace(strings.TrimSpace(line)[len(fields[0]):]), "\"")
		case "INDEX":
			if fields[1] != "01" {
				continue
			}
			if len(fields) != 3 {
				return nil, errors.New("invalid INDEX 01")
			}
			parts := strings.Split(fields[2], ":")
			if len(parts) != 3 {
				return nil, errors.New("invalid INDEX 01")
			}
			var n [3]int
			for i, p := range parts {
				v, err := strconv.Atoi(p)
				if err != nil || v < 0 {
					return nil, errors.New("invalid INDEX 01")
				}
				n[i] = v
			}
			if n[1] >= 60 || n[2] >= 75 {
				return nil, errors.New("invalid INDEX 01")
			}
			list = append(list, chapter(float64(n[0])*60+float64(n[1])+float64(n[2])/75, title))
		}
	}
	if len(list) == 0 {
		return nil, errors.New("missing INDEX 01")
	}
	return list, nil
}
