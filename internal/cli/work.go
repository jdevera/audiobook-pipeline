package cli

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func workerLimit(cmd *cobra.Command, r *pipeline.Runner) {
	cmd.Flags().IntVar(&r.Workers, "workers", 1, "maximum number of books in progress")
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed("workers") {
			count, err := strconv.Atoi(setting("WORKERS", "1"))
			if err != nil {
				return errors.New("ABP_WORKERS must be a positive integer")
			}
			r.Workers = count
		}
		if r.Workers < 1 {
			return errors.New("workers must be a positive integer")
		}
		return nil
	}
}

func work(s service.Service, r *pipeline.Runner) *cobra.Command {
	cmd := &cobra.Command{Use: "work", Short: "Work through the queue once", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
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
	workerLimit(cmd, r)
	return cmd
}
