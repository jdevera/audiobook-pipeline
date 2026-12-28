package transform

import (
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

type Limits struct {
	MonoMin, MonoMax, StereoMin, StereoMax int
	MonoShare                              float64
}
type Plan struct {
	Kind        string
	Target      media.Target
	mono, total float64
	threshold   float64
}

func DefaultLimits() Limits { return Limits{64, 96, 64, 128, .90} }
func MakePlan(f []book.SourceFile, l Limits) Plan {
	if l == (Limits{}) {
		l = DefaultLimits()
	}
	if len(f) == 0 {
		return Plan{}
	}
	first := f[0]
	matching := first.Codec == "aac"
	var mono, total float64
	for _, file := range f {
		total += file.Duration
		if file.Channels == 1 {
			mono += file.Duration
		}
		if file.Codec != "aac" || file.Profile != first.Profile || file.Channels != first.Channels || file.SampleRate != first.SampleRate {
			matching = false
		}
	}
	if matching {
		if len(f) == 1 {
			return Plan{Kind: "keep"}
		}
		if first.Profile == "LC" || first.Profile == "HE-AAC" {
			return Plan{Kind: "copy"}
		}
	}
	channels, low, high := 2, l.StereoMin, l.StereoMax
	if mono >= total*l.MonoShare {
		channels, low, high = 1, l.MonoMin, l.MonoMax
	}
	tg := media.Target{Channels: channels}
	for _, file := range f {
		if file.Channels == channels || channels == 2 && file.Channels > 2 {
			tg.BitrateK = max(tg.BitrateK, file.BitrateK)
			tg.SampleRate = max(tg.SampleRate, file.SampleRate)
		}
	}
	if tg.SampleRate == 0 {
		tg.SampleRate = first.SampleRate
	}
	tg.SampleRate = min(48000, tg.SampleRate)
	tg.BitrateK = min(high, max(low, tg.BitrateK))
	return Plan{Kind: "encode", Target: tg, mono: mono, total: total, threshold: l.MonoShare}
}
