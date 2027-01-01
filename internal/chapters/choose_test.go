package chapters

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

func model(marks []float64, cut float64) (Stage, *book.Document, *int) {
	d := doc()
	d.Audio.Duration = marks[len(marks)-1] + 20
	d.Details = &book.Details{Audible: &book.Audible{ASIN: "id"}}
	e := book.Edition{ASIN: "id", Minutes: int((d.Audio.Duration + cut) / 60)}
	e.Chapters.Seconds = d.Audio.Duration + cut
	d.Chapters.List = nil
	for i, at := range marks {
		title := fmt.Sprintf("Chapter %d", i+1)
		d.Chapters.List = append(d.Chapters.List, book.Chapter{Title: title, Start: at})
		if i >= 2 {
			at += cut
		}
		e.Chapters.List = append(e.Chapters.List, book.Chapter{Title: title, Start: at})
	}
	d.Editions = []book.Edition{e}
	calls := 0
	s := Stage{Listener: listener(func(at float64) string {
		calls++
		for i, start := range marks {
			if math.Abs(start-at) < .2 {
				return fmt.Sprintf("Chapter %d", i+1)
			}
		}
		return "a sentence"
	})}
	return s, d, &calls
}

func modelWithAudio(t *testing.T, marks []float64, cut float64) (Stage, *book.Document, string) {
	t.Helper()
	s, d, _ := model(marks, cut)
	dir := t.TempDir()
	var silence []string
	for _, at := range marks[1:] {
		silence = append(silence, fmt.Sprintf("between(t,%f,%f)", at-.5, at+.5))
	}
	filter := fmt.Sprintf("sine=r=16000:d=%f,volume=0:enable='%s'", d.Audio.Duration, strings.Join(silence, "+"))
	if b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", filter, "-c:a", "aac", filepath.Join(dir, d.Audio.File)).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	return s, d, dir
}

func TestChoose(t *testing.T) {
	for _, name := range []string{"Catch-22", "Sapiens", "Polywise"} {
		t.Run(name, func(t *testing.T) {
			cut := 0.0
			if name == "Polywise" {
				cut = 240
			}
			s, d, dir := modelWithAudio(t, []float64{0, 30, 60, 90}, cut)
			want := "embedded"
			switch name {
			case "Catch-22":
				want = "file_joins"
				d.Chapters.Origin = want
				d.Chapters.List[1].Title = "02 - Chapter 2"
				d.Editions[0].Chapters.List[1].Start = 45
			case "Sapiens":
				d.Editions[0].Chapters.List[1].Title = "Chapter 7"
			case "Polywise":
				d.Chapters = nil
				want = "edition"
			}
			r, err := s.Run(t.Context(), dir, d, false, nil)
			if err != nil || d.FinalChapters.Origin != want || !strings.Contains(r.Message, "0 doubts") {
				t.Fatal(r, err, d.FinalChapters)
			}
			for i, c := range d.FinalChapters.List {
				if math.Abs(c.Start-float64(i*30)) > .15 || c.Title != fmt.Sprintf("Chapter %d", i+1) {
					t.Fatal(c)
				}
			}
			if name == "Catch-22" && d.FinalChapters.List[1].SourceTitle != "02 - Chapter 2" {
				t.Fatal(d.FinalChapters)
			}
			if d.FinalChapters.Reason == "" {
				t.Fatal("missing reason for choosing the chapter list")
			}
		})
	}
}

func TestHundred(t *testing.T) {
	marks := make([]float64, 100)
	for i := range marks {
		marks[i] = float64(i * 30)
	}
	s, d, calls := model(marks, 0)
	s.Pauses = func(_ context.Context, _ string, from, to float64) ([]media.Pause, error) {
		var pauses []media.Pause
		for _, at := range marks[1:] {
			if at-.5 >= from && at+.5 <= to {
				pauses = append(pauses, media.Pause{Start: at - .5, End: at + .5})
			}
		}
		return pauses, nil
	}
	r, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || len(d.FinalChapters.List) != 100 || *calls > 300 || *calls < 100 || !strings.Contains(r.Message, "0 doubts") {
		t.Fatal(r, err, *calls)
	}
	for i, chapter := range d.FinalChapters.List {
		if math.Abs(chapter.Start-marks[i]) > .15 || chapter.Title != fmt.Sprintf("Chapter %d", i+1) || chapter.Doubt != "" {
			t.Fatalf("chapter %d: %+v", i+1, chapter)
		}
	}
}

