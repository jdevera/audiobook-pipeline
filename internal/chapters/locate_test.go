package chapters

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/media"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func TestLocate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "book.m4b")
	generate := func(duration string) {
		t.Helper()
		filter := "sine=d=" + duration + ",volume=0:enable='between(t,3,3.3)+between(t,5,6)+between(t,10,10.3)+between(t,14,15)':eval=frame"
		if b, err := exec.Command("ffmpeg", "-v", "error", "-y", "-f", "lavfi", "-i", filter, "-c:a", "aac", path).CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
	}
	generate("20")
	d := doc()
	d.Audio.Duration = 20
	d.Chapters.List = []book.Chapter{{Title: "Opening Credits"}, {Title: "The Tree of Knowledge", Start: 3}, {Title: "The Texan", Start: 10.4}, {Title: "Imperial Visions", Start: 14.387}}
	calls, previous := 0, 0
	s := Stage{Listener: listener(func(at float64) string {
		calls++
		switch {
		case at < 5:
			return "to its unique language. The Tree of Knowledge"
		case at < 9:
			return "The Tree of Knowledge"
		case at < 13:
			return "The Texan"
		default:
			return "Imperial Visions"
		}
	})}
	for i := range 2 {
		r, err := s.Run(t.Context(), dir, d, false, nil)
		if err != nil || !strings.Contains(r.Message, "Are the chapters right?") || !strings.Contains(r.Message, "4 chapters, 2 moved, 0 doubts, took ") {
			t.Fatal(r, err, d.FinalChapters)
		}
		list := d.FinalChapters.List
		if math.Abs(list[1].Start-5.55) > .06 || math.Abs(list[2].Start-10.15) > .06 || list[3].Start != 14.387 {
			t.Fatal(list)
		}
		if calls == 0 {
			t.Fatal("no listening")
		}
		if i == 1 && calls != previous {
			t.Fatal("cache missed", calls)
		}
		previous = calls
	}
	if calls != previous {
		t.Fatal(calls)
	}
	generate("21")
	if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil || calls == previous {
		t.Fatal(err, calls)
	}
}

func TestLongest(t *testing.T) {
	s := stage()
	s.Listener = nil
	s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
		return []media.Pause{{Start: 29, End: 30.3}, {Start: 31, End: 33}}, nil
	}
	d := doc()
	d.Chapters.List = d.Chapters.List[:2]
	_, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || d.FinalChapters.List[1].Start != 32.55 {
		t.Fatal(err, d.FinalChapters)
	}
}

type retryListener struct{ cuts []float64 }

func (l *retryListener) Listen(ctx context.Context, path string, at, seconds float64) (string, error) {
	l.cuts = append(l.cuts, seconds)
	if seconds == 25 && at == 12 {
		return "Recovered", nil
	}
	return "", nil
}

