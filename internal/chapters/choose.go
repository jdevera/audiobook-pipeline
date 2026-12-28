package chapters

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

var joinNumber = regexp.MustCompile(`^\s*(\d+)\s*(?:[.\-–—]\s*|\s+)(.+)$`)

type candidate struct {
	origin            string
	list              []book.Chapter
	generic, numbered bool
	partial           float64
	share, difference float64
	checked, samples  int
}

func (c *candidate) headings() []int {
	var marks []int
	for index, ch := range c.list {
		if !ParseHeading(ch.Title).Silent {
			marks = append(marks, index)
		}
	}
	return marks
}
func (l *locator) judge(c *candidate) error {
	marks := c.headings()
	count := min(8, len(marks))
	for i := range count {
		index := marks[i*(len(marks)-1)/max(1, count-1)]
		ch := c.list[index]
		l.bounds(c.list, index, 0)
		if ch.Start < 0 || ch.Start >= l.duration {
			continue
		}
		f, err := l.near(ch.Start, ParseHeading(ch.Title), false)
		if err != nil {
			return err
		}
		c.numbered = c.numbered || f.numbered
		if f.clipped {
			c.partial += 1 / float64(count)
		}
		if f.complete() {
			c.share += 1 / float64(count)
		}
		c.checked++
		l.comparing()
	}
	return nil
}

func (l *locator) choose(d *book.Document) (candidate, error) {
	if v, ok := d.Corrections["chapters"]; ok {
		list, err := ParseFile([]byte(v.Value))
		return candidate{origin: "imported", list: list}, err
	}
	var options []candidate
	e := edition(d)
	source := d.Chapters
	if source != nil && len(source.List) > 0 && (!source.Regular || source.Origin == "file_joins") {
		c := candidate{origin: source.Origin, list: slices.Clone(source.List)}
		prefixes := joinPrefixes(c.list)
		if c.origin == "file_joins" || prefixes != nil {
			for i := range c.list {
				ch := &c.list[i]
				title := dropTrack(ch.Title)
				if prefixes != nil {
					title = prefixes[i]
				}
				if title != ch.Title {
					if ch.SourceTitle == "" {
						ch.SourceTitle = ch.Title
					}
					ch.Title = title
				}
			}
		}
		c.generic = genericNames(c.list, d.Source.Files, bookTitle(d))
		if c.generic && e != nil && len(e.Chapters.List) == len(c.list) && !genericNames(e.Chapters.List, d.Source.Files, bookTitle(d)) {
			for i := range c.list {
				c.list[i].Title = e.Chapters.List[i].Title
			}
			c.generic = false
		}
		options = append(options, c)
	}
	if e != nil && len(e.Chapters.List) > 0 && e.Chapters.Seconds > 0 {
		diff := l.duration - e.Chapters.Seconds
		if math.Abs(diff) <= 2 {
			diff = 0
		}
		if diff == 0 || l.listening() {
			options = append(options, candidate{origin: "edition", list: slices.Clone(e.Chapters.List), generic: genericNames(e.Chapters.List, d.Source.Files, bookTitle(d)), difference: diff})
		}
	}
	if len(options) == 0 {
		title := d.TitleGuess
		if d.Details != nil {
			title = d.Details.Title
		}
		return candidate{origin: "whole_book", list: []book.Chapter{{Title: title}}}, nil
	}
	if len(options) == 1 {
		return options[0], nil
	}
	if !l.listening() {
		if options[0].origin == "file_joins" && options[0].generic {
			return options[1], nil
		}
		return options[0], nil
	}
	if l.note != nil {
		l.note(fmt.Sprintf("comparing %d %s marks with %d edition marks by listening to up to 8 headings from each list",
			len(options[0].list), SourceName(options[0].origin), len(options[1].list)))
	}
	if l.live != nil {
		l.candidates = options
		for i := range options {
			options[i].samples = min(8, len(options[i].headings()))
		}
		l.comparing()
	}
	for i := range options {
		if err := l.judge(&options[i]); err != nil {
			return candidate{}, err
		}
	}
	a, b := options[0], options[1]
	if !a.numbered && !b.numbered {
		a.share += a.partial
		b.share += b.partial
	}
	if math.Abs(a.share-b.share) <= .15 {
		if a.generic && !b.generic {
			return b, nil
		}
		return a, nil
	}
	if b.share > a.share {
		return b, nil
	}
	return a, nil
}

func (l *locator) wide(at, diff float64, h Heading) (found, error) {
	original := found{Start: at}
	if h.Silent || at == 0 {
		return l.near(at, h, false)
	}
	if at > 0 && at < l.duration {
		near, err := l.near(at, h, false)
		if err != nil || near.complete() || near.clipped && near.Start != at {
			return near, err
		}
		original.Heard = near.Heard
		if near.clipped {
			original = near
		}
	}
	from := max(0, at-15+min(diff, 0))
	to := min(l.duration, at+30+math.Abs(diff))
	pauses, err := l.nearby(from, to)
	if err != nil {
		return original, err
	}
	slices.SortStableFunc(pauses, func(a, b media.Pause) int {
		return cmp.Compare(b.End-b.Start, a.End-a.Start)
	})
	best := original
	for _, p := range pauses[:min(14, len(pauses))] {
		if p.End-p.Start < .7 {
			break
		}
		f, err := l.listen(position(p), h)
		if err != nil {
			return original, err
		}
		if f.betterThan(best) {
			f.Lead = p.End - f.Start
			best = f
			if f.complete() && f.Score == 1 {
				break
			}
		}
	}
	if best.Score >= .6 {
		return best, nil
	}
	return original, nil
}

func joinPrefixes(list []book.Chapter) []string {
	titles := make([]string, len(list))
	for i, ch := range list {
		m := joinNumber.FindStringSubmatch(ch.Title)
		if m == nil || strings.TrimLeft(m[1], "0") != strconv.Itoa(i+1) {
			return nil
		}
		titles[i] = strings.TrimSpace(m[2])
	}
	return titles
}
