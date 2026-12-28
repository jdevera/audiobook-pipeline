package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func checkout(s service.Service) []*cobra.Command {
	out := &cobra.Command{Use: "checkout BOOK [DIR]", Short: "Take a working copy", Args: cobra.RangeArgs(1, 2), RunE: func(cmd *cobra.Command, args []string) error {
		b, err := s.Resolve(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		dir := b.ID
		if len(args) == 2 {
			dir = args[1]
		}
		if err = s.Checkout(cmd.Context(), b.ID, dir); err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), dir)
		return err
	}}
	var discard bool
	in := &cobra.Command{Use: "checkin DIR", Short: "Return a working copy", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if discard {
			b, err := s.Resolve(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return s.Discard(cmd.Context(), b.ID)
		}
		return s.Checkin(cmd.Context(), args[0])
	}}
	in.Flags().BoolVar(&discard, "discard", false, "release BOOK without changes")
	return []*cobra.Command{out, in}
}