func TestTranscriptVersion(t *testing.T) {
	for _, version := range []int{0, 1, 2} {
		t.Run(strconv.Itoa(version), func(t *testing.T) {
			dir := fixture(t)
			l := locator{Stage: stage(), ctx: t.Context(), path: filepath.Join(dir, "book.m4b"), duration: 60}
			if err := l.load(); err != nil {
				t.Fatal(err)
			}
			l.heard.Pieces["12/8"] = "One"
			raw, err := json.Marshal(l.heard)
			if err != nil || !strings.Contains(string(raw), `"version":1`) {
				t.Fatal(string(raw), err)
			}
			switch version {
			case 0:
				raw = []byte(strings.Replace(string(raw), `"version":1,`, "", 1))
			case 2:
				raw = []byte(strings.Replace(string(raw), `"version":1`, `"version":2`, 1))
			}
			if err = os.WriteFile(l.cache, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if err = l.load(); err != nil {
				t.Fatal(err)
			}
			if version == 2 {
				if len(l.heard.Pieces) != 0 {
					t.Fatal("reused an unsupported cache")
				}
				return
			}
			data, err := os.ReadFile(l.cache)
			if err != nil || !strings.Contains(string(data), `"version":1`) || l.heard.Pieces["12/8"] != "One" {
				t.Fatal(string(data), err)
			}
		})
	}
}

func TestRetryEmpty(t *testing.T) {
	dir := fixture(t)
	l := locator{Stage: stage(), ctx: t.Context(), path: filepath.Join(dir, "book.m4b"), duration: 60}
	reader := &retryListener{}
	l.Listener = reader
	if err := l.load(); err != nil {
		t.Fatal(err)
	}
	l.heard.Pieces["12/8"] = ""
	raw, _ := json.Marshal(l.heard)
	os.WriteFile(l.cache, raw, 0600)
	for range 2 {
		if err := l.load(); err != nil {
			t.Fatal(err)
		}
		f, err := l.listen(12, ParseHeading("Recovered"))
		if err != nil || f.Heard != "Recovered" {
			t.Fatal(err, f)
		}
	}
	for range 2 {
		if err := l.load(); err != nil {
			t.Fatal(err)
		}
		if _, err := l.listen(30, ParseHeading("empty")); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(reader.cuts, []float64{8, 25, 8, 25}) {
		t.Fatal(reader.cuts)
	}
}

func TestNeighbouringMarks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pause media.Pause
		heard string
	}{
		{"crossing", media.Pause{Start: 120, End: 121.37}, "Part One, Liberté, Chapter One"},
		{"shared", media.Pause{Start: 118, End: 119.36}, "Part One, Liberté, Chapter One"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := doc()
			d.Audio.Duration = 180
			d.Chapters.List = []book.Chapter{{Title: "Opening"}, {Title: "I - Liberty", Start: 118}, {Title: "Chapter 01", Start: 120}, {Title: "Next", Start: 150}}
			s := stage()
			s.Listener = listener(func(at float64) string {
				if at == position(tc.pause) {
					return tc.heard
				}
				return "a sentence"
			})
			s.Pauses = func(_ context.Context, _ string, from, to float64) ([]media.Pause, error) {
				if tc.pause.End > from && tc.pause.Start < to {
					return []media.Pause{tc.pause}, nil
				}
				return nil, nil
			}
			_, err := s.Run(t.Context(), fixture(t), d, false, nil)
			marks := d.FinalChapters.List
			if err != nil || marks[1].Start != 118 || marks[2].Start != 120 {
				t.Fatal(err, marks)
			}
		})
	}
}

func TestHeardOutsideLead(t *testing.T) {
	s := stage()
	s.Listener = listener(func(at float64) string {
		if at == 30 {
			return "Unquiet nights. Seattle, September."
		}
		return "another sentence"
	})
	s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
		return []media.Pause{{Start: 28, End: 29}}, nil
	}
	d := doc()
	d.Chapters.List = []book.Chapter{{Title: "Opening"}, {Title: "Unquiet Nights", Start: 30}}
	_, err := s.Run(t.Context(), fixture(t), d, false, nil)
	mark := d.FinalChapters.List[1]
	if err != nil || mark.Start != 30 || strings.Contains(mark.Doubt, "heard") || mark.Doubt != "starts 1.00 s after the heading starts" {
		t.Fatal(err, mark)
	}
}

func TestLeadDescriptions(t *testing.T) {
	for end, want := range map[float64]string{
		30.14: "starts only 0.14 s before the heading",
		32:    "starts 2.00 s before the heading",
	} {
		s := stage()
		s.Listener = listener(func(at float64) string {
			if at == 30 {
				return "Unquiet nights"
			}
			return "another sentence"
		})
		s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
			return []media.Pause{{Start: 30.05, End: end}}, nil
		}
		d := doc()
		d.Chapters.List = []book.Chapter{{Title: "Opening"}, {Title: "Unquiet Nights", Start: 30}}
		_, err := s.Run(t.Context(), fixture(t), d, false, nil)
		if err != nil || d.FinalChapters.List[1].Doubt != want {
			t.Fatal(err, d.FinalChapters)
		}
	}
}

