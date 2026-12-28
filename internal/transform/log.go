package transform

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func (s *Stage) Start(ctx context.Context, d *book.Document, approved bool) (string, error) {
	s.encoder = ""
	if approved && d.Audio != nil && d.Audio.File == "book.m4b.partial" && d.Chapters != nil {
		return "accepting the checked M4B", nil
	}
	files := playable(d)
	if len(files) == 0 {
		return "", nil
	}
	plan := MakePlan(files, s.Limits)
	msg := describe(files)
	switch plan.Kind {
	case "keep":
		return msg + " → M4B, keeping the audio as it is", nil
	case "copy":
		return msg + " → M4B, joining compatible AAC without re-encoding", nil
	}
	encoder, err := s.Tools.PickEncoder(ctx)
	if err != nil {
		return "", err
	}
	s.encoder = encoder
	layout, comparison := "mono", "at least"
	if plan.Target.Channels == 2 {
		layout, comparison = "stereo", "below"
	}
	reason := "no duration reported"
	if plan.total > 0 {
		reason = fmt.Sprintf("%g%% of playing time is mono, %s the %g%% threshold", math.Round(1000*plan.mono/plan.total)/10, comparison, 100*plan.threshold)
	}
	return fmt.Sprintf("%s → M4B, %s at %d kbit/s %s (%s). Long books can take a while.",
		msg, encoder, plan.Target.BitrateK, layout, reason), nil
}

func describe(files []book.SourceFile) string {
	var duration float64
	var low, high int
	var layouts []string
	for _, f := range files {
		duration += f.Duration
		if f.BitrateK > 0 {
			if low == 0 || f.BitrateK < low {
				low = f.BitrateK
			}
			high = max(high, f.BitrateK)
		}
		layout := fmt.Sprintf("%d channels", f.Channels)
		switch f.Channels {
		case 1:
			layout = "mono"
		case 2:
			layout = "stereo"
		}
		if !slices.Contains(layouts, layout) {
			layouts = append(layouts, layout)
		}
	}
	rate := "unknown bitrate"
	if low > 0 {
		rate = fmt.Sprintf("%d kbit/s", low)
		if low != high {
			rate = fmt.Sprintf("%d–%d kbit/s", low, high)
		}
	}
	return fmt.Sprintf("%s, %s, %s, %s", book.FileCount(files), book.Duration(duration), rate, strings.Join(layouts, " and "))
}

func size(bytes int64) string {
	switch {
	case bytes >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
	default:
		return fmt.Sprintf("%.1f KiB", float64(bytes)/(1<<10))
	}
}
