package cli

import (
	"encoding/json"
	"fmt"

	"github.com/jdevera/audiobook-pipeline/internal/review"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func show(s service.Service) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "show BOOK", Short: "Show the book and its log", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		b, err := s.Resolve(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		d, err := s.Show(cmd.Context(), b.ID)
		if err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(d)
		}
		style := terminalDisplay(cmd.OutOrStdout())
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s %s  %s  %s\n", style.heading("Book:"), b.ID, b.TitleGuess, b.Status); err != nil {
			return err
		}
		if d.Document != nil && d.Document.Details != nil {
			if _, err := fmt.Fprint(cmd.OutOrStdout(), review.ProposalText(d.Document)); err != nil {
				return err
			}
		} else if d.Document != nil {
			data, err := json.MarshalIndent(d.Document, "", "  ")
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), string(data)); err != nil {
				return err
			}
		}
		for _, e := range d.Events {
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), e.Line()); err != nil {
				return err
			}
		}
		if d.Progress != "" {
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), d.Progress); err != nil {
				return err
			}
		}
		items, err := s.List(cmd.Context(), false)
		if err != nil {
			return err
		}
		return printWaiting(cmd, items)
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "show JSON")
	return cmd
}
