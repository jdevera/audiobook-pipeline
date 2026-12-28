package chapters

import (
	"fmt"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func (l *locator) progress(msg string) {
	if l.live != nil && msg != l.phase {
		l.phase = msg
		l.live(msg)
	}
}

func (l *locator) comparing() {
	if l.live == nil {
		return
	}
	var counts []string
	for _, c := range l.candidates {
		counts = append(counts, fmt.Sprintf("%s %d/%d", SourceName(c.origin), c.checked, c.samples))
	}
	l.progress("comparing headings · " + strings.Join(counts, " · "))
}

func (l *locator) checking(result *book.FinalChapters, total, moved int) {
	if l.live == nil {
		return
	}
	doubts := 0
	for _, mark := range result.List {
		if mark.Doubt != "" {
			doubts++
		}
	}
	l.progress(fmt.Sprintf("checking %s · %d/%d marks · %d moved · %d doubts", SourceName(result.Origin), len(result.List), total, moved, doubts))
}
