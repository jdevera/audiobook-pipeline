package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func controls(s service.Service) []*cobra.Command {
	var after, from string
	var yes bool
	control := func(use, short string, action func(*cobra.Command, book.Book, []string) error) *cobra.Command {
		return &cobra.Command{Use: use, Short: short, Args: cobra.ExactArgs(len(strings.Fields(use)) - 1), RunE: func(cmd *cobra.Command, args []string) error {
			b, err := s.Resolve(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return action(cmd, b, args)
		}}
	}
	approve := control("approve BOOK STAGE", "Approve a waiting stage", func(cmd *cobra.Command, b book.Book, args []string) error {
		stage, err := book.ParseStage(args[1])
		if err != nil {
			return err
		}
		if err = s.Approve(cmd.Context(), b.ID, stage); err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Approved", b.ID, strings.ToLower(stage.Label())+". The book is queued.")
		return err
	})
	pause := control("pause BOOK", "Pause after a stage", func(cmd *cobra.Command, b book.Book, args []string) error {
		stage, err := book.ParseStage(after)
		if err != nil {
			return err
		}
		return s.Pause(cmd.Context(), b.ID, stage)
	})
	pause.Flags().StringVar(&after, "after", "", "stage to pause after")
	resume := control("resume BOOK", "Resume a paused book", func(cmd *cobra.Command, b book.Book, args []string) error { return s.Resume(cmd.Context(), b.ID) })
	run := control("run BOOK", "Queue a book again", func(cmd *cobra.Command, b book.Book, args []string) error {
		var stage book.Stage
		if from != "" {
			n, err := book.ParseStage(from)
			if err != nil {
				return err
			}
			stage = n
		}
		return s.RunFrom(cmd.Context(), b.ID, stage)
	})
	run.Flags().StringVar(&from, "from", "", "first stage to rerun")
	cancel := control("cancel BOOK", "Cancel a book", func(cmd *cobra.Command, b book.Book, args []string) error {
		if !yes {
			name := "local"
			if remote, ok := s.(*selected); ok {
				name = remote.target.Name
			}
			if _, err := fmt.Fprint(cmd.ErrOrStderr(), question(b.TitleGuess, name)+" "); err != nil {
				return err
			}
			input, ok := cmd.InOrStdin().(*os.File)
			if !ok || !term.IsTerminal(int(input.Fd())) { // #nosec G115 -- A file descriptor fits in int.
				return errors.New("use --yes without a terminal")
			}
			answer, err := bufio.NewReader(input).ReadString('\n')
			if err != nil {
				return err
			}
			if !strings.EqualFold(strings.TrimSpace(answer), "y") {
				return nil
			}
		}
		return s.Cancel(cmd.Context(), b.ID)
	})
	cancel.Flags().BoolVar(&yes, "yes", false, "skip the question")
	return []*cobra.Command{approve, pause, resume, run, cancel}
}
