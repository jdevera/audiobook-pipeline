package chapters

import (
	"fmt"
	"math"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/speech"
)

const retrySeconds = 22

func (l *locator) timedWords(start, seconds float64) ([]speech.Word, error) {
	key := fmt.Sprintf("%g/%g", start, seconds)
	if words, ok := l.heard.Timed[key]; ok {
		return words, nil
	}
	if err := l.open(); err != nil {
		return nil, err
	}
	listener, ok := l.Listener.(speech.TimedListener)
	if !ok {
		return nil, nil
	}
	words, err := listener.ListenTimed(l.ctx, l.path, start, seconds)
	if err != nil {
		return nil, err
	}
	if l.heard.Timed == nil {
		l.heard.Timed = map[string][]speech.Word{}
	}
	l.heard.Timed[key] = words
	return words, l.saveTranscripts()
}

// Only replace placeholder names when every file is accounted for and the
// spoken numbers form a continuous sequence. Otherwise compare the usual lists.
func (l *locator) timedJoins(d *book.Document) (*book.FinalChapters, int, error) {
	src := d.Chapters
	if !l.listening() || src == nil || src.Origin != "file_joins" || len(src.List) < 3 || src.List[0].Start != 0 || !genericNames(src.List, d.Source.Files, bookTitle(d)) {
		return nil, 0, nil
	}
	if _, ok := d.Corrections["chapters"]; ok {
		return nil, 0, nil
	}
	if e := edition(d); e != nil && !genericNames(e.Chapters.List, d.Source.Files, bookTitle(d)) {
		return nil, 0, nil
	}
	if l.note != nil {
		l.note(fmt.Sprintf("Listening settings · %g s clips at file boundaries · %g s minimum pause after a title", l.Settings.ClipSeconds, l.Settings.TitlePauseSeconds))
	}
	result := &book.FinalChapters{Origin: src.Origin}
	chapters, parts, moved := 0, 0, 0
	for i, ch := range src.List {
		l.progress(fmt.Sprintf("listening for headings at file boundaries · %d/%d", i+1, len(src.List)))
		l.bounds(src.List, i, 0)
		seconds := min(l.Settings.ClipSeconds, l.upper-ch.Start)
		if seconds <= 0 {
			return nil, 0, nil
		}
		marks, err := l.headingsAt(ch.Start, seconds)
		if err != nil {
			return nil, 0, err
		}
		if len(marks) == 0 && seconds < l.Settings.RetrySeconds && ch.Start+seconds < l.upper {
			longer := min(l.Settings.RetrySeconds, l.upper-ch.Start)
			if l.note != nil {
				l.note(fmt.Sprintf("No heading in the first %g s of file %d. Listening for %g s.", seconds, i+1, longer))
			}
			marks, err = l.headingsAt(ch.Start, longer)
			if err != nil {
				return nil, 0, err
			}
		}
		if len(marks) == 0 {
			return nil, 0, nil
		}
		for j, mark := range marks {
			switch {
			case mark.Title == "Opening Credits" && i == 0 && j == 0:
			case mark.Title == "Closing Credits" && i == len(src.List)-1 && j == 0:
			case strings.HasPrefix(mark.Title, "Part "):
				parts++
				if ParseHeading(mark.Title).Number != parts {
					return nil, 0, nil
				}
			case strings.HasPrefix(mark.Title, "Chapter "):
				chapters++
				if ParseHeading(mark.Title).Number != chapters {
					return nil, 0, nil
				}
			default:
				return nil, 0, nil
			}
			if mark.Start >= l.upper || len(result.List) > 0 && mark.Start <= result.List[len(result.List)-1].Start {
				return nil, 0, nil
			}
			mark.SourceTitle = ch.Title
			result.List = append(result.List, mark)
		}
		if marks[0].Start != ch.Start {
			moved++
		}
	}
	if chapters == 0 || result.List[0].Start != 0 {
		return nil, 0, nil
	}
	result.Reason = fmt.Sprintf("The recording announces %d chapters and %d parts in order. Each file boundary has a spoken heading or credits. Pauses separate the headings from the narration.", chapters, parts)
	return result, moved, nil
}

func (l *locator) headingsAt(start, seconds float64) ([]book.FinalChapter, error) {
	words, err := l.timedWords(start, seconds)
	if err != nil || len(words) < 2 {
		return nil, err
	}
	pauses, err := l.Pauses(l.ctx, l.path, start, start+seconds)
	if err != nil {
		return nil, err
	}
	marks := spokenHeadings(words, pauses, l.Settings.TitlePauseSeconds)
	if start == 0 && len(marks) > 0 && strings.HasPrefix(marks[0].Title, "Part 1 ·") && marks[0].Start > 5 {
		marks = append([]book.FinalChapter{{Chapter: book.Chapter{Title: "Opening Credits"}, Heard: words[0].Text}}, marks...)
	}
	return marks, nil
}

func spokenHeadings(words []speech.Word, pauses []media.Pause, titlePause float64) []book.FinalChapter {
	var marks []book.FinalChapter
	for i, w := range words[:len(words)-1] {
		kind := clean(w.Text)
		closing := i == 0 && kind == "the" && clean(words[1].Text) == "end"
		if !closing && kind != "part" && kind != "chapter" {
			continue
		}
		var pause media.Pause
		best := .6
		for _, p := range pauses {
			if distance := math.Abs(p.End - w.Start); p.Start <= w.Start && distance < best {
				best, pause = distance, p
			}
		}
		if pause.End == 0 {
			continue
		}
		mark := book.FinalChapter{Chapter: book.Chapter{Start: position(pause)}}
		mark.Lead = pause.End - mark.Start
		if closing {
			mark.Title = "Closing Credits"
			mark.Heard = words[0].Text + " " + words[1].Text
			return []book.FinalChapter{mark}
		}
		n, count := announcedAt(strings.Fields(clean(words[i+1].Text)))
		if n == 0 || count != 1 {
			continue
		}
		end := len(words)
		for _, p := range pauses {
			if p.Start > words[i+1].Start && p.End-p.Start >= titlePause {
				for end > i+2 && words[end-1].Start >= (p.Start+p.End)/2 {
					end--
				}
				break
			}
		}
		if end == i+2 || end == len(words) && !strings.HasSuffix(words[end-1].Text, ".") {
			continue
		}
		var text []string
		for _, word := range words[i:end] {
			text = append(text, word.Text)
		}
		mark.Heard = strings.Join(text, " ")
		title := cases.Title(language.English)
		for j, word := range text[2:] {
			lower := strings.ToLower(word)
			switch lower {
			case "to", "on", "and", "the", "of", "at", "about":
				if j > 0 {
					text[j+2] = lower
					continue
				}
			}
			text[j+2] = title.String(word)
		}
		mark.Title = fmt.Sprintf("%s %d · %s", title.String(kind), n, strings.TrimRight(strings.Join(text[2:], " "), ".:;,"))
		marks = append(marks, mark)
	}
	return marks
}
