package review

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/match"
)

type Candidate struct {
	Key       string           `json:"key,omitempty"`
	Number    int              `json:"number"`
	Rank      int              `json:"rank"`
	Selected  bool             `json:"selected"`
	Strength  string           `json:"strength"`
	Summary   string           `json:"summary"`
	Evidence  []match.Evidence `json:"evidence"`
	Edition   book.Edition     `json:"edition"`
	Proposal  *book.Details    `json:"proposal,omitempty"`
	Points    int              `json:"points"`
	MaxPoints int              `json:"max_points"`
}

func (q *Question) editions(d *book.Document) {
	selected := match.SelectedEdition(d)
	if selected != nil {
		q.Selection = match.SelectionReason(d, selected)
	}
	for i, e := range d.Editions {
		points, evidence := match.Assess(d, e)
		c := Candidate{Number: i + 1, Selected: selected == &d.Editions[i], Edition: e, Evidence: evidence, Points: points, MaxPoints: match.MaxPoints}
		c.Proposal = d.Proposal(i + 1)
		if c.Selected {
			q.Selected = c.Number
			c.Proposal = d.Details
		}
		q.Editions = append(q.Editions, c)
	}
	slices.SortStableFunc(q.Editions, func(a, b Candidate) int { return b.Points - a.Points })
	rank := 0
	for i := range q.Editions {
		c := &q.Editions[i]
		c.Key = fmt.Sprint(c.Number)
		if i == 0 || c.Points != q.Editions[i-1].Points {
			rank++
		}
		c.Rank = rank
		switch {
		case c.Points < 0:
			c.Strength = "Title and length differ"
		case rank == 1:
			c.Strength = "Best match"
		default:
			c.Strength = "Weaker match"
		}
		c.Summary = editionSummary(c.Edition, selected, c.Selected)
	}
}

func editionSummary(e book.Edition, selected *book.Edition, full bool) string {
	var summary []string
	if selected == nil {
		full = true
		selected = &e
	}
	add := func(label, value, previous string) {
		if full && value != "" {
			summary = append(summary, value)
		} else if !full && value != previous {
			if value == "" {
				value = "unknown"
			}
			summary = append(summary, label+" "+value)
		}
	}
	add("Author", names(e.Credits, "author"), names(selected.Credits, "author"))
	add("Narrator", names(e.Credits, "narrator"), names(selected.Credits, "narrator"))
	add("Publisher", e.Publisher, selected.Publisher)
	add("Release", e.ReleaseDate, selected.ReleaseDate)
	add("Language", strings.ToUpper(e.Language), strings.ToUpper(selected.Language))
	if full || e.Abridged != selected.Abridged {
		if e.Abridged {
			summary = append(summary, "Abridged")
		} else {
			summary = append(summary, "Unabridged")
		}
	}
	if full || e.Minutes != selected.Minutes {
		if e.Minutes > 0 {
			summary = append(summary, fmt.Sprintf("%d min", e.Minutes))
		} else {
			summary = append(summary, "Length unknown")
		}
	}
	if full || !slices.Equal(e.Chapters.List, selected.Chapters.List) {
		switch {
		case len(e.Chapters.List) == 0:
			summary = append(summary, "No chapter list")
		case !full && len(e.Chapters.List) == len(selected.Chapters.List):
			summary = append(summary, "Different chapter marks")
		default:
			summary = append(summary, fmt.Sprintf("%d chapters", len(e.Chapters.List)))
		}
	}
	cover := func(c *book.Cover) string {
		if c == nil {
			return "No cover"
		}
		return fmt.Sprintf("Cover %d × %d", c.Width, c.Height)
	}
	if full || cover(e.Cover) != cover(selected.Cover) {
		summary = append(summary, cover(e.Cover))
	}
	if e.CompanionPDF {
		summary = append(summary, "Companion PDF")
	}
	if !full && e.Subtitle != selected.Subtitle {
		add("Subtitle", e.Subtitle, selected.Subtitle)
	}
	if !full && !slices.Equal(e.Series, selected.Series) {
		summary = append(summary, "Different series")
	}
	if !full && e.Title != selected.Title {
		summary = append(summary, "Different title")
	}
	if len(summary) == 0 {
		return "Same recording details as selected"
	}
	return strings.Join(summary, "\n")
}

func (c Candidate) write(out *strings.Builder, all bool) {
	e := c.Edition
	label := c.Strength
	if c.Selected {
		label += "  Selected"
	}
	if c.Points >= 0 {
		label = fmt.Sprintf("%d/%d points  %s", c.Points, c.MaxPoints, label)
	}
	fmt.Fprintf(out, "\n[%s] %s %s  %s\n", c.Key, strings.ToUpper(e.Store), e.ASIN, label)
	if c.Proposal != nil {
		e.Title = c.Proposal.Title
		fmt.Fprintf(out, "    Sort title  %s\n", c.Proposal.SortTitle)
		for _, doubt := range c.Proposal.Doubts {
			if !strings.HasPrefix(doubt, "these fit equally well:") {
				fmt.Fprintf(out, "    Check %s\n", doubt)
			}
		}
	}
	fmt.Fprintf(out, "    %s\n", e.Title)
	var agrees []string
	for _, clue := range c.Evidence {
		if clue.Result == "Agrees" && !all {
			agrees = append(agrees, clue.Field)
			continue
		}
		files, edition := clue.Files, clue.Edition
		if files == "" {
			files = "unknown"
		}
		if edition == "" {
			edition = "unknown"
		}
		fmt.Fprintf(out, "    %s  %s   Files: %s   Edition: %s\n", clue.Field, clue.Result, files, edition)
	}
	if len(agrees) > 0 && (c.Selected || !strings.HasPrefix(c.Summary, "Same recording details")) {
		fmt.Fprintf(out, "    Agrees on %s\n", strings.Join(agrees, ", "))
	}
	fmt.Fprintf(out, "    %s\n", strings.ReplaceAll(c.Summary, "\n", "\n    "))
	if !all {
		return
	}
	for _, field := range [][2]string{{"Subtitle", e.Subtitle}, {"Description", e.Description}, {"Genres", strings.Join(e.Genres, "; ")}, {"Tags", strings.Join(e.Tags, "; ")}} {
		if field[1] != "" {
			fmt.Fprintf(out, "    %s  %s\n", field[0], field[1])
		}
	}
	for _, series := range e.Series {
		fmt.Fprintf(out, "    Series  %s %s\n", series.Name, series.Position)
	}
	for _, credit := range e.Credits {
		if credit.Role != "author" && credit.Role != "narrator" {
			fmt.Fprintf(out, "    %s  %s\n", credit.Role, credit.Name)
		}
	}
	for _, mark := range e.Chapters.List {
		fmt.Fprintf(out, "    %s  %s\n", chapters.Timestamp(mark.Start), mark.Title)
	}
}
