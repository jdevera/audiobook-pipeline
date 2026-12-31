package chapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/speech"
)

func DefaultSettings() book.ChapterSettings {
	return book.ChapterSettings{ClipSeconds: 15, TitlePauseSeconds: 1.8}
}

type Stage struct {
	Settings    book.ChapterSettings
	Advisor     Advisor
	Tools       media.Tools
	Listener    speech.Listener
	Open        func(context.Context, func(string), func(string)) (speech.Listener, error)
	Pauses      func(context.Context, string, float64, float64) ([]media.Pause, error)
	AutoApprove bool
}

func (Stage) Number() book.Stage { return book.ChaptersStage }
func (s Stage) Start(_ context.Context, d *book.Document, approved bool) (string, error) {
	if approved && d.FinalChapters != nil {
		return "accepting the proposed chapters", nil
	}
	if !s.listening() {
		return "checking chapter marks with listening off", nil
	}
	return "listening for spoken headings and checking pauses. This can take a few minutes.", nil
}
func (s Stage) listening() bool { return s.Listener != nil || s.Open != nil }
func edition(d *book.Document) *book.Edition {
	if d.Details == nil || d.Details.Audible == nil {
		return nil
	}
	for i, e := range d.Editions {
		if e.ASIN == d.Details.Audible.ASIN && e.Store == d.Details.Audible.Store {
			return &d.Editions[i]
		}
	}
	return nil
}
func (s Stage) Defaults() book.ChapterSettings {
	if s.Settings == (book.ChapterSettings{}) {
		return DefaultSettings()
	}
	return s.Settings
}

func (s Stage) settings(d *book.Document) book.ChapterSettings {
	settings := s.Defaults()
	if d.ChapterOverride != nil {
		settings = *d.ChapterOverride
	}
	if settings.ClipSeconds < retrySeconds {
		settings.RetrySeconds = retrySeconds
	}
	return settings
}

func (s Stage) Inputs(d *book.Document) string {
	var names []string
	for _, f := range d.Source.Files {
		names = append(names, f.Path)
	}
	data, _ := json.Marshal(struct {
		Rules        int
		Settings     book.ChapterSettings
		Audio        *book.Audio
		Source       *book.Chapters
		Edition      *book.Edition
		Names        []string
		Correction   string
		Listen, Auto bool
	}{20, s.settings(d), d.Audio, d.Chapters, edition(d), names, d.Corrections["chapters"].Value, s.listening(), s.AutoApprove})
	return string(data)
}
func doubt(c *book.FinalChapter, reason string) {
	if reason == "" {
		return
	}
	if c.Doubt != "" {
		c.Doubt += ". "
	}
	c.Doubt += reason
}
func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	return s.RunWithProgress(ctx, dir, d, approved, note, nil)
}
func (s Stage) RunWithProgress(ctx context.Context, dir string, d *book.Document, approved bool, note, live func(string)) (book.Result, error) {
	result, err := s.run(ctx, dir, d, approved, note, live)
	var unavailable listeningError
	if errors.As(err, &unavailable) && ctx.Err() == nil {
		d.FinalChapters = nil
		return book.Result{Outcome: book.NeedsYou, Message: unavailable.Error()}, nil
	}
	return result, err
}

