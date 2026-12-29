package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/review"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func reviewCommand(s service.Service, r *pipeline.Runner) *cobra.Command {
	var all, asJSON bool
	var answer review.Answer
	var output string
	cmd := &cobra.Command{Use: "review [BOOK]", Short: "Review books that need a decision", Args: cobra.MaximumNArgs(1)}
	flags := cmd.Flags()
	flags.BoolVar(&all, "all", false, "show all fields or all chapters")
	flags.BoolVar(&asJSON, "json", false, "print the question and choices as JSON")
	flags.StringVar(&answer.Action, "action", "", "answer one question without prompting")
	flags.StringVar(&answer.Field, "field", "", "field to correct")
	flags.StringVar(&answer.Value, "value", "", "new value, edition, or path to a file")
	flags.IntVar(&answer.Mark, "mark", 0, "chapter number")
	flags.StringVar(&output, "output", "", "save a cover or audio clip to this file")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		var ref string
		if len(args) > 0 {
			ref = args[0]
		}
		if answer.Action != "" && (ref == "" || asJSON) {
			return errors.New("give a book for --action and omit --json")
		}
		in, ok := cmd.InOrStdin().(*os.File)
		out, writing := cmd.OutOrStdout().(*os.File)
		interactive := ok && writing && term.IsTerminal(int(in.Fd())) && term.IsTerminal(int(out.Fd())) && !asJSON && answer.Action == ""
		var terminal *reviewTerminal
		if interactive {
			terminal = &reviewTerminal{in: in, reader: bufio.NewReader(in), out: out}
		}
		var items []service.Summary
		var err error
		if ref != "" {
			b, err := s.Resolve(ctx, ref)
			if err != nil {
				return err
			}
			items = []service.Summary{{Book: b}}
		} else {
			items, err = s.List(ctx, false)
			if err != nil {
				return err
			}
		}
		found := false
		for _, item := range items {
			if item.Book.Status != book.NeedsApproval {
				continue
			}
			d, err := s.Show(ctx, item.Book.ID)
			if err != nil {
				return err
			}
			if d.Book.Status != book.NeedsApproval {
				continue
			}
			found = true
			if terminal != nil {
				if err = terminal.review(ctx, s, r, d, all); errors.Is(err, io.EOF) {
					return nil
				} else if err != nil {
					return err
				}
				continue
			}
			q := review.Ask(d, all)
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(q)
			}
			if answer.Action == "" {
				return printQuestion(cmd.OutOrStdout(), q, display{})
			}
			return applyAnswer(ctx, s, d, answer, output, cmd.OutOrStdout())
		}
		if !found {
			if answer.Action != "" {
				return errors.New("this book is not waiting for a decision")
			}
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(review.Question{Question: "No books need you.", Choices: []review.Choice{}})
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "No books need you.")
		}
		return err
	}
	return cmd
}

func printQuestion(out io.Writer, q review.Question, style display) error {
	var menu strings.Builder
	column := 0
	for _, c := range q.Choices {
		width := 4 + len(c.Label)
		if column > 0 && style.width > 0 && column+3+width > style.width {
			menu.WriteByte('\n')
			column = 0
		}
		if column > 0 {
			menu.WriteString("   ")
			column += 3
		}
		menu.WriteString(style.key("["+c.Key+"]") + " " + c.Label)
		column += width
	}
	_, err := fmt.Fprintf(out, "%s\n\n%s\n%s\n", style.heading(q.Question), q.Body(), menu.String())
	return err
}

func applyAnswer(ctx context.Context, s service.Service, d service.Detail, a review.Answer, output string, out io.Writer) error {
	if a.Action == "skip" {
		return nil
	}
	if a.Action == "cover" || a.Action == "play" {
		if output == "" {
			return errors.New("give an output file with --output")
		}
		data, err := preview(ctx, s, d, a)
		if err != nil {
			return err
		}
		if err = book.WriteFile(output, data); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, output)
		return err
	}
	if a.Action == "set" && a.Field == "cover" {
		data, err := readCoverFile(a.Value)
		if err != nil {
			return err
		}
		a.Cover = data
	}
	if a.Action == "edit" || a.Action == "order" {
		data, err := os.ReadFile(a.Value) // #nosec G703 -- The local user supplies the import file.
		if err != nil {
			return err
		}
		a.Value = string(data)
	}
	if err := a.Apply(ctx, s, d); err != nil {
		return err
	}
	_, err := fmt.Fprintln(out, "Saved. The book is queued.")
	return err
}

func preview(ctx context.Context, s service.Service, d service.Detail, a review.Answer) ([]byte, error) {
	if !review.Ask(d, false).Offers(a.Action) {
		return nil, errors.New("that preview is unavailable")
	}
	if a.Action == "cover" {
		return s.Cover(ctx, d.Book.ID)
	}
	return s.Clip(ctx, d.Book.ID, a.Mark)
}

func updated(ctx context.Context, s service.Service, r *pipeline.Runner, id string) (service.Detail, error) {
	if selected, ok := s.(*selected); !ok || selected.target.Name == "local" {
		if err := r.RunBook(ctx, id); err != nil {
			return service.Detail{}, err
		}
		return s.Show(ctx, id)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		d, err := s.Show(ctx, id)
		if err != nil || d.Book.Status != book.Queued && d.Book.Status != book.Running || time.Now().After(deadline) {
			return d, err
		}
		select {
		case <-ctx.Done():
			return service.Detail{}, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
