package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func work(s service.Service, r *pipeline.Runner) *cobra.Command {
	return &cobra.Command{Use: "work", Short: "Work through the queue once", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		start := time.Now()
		if err := r.Work(cmd.Context(), true); err != nil {
			return err
		}
		items, err := s.List(cmd.Context(), false)
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.Book.Status == book.NeedsApproval && !item.Book.UpdatedAt.Before(start) {
				if _, err = fmt.Fprintln(cmd.OutOrStdout(), item.Book.ID, item.Title, item.LastLine); err != nil {
					return err
				}
			}
		}
		return printWaiting(cmd, items)
	}}
}
