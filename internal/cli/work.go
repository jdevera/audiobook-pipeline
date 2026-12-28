package cli

import (
	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
)

func work(r *pipeline.Runner) *cobra.Command {
	return &cobra.Command{Use: "work", Short: "Work through the queue once", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error { return r.Work(cmd.Context(), true) }}
}
