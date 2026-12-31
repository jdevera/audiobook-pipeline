package chapters

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

var partAnnouncement = regexp.MustCompile(`(?i)^\s*(part|parte)\s+(.+?)\b(chapter|cap[ií]tulo)\b(.*)$`)

// A single file can contain both announcements. Recheck the audio at the
// intervening pause before treating the chapter start as confirmed.
func (l *locator) splitParts(result *book.FinalChapters) error {
	var expanded []book.FinalChapter
	for i, mark := range result.List {
		end := l.duration
		if i+1 < len(result.List) {
			end = result.List[i+1].Start
		}
		if mark.SourceTitle == "" && !strings.HasPrefix(clean(mark.Title), "part ") && !strings.HasPrefix(clean(mark.Title), "parte ") {
			expanded = append(expanded, mark)
			continue
		}
		pair := partAnnouncement.FindStringSubmatch(mark.Heard)
		if pair == nil {
			expanded = append(expanded, mark)
			continue
		}
		part := announcedNumber(pair[1] + " " + pair[2])
		if part == "" {
			expanded = append(expanded, mark)
			continue
		}
		words := strings.Fields(pair[2])
		_, n := announcedAt(strings.Fields(clean(pair[2])))
		if n < len(words) {
			title := strings.Trim(strings.Join(words[n:], " "), " :,.–—-")
			if title != "" {
				part += " · " + title
			}
		}
		mark.Title = part
		chapter := announcedNumber(pair[3] + pair[4])
		if chapter == "" && end-mark.Start > 8 {
			longer, err := l.Listener.Listen(l.ctx, l.path, mark.Start, min(18, end-mark.Start))
			if err != nil {
				return err
			}
			if more := partAnnouncement.FindStringSubmatch(longer); more != nil && announcedNumber(more[1]+" "+more[2]) == announcedNumber(pair[1]+" "+pair[2]) {
				chapter = announcedNumber(more[3] + more[4])
				if chapter != "" {
					mark.Heard = longer
				}
			}
		}
		if chapter == "" {
			doubt(&mark, "A chapter follows this part. Listen further to identify its number and start.")
			expanded = append(expanded, mark)
			continue
		}
		if i+1 < len(result.List) && ParseHeading(result.List[i+1].Title).Number == ParseHeading(chapter).Number && strings.HasPrefix(clean(result.List[i+1].Title), clean(pair[3])+" ") {
			expanded = append(expanded, mark)
			continue
		}
		if end-mark.Start < 2 {
			doubt(&mark, "Check the chapter start immediately after this part.")
			expanded = append(expanded, mark)
			continue
		}
		l.lower, l.upper = mark.Start, end
		pauses, err := l.nearby(mark.Start, min(end, mark.Start+10))
		if err != nil {
			return err
		}
		next := book.FinalChapter{Chapter: book.Chapter{Title: chapter}, Heard: mark.Heard}
		for _, p := range pauses {
			at := position(p)
			if at-mark.Start < 1 || end-at < 1 {
				continue
			}
			f, err := l.listen(at, ParseHeading(chapter))
			if err != nil {
				return err
			}
			if announcedNumber(f.Heard) == chapter {
				next.Start, next.Lead, next.Heard = at, p.End-at, f.Heard
				break
			}
		}
		if next.Start == 0 {
			// Word counts provide only a starting point for manual adjustment.
			estimate := mark.Lead + float64(1+len(words))*.4
			next.Start = mark.Start + math.Min(end-mark.Start-1, math.Max(1, estimate))
			doubt(&next, "Estimated start. Listen and adjust it to the spoken chapter number.")
		}
		if l.note != nil {
			l.note(fmt.Sprintf("Found %s followed by %s at %s", part, chapter, Timestamp(next.Start)))
		}
		expanded = append(expanded, mark, next)
	}
	result.List = expanded
	return nil
}
