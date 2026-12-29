package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/review"
)

func TestReviewMenu(t *testing.T) {
	q := review.Question{Question: "Are the chapters right?", Choices: []review.Choice{{Key: "y", Label: "Accept all 46 chapters"}, {Key: "s", Label: "Skip"}}}
	var plain, styled strings.Builder
	if err := printQuestion(&plain, q, display{}); err != nil {
		t.Fatal(err)
	}
	if err := printQuestion(&styled, q, display{color: true}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.String(), "\x1b") || !strings.Contains(plain.String(), "[y] Accept all 46 chapters") || !strings.Contains(styled.String(), "\x1b[") {
		t.Fatal(plain.String(), styled.String())
	}
}

func TestPlaybackClock(t *testing.T) {
	for _, tc := range []struct {
		mark    float64
		elapsed time.Duration
		want    string
	}{
		{30, 0, "3.0 s before the mark"},
		{30, 3 * time.Second, "At the mark"},
		{30, 4 * time.Second, "1.0 s after the mark"},
		{0, 0, "At the mark"},
		{1.5, 500 * time.Millisecond, "1.0 s before the mark"},
	} {
		if got := playbackPosition(tc.mark, tc.elapsed); got != tc.want {
			t.Errorf("%v: %s", tc, got)
		}
	}
}
