package cli

import (
	"errors"
	"image"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/match"
)

var errBanner = errors.New("the cover has Audible's banner: replace it with abp set BOOK cover FILE")

func coverCommand() *cobra.Command {
	root := &cobra.Command{Use: "cover", Short: "Check a cover"}
	root.AddCommand(&cobra.Command{Use: "check BOOK_DIR", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		d, err := book.Load(filepath.Join(args[0], "audiobook.json"))
		if err != nil {
			return err
		}
		if d.Details == nil || d.Details.Cover == nil {
			return nil
		}
		dir, err := os.OpenRoot(args[0])
		if err != nil {
			return err
		}
		defer func() { _ = dir.Close() }()
		file, err := dir.Open(d.Details.Cover.File)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		img, _, err := image.Decode(file)
		if err != nil {
			return err
		}
		if match.HasBanner(img) {
			return errBanner
		}
		return nil
	}})
	return root
}
