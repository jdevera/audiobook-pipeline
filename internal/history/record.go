package history

import (
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

type Phase struct {
	Status   string  `json:"status"`
	Seconds  float64 `json:"elapsed_seconds"`
	Input    any     `json:"input,omitempty"`
	Result   any     `json:"result,omitempty"`
	Decision string  `json:"decision,omitempty"`
	Summary  string  `json:"summary,omitempty"`
}

type Record struct {
	Version int               `json:"version"`
	ID      string            `json:"id"`
	Title   string            `json:"title_guess"`
	Stages  map[string]*Phase `json:"stages"`
	Covers  []string          `json:"covers,omitempty"`
}

func Build(d *book.Document, events []journal.Event, diffs []book.Difference) Record {
	rec := Record{Version: 1, ID: d.ID, Title: d.TitleGuess, Stages: map[string]*Phase{}}
	starts := map[book.Stage]time.Time{}
	for _, event := range events {
		name := strings.ToLower(event.Stage.Label())
		if name == "" {
			continue
		}
		phase := rec.Stages[name]
		if phase == nil {
			phase = &Phase{Status: "waiting"}
			rec.Stages[name] = phase
		}
		switch event.Kind {
		case "started", "rechecking", "finalizing":
			starts[event.Stage] = event.At
			phase.Status = "running"
		case "done", "NEEDS YOU", "failed", "cancelled":
			if start := starts[event.Stage]; !start.IsZero() {
				phase.Seconds += event.At.Sub(start).Seconds()
				delete(starts, event.Stage)
			}
			phase.Status = event.Kind
			if event.Kind == "done" {
				phase.Status = "passed"
			}
			phase.Summary = event.Message
		case "approved", "corrected":
			phase.Decision = event.Message
		}
	}
	for stage, start := range starts {
		rec.Stages[strings.ToLower(stage.Label())].Seconds += time.Since(start).Seconds()
	}
	for name, p := range rec.Stages {
		switch name {
		case "intake":
			p.Input = map[string]any{"mode": d.Source.Mode, "credentials": d.Credentials}
			p.Result = map[string]any{"files": d.Source.Files, "tags": d.Source.Tags, "covers": d.Source.Covers}
		case "transform":
			p.Input = map[string]any{"files": len(d.Source.Files)}
			p.Result = d.Audio
		case "gather":
			p.Input = map[string]any{"title": d.TitleGuess, "author": d.Source.Tags.Author}
			p.Result = map[string]any{"editions": d.Editions}
		case "match":
			p.Input = d.Source.Tags
			p.Result = d.Details
		case "chapters":
			var edition *book.EditionChapters
			if d.Details != nil && d.Details.Audible != nil {
				for _, e := range d.Editions {
					if e.ASIN == d.Details.Audible.ASIN && e.Store == d.Details.Audible.Store {
						edition = &e.Chapters
						break
					}
				}
			}
			p.Input = map[string]any{"file_marks": d.Chapters, "edition_marks": edition, "settings": d.ChapterSettings}
			p.Result = d.FinalChapters
		case "ready":
			p.Input = map[string]any{"duplicate": d.Corrections["duplicate"].Value}
		case "embed":
			if d.Details != nil {
				p.Result = map[string]any{"cover": d.Details.Cover, "credits": d.Details.Credits}
			}
		case "import":
			p.Result = map[string]any{"metadata": "audiobook.json", "summary": p.Summary}
		case "publish":
			if diffs == nil {
				diffs = []book.Difference{}
			}
			p.Result = map[string]any{"differences": diffs}
		}
	}
	return rec
}
