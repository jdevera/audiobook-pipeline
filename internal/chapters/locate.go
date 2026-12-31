package chapters

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/speech"
)

type found struct {
	Start, Lead, Score float64
	Heard              string
	numbered, clipped  bool
}

func (f found) complete() bool {
	return f.Score >= .6 && !f.clipped
}

func (f found) betterThan(other found) bool {
	if f.complete() != other.complete() {
		return f.complete()
	}
	return f.Score >= .6 && f.Score > other.Score
}

const transcriptVersion = 1

type transcripts struct {
	Version        int `json:"version"`
	Size, Modified int64
	Duration       float64
	Pieces         map[string]string
	Retried        map[string]bool
	Timed          map[string][]speech.Word `json:",omitempty"`
}

type locator struct {
	Stage
	note         func(string)
	live         func(string)
	phase        string
	candidates   []candidate
	ctx          context.Context
	path, cache  string
	duration     float64
	lower, upper float64
	heard        transcripts
}

type listeningError struct{ error }

func (l *locator) load() error {
	if !l.listening() {
		return nil
	}
	info, err := os.Stat(l.path)
	if err != nil {
		return err
	}
	l.cache = filepath.Join(filepath.Dir(l.path), "gathered", "heard.json")
	raw, err := os.ReadFile(l.cache)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var old transcripts
	if json.Unmarshal(raw, &old) == nil && (old.Version == 0 || old.Version == transcriptVersion) &&
		old.Size == info.Size() && old.Modified == info.ModTime().UnixNano() && old.Duration == l.duration && old.Pieces != nil {
		l.heard = old
		if old.Version == 0 {
			// The original unversioned cache has the same fields as version 1.
			l.heard.Version = transcriptVersion
			return l.saveTranscripts()
		}
		return nil
	}
	l.heard = transcripts{Version: transcriptVersion, Size: info.Size(), Modified: info.ModTime().UnixNano(), Duration: l.duration, Pieces: map[string]string{}, Retried: map[string]bool{}}
	return files.MkdirAll(filepath.Dir(l.cache))
}

func (l *locator) saveTranscripts() error {
	data, err := json.Marshal(l.heard)
	if err != nil {
		return err
	}
	return book.WriteFile(l.cache, data)
}

func (l *locator) open() error {
	var err error
	if l.Open != nil {
		l.Listener, err = l.Open(l.ctx, l.note, l.live)
		if err != nil {
			return listeningError{err}
		}
		l.Open = nil
		if l.live != nil && l.phase != "" {
			l.live(l.phase)
		}
	}
	return nil
}

func (l *locator) listen(start float64, h Heading) (found, error) {
	f := found{Start: start}
	if !l.listening() || h.Silent {
		return f, nil
	}
	const seconds = 8
	key := strconv.FormatFloat(start, 'f', -1, 64) + "/8"
	text, ok := l.heard.Pieces[key]
	if !ok || text == "" && !l.heard.Retried[key] {
		var err error
		if err = l.open(); err != nil {
			return f, err
		}
		text, err = l.Listener.Listen(l.ctx, l.path, start, seconds)
		if err == nil && text == "" {
			text, err = l.Listener.Listen(l.ctx, l.path, start, 25)
			if err == nil && text == "" {
				if l.heard.Retried == nil {
					l.heard.Retried = map[string]bool{}
				}
				l.heard.Retried[key] = true
			}
		}
		if err != nil {
			return f, err
		}
		l.heard.Pieces[key] = text
		if l.cache != "" {
			if err = l.saveTranscripts(); err != nil {
				return f, err
			}
		}
	}
	f.Heard = text
	score, word, numbered := hear(text, h)
	if word == 0 {
		f.Score = score
		f.numbered = numbered && score >= .6
		f.clipped = h.Number != 0 && !numbered && score >= .6
	}
	return f, nil
}

func position(p media.Pause) float64 {
	if p.End-p.Start < .6 {
		return (p.Start + p.End) / 2
	}
	return p.End - .45
}

func (l *locator) bounds(list []book.Chapter, i int, offset float64) {
	l.lower, l.upper = 0, l.duration
	if i > 0 {
		l.lower = list[i-1].Start
	}
	if i+1 < len(list) {
		l.upper = min(l.upper, list[i+1].Start+offset)
	}
}

func (l *locator) nearby(from, to float64) ([]media.Pause, error) {
	if l.upper > 0 {
		from, to = max(from, l.lower), min(to, l.upper)
	}
	if to <= from {
		return nil, nil
	}
	pauses, err := l.Pauses(l.ctx, l.path, from, to)
	return slices.DeleteFunc(pauses, func(p media.Pause) bool {
		return position(p) <= from || position(p) >= to || p.End >= to
	}), err
}

func (l *locator) near(at float64, h Heading, fixed bool) (found, error) {
	original, err := l.listen(at, h)
	if err != nil || at == 0 {
		return original, err
	}
	pauses, err := l.nearby(max(0, at-6), min(l.duration, at+10))
	if err != nil {
		return original, err
	}
	slices.SortStableFunc(pauses, func(a, b media.Pause) int {
		return cmp.Compare(math.Abs(a.End-at), math.Abs(b.End-at))
	})
	good := false
	for _, p := range pauses {
		lead := p.End - at
		if !fixed && original.Score >= .6 && p.Start <= at && lead > 1.5+1e-8 {
			original.Start = position(p)
			original.Lead = p.End - original.Start
			if original.clipped {
				f, err := l.listen(original.Start, h)
				if err != nil {
					return original, err
				}
				if f.numbered {
					f.Lead = original.Lead
					return f, nil
				}
			}
			return original, nil
		}
		if lead >= .15-1e-8 && lead <= 1.5+1e-8 {
			original.Lead = lead
			good = true
			break
		}
	}
	if fixed || original.complete() && (good || len(pauses) == 0) {
		return original, nil
	}
	if original.clipped {
		for _, p := range pauses {
			if p.End > at {
				continue
			}
			f, err := l.listen(position(p), h)
			if err != nil {
				return original, err
			}
			if f.numbered {
				f.Lead = p.End - f.Start
				return f, nil
			}
		}
		return original, nil
	}
	best := original
	best.Score = 0
	longest := 0.0
	for i, p := range pauses {
		if math.Abs(p.End-at) <= 4 && p.End-p.Start > longest {
			longest = p.End - p.Start
			if original.Score < .6 && (!good || !l.listening() || h.Silent) {
				original.Start = position(p)
				original.Lead = p.End - original.Start
			}
		}
		if i >= 8 || !l.listening() || h.Silent {
			continue
		}
		f, err := l.listen(position(p), h)
		if err != nil {
			return f, err
		}
		if f.betterThan(best) {
			f.Lead = p.End - f.Start
			best = f
			if f.complete() && f.Score == 1 {
				break
			}
		}
	}
	if best.Score >= .6 {
		return best, nil
	}
	if original.Score >= .6 && len(pauses) > 0 {
		original.Lead = pauses[0].End - at
	}
	return original, nil
}
