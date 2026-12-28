package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func add(s service.Service) *cobra.Command {
	var req service.AddRequest
	var pause string
	cmd := &cobra.Command{Use: "add PATH", Short: "Queue a book", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		req.Path = args[0]
		if pause != "" {
			stage, err := book.ParseStage(pause)
			if err != nil {
				return err
			}
			req.PauseAfter = stage
		}
		typed := req.Path
		if remote, ok := s.(*selected); ok && remote.target.Name != "local" {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			req.Path, err = remote.target.MapPath(typed, cwd)
			if err != nil {
				return err
			}
		}
		b, err := s.Add(cmd.Context(), req)
		if err != nil {
			var problem *service.Error
			if remote, ok := s.(*selected); ok && remote.target.Name != "local" && errors.As(err, &problem) && problem.Code == "no_such_path" {
				return errors.New(missingPath(remote.target, typed, req.Path))
			}
			return err
		}
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), b.ID); err != nil {
			return err
		}
		return nil
	}}
	cmd.Flags().BoolVar(&req.Move, "move", false, "move the source when work runs. Never use on files another program still needs")
	cmd.Flags().StringVar(&pause, "pause-after", "", "pause after this stage")
	return cmd
}
