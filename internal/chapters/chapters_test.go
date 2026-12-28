package chapters

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/speech"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type listener func(float64) string

func (l listener) Listen(ctx context.Context, audio string, start, seconds float64) (string, error) {
	return l(start), nil
}
func stage() Stage {
	return Stage{Pauses: func(ctx context.Context, path string, from, to float64) ([]media.Pause, error) {
		return []media.Pause{{Start: from + 5, End: from + 6.4}}, nil
	}, Listener: listener(func(at float64) string {
		switch {
		case at < 20:
			return "One"
		case at < 50:
			return "Two"
		default:
			return "Three"
		}
	}), AutoApprove: true}
}
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "book.m4b"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}
func doc() *book.Document {
	return &book.Document{Audio: &book.Audio{Duration: 120, File: "book.m4b"}, Chapters: &book.Chapters{Origin: "embedded", List: []book.Chapter{{Title: "Chapter 1"}, {Title: "Chapter 2", Start: 30}, {Title: "Chapter 3", Start: 60}}}}
}
func TestLastEditionMark(t *testing.T) {
	for _, tc := range []struct {
		start float64
		want  string
	}{{119.971, "29 ms"}, {120, "at the end"}, {121, "after the end"}, {117, ""}} {
		d := doc()
		d.Chapters = nil
		d.Details = &book.Details{Audible: &book.Audible{ASIN: "id"}}
		d.Editions = []book.Edition{{ASIN: "id", Chapters: book.EditionChapters{Seconds: 180, List: []book.Chapter{
			{Title: "Opening Credits"}, {Title: "Bonus excerpt", Start: tc.start},
		}}}}
		s := stage()
		s.Listener = listener(func(float64) string { return "" })
		s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) { return nil, nil }
		r, err := s.Run(t.Context(), fixture(t), d, false, nil)
		if err != nil || r.Outcome != book.NeedsYou {
			t.Fatal(r, err)
		}
		last := d.FinalChapters.List[1]
		if last.Start != tc.start || strings.Contains(last.Doubt, "may be missing") != (tc.want != "") || !strings.Contains(last.Doubt, tc.want) {
			t.Fatal(last)
		}
		if tc.want != "" && strings.Contains(last.Doubt, "no nearby pause") {
			t.Fatal(last)
		}
	}
}
func TestChapterProgress(t *testing.T) {
	s := stage()
	d := doc()
	d.Details = &book.Details{Audible: &book.Audible{ASIN: "id"}}
	d.Editions = []book.Edition{{ASIN: "id", Chapters: book.EditionChapters{Seconds: 120, List: d.Chapters.List}}}
	var live, notes []string
	_, err := s.RunWithProgress(t.Context(), fixture(t), d, false, func(msg string) { notes = append(notes, msg) }, func(msg string) { live = append(live, msg) })
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(live, "\n")
	for _, want := range []string{"comparing", "embedded 3/3", "edition 0/3", "edition 3/3", "checking", "3/3 marks", "moved", "doubts", "elapsed"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "%") || strings.Contains(strings.Join(notes, "\n"), "3/3") {
		t.Fatal(live, notes)
	}
}
func TestChapterLog(t *testing.T) {
	s := stage()
	d := doc()
	var notes []string
	r, err := s.Run(t.Context(), fixture(t), d, false, func(msg string) { notes = append(notes, msg) })
	if err != nil || len(notes) == 0 || !strings.Contains(notes[0], "3 embedded marks") || !strings.Contains(r.Message, "took ") {
		t.Fatal(notes, r, err)
	}
}
func TestPositions(t *testing.T) {
	s := stage()
	d := doc()
	s.Pauses = func(ctx context.Context, path string, from, to float64) ([]media.Pause, error) {
		if from == 24 {
			return []media.Pause{{Start: 29, End: 30.6}}, nil
		}
		return []media.Pause{{Start: 59, End: 59.9}}, nil
	}
	r, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.Done || d.FinalChapters.List[1].Start != 30 || math.Abs(d.FinalChapters.List[2].Start-59.45) > .001 || !strings.Contains(r.Message, "1 moved") {
		t.Fatal(r, err, d.FinalChapters)
	}
	s.Pauses = func(ctx context.Context, path string, from, to float64) ([]media.Pause, error) {
		if from == 24 {
			return []media.Pause{{Start: 29, End: 30.6}}, nil
		}
		return []media.Pause{{Start: 59, End: 59.9}}, nil
	}
}
func TestListening(t *testing.T) {
	s := stage()
	d := doc()
	s.Listener = listener(func(start float64) string {
		if start == 0 {
			return "Chapter one"
		}
		if start == 30 {
			return "Capítulo dos"
		}
		return "Chapter 3"
	})
	r, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.Done {
		t.Fatal(r, err)
	}
	s.Listener = listener(func(start float64) string {
		if start == 0 {
			return "One"
		}
		return "Chapter four"
	})
	r, err = s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(d.FinalChapters.List[1].Doubt, "Chapter four") {
		t.Fatal(r, err, d.FinalChapters)
	}
	s.Listener = nil
	r, err = s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "the marks are unchecked") {
		t.Fatal(r, err)
	}
}
func TestSpinList(t *testing.T) {
	data, err := os.ReadFile("../audible/testdata/audnexus-chapters-spin.json")
	if err != nil {
		t.Fatal(err)
	}
	var spin struct {
		RuntimeLengthMs int64
		Chapters        []struct {
			Title         string
			StartOffsetMs int64
		}
	}
	if err = json.Unmarshal(data, &spin); err != nil {
		t.Fatal(err)
	}
	d := doc()
	d.Chapters.Regular = true
	d.Audio.Duration = 1048*60 + 100
	d.Details = &book.Details{Audible: &book.Audible{ASIN: "B002V0Q3UI", Store: "us"}}
	e := book.Edition{ASIN: "B002V0Q3UI", Store: "us", Minutes: 1048}
	e.Chapters.Seconds = float64(spin.RuntimeLengthMs) / 1000
	for _, c := range spin.Chapters {
		e.Chapters.List = append(e.Chapters.List, book.Chapter{Title: c.Title, Start: float64(c.StartOffsetMs) / 1000})
	}
	d.Editions = []book.Edition{e}
	r, err := stage().Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || len(d.FinalChapters.List) != 30 || strings.Contains(r.Message, "scaled") || d.FinalChapters.List[1].Start != 445.965 {
		t.Fatal(r, err, d.FinalChapters)
	}
	d.Chapters.Regular = false
	d.Chapters.List = []book.Chapter{{Title: "1"}, {Title: "Track 2", Start: 30}, {Title: "Capítulo 3", Start: 60}}
	d.Editions[0].Chapters.List = e.Chapters.List[:3]
	r, err = stage().Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || d.FinalChapters.List[1].Title != "The Big House" || d.FinalChapters.List[1].Start != 30 {
		t.Fatal(r, err, d.FinalChapters)
	}
}
func TestChapterFile(t *testing.T) {
	text := "00:00:00.000 Opening\n00:01:02.345 Capítulo dos\n01:11:12.123 End\n"
	v, err := ParseFile([]byte(text))
	if err != nil || len(v) != 3 || v[1].Start != 62.345 || Format(v) != text {
		t.Fatal(v, err)
	}
	for _, bad := range []string{"bad", "00:60:00.000 Bad", "00:00:00.000", "00:00:60.000 Bad"} {
		if _, err = ParseFile([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
	d := doc()
	d.Corrections = map[string]book.Correction{"chapters": {Value: "00:00:00.000 Opening\n00:00:00.500 Short\n00:02:01.000 Outside\n"}}
	s := stage()
	s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
		return []media.Pause{{Start: 1, End: 1.5}}, nil
	}
	r, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || d.FinalChapters.List[1].Start != .5 || d.FinalChapters.List[1].Doubt == "" || d.FinalChapters.List[2].Doubt == "" {
		t.Fatal(r, err, d.FinalChapters)
	}
}
func TestFallback(t *testing.T) {
	d := doc()
	d.Chapters = nil
	r, err := stage().Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || len(d.FinalChapters.List) != 1 {
		t.Fatal(r, err, d.FinalChapters)
	}
	d.Chapters = &book.Chapters{Origin: "file_joins", List: []book.Chapter{{Title: "a"}, {Title: "b", Start: 10}}}
	r, err = stage().Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || d.FinalChapters.Origin != "file_joins" {
		t.Fatal(r, err)
	}
}

func TestListeningStartsOnDemand(t *testing.T) {
	d := doc()
	s := stage()
	s.Listener = nil
	dir := fixture(t)
	var calls int
	s.Open = func(context.Context, func(string), func(string)) (speech.Listener, error) {
		calls++
		return nil, errors.New("speech program missing")
	}
	d.FinalChapters = &book.FinalChapters{}
	if _, err := s.Run(t.Context(), dir, d, true, nil); err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
	d.Chapters.List = []book.Chapter{{Title: "Opening"}}
	if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil || calls != 0 {
		t.Fatal(err, calls)
	}
	d.Chapters.List = []book.Chapter{{Title: "Chapter 1"}}
	r, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "speech program missing") || calls != 1 {
		t.Fatal(err, r, calls)
	}
	s.Open = nil
	r, err = s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "listening is off") || !strings.Contains(r.Message, "1 doubt") {
		t.Fatal(err, r)
	}
}
