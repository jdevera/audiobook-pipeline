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
	case "yes":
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
		return a.setChapters(ctx, s, d)
	}
	return fmt.Errorf("unknown answer %q", a.Action)
}

func (a Answer) setChapters(ctx context.Context, s service.Service, d service.Detail) error {
	text := a.Value
	if a.Action != "edit" {
		var marks []book.Chapter
		for _, c := range d.Document.FinalChapters.List {
			marks = append(marks, c.Chapter)
		}
		if a.Mark < 1 || a.Mark > len(marks) {
			return errors.New("choose a chapter number from the list")
		}
		m := &marks[a.Mark-1]
		if a.Action == "move" {
			parsed, err := chapters.ParseFile([]byte(a.Value + " " + m.Title))
			if err != nil || len(parsed) != 1 {
				return errors.New("use a time such as 00:01:23.456")
			}
			m.Start = parsed[0].Start
		} else {
			m.Title = strings.TrimSpace(a.Value)
			if m.Title == "" || strings.ContainsAny(m.Title, "\n\r") {
				return errors.New("give a chapter title on one line")
			}
		}
		text = chapters.Format(marks)
	}
	list, err := chapters.ParseFile([]byte(text))
	if err != nil {
		return err
	}
	if len(list) == 0 || list[0].Start != 0 {
		return errors.New("the first chapter must start at zero")
	}
	for i, m := range list {
		if i > 0 && m.Start <= list[i-1].Start {
			return errors.New("each chapter must start after the previous one")
		}
		if d.Document.Audio != nil && m.Start >= d.Document.Audio.Duration {
			return errors.New("a chapter starts after the end of the book")
		}
	}
	return s.SetChapters(ctx, d.Book.ID, text)
}
