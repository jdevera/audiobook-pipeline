package check

import (
	"slices"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func TestLibraryInvariants(t *testing.T) {
	d := book.LibraryDocument{
		Details: book.Details{Title: "Book"},
		Audio:   book.Audio{Duration: 10},
		FinalChapters: book.FinalChapters{List: []book.FinalChapter{
			{Chapter: book.Chapter{Start: 5, Title: "One"}},
		}},
	}
	issues := invariants(&d)
	for _, want := range []string{"no sort title", "chapters must start at 0"} {
		if !slices.Contains(issues, want) {
			t.Fatal(issues)
		}
	}
}
