package transform

import (
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func SourceChapters(f []book.SourceFile, starts []float64, cue []book.Chapter) book.Chapters {
	if len(starts) < len(f) {
		return book.Chapters{Origin: "none"}
	}
	embedded := false
	counts := map[string]int{}
	for _, file := range f {
		embedded = embedded || len(file.Chapters) > 1
		counts[file.Title]++
	}
	c := book.Chapters{Origin: "none"}
	switch {
	case embedded:
		c.Origin = "embedded"
	case len(f) == 1 && len(cue) > 0:
		c.Origin = "cue"
		c.List = slices.Clone(cue)
	case len(f) > 1:
		c.Origin = "file_joins"
	}
	if c.Origin == "embedded" || c.Origin == "file_joins" {
		for i, start := range starts[:len(f)] {
			file := f[i]
			if embedded && len(file.Chapters) > 0 {
				for _, ch := range file.Chapters {
					ch.Start += start
					c.List = append(c.List, ch)
				}
				continue
			}
			name := file.Title
			if name == "" || counts[name] > 1 {
				name = strings.TrimSuffix(filepath.Base(file.Path), filepath.Ext(file.Path))
			}
			c.List = append(c.List, book.Chapter{Start: start, Title: name})
		}
	}
	c.Regular = IsRegular(c.List)
	return c
}
func IsRegular(ch []book.Chapter) bool {
	if len(ch) < 4 {
		return false
	}
	gaps := make([]float64, len(ch)-2)
	for i := range gaps {
		gaps[i] = ch[i+1].Start - ch[i].Start
	}
	slices.Sort(gaps)
	mid := gaps[len(gaps)/2]
	if len(gaps)%2 == 0 {
		mid = (mid + gaps[len(gaps)/2-1]) / 2
	}
	for _, gap := range gaps {
		if math.Abs(gap-mid) > 2 {
			return false
		}
	}
	return mid > 0
}