func (s Stage) run(ctx context.Context, dir string, d *book.Document, approved bool, note, live func(string)) (book.Result, error) {
	started := time.Now()
	if approved && d.FinalChapters != nil {
		return book.Result{Outcome: book.Done, Message: summary(d.FinalChapters, 0)}, nil
	}
	s.Settings = s.settings(d)

	if err := s.Settings.Validate(); err != nil {
		return book.Result{}, err
	}
	d.ChapterSettings = &s.Settings
	if d.Audio == nil || !filepath.IsLocal(d.Audio.File) {
		return book.Result{}, errors.New("missing audio")
	}
	path := filepath.Join(dir, d.Audio.File)
	l := locator{Stage: s, ctx: ctx, path: path, duration: d.Audio.Duration, note: note}
	if live != nil {
		l.live = func(msg string) { live(fmt.Sprintf("%s · %s elapsed", msg, time.Since(started).Round(time.Second))) }
	}
	if l.Pauses == nil {
		l.Pauses = s.Tools.Pauses
	}
	if err := l.load(); err != nil {
		return book.Result{}, err
	}
	timed, moved, err := l.timedJoins(d)
	if err != nil {
		return book.Result{}, err
	}
	if timed != nil {
		if note != nil {
			note(timed.Reason)
		}
		return l.finish(d, timed, moved, started, "")
	}
	chosen, err := l.choose(d)
	if err != nil {
		return book.Result{}, err
	}
	origin, list := chosen.origin, chosen.list
	if note != nil {
		note(fmt.Sprintf("checking %d %s marks", len(list), SourceName(origin)))
	}
	result := &book.FinalChapters{Origin: origin, Reason: chosen.reason}
	if note != nil && chosen.reason != "" {
		note(chosen.reason)
	}
	l.checking(result, len(list), moved)
	var unnamed []int
	var clipped []int
	var numbered bool
	shift := 0.0
	upperOffset := max(0, chosen.difference)
	for i, ch := range list {
		if err = ctx.Err(); err != nil {
			return book.Result{}, err
		}
		mark := book.FinalChapter{Chapter: ch}
		l.bounds(list, i, upperOffset)
		if i > 0 {
			l.lower = result.List[i-1].Start
		}
		if i == 0 {
			if origin == "whole_book" {
				doubt(&mark, "one chapter for the whole book")
			}
			if !s.listening() {
				doubt(&mark, "listening is off, so the marks are unchecked")
			}
		}
		if i == 0 && ch.Start != 0 {
			doubt(&mark, "the first mark must start at zero")
		}
		if chosen.difference == 0 && (ch.Start < 0 || ch.Start >= d.Audio.Duration) {
			doubt(&mark, "mark outside the book")
		} else {
			h := ParseHeading(ch.Title)
			var f found
			if chosen.difference != 0 {
				at := ch.Start + shift
				if at <= l.lower || at >= l.upper {
					at = ch.Start
				}
				f, err = l.wide(at, chosen.difference, h)
				if f.Score >= .6 && ch.Start > 0 {
					shift = f.Start - ch.Start
					upperOffset = max(0, shift)
				}
				if f.Start < 0 || f.Start >= d.Audio.Duration {
					doubt(&mark, "mark outside the book")
				}
			} else {
				f, err = l.near(ch.Start, h, origin == "imported")
			}
			if err != nil {
				return book.Result{}, err
			}
			if i > 0 && (f.Start <= l.lower || f.Start >= l.upper) {
				f.Start, f.Lead = ch.Start, 0
				doubt(&mark, "heading outside neighbouring marks")
			}
			if i > 0 {
				prev := &result.List[i-1]
				shared := prev.Lead > 0 && math.Abs(prev.Start+prev.Lead-f.Start-f.Lead) < .001
				if !shared && prev.Start != list[i-1].Start && f.Score < .6 && ch.Start-list[i-1].Start < 8 {
					score, _ := Hear(prev.Heard, h)
					shared = score >= .6
				}
				if !shared && f.Lead > 0 && f.Start != ch.Start && prev.Doubt != "" && ch.Start-list[i-1].Start < 8 {
					score, _ := Hear(f.Heard, ParseHeading(list[i-1].Title))
					shared = score >= .6
				}
				if shared {
					if prev.Start != list[i-1].Start {
						moved--
					}
					prev.Start, prev.Lead = list[i-1].Start, 0
					f.Start, f.Lead = ch.Start, 0
					doubt(prev, "shared heading")
					doubt(&mark, "shared heading")
				}
			}
			mark.Start, mark.Lead, mark.Heard = f.Start, f.Lead, f.Heard
			if f.clipped {
				clipped = append(clipped, i)
			}
			numbered = numbered || f.numbered
			if mark.Start != ch.Start {
				moved++
			}
			placeholder := origin != "imported" && placeholderName(ch, d)
			if placeholder {
				if title := announcedNumber(f.Heard); title != "" {
					if mark.SourceTitle == "" {
						mark.SourceTitle = ch.Title
					}
					mark.Title = title
				}
			}
			if !h.Silent {
				if s.listening() && f.Score < .6 && ch.Start != 0 && !(placeholder && f.Lead >= .15 && f.Lead <= 1.5) {
					doubt(&mark, fmt.Sprintf("heard %q", mark.Heard))
				}
				if ch.Start > 0 && f.Score >= .6 && mark.Lead != 0 && (mark.Lead < .15-1e-8 || mark.Lead > 1.5+1e-8) {
					switch {
					case mark.Lead < 0:
						doubt(&mark, fmt.Sprintf("starts %.2f s after the heading starts", -mark.Lead))
					case mark.Lead < .15:
						doubt(&mark, fmt.Sprintf("starts only %.2f s before the heading", mark.Lead))
					default:
						doubt(&mark, fmt.Sprintf("starts %.2f s before the heading", mark.Lead))
					}
				}
				if ch.Start > 0 && mark.Lead == 0 && f.Score < .6 {
					doubt(&mark, "no nearby pause")
				}
			}
		}
		if i == len(list)-1 && origin == "edition" {
			if reason := EndDoubt(mark.Start, d.Audio.Duration); reason != "" {
				mark.Doubt = reason
			}
		}
		if i > 0 {
			gap := mark.Start - result.List[i-1].Start
			if gap <= 0 {
				doubt(&mark, "marks must increase")
			} else if gap < 1 {
				doubt(&mark, "less than a second since the previous mark")
			}
		}
		if origin != "imported" && origin != "whole_book" && placeholderName(mark.Chapter, d) {
			unnamed = append(unnamed, i)
		}
		result.List = append(result.List, mark)
		l.checking(result, len(list), moved)
	}
	if numbered {
		for _, i := range clipped {
			doubt(&result.List[i], "heard the title but not the number")
		}
	}
	if len(unnamed) > 0 && len(unnamed) == len(result.List) {
		doubt(&result.List[0], "all chapter names are placeholders")
	} else {
		for _, i := range unnamed {
			doubt(&result.List[i], "chapter name is a placeholder")
		}
	}
	if origin != "imported" && s.listening() {
		if err := l.splitParts(result); err != nil {
			return book.Result{}, err
		}
	}
	extra := ""
	if e := edition(d); e != nil && len(e.Chapters.List) >= len(list)*2 && !genericNames(e.Chapters.List, d.Source.Files, bookTitle(d)) && (chosen.generic || origin == "whole_book") {
		extra = fmt.Sprintf(", the edition lists %d", len(e.Chapters.List))
	}
	return l.finish(d, result, moved, started, extra)
}

