package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/match"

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
		line("Doubt", match.Explain(d, reason))
	}
	if d.FinalChapters != nil {
		for _, c := range d.FinalChapters.List {
			if c.Doubt != "" {
				line("Doubt", strings.TrimSpace(chapters.Format([]book.Chapter{c.Chapter}))+" — "+c.Doubt)
			}
		}
	}
	compare := func(label, proposal, files string) {
		if files != "" {
			if proposal == "" {
				proposal = "missing"
			}
			proposal += "  |  Files: " + files
		}
		line(label, proposal)
	}
	tags := d.Source.Tags
	compare("Title", v.Title, tags.Title)
	line("Subtitle", v.Subtitle)
	var fileID string
	if tags.ASIN != "" {
		fileID = strings.TrimSpace(tags.Store + " " + tags.ASIN)
	}
	var editionID string
	if v.Audible != nil {
		editionID = strings.TrimSpace(v.Audible.Store + " " + v.Audible.ASIN)
	}
	compare("Audible", editionID, fileID)
	var authors, narrators []string
	for _, c := range v.Credits {
		switch c.Role {
		case "author":
			authors = append(authors, c.Name)
		case "narrator":
			narrators = append(narrators, c.Name)
		case "":
		default:
			line(strings.ToUpper(c.Role[:1])+c.Role[1:], c.Name)
		}
	}
	compare("Author", strings.Join(authors, "; "), tags.Author)
	compare("Narrator", strings.Join(narrators, "; "), tags.Narrator)
	compare("Language", v.Language, tags.Language)
	compare("Release date", v.ReleaseDate, tags.Year)
	if d.Audio != nil && d.Audio.Duration > 0 {
		length := fmt.Sprintf("%.1f min", d.Audio.Duration/60)
		if e := match.SelectedEdition(d); e != nil && e.Minutes > 0 {
			compare("Length", fmt.Sprintf("%d min", e.Minutes), length)
		} else {
			line("Length", length)
		}
	}
	for _, s := range v.Series {
		line("Series", strings.TrimSpace(s.Name+" "+s.Position))
	}
	for _, part := range [][2]string{{"Sort title", v.SortTitle}, {"File under", v.FileUnder}, {"Publisher", v.Publisher}, {"Description", v.Description}, {"Genres", strings.Join(v.Genres, "; ")}, {"Tags", strings.Join(v.Tags, "; ")}} {
		line(part[0], part[1])
	}
	if v.OriginalYear != 0 {
		line("Original year", fmt.Sprint(v.OriginalYear))
	}
	if v.Abridged {
		line("Abridged", "yes")
	}
	var cover, fileCover string
	if v.Cover != nil {
		cover = fmt.Sprintf("%s %d×%d", v.Cover.File, v.Cover.Width, v.Cover.Height)
	}
	for _, c := range d.Source.Covers {
		fileCover += fmt.Sprintf("%d×%d ", c.Width, c.Height)
	}
	compare("Cover", cover, strings.TrimSpace(fileCover))
	if d.FinalChapters != nil {
		for _, c := range d.FinalChapters.List {
			line("Chapter", chapters.Format([]book.Chapter{c.Chapter}))
		}
	}
	return out.String()
}