func TestClippedHeading(t *testing.T) {
	const at = 2828.94
	earlier := media.Pause{Start: 2821.94 + 3.627, End: 2821.94 + 5.882}
	for _, mode := range []string{"near", "wide", "imported"} {
		t.Run(mode, func(t *testing.T) {
			d := doc()
			d.Audio.Duration = 3000
			d.Chapters.List = []book.Chapter{{Title: "Opening"}, {Title: "Chapter 1 - Shifting Paradigms", Start: at}}
			switch mode {
			case "wide":
				d.Details = &book.Details{Audible: &book.Audible{ASIN: "id"}}
				d.Editions = []book.Edition{{ASIN: "id", Chapters: book.EditionChapters{Seconds: 2990, List: d.Chapters.List}}}
				d.Chapters = nil
			case "imported":
				d.Corrections = map[string]book.Correction{"chapters": {Value: Format(d.Chapters.List)}}
			}
			var calls []float64
			s := stage()
			s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
				return []media.Pause{{Start: at - 5, End: at - 4}, earlier, {Start: 2821.94 + 6.786, End: 2821.94 + 7.205}}, nil
			}
			s.Listener = listener(func(start float64) string {
				calls = append(calls, start)
				if start == at {
					return "Shifting Paradigms In my sophomore"
				}
				return "Chapter one. Shifting Paradigms"
			})
			dir := fixture(t)
			want := position(earlier)
			wantCalls := []float64{at, want}
			if mode == "imported" {
				want, wantCalls = at, []float64{at}
			}
			for range 2 {
				_, err := s.Run(t.Context(), dir, d, false, nil)
				if err != nil || math.Abs(d.FinalChapters.List[1].Start-want) > .001 || !slices.Equal(calls, wantCalls) {
					t.Fatal(err, d.FinalChapters, calls)
				}
			}
		})
	}
}

func TestNumberDoubts(t *testing.T) {
	for _, imported := range []bool{false, true} {
		for _, numbered := range []bool{false, true} {
			d := doc()
			d.Chapters.List = []book.Chapter{{Title: "Opening"}, {Start: 30, Title: "2. Clevinger"}, {Start: 60, Title: "26. Aarfy"}}
			if imported {
				d.Corrections = map[string]book.Correction{"chapters": {Value: Format(d.Chapters.List)}}
			}
			s := stage()
			s.Pauses = func(_ context.Context, _ string, from, _ float64) ([]media.Pause, error) {
				return []media.Pause{{Start: from + 3, End: from + 4}, {Start: from + 5, End: from + 6.4}}, nil
			}
			s.Listener = listener(func(at float64) string {
				if at < 50 {
					if numbered {
						return "two. Clevinger"
					}
					return "Clevinger"
				}
				return "Aarfy"
			})
			r, err := s.Run(t.Context(), fixture(t), d, false, nil)
			marks := d.FinalChapters.List
			if err != nil || marks[1].Start != 30 || marks[2].Start != 60 || marks[1].Doubt != "" ||
				(marks[2].Doubt == "heard the title but not the number") != numbered || (r.Outcome == book.NeedsYou) != numbered {
				t.Fatal(imported, numbered, r, err, marks)
			}
		}
	}
}

func TestNumberedHeadingEvidence(t *testing.T) {
	for _, pair := range [][2]string{
		{"2. Clevinger", "two. Clevinger"},
		{"94. Una botellita", "Noventa y cuatro. Una botellita"},
		{"I - Liberty", "Part One Liberté, Chapter One"},
		{"005 Part Two: The Agricultural Revolution", "Part two. The Agricultural Revolution"},
	} {
		s := stage()
		s.Listener = listener(func(at float64) string {
			if at != 30 {
				t.Fatal("extra transcription", at)
			}
			return pair[1]
		})
		l := locator{Stage: s, ctx: t.Context(), duration: 120, heard: transcripts{Pieces: map[string]string{}}}
		c := candidate{list: []book.Chapter{{Start: 30, Title: pair[0]}}}
		if err := l.judge(&c); err != nil || c.share != 1 {
			t.Fatal(pair, err, c.share)
		}
	}
	s := stage()
	s.Listener = listener(func(float64) string { return "Aarfy" })
	l := locator{Stage: s, ctx: t.Context(), duration: 120, heard: transcripts{Pieces: map[string]string{}}}
	c := candidate{list: []book.Chapter{{Start: 30, Title: "26. Aarfy"}}}
	if err := l.judge(&c); err != nil || c.share != 0 {
		t.Fatal(err, c.share)
	}
}