func TestOfflineChoice(t *testing.T) {
	d := doc()
	d.Details = &book.Details{Audible: &book.Audible{ASIN: "id"}}
	e := book.Edition{ASIN: "id", Minutes: 2}
	e.Chapters.Seconds = 122
	e.Chapters.List = []book.Chapter{{Title: "Opening"}, {Start: 50, Title: "The Tree"}}
	d.Editions = []book.Edition{e}
	d.Chapters.Origin = "file_joins"
	d.Chapters.List[0].Title = "Track 1"
	d.Chapters.List[1].Title = "Track 2"
	d.Chapters.List[2].Title = "Track 3"
	s := stage()
	s.Listener = nil
	for _, tc := range []struct {
		seconds float64
		origin  string
	}{{122, "edition"}, {122.001, "file_joins"}, {0, "file_joins"}} {
		d.Editions[0].Chapters.Seconds = tc.seconds
		_, err := s.Run(t.Context(), fixture(t), d, false, nil)
		if err != nil || d.FinalChapters.Origin != tc.origin {
			t.Fatal(err, d.FinalChapters)
		}
	}
	d.Chapters = nil
	r, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || !strings.Contains(r.Message, "the edition lists 2") {
		t.Fatal(r, err)
	}
}

func TestShiftedHeading(t *testing.T) {
	d := doc()
	d.Details = &book.Details{Audible: &book.Audible{ASIN: "id"}}
	d.Chapters = nil
	d.Editions = []book.Edition{{ASIN: "id", Chapters: book.EditionChapters{Seconds: 360, List: []book.Chapter{{Title: "Start"}, {Title: "Second Wave", Start: 30}, {Title: "Chapter Six Contiinued", Start: 60}}}}}
	s := stage()
	s.Listener = listener(func(at float64) string {
		if at == 30 {
			return "Second wave The second wave of people"
		}
		if at == 60 {
			return "Chapter six continued"
		}
		return "an unrelated sentence"
	})
	s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) { return nil, nil }
	r, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.Done || d.FinalChapters.List[1].Start != 30 {
		t.Fatal(r, err, d.FinalChapters)
	}
}

func TestJoinNumbers(t *testing.T) {
	d := doc()
	d.Chapters.Origin = "file_joins"
	d.Chapters.List = nil
	for i := range 12 {
		d.Chapters.List = append(d.Chapters.List, book.Chapter{Start: float64(i) * 5, Title: fmt.Sprintf("%02d - Chapter %d - Wintergreen", i+1, i+1)})
	}
	s := stage()
	s.Listener = nil
	_, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || d.FinalChapters.List[9].Title != "Chapter 10 - Wintergreen" || d.FinalChapters.List[9].SourceTitle != "10 - Chapter 10 - Wintergreen" {
		t.Fatal(err, d.FinalChapters)
	}
}

func TestEmbeddedPrefixes(t *testing.T) {
	d := doc()
	d.Chapters.List = []book.Chapter{{Title: "001 Opening"}, {Title: "002 2: The Tree of Knowledge", Start: 30}, {Title: "003 ...Dualistic religions", Start: 60}}
	s := stage()
	s.Listener = nil
	_, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || d.FinalChapters.List[1].Title != "2: The Tree of Knowledge" || d.FinalChapters.List[1].SourceTitle != "002 2: The Tree of Knowledge" {
		t.Fatal(d.FinalChapters, err)
	}
}

func TestGenericAnnouncement(t *testing.T) {
	d := doc()
	d.Details = &book.Details{Title: "Emotional First Aid"}
	d.Chapters.List = []book.Chapter{{Title: "Emotional First Aid - Part 01"}, {Title: "Emotional First Aid - Part 05", Start: 30}, {Title: "Emotional First Aid - Part 06", Start: 60}}
	s := stage()
	s.Listener = listener(func(start float64) string {
		if start == 30 {
			return "Chapter two: Loneliness"
		}
		return "A story begins"
	})
	r, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "2 doubts") || d.FinalChapters.List[1].Title != "Chapter 2" || d.FinalChapters.List[2].Title != d.Chapters.List[2].Title {
		t.Fatal(r, err, d.FinalChapters)
	}
}