func (l *locator) finish(d *book.Document, result *book.FinalChapters, moved int, started time.Time, extra string) (book.Result, error) {
	d.FinalChapters = result
	l.checking(result, len(result.List), moved)
	outcome := book.NeedsYou
	if l.AutoApprove && !slices.ContainsFunc(result.List, func(c book.FinalChapter) bool { return c.Doubt != "" }) {
		outcome = book.Done
	}
	msg := summary(result, moved)
	if outcome == book.NeedsYou {
		msg = "Are the chapters right? " + msg
	}
	if l.note != nil {
		for i, mark := range result.List {
			if mark.Doubt != "" {
				l.note(fmt.Sprintf("Chapter %d, %s — %s", i+1, strings.TrimSpace(Format([]book.Chapter{mark.Chapter})), mark.Doubt))
			}
		}
	}
	return book.Result{Outcome: outcome, Message: msg + extra + ", took " + time.Since(started).Round(time.Millisecond).String()}, nil
}

// A final edition mark can fall inside the file but leave too little
// audio for a spoken heading. Check its position after alignment.
func EndDoubt(start, duration float64) string {
	if duration <= 0 || start < 0 || duration-start >= 1 {
		return ""
	}
	const missing = "This chapter may be missing. "
	if start > duration {
		return missing + "The mark is after the end of the audio."
	}
	if start == duration {
		return missing + "The mark is at the end of the audio."
	}
	ms := int(math.Round((duration - start) * 1000))
	if ms == 0 {
		return missing + "Less than 1 ms of audio remains after this mark."
	}
	return fmt.Sprintf("%sOnly %d ms of audio remain after this mark.", missing, ms)
}
func SourceName(origin string) string {
	switch origin {
	case "file_joins":
		return "file join"
	case "edition":
		return "edition"
	case "whole_book":
		return "whole book"
	default:
		return origin
	}
}
func summary(v *book.FinalChapters, moved int) string {
	var issues []string
	for _, c := range v.List {
		if c.Doubt != "" {
			issues = append(issues, c.Doubt)
		}
	}
	label := "doubts"
	if len(issues) == 1 {
		label = "doubt"
	}
	msg := fmt.Sprintf("%d chapters, %d moved, %d %s", len(v.List), moved, len(issues), label)
	if len(issues) > 0 {
		msg += ": " + strings.TrimSpace(issues[0])
	}
	return msg
}
