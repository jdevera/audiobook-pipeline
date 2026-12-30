package review

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type Answer struct {
	Action, Field, Value string
	Mark                 int
	Cover                []byte
}

func (a Answer) Apply(ctx context.Context, s service.Service, d service.Detail) error {
	q := Ask(d, false)
	if d.Book.Status != book.NeedsApproval || !q.Offers(a.Action) {
		return fmt.Errorf("cannot %s for this book", a.Action)
	}
	id := d.Book.ID
	switch a.Action {
	case "artwork":
		for _, art := range q.Artwork {
			if art.Value == a.Value {
				return s.Set(ctx, id, "cover", art.Cover.File)
			}
		}
		return errors.New("choose a cover from the list")
	case "generate":
		data, err := a.GeneratedCover(d)
		if err != nil {
			return err
		}
		return s.SetCover(ctx, id, data)
	case "yes":
		if d.Book.Stage == book.Match && d.Document.Details.Cover == nil && a.Value == "" {
			return errors.New("add a cover before accepting this book")
		}
		if d.Book.Stage == book.Match && a.Value != "" {
			return s.Set(ctx, id, "approved_edition", a.Value)
		}
		return s.Approve(ctx, id, d.Book.Stage)
	case "retry":
		return s.RunFrom(ctx, id, 0)
	case "keep", "replace":
		return s.Set(ctx, id, "duplicate", a.Action)
	case "order":
		return s.Set(ctx, id, "order", a.Value)
	case "none":
		return s.Set(ctx, id, "edition", "none")
	case "edition":
		value := strings.TrimSpace(a.Value)
		if n, err := strconv.Atoi(value); err == nil && len(value) < 10 {
			if n < 1 || n > len(d.Document.Editions) {
				return errors.New("choose an edition from the list")
			}
			e := d.Document.Editions[n-1]
			value = e.ASIN + ":" + e.Store
		}
		if value == "" {
			return errors.New("give an edition number, link or ID")
		}
		return s.Set(ctx, id, "edition", value)
	case "set":
		if !slices.Contains(q.Fields, a.Field) {
			return errors.New("choose a field from the list")
		}
		if a.Field == "cover" {
			return s.SetCover(ctx, id, a.Cover)
		}
		return s.Set(ctx, id, a.Field, a.Value)
	case "move", "rename", "edit":
		draft, err := a.ChapterDraft(d)
		if err != nil {
			return err
		}
		return draft.Apply(ctx, s, d)
	}
	return fmt.Errorf("unknown answer %q", a.Action)
}

func (a Answer) ChapterDraft(d service.Detail) (ChapterDraft, error) {
	var draft ChapterDraft
	if d.Document == nil || !Ask(d, false).Offers(a.Action) {
		return draft, errors.New("no chapter list to edit")
	}
	text := a.Value
	var marks []book.Chapter
	if d.Document.FinalChapters != nil {
		for _, c := range d.Document.FinalChapters.List {
			marks = append(marks, c.Chapter)
		}
	}
	before := chapters.Format(marks)
	if a.Action != "edit" {
		if a.Mark < 1 || a.Mark > len(marks) {
			return draft, errors.New("choose a chapter number from the list")
		}
		m := &marks[a.Mark-1]
		if a.Action == "move" {
			parsed, err := chapters.ParseFile([]byte(a.Value + " " + m.Title))
			if err != nil || len(parsed) != 1 {
				return draft, errors.New("use a time such as 00:01:23.456")
			}
			m.Start = parsed[0].Start
		} else {
			m.Title = strings.TrimSpace(a.Value)
			if m.Title == "" || strings.ContainsAny(m.Title, "\n\r") {
				return draft, errors.New("give a chapter title on one line")
			}
		}
		text = chapters.Format(marks)
	}
	var duration float64
	if d.Document.Audio != nil {
		duration = d.Document.Audio.Duration
	}
	list, err := chapters.ValidateList(text, duration)
	if err != nil {
		return draft, err
	}
	draft.Text = chapters.Format(list)
	if before == draft.Text {
		return draft, errors.New("nothing changed")
	}
	draft.Removed = changedLines(before, draft.Text)
	draft.Added = changedLines(draft.Text, before)
	return draft, nil
}

type ChapterDraft struct {
	Text    string   `json:"-"`
	Removed []string `json:"removed"`
	Added   []string `json:"added"`
}

func changedLines(from, to string) []string {
	keep := map[string]bool{}
	for line := range strings.SplitSeq(to, "\n") {
		keep[line] = true
	}
	var changes []string
	for line := range strings.SplitSeq(from, "\n") {
		if !keep[line] {
			changes = append(changes, line)
		}
	}
	return changes
}

func (draft ChapterDraft) Question() Question {
	q := Question{Question: "Apply these chapter changes?", Choices: []Choice{{"y", "apply", "Apply and continue"}, {"e", "edit", "Edit again"}, {"d", "discard", "Discard changes"}}}
	for _, line := range draft.Removed {
		q.Notes = append(q.Notes, "− "+line)
	}
	for _, line := range draft.Added {
		q.Notes = append(q.Notes, "+ "+line)
	}
	return q
}

func (draft ChapterDraft) Apply(ctx context.Context, s service.Service, d service.Detail) error {
	if d.Book.Stage == book.ChaptersStage {
		return s.Set(ctx, d.Book.ID, "approved_chapters", draft.Text)
	}
	return s.SetChapters(ctx, d.Book.ID, draft.Text)
}
