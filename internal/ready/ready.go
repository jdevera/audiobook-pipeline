package ready

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type Stage struct {
	Store *store.Store
	Tools media.Tools
}

func (Stage) Number() book.Stage { return book.Ready }
func (Stage) Inputs(d *book.Document) string {
	data, _ := json.Marshal(struct {
		Rules                         int
		Audio                         *book.Audio
		Details                       *book.Details
		Chapters                      *book.FinalChapters
		Edition, FileUnder, Duplicate string
	}{1, d.Audio, d.Details, d.FinalChapters, d.Corrections["edition"].Value, d.Corrections["file_under"].Value, d.Corrections["duplicate"].Value})
	return string(data)
}

func names(v *book.Details, role string) []string {
	var out []string
	for _, c := range v.Credits {
		if c.Role == role && strings.TrimSpace(c.Name) != "" {
			out = append(out, c.Name)
		}
	}
	return out
}

func equalNames(a, b []string) bool { return slices.EqualFunc(a, b, strings.EqualFold) }
func same(a, b *book.Document) bool {
	if a.Details == nil || b.Details == nil {
		return false
	}
	x, y := a.Details, b.Details
	if x.Audible != nil && y.Audible != nil && *x.Audible == *y.Audible {
		return true
	}
	return a.Audio != nil && b.Audio != nil && a.Audio.Duration > 0 && math.Abs(a.Audio.Duration-b.Audio.Duration) <= a.Audio.Duration*.01 && strings.EqualFold(x.Title, y.Title) && equalNames(names(x, "author"), names(y, "author")) && equalNames(names(x, "narrator"), names(y, "narrator"))
}

func matchProblems(dir string, d *book.Document) []string {
	var problems []string
	v := d.Details
	if v == nil {
		v = &book.Details{}
	}
	if strings.TrimSpace(v.Title) == "" {
		problems = append(problems, "no title")
	}
	authors := names(v, "author")
	if len(authors) == 0 {
		problems = append(problems, "no author")
	}
	if len(names(v, "narrator")) == 0 {
		problems = append(problems, "no narrator")
	}
	if strings.TrimSpace(v.Language) == "" {
		problems = append(problems, "no language")
	}
	if (v.Audible == nil || v.Audible.ASIN == "" || v.Audible.Store == "") && d.Corrections["edition"].Value != "none" {
		problems = append(problems, "no edition")
	}
	if v.FileUnder == "" || !slices.Contains(authors, v.FileUnder) && d.Corrections["file_under"].Value != v.FileUnder {
		problems = append(problems, "invalid file_under")
	}
	if v.Cover == nil || !filepath.IsLocal(v.Cover.File) {
		problems = append(problems, "no cover")
	} else {
		raw, err := os.ReadFile(filepath.Join(dir, v.Cover.File))
		if err == nil {
			_, _, _, _, err = media.RepairImage(raw)
		}
		if err != nil {
			problems = append(problems, "unreadable cover")
		}
	}
	return problems
}

func chapterProblems(v *book.FinalChapters, duration float64) []string {
	if v == nil || len(v.List) == 0 {
		return []string{"no chapters"}
	}
	var issues []string
	if v.List[0].Start != 0 {
		issues = append(issues, "chapters must start at 0")
	}
	for i, c := range v.List {
		if i > 0 && c.Start <= v.List[i-1].Start {
			issues = append(issues, "chapters must increase")
			break
		}
	}
	for _, c := range v.List {
		if c.Start < 0 || c.Start >= duration {
			issues = append(issues, "chapter outside the book")
			break
		}
	}
	return issues
}

func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	done, err := s.Store.StageInputs(ctx, d.ID)
	if err != nil {
		return book.Result{}, err
	}
	var issues []string
	info, err := s.Tools.Probe(ctx, filepath.Join(dir, "book.m4b"))
	if ctx.Err() != nil {
		return book.Result{}, ctx.Err()
	}
	if err != nil || info.Duration <= 0 || d.Audio == nil || d.Audio.File != "book.m4b" {
		issues = append(issues, "unreadable book.m4b (fix in 020 Transform)")
	}
	for _, group := range []struct {
		stage    book.Stage
		problems []string
		label    string
	}{
		{book.Match, matchProblems(dir, d), "040 Match"},
		{book.ChaptersStage, chapterProblems(d.FinalChapters, info.Duration), "050 Chapters"},
	} {
		if _, ok := done[group.stage]; !ok {
			group.problems = append(group.problems, "approval missing")
		}
		if len(group.problems) > 0 {
			issues = append(issues, strings.Join(group.problems, "; ")+" (fix in "+group.label+")")
		}
	}
	docs, err := s.Store.DuplicateCandidates(ctx)
	if err != nil {
		return book.Result{}, err
	}
	answer := d.Corrections["duplicate"].Value
	for _, old := range docs {
		if old.ID != d.ID && same(d, old) && answer == "replace" {
			status, err := s.Store.Status(ctx, old.ID)
			if err != nil {
				return book.Result{}, err
			}
			if status != book.Imported {
				issues = append(issues, "already in the library: "+old.ID+" is still being checked. Wait for it to finish before replacing it.")
				continue
			}
			if err = s.Store.CheckImport(ctx, old.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
				issues = append(issues, "library file changed: "+err.Error())
			} else if err = s.Store.Replace(ctx, d.ID, old.ID); err != nil {
				return book.Result{}, err
			}
		}
		if old.ID != d.ID && same(d, old) && answer != "keep" && answer != "replace" {
			issues = append(issues, fmt.Sprintf("already in the library: %s %s. Keep both recordings or replace the old one?", old.ID, old.Details.Title))
		}
	}
	if len(issues) > 0 {
		msg := strings.Join(issues, "; ")
		if !strings.HasPrefix(msg, "already in the library:") {
			msg = "not ready: " + msg
		}
		return book.Result{Outcome: book.NeedsYou, Message: msg}, nil
	}
	return book.Result{Outcome: book.Done, Message: "ready"}, nil
}