func TestLateShortPart(t *testing.T) {
	for _, known := range []bool{true, false} {
		s, d, dir := modelWithAudio(t, []float64{0, 70, 90, 95}, 0)
		d.Chapters = nil
		e := &d.Editions[0].Chapters
		e.Seconds -= 60
		e.List[0].Title = "Opening"
		e.List[1].Start = 10
		e.List[2].Start = 30
		e.List[3].Start = 35
		e.List[2].Title = "Part 1"
		if !known {
			e.List = append(e.List[:1], e.List[2:]...)
		}
		s.Listener = listener(func(at float64) string {
			if math.Abs(at-90) < .2 {
				return "Part one"
			}
			if math.Abs(at-70) < .2 {
				return "Chapter two"
			}
			if math.Abs(at-95) < .2 {
				return "Chapter four"
			}
			return "a sentence"
		})
		_, err := s.Run(t.Context(), dir, d, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		marks := d.FinalChapters.List
		if math.Abs(marks[len(marks)-2].Start-90) > .15 || math.Abs(marks[len(marks)-1].Start-95) > .15 {
			t.Fatal(marks)
		}
	}
}

func TestRemainingPlaceholders(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		d := doc()
		d.Details = &book.Details{Title: "Emotional First Aid"}
		d.Source.Files = []book.SourceFile{{Path: "Part 05.mp3"}}
		d.Chapters.List = []book.Chapter{{Title: "Emotional First Aid - Part 01"}, {Title: "Part 05", Start: 30}, {Title: "Track 8", Start: 60}}
		if mixed {
			d.Chapters.List[2].Title = "Chapter 5"
		}
		s := stage()
		s.Listener = listener(func(at float64) string {
			if at == 60 && mixed {
				return "Chapter five"
			}
			return "a sentence"
		})
		r, err := s.Run(t.Context(), fixture(t), d, false, nil)
		if err != nil || r.Outcome != book.NeedsYou {
			t.Fatal(r, err)
		}
		for i, mark := range d.FinalChapters.List {
			if (mark.Doubt != "") != (i == 0 || mixed && i == 1) {
				t.Fatal(mixed, mark)
			}
		}
	}
}

func TestTitleOnlyShift(t *testing.T) {
	d := doc()
	d.Chapters = nil
	d.Details = &book.Details{Audible: &book.Audible{ASIN: "id"}}
	d.Editions = []book.Edition{{ASIN: "id", Chapters: book.EditionChapters{Seconds: 80, List: []book.Chapter{
		{Title: "Opening"}, {Start: 20, Title: "1. The Flood"}, {Start: 50, Title: "2. The Storm"},
	}}}}
	s := stage()
	s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
		return []media.Pause{{Start: 59, End: 60.45}}, nil
	}
	s.Listener = listener(func(at float64) string {
		switch at {
		case 60:
			return "The Flood"
		case 90:
			return "The Storm"
		}
		return "a sentence"
	})
	r, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil || r.Outcome != book.Done || d.FinalChapters.List[1].Start != 60 || d.FinalChapters.List[2].Start != 90 {
		t.Fatal(err, r, d.FinalChapters)
	}
}

func TestTitleOnlyChoice(t *testing.T) {
	d := doc()
	d.Chapters.List = []book.Chapter{{Title: "Opening"}, {Start: 30, Title: "1. The Flood"}}
	d.Details = &book.Details{Audible: &book.Audible{ASIN: "id"}}
	d.Editions = []book.Edition{{ASIN: "id", Chapters: book.EditionChapters{Seconds: 120, List: []book.Chapter{
		{Title: "Opening"}, {Start: 60, Title: "1. The Storm"},
	}}}}
	for _, numbered := range []bool{false, true} {
		s := stage()
		s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) { return nil, nil }
		s.Listener = listener(func(at float64) string {
			if at == 30 && numbered {
				return "One. The Flood"
			}
			return "The Storm"
		})
		l := locator{Stage: s, ctx: t.Context(), duration: 120, heard: transcripts{Pieces: map[string]string{}}}
		c, err := l.choose(d)
		if err != nil || (c.origin == "embedded") != numbered {
			t.Fatal(err, c)
		}
	}
}

func TestWidePrefersNumber(t *testing.T) {
	s := stage()
	s.Pauses = func(context.Context, string, float64, float64) ([]media.Pause, error) {
		return []media.Pause{{Start: 38, End: 40.45}, {Start: 59, End: 60.45}}, nil
	}
	s.Listener = listener(func(at float64) string {
		switch at {
		case 20, 40:
			return "The Flood"
		case 60:
			return "Four. The Flud"
		}
		return "a sentence"
	})
	l := locator{Stage: s, ctx: t.Context(), duration: 120, upper: 120, heard: transcripts{Pieces: map[string]string{}}}
	f, err := l.wide(20, 40, ParseHeading("4. The Flood"))
	if err != nil || f.Start != 60 || !f.numbered {
		t.Fatal(err, f)
	}
}