func TestPolywiseCachedPauses(t *testing.T) {
	const at = 2829.721
	earlier := media.Pause{Start: 2825.567, End: 2827.821596}
	later := media.Pause{Start: 2828.726374, End: 2829.144719}
	s := stage()
	s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
		return []media.Pause{earlier, later}, nil
	}
	s.Listener = listener(func(start float64) string {
		t.Fatal("cache missed", start)
		return ""
	})
	l := locator{Stage: s, ctx: t.Context(), duration: 3000, upper: 3000, heard: transcripts{Pieces: map[string]string{
		"2829.721/8":     "Paradigms. In my sophomore year of high school",
		"2828.9355465/8": "Shifting Paradigms In my sophomore year of high school",
	}}}
	l.heard.Pieces[strconv.FormatFloat(position(earlier), 'f', -1, 64)+"/8"] = "CHAPTER One SHIFTING PARADIMS In my sophomore year"
	f, err := l.wide(at, 10, ParseHeading("Chapter One: Shifting Paradigms"))
	if err != nil || math.Abs(f.Start-2827.372) > .001 {
		t.Fatal(err, f)
	}
}

func TestClippedBeforeNumbered(t *testing.T) {
	d := doc()
	d.Chapters.List = []book.Chapter{{Title: "Opening"}, {Start: 28, Title: "Introduction"}, {Start: 30, Title: "2. Clevinger"}, {Start: 60, Title: "26. Aarfy"}}
	s := stage()
	s.Pauses = func(_ context.Context, _ string, from, _ float64) ([]media.Pause, error) {
		return []media.Pause{{Start: from - 2, End: from - 1}, {Start: from - .5, End: from + .4}}, nil
	}
	s.Listener = listener(func(at float64) string {
		switch at {
		case 30:
			return "Clevinger"
		case 60:
			return "Twenty-six. Aarfy"
		default:
			t.Fatal("unexpected cut", at)
			return ""
		}
	})
	_, err := s.Run(t.Context(), fixture(t), d, false, nil)
	marks := d.FinalChapters.List
	if err != nil || marks[2].Start != 30 || marks[2].Doubt != "heard the title but not the number" || marks[3].Doubt != "" {
		t.Fatal(err, marks)
	}
}

func TestInsideLongPause(t *testing.T) {
	for _, tc := range []struct {
		title, heard, retry string
		at, end             float64
	}{
		{"4: The Flood", "The Flood", "Four. The Flood", 8122.903333, 8125.47},
		{"8: There is No Justice in History", "There is no justice in history", "There is no justice in history", 17030.055, 17032.75},
		{"Unquiet Nights", "Unquiet nights. Seattle, September", "", 13612.993, 13615.29},
	} {
		s := stage()
		s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
			return []media.Pause{{Start: tc.at - .55, End: tc.end}}, nil
		}
		s.Listener = listener(func(at float64) string {
			if at == tc.at {
				return tc.heard
			}
			if tc.retry == "" || at != tc.end-.45 {
				t.Fatal("unexpected cut", at)
			}
			return tc.retry
		})
		l := locator{Stage: s, ctx: t.Context(), duration: 20000, upper: 20000, heard: transcripts{Pieces: map[string]string{}}}
		h := ParseHeading(tc.title)
		f, err := l.near(tc.at, h, false)
		if err != nil || f.Start != tc.end-.45 || math.Abs(f.Lead-.45) > .001 || f.clipped != (tc.retry == tc.heard) {
			t.Fatal(tc.title, err, f)
		}
		f, err = l.near(tc.at, h, true)
		if err != nil || f.Start != tc.at {
			t.Fatal("import", err, f)
		}
	}
}
