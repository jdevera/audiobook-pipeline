package cli

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

var errDifferences = errors.New("differences found")

func checkCommand(s service.Service) *cobra.Command {
	var quick, asJSON bool
	cmd := &cobra.Command{Use: "check [BOOK]", Short: "Check library files and servers", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		ref := ""
		if len(args) > 0 {
			ref = args[0]
		}
		result, err := s.Check(cmd.Context(), ref, quick)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if asJSON {
			if err = json.NewEncoder(out).Encode(result); err != nil {
				return err
			}
		} else {
			for _, item := range result.Items {
				for _, group := range []struct {
					label string
					items []string
				}{{"Difference", item.Differences}, {"Accepted", item.Accepted}, {"Pending", item.Pending}} {
					for _, msg := range group.items {
						if _, err = fmt.Fprintf(out, "%s %s  %s: %s\n", item.ID, item.Title, group.label, msg); err != nil {
							return err
						}
					}
				}
			}
			for _, path := range result.Unknown {
				if _, err = fmt.Fprintln(out, "Unknown folder:", path); err != nil {
					return err
				}
			}
			if _, err = fmt.Fprintf(out, "%d books, %d with differences\n", result.Books, result.Different); err != nil {
				return err
			}
		}
		if result.Different > 0 || len(result.Unknown) > 0 {
			return errDifferences
		}
		return nil
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "show JSON")
	cmd.Flags().BoolVar(&quick, "quick", false, "skip checksums")
	return cmd
}
