package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/review"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func list(s service.Service) *cobra.Command {
	var all, log bool
	cmd := &cobra.Command{Use: "ls", Short: "List books", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		items, err := s.List(cmd.Context(), all)
		if err != nil {
			return err
		}
		style := terminalDisplay(cmd.OutOrStdout())
		for _, item := range items {
			if err := style.bookRow(cmd.OutOrStdout(), item.StatusItem(), log); err != nil {
				return err
			}
		}
		return printWaiting(cmd, items)
	}}
	cmd.Flags().BoolVar(&all, "all", false, "include imported, replaced and cancelled books")
	cmd.Flags().BoolVar(&log, "log", false, "show the last log entry for each book")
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
