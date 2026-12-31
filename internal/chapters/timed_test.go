package chapters

import (
	"context"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/speech"
)

type timedFixture map[float64][]speech.Word

func (f timedFixture) Listen(context.Context, string, float64, float64) (string, error) {
	return "", nil
}
func (f timedFixture) ListenTimed(_ context.Context, _ string, start, _ float64) ([]speech.Word, error) {
	return f[start], nil
}

type shortOpening struct{ timedFixture }

func (f shortOpening) ListenTimed(ctx context.Context, path string, start, seconds float64) ([]speech.Word, error) {
	if start == 0 && seconds == 15 {
		return []speech.Word{{Start: 1, Text: "Presented"}, {Start: 2, Text: "by"}}, nil
	}
	return f.timedFixture.ListenTimed(ctx, path, start, seconds)
}

func TestTimedHeadings(t *testing.T) {
	d := doc()
	d.Chapters.Origin = "file_joins"
	d.Chapters.List = []book.Chapter{{Title: "001"}, {Title: "002", Start: 30}, {Title: "003", Start: 60}}
	s := stage()
	s.Listener = shortOpening{timedFixture{
		0:  {{Start: 1, Text: "Presented"}, {Start: 15, Text: "Part"}, {Start: 16, Text: "one"}, {Start: 17, Text: "Arrival."}},
		30: {{Start: 31, Text: "Chapter"}, {Start: 32, Text: "1."}, {Start: 33, Text: "A"}, {Start: 34, Text: "journey."}, {Start: 37, Text: "Once"}},
		60: {{Start: 61, Text: "The"}, {Start: 62, Text: "End."}},
	}}
	s.Pauses = func(_ context.Context, _ string, from, to float64) ([]media.Pause, error) {
		if from != 0 && to-from != 15 {
			t.Fatalf("expected a 15 second clip, got %g", to-from)
		}
		if from == 0 {
			return []media.Pause{{Start: 11, End: 15.2}}, nil
		}
		return []media.Pause{{Start: from, End: from + 1.2}, {Start: from + 4, End: from + 7}}, nil
	}
	_, err := s.Run(t.Context(), fixture(t), d, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d.ChapterSettings.ClipSeconds != 15 || d.ChapterSettings.RetrySeconds != 22 {
		t.Fatal(d.ChapterSettings)
	}
	got := d.FinalChapters.List
	if len(got) != 4 || got[0].Title != "Opening Credits" || got[1].Title != "Part 1 · Arrival" || got[2].Title != "Chapter 1 · A Journey" || got[2].Start != 30.75 || got[3].Title != "Closing Credits" {
		t.Fatal(got)
	}
}

func TestChapterSettings(t *testing.T) {
	d := doc()
	d.Chapters.Origin = "file_joins"
	d.Chapters.List = []book.Chapter{{Title: "001"}, {Title: "002", Start: 30}, {Title: "003", Start: 60}}
	s := stage()
	s.Settings = book.ChapterSettings{ClipSeconds: 18, TitlePauseSeconds: 1.8}
	d.ChapterOverride = &book.ChapterSettings{ClipSeconds: 20, TitlePauseSeconds: 1.2}
	s.Listener = timedFixture{
		0:  {{Start: 1, Text: "Presented"}, {Start: 15, Text: "Part"}, {Start: 16, Text: "one"}, {Start: 17, Text: "Arrival."}},
		30: {{Start: 31, Text: "Chapter"}, {Start: 32, Text: "1."}, {Start: 33, Text: "Journey"}, {Start: 36, Text: "Once"}},
		60: {{Start: 61, Text: "The"}, {Start: 62, Text: "End."}},
	}
	s.Pauses = func(_ context.Context, _ string, from, to float64) ([]media.Pause, error) {
		if to-from != 20 {
			t.Fatalf("clip length %g", to-from)
		}
		if from == 0 {
			return []media.Pause{{Start: 11, End: 15.2}}, nil
		}
		return []media.Pause{{Start: from, End: from + 1.2}, {Start: from + 4, End: from + 5.5}}, nil
	}
	if _, err := s.Run(t.Context(), fixture(t), d, false, nil); err != nil {
		t.Fatal(err)
	}
	if d.FinalChapters.List[2].Title != "Chapter 1 · Journey" || d.ChapterSettings.ClipSeconds != d.ChapterOverride.ClipSeconds || d.ChapterSettings.TitlePauseSeconds != d.ChapterOverride.TitlePauseSeconds {
		t.Fatal(d.FinalChapters, d.ChapterSettings)
	}
	d.ChapterOverride = nil
	if _, err := s.Run(t.Context(), fixture(t), d, true, nil); err != nil {
		t.Fatal(err)
	}
	if d.ChapterSettings.ClipSeconds != 20 {
		t.Fatal(d.ChapterSettings)
	}
}
