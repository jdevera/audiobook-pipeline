package chapters

import (
	"context"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

func TestPartAndChapter(t *testing.T) {
	for _, tc := range []struct {
		name, heard  string
		pause, split bool
	}{
		{"clear", "Part two Self Expression Chapter three", true, true},
		{"continuous", "Part two Self Expression Chapter three", false, true},
		{"incomplete", "Part two Self Expression Chapter", false, false},
		{"prose", "In part two we discussed chapter three", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := doc()
			d.Chapters.Origin = "file_joins"
			d.Chapters.List = []book.Chapter{{Title: "Chapter 2"}, {Title: "Track 2", Start: 30}, {Title: "Chapter 4", Start: 60}}
			s := stage()
			s.Pauses = func(_ context.Context, _ string, from, to float64) ([]media.Pause, error) {
				if tc.pause && from >= 30 && from < 33 && to > 33.5 {
					return []media.Pause{{Start: 33, End: 33.5}}, nil
				}
				return nil, nil
			}
			s.Listener = listener(func(at float64) string {
				if at == 30 {
					return tc.heard
				}
				if at > 33 && at < 34 && tc.pause {
					return "Chapter three. The title."
				}
				return "a sentence"
			})
			_, err := s.Run(t.Context(), fixture(t), d, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			got := d.FinalChapters.List
			if !tc.split {
				if len(got) != 3 || tc.name == "incomplete" && !strings.Contains(got[1].Doubt, "chapter") {
					t.Fatal(got)
				}
				return
			}
			if len(got) != 4 || got[1].Title != "Part 2 · Self Expression" || got[2].Title != "Chapter 3" || got[2].Start <= 30 || got[2].Start >= 60 {
				t.Fatal(got)
			}
			if tc.pause && got[2].Start != 33.25 || !tc.pause && got[2].Doubt == "" {
				t.Fatal(got[2])
			}
		})
	}
}
