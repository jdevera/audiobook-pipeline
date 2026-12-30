package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/intake"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/review"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type reviewTerminal struct {
	in     *os.File
	out    io.Writer
	reader *bufio.Reader
}

func (t *reviewTerminal) key(q review.Question) (string, error) {
	fd := int(t.in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer func() { _ = term.Restore(fd, state) }()
	for {
		key, err := t.reader.ReadByte()
		if err != nil || key == 3 || key == 4 {
			return "", io.EOF
		}
		for _, c := range q.Choices {
			if strings.EqualFold(c.Key, string(key)) {
				return c.Action, nil
			}
		}
		for _, c := range q.Editions {
			if c.Key == string(key) {
				return "choose:" + strconv.Itoa(c.Number), nil
			}
		}
	}
}

func (t *reviewTerminal) prompt(label string) (string, error) {
	if _, err := fmt.Fprint(t.out, label+": "); err != nil {
		return "", err
	}
	line, err := t.reader.ReadString('\n')
	return strings.TrimSpace(line), err
}

func (t *reviewTerminal) review(ctx context.Context, s service.Service, r *pipeline.Runner, d service.Detail, all bool) error {
	style := terminalDisplay(t.out)
	page := 0
	for {
		q := review.Ask(d, all)
		if len(q.Editions) > 9 {
			start := page * 9
			if start >= len(q.Editions) {
				page, start = 0, 0
			}
			end := min(start+9, len(q.Editions))
			if start > 0 {
				q.Choices = append(q.Choices, review.Choice{Key: "[", Action: "previous", Label: "Previous editions"})
			}
			if end < len(q.Editions) {
				q.Choices = append(q.Choices, review.Choice{Key: "]", Action: "next", Label: "More editions"})
			}
			q.Editions = q.Editions[start:end]
			for i := range q.Editions {
				q.Editions[i].Key = strconv.Itoa(i + 1)
			}
		}
		if err := printQuestion(t.out, q, style); err != nil {
			return err
		}
		action, err := t.key(q)
		if err != nil {
			return err
		}
		switch action {
		case "previous":
			page--
			continue
		case "next":
			page++
			continue
		case "skip":
			_, err = fmt.Fprintln(t.out, "Skipped.")
			return err
		case "all", "differences":
			all = action == "all"
			continue
		}
		if strings.HasPrefix(action, "choose:") {
			page = 0
		}
		a, err := t.answer(ctx, s, d, q, action)
		action = a.Action
		switch {
		case err != nil:
		case action == "skip":
			continue
		case action == "cover" || action == "play":
			err = t.open(ctx, s, d, a)
			if err == nil {
				continue
			}
		case action == "edit" || action == "move" || action == "rename":
			var applied bool
			applied, err = t.confirmChapters(ctx, s, d, a)
			if err == nil && !applied {
				continue
			}
		default:
			err = a.Apply(ctx, s, d)
		}
		if errors.Is(err, io.EOF) {
			return err
		}
		if err != nil {
			var refused *service.Error
			if errors.As(err, &refused) && refused.Code == "internal" {
				return err
			}
			if _, err = fmt.Fprintln(t.out, style.warning(err.Error())); err != nil {
				return err
			}
			continue
		}
		if _, err = fmt.Fprintln(t.out, style.success("Saved. The book is queued.")); err != nil {
			return err
		}
		switch action {
		case "set", "none", "edition", "move", "rename", "edit", "generate", "artwork":
			d, err = updated(ctx, s, r, d.Book.ID, t.out)
			if err != nil {
				return err
			}
			if d.Book.Status == book.NeedsApproval {
				continue
			}
			if d.Book.Status == book.Failed {
				if len(d.Events) == 0 {
					return errors.New("the book stopped")
				}
				return errors.New("the book stopped: " + d.Events[len(d.Events)-1].Message)
			}
			_, err = fmt.Fprintln(t.out, "Book status:", d.Book.Status)
			return err
		}
		return nil
	}
}

func (t *reviewTerminal) confirmChapters(ctx context.Context, s service.Service, d service.Detail, a review.Answer) (bool, error) {
	for {
		draft, err := a.ChapterDraft(d)
		if err != nil {
			return false, err
		}
		q := draft.Question()
		if err = printQuestion(t.out, q, terminalDisplay(t.out)); err != nil {
			return false, err
		}
		action, err := t.key(q)
		if err != nil {
			return false, err
		}
		switch action {
		case "apply":
			return true, draft.Apply(ctx, s, d)
		case "discard":
			return false, nil
		case "edit":
			a.Action = "edit"
			a.Value, err = t.edit(ctx, "chapters.txt", draft.Text)
			if err != nil {
				return false, err
			}
		}
	}
}
func (t *reviewTerminal) answer(ctx context.Context, s service.Service, d service.Detail, q review.Question, action string) (review.Answer, error) {
	if value, ok := strings.CutPrefix(action, "choose:"); ok {
		number, err := strconv.Atoi(value)
		if err != nil || number < 1 || number > len(d.Document.Editions) {
			return review.Answer{}, errors.New("choose an edition from the list")
		}
		e := d.Document.Editions[number-1]
		return review.Answer{Action: "yes", Value: e.ASIN + ":" + e.Store}, nil
	}
	a := review.Answer{Action: action}
	var err error
	switch action {
	case "artwork":
		a.Value, err = t.prompt("Cover key, such as file:1 or edition:2")
	case "generate":
		for i, name := range q.Colors {
			if _, err = fmt.Fprintf(t.out, "%d %s  ", i+1, name); err != nil {
				return a, err
			}
		}
		for {
			a.Value, err = t.prompt("\nColor number, or Enter for the default")
			if err != nil {
				return a, err
			}
			if err = t.open(ctx, s, d, a); err != nil {
				return a, err
			}
			choice, err := t.prompt("Use this cover? [y] Yes  [c] Change color  [Enter] Go back")
			if err != nil {
				return a, err
			}
			if choice == "y" {
				return a, nil
			}
			if choice != "c" {
				return review.Answer{Action: "skip"}, nil
			}
		}
	case "set":
		if len(q.Fields) == 1 {
			a.Field = q.Fields[0]
		} else {
			if _, err = fmt.Fprintln(t.out, strings.Join(q.Fields, ", ")); err != nil {
				return a, err
			}
			a.Field, err = t.prompt("Field")
			if err != nil {
				return a, err
			}
		}
		a.Value, err = t.prompt(a.Field)
		if err == nil && a.Field == "cover" {
			a.Cover, err = readCoverFile(a.Value)
		}
	case "edition":
		a.Value, err = t.prompt("Audible link or ID")
	case "cover":
		if len(q.Editions) > 0 {
			if _, err = fmt.Fprintln(t.out, "Press an edition key to open its cover, or o for the proposed cover."); err != nil {
				return a, err
			}
			key, err := t.key(review.Question{Editions: q.Editions, Choices: []review.Choice{{Key: "o", Action: "cover"}}})
			if err != nil {
				return a, err
			}
			a.Value, _ = strings.CutPrefix(key, "choose:")
		}
	case "play", "rename", "move":
		var n string
		label := "Chapter number"
		if len(q.Marks) > 0 && q.Marks[0].Doubt != "" && (len(q.Marks) == 1 || q.Marks[1].Doubt == "") {
			label += fmt.Sprintf(" [%d]", q.Marks[0].Number)
		}
		n, err = t.prompt(label)
		if err != nil {
			return a, err
		}
		if n == "" && label != "Chapter number" {
			n = strconv.Itoa(q.Marks[0].Number)
		}
		a.Mark, err = strconv.Atoi(n)
		if err != nil {
			return a, errors.New("enter a chapter number")
		}
		switch action {
		case "rename":
			a.Value, err = t.prompt("New title")
		case "move":
			a.Value, err = t.prompt("New time (HH:MM:SS.mmm)")
		}
	case "order":
		a.Value, err = t.edit(ctx, "order.txt", intake.OrderText(d.Document.Source.Files))
	case "edit":
		var original string
		original, err = s.Chapters(ctx, d.Book.ID)
		if err != nil && d.Book.Stage != book.Ready {
			return a, err
		}
		a.Value, err = t.edit(ctx, "chapters.txt", original)
	}
	return a, err
}

func (t *reviewTerminal) edit(ctx context.Context, name, original string) (string, error) {
	dir, err := os.MkdirTemp("", "abp-edit-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, name)
	if err = book.WriteFile(path, []byte(original)); err != nil {
		return "", err
	}
	editor := strings.Fields(os.Getenv("EDITOR"))
	if len(editor) == 0 {
		editor = []string{"vi"}
	}
	cmd := exec.CommandContext(ctx, editor[0], append(editor[1:], path)...) // #nosec G702 -- The local user chooses the editor, and the filename is generated here.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = t.in, t.out, t.out
	if err = cmd.Run(); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err == nil && string(data) == original {
		return "", errors.New("nothing changed")
	}
	return string(data), err
}

func (t *reviewTerminal) open(ctx context.Context, s service.Service, d service.Detail, a review.Answer) error {
	var mark float64
	if a.Action == "play" {
		marks := d.Document.FinalChapters.List
		if a.Mark < 1 || a.Mark > len(marks) {
			return errors.New("choose a chapter number from the list")
		}
		mark = marks[a.Mark-1].Start
		if _, err := fmt.Fprintf(t.out, "Fetching audio for chapter %d…\n", a.Mark); err != nil {
			return err
		}
	}
	data, err := preview(ctx, s, d, a)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "abp-preview-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	name, program := "cover.jpg", "xdg-open"
	if runtime.GOOS == "darwin" {
		program = "open"
	}
	if a.Action == "play" {
		name, program = "clip.wav", "ffplay"
		if runtime.GOOS == "darwin" {
			program = "afplay"
		}
	} else if strings.HasPrefix(string(data), "\x89PNG") {
		name = "cover.png"
	}
	path := filepath.Join(dir, name)
	if err = book.WriteFile(path, data); err != nil {
		return err
	}
	args := []string{path}
	if program == "ffplay" {
		args = []string{"-autoexit", "-nodisp", "-loglevel", "error", path}
	}
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stderr = t.out
	if a.Action == "play" {
		return t.play(cmd, mark)
	}
	if err = cmd.Run(); err != nil {
		return err
	}
	if a.Action == "cover" {
		_, err = t.prompt("Press Enter when you’re done")
	}
	return err
}
