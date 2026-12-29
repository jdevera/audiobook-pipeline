package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/review"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func list(s service.Service) *cobra.Command {
	var all bool
	cmd := &cobra.Command{Use: "ls", Short: "List books", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		items, err := s.List(cmd.Context(), all)
		if err != nil {
			return err
		}
		style := terminalDisplay(cmd.OutOrStdout())
		for _, item := range items {
			line := item.LastLine
			if item.Book.Status == book.NeedsApproval {
				line = strings.Replace(line, "NEEDS YOU", style.warning("NEEDS YOU"), 1)
			}
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s  %s  %s\n", style.heading(item.Book.ID), item.Title, line); err != nil {
				return err
			}
		}
		return printWaiting(cmd, items)
	}}
	cmd.Flags().BoolVar(&all, "all", false, "include cancelled books")
	return cmd
}
func printWaiting(cmd *cobra.Command, items []service.Summary) error {
	if msg := review.Waiting(items); msg != "" {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), terminalDisplay(cmd.OutOrStdout()).warning(msg))
		return err
	}
	return nil
}

func libraryList(s service.Service) *cobra.Command {
	return &cobra.Command{Use: "library", Short: "List imported books", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		list, err := s.Library(cmd.Context())
		if err != nil {
			return err
		}
		for _, item := range list {
			if _, err = fmt.Fprintf(cmd.OutOrStdout(), "%s  %s  %s\n", item.ID, item.Title, item.Path); err != nil {
				return err
			}
		}
		return nil
	}}
}
