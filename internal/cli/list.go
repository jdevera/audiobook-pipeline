package cli

import (
	"fmt"

	"github.com/spf13/cobra"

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
		for _, item := range items {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s  %s  %s\n", item.Book.ID, item.Title, item.LastLine); err != nil {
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
		_, err := fmt.Fprintln(cmd.OutOrStdout(), msg)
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
