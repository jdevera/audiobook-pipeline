package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func author(s service.Service) *cobra.Command {
	root := &cobra.Command{Use: "author", Short: "Manage authors"}
	root.AddCommand(&cobra.Command{Use: "ls", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		list, err := s.Authors(cmd.Context())
		if err != nil {
			return err
		}
		for _, a := range list {
			if _, err = fmt.Fprintln(cmd.OutOrStdout(), a.ID, a.Name, a.ASIN); err != nil {
				return err
			}
		}
		return nil
	}})
	root.AddCommand(&cobra.Command{Use: "show ID_OR_NAME", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		a, err := s.Author(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		return json.NewEncoder(cmd.OutOrStdout()).Encode(a)
	}})
	root.AddCommand(&cobra.Command{Use: "set ID_OR_NAME FIELD VALUE", Args: cobra.ExactArgs(3), RunE: func(cmd *cobra.Command, args []string) error {
		var raw []byte
		if args[1] == "photo" {
			f, err := os.Open(args[2])
			if err != nil {
				return err
			}
			raw, err = io.ReadAll(io.LimitReader(f, service.MaxCover+1))
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
		}
		return s.SetAuthor(cmd.Context(), args[0], args[1], args[2], raw)
	}})
	return root
}
