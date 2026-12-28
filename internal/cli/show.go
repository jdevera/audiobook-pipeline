package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"

	"github.com/spf13/cobra"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func show(s service.Service) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "show BOOK", Short: "Show the book and its log", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		b, err := s.Resolve(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		d, err := s.Show(cmd.Context(), b.ID)
		if err != nil {
			return err
		}
		if asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(d)
		}
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Book: %s  %s  %s\n", b.ID, b.TitleGuess, b.Status); err != nil {
			return err
		}
		if d.Document != nil && d.Document.Details != nil {
			if _, err := fmt.Fprint(cmd.OutOrStdout(), proposalText(d.Document)); err != nil {
				return err
			}
		} else if d.Document != nil {
			data, err := json.MarshalIndent(d.Document, "", "  ")
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), string(data)); err != nil {
				return err
			}
		}
		for _, e := range d.Events {
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), e.Line()); err != nil {
				return err
			}
		}
		return nil
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "show JSON")
	return cmd
}
func proposalText(d *book.Document) string {
	var out strings.Builder
	v := d.Details
	line := func(label, value string) {
		for row := range strings.SplitSeq(value, "\n") {
			if strings.TrimSpace(row) != "" {
				fmt.Fprintf(&out, "%s: %s\n", label, row)
			}
		}
	}
	for _, reason := range v.Doubts {
		line("Doubt", reason)
	}
	if d.FinalChapters != nil {
		for _, c := range d.FinalChapters.List {
			line("Doubt", c.Doubt)
		}
	}
	line("Title", v.Title)
	line("Subtitle", v.Subtitle)
	if v.Audible != nil {
		line("Audible", strings.TrimSpace(v.Audible.Store+" "+v.Audible.ASIN))
	}
	for _, c := range v.Credits {
		if c.Role != "" {
			line(strings.ToUpper(c.Role[:1])+c.Role[1:], c.Name)
		}
	}
	for _, s := range v.Series {
		line("Series", strings.TrimSpace(s.Name+" "+s.Position))
	}
	for _, part := range [][2]string{{"Sort title", v.SortTitle}, {"File under", v.FileUnder}, {"Language", v.Language}, {"Publisher", v.Publisher}, {"Release date", v.ReleaseDate}, {"Description", v.Description}, {"Genres", strings.Join(v.Genres, "; ")}, {"Tags", strings.Join(v.Tags, "; ")}} {
		line(part[0], part[1])
	}
	if v.OriginalYear != 0 {
		line("Original year", fmt.Sprint(v.OriginalYear))
	}
	if v.Abridged {
		line("Abridged", "yes")
	}
	if v.Cover != nil {
		line("Cover", fmt.Sprintf("%s %d×%d", v.Cover.File, v.Cover.Width, v.Cover.Height))
	}
	if d.FinalChapters != nil {
		for _, c := range d.FinalChapters.List {
			line("Chapter", chapters.Format([]book.Chapter{c.Chapter}))
		}
	}
	return out.String()
}
