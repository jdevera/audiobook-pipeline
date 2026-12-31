package transform

import (
	"fmt"
	"math"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/media"
)

type progress struct {
	start, last     time.Time
	tracks          int
	total, previous float64
	stable          int
	report          func(string)
}

func clock(seconds float64) string {
	n := int64(math.Round(seconds))
	return fmt.Sprintf("%02d:%02d:%02d", n/3600, n/60%60, n%60)
}

func (p *progress) update(now time.Time, v media.Progress) {
	if !v.Finalizing && now.Sub(p.last) < 5*time.Second {
		return
	}
	elapsed := now.Sub(p.start)
	if v.Finalizing {
		p.report(fmt.Sprintf("finalizing M4B with %s of audio, %s elapsed", clock(v.Seconds), elapsed.Round(time.Second)))
		return
	}
	msg := fmt.Sprintf("track %d/%d at %s", v.Track, p.tracks, clock(v.Seconds))
	if p.total > 0 {
		percent := min(99, int(100*v.Seconds/p.total))
		msg += fmt.Sprintf(" / %s (%d%%)", clock(p.total), percent)
	}
	msg += fmt.Sprintf(", %s elapsed", elapsed.Round(time.Second))
	if !p.last.IsZero() && v.Seconds > 0 && elapsed > 0 {
		rate := (v.Seconds - p.previous) / now.Sub(p.last).Seconds()
		average := v.Seconds / elapsed.Seconds()
		if math.Abs(rate-average) <= average*.2 {
			p.stable++
		} else {
			p.stable = 0
		}
		if elapsed >= 30*time.Second && p.stable >= 3 && p.total > v.Seconds {
			left := time.Duration((p.total - v.Seconds) / average * float64(time.Second)).Round(5 * time.Second)
			if left > 0 {
				msg += ", about " + left.String() + " left"
			}
		}
	}
	p.last, p.previous = now, v.Seconds
	p.report(msg)
}
