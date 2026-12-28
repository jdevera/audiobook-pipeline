package journal

import (
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func TestLine(t *testing.T) {
	a := time.Date(2026, 12, 26, 10, 9, 23, 0, time.Local)
	for _, c := range []struct {
		e    Event
		want string
	}{
		{Event{a, book.Transform, "done", "joined 14 MP3s, 64k mono,\n14 file marks", "me"}, "2026-12-26 10:09  020 TRANSFORM  done       joined 14 MP3s, 64k mono, 14 file marks"},
		{Event{a.Add(time.Minute), book.Match, "NEEDS YOU", "US and UK editions both fit", "me"}, "2026-12-26 10:10  040 MATCH      NEEDS YOU  US and UK editions both fit"},
	} {
		if c.e.Line() != c.want {
			t.Fatal(c.e.Line())
		}
	}
}
