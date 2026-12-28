package cli

import (
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func chaptersCmd(s service.Service) *cobra.Command {
	var path string
	cmd := &cobra.Command{Use: "chapters BOOK", Short: "Print or import chapter marks", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		b, err := s.Resolve(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if path != "" {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return s.SetChapters(cmd.Context(), b.ID, string(data))
		}
		text, err := s.Chapters(cmd.Context(), b.ID)
		if err != nil {
			return err
		}
		_, err = io.WriteString(cmd.OutOrStdout(), text)
		return err
	}}
	cmd.Flags().StringVar(&path, "import", "", "chapter list file")
	return cmd
}
