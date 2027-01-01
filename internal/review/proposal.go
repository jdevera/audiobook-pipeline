package review

import (
	"fmt"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/match"
)

// ChapterMark formats a final chapter and measures it to the next mark or audio end.
func ChapterMark(d *book.Document, i int) Mark {
	v := d.FinalChapters
	mark := v.List[i]
	m := Mark{Number: i + 1, Time: chapters.Timestamp(mark.Start), Title: mark.Title, Doubt: mark.Doubt, Heard: mark.Heard}
	m.Doubt = strings.NewReplacer("all chapter names are placeholders", "All titles look like track names. Rename them or choose another list", "chapter name is a placeholder", "This looks like a track name. Rename it or keep it as shown", `heard ""`, "No heading was recognized", "no nearby pause", "No pause was found near this start time").Replace(m.Doubt)
	var end float64
	if i+1 < len(v.List) {
		end = v.List[i+1].Start
	} else if d.Audio != nil {
		end = d.Audio.Duration
		if v.Origin == "edition" {
			if reason := chapters.EndDoubt(mark.Start, end); reason != "" {
				m.Doubt = reason
			}
		}
	}
	if end > mark.Start {
		m.Duration = chapters.Timestamp(end - mark.Start)
	}
	return m
}
func ProposalText(d *book.Document) string {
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
		for i, c := range d.FinalChapters.List {
			if reason := ChapterMark(d, i).Doubt; reason != "" {
				line("Doubt", strings.TrimSpace(chapters.Format([]book.Chapter{c.Chapter}))+"  "+reason)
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
		for i := range d.FinalChapters.List {
			m := ChapterMark(d, i)
			text := m.Time + " " + m.Title
			if m.Duration != "" {
				text += " (" + m.Duration + ")"
			}
			line("Chapter", text)
		}
	}
	return out.String()
}
