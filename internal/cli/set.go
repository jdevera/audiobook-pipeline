package cli

import (
	"errors"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/correct"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func setField(s service.Service) *cobra.Command {
	var reset bool
	cmd := &cobra.Command{Use: "set BOOK FIELD VALUE", Short: "Correct a field or forget a correction", Args: cobra.RangeArgs(2, 3), RunE: func(cmd *cobra.Command, args []string) error {
		if reset != (len(args) == 2) {
			return errors.New("give a value or --reset")
		}
		value := correct.Reset
		if !reset {
			value = args[2]
		}
		b, err := s.Resolve(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if args[1] == "cover" && !reset && value != "" {
			data, err := readCoverFile(value)
			if err != nil {
				return err
			}
			return s.SetCover(cmd.Context(), b.ID, data)
		}
		return s.Set(cmd.Context(), b.ID, args[1], value)
	}}
	cmd.Flags().BoolVar(&reset, "reset", false, "forget the correction")
	return cmd
}
func readCoverFile(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G703 -- The local user supplies the cover file.
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, service.MaxCover+1))
	return data, errors.Join(err, f.Close())
}
