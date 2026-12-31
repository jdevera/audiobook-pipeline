package review

import (
	"fmt"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/intake"
	"github.com/jdevera/audiobook-pipeline/internal/match"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type Choice struct {
	Key    string `json:"key"`
	Action string `json:"action"`
	Label  string `json:"label"`
}
type Mark struct {
	Heard    string `json:"heard,omitempty"`
	Duration string `json:"duration,omitempty"`
	Number   int    `json:"number"`
	Time     string `json:"time"`
	Title    string `json:"title"`
	Doubt    string `json:"doubt,omitempty"`
}
type Question struct {
	Artwork        []Artwork   `json:"artwork,omitempty"`
	Colors         []string    `json:"colors,omitempty"`
	All            bool        `json:"all,omitempty"`
	ID             string      `json:"id"`
	Question       string      `json:"question"`
	Title          string      `json:"title"`
	Notes          []string    `json:"notes,omitempty"`
	Marks          []Mark      `json:"marks,omitempty"`
	Recommendation string      `json:"recommendation,omitempty"`
	Choices        []Choice    `json:"choices"`
	Fields         []string    `json:"fields,omitempty"`
	Editions       []Candidate `json:"editions,omitempty"`
	Selected       int         `json:"selected,omitempty"`
	Selection      string      `json:"selection,omitempty"`
}

func (q Question) Offers(action string) bool {
	for _, choice := range q.Choices {
		if choice.Action == action {
			return true
		}
	}
	return false
}

func (q Question) Text() string {
	return q.Question + "\n\n" + q.Body()
}
func (q Question) Body() string {
	var out strings.Builder
	if q.Title != "" || q.ID != "" {
		fmt.Fprintf(&out, "%s  (%s)\n", q.Title, q.ID)
	}
	for _, line := range q.Notes {
		fmt.Fprintln(&out, line)
	}
	if q.Recommendation != "" {
		fmt.Fprintln(&out, q.Recommendation)
	}
	for _, art := range q.Artwork {
		fmt.Fprintf(&out, "Cover %s · %s · %d × %d\n", art.Value, art.Label, art.Cover.Width, art.Cover.Height)
	}
	if len(q.Editions) > 0 {
		fmt.Fprintln(&out, "\nAudible editions · Press an edition key to accept it and check chapters")
		if q.Selection != "" {
			fmt.Fprintln(&out, q.Selection)
		}
		for _, candidate := range q.Editions {
			candidate.write(&out, q.All)
		}
	}
	for i, mark := range q.Marks {
		heading := ""
		if i == 0 && mark.Doubt != "" {
			heading = "Check these chapters"
			if len(q.Marks) == 1 || q.Marks[1].Doubt == "" {
				heading = "Check this chapter"
			}
		}
		if mark.Doubt == "" && (i == 0 || q.Marks[i-1].Doubt != "") {
			if !q.All {
				break
			}
			if i == 0 {
				heading = "All chapters"
			} else {
				heading = "Other chapters"
			}
		}
		if heading != "" {
			fmt.Fprintf(&out, "\n%s\n  #  Start         Duration      Title\n", heading)
		}
		duration := mark.Duration
		if duration == "" {
			duration = "—"
		}
		fmt.Fprintf(&out, "%3d  %s  %-12s  %s\n", mark.Number, mark.Time, duration, mark.Title)
		if mark.Doubt != "" {
			fmt.Fprintf(&out, "     %s\n", mark.Doubt)
			if mark.Heard != "" {
				fmt.Fprintf(&out, "     Heard “%s”\n", mark.Heard)
			}
		}
	}
	return out.String()
}

func Waiting(items []service.Summary) string {
	n := 0
	for _, item := range items {
		if item.Book.Status == book.NeedsApproval {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "1 book needs you. Run abp review."
	default:
		return fmt.Sprintf("%d books need you. Run abp review.", n)
	}
}

func reason(d service.Detail) string {
	for i := len(d.Events) - 1; i >= 0; i-- {
		e := d.Events[i]
		if e.Kind == "NEEDS YOU" && e.Stage == d.Book.Stage {
			return e.Message
		}
	}
	return ""
}

var yes = Choice{"y", "yes", "Accept and continue"}

func Ask(d service.Detail, all bool) Question {
	q := Question{ID: d.Book.ID, Title: d.Title(), All: all}
	why := reason(d)
	if why != "" {
		q.Notes = []string{why}
	}
	switch d.Book.Stage {
	case book.Match:
		if d.Document != nil && d.Document.Details != nil {
			q.match(d.Document, all)
			if strings.Contains(why, match.ManualApproval) {
				q.Recommendation = "Automatic approval would accept the proposed match. Please approve it because auto-approval is off."
			}
			if strings.Contains(why, "banner") && !strings.Contains(strings.Join(q.Notes, " "), "banner") {
				q.Notes = append(q.Notes, why)
			}
		} else {
			q.Question = "Would you like to try matching the book again?"
			q.Choices = []Choice{{"r", "retry", "Retry matching"}}
		}
	case book.ChaptersStage:
		if d.Document != nil && d.Document.FinalChapters != nil {
			q.chapters(d.Document)
		} else {
			q.Question = "Would you like to try listening again?"
			q.Choices = []Choice{{"r", "retry", "Retry chapter detection"}}
		}
	case book.Intake:
		q.Question = "Are these files in the right order?"
		q.Choices = []Choice{{"y", "yes", "Use this order and continue"}}
		if strings.Contains(why, "order.txt") && d.Document != nil {
			q.Notes = []string{"The filenames and track numbers disagree.", strings.TrimSpace(intake.OrderText(d.Document.Source.Files))}
			if strings.Contains(why, "several albums:") || strings.Contains(why, "different album names:") {
				q.Notes = append(q.Notes, "These files have different album names. Check that they belong to the same book.")
			}
			q.Choices = append(q.Choices, Choice{"e", "order", "Edit the order"})
		} else {
			q.Question = "Do these files belong to one book?"
			q.Choices = []Choice{{"y", "yes", "Confirm one book and continue"}}
		}
	case book.Transform:
		q.Question = "Keep the converted audio?"
		q.Choices = []Choice{{"y", "yes", "Keep this audio and continue"}, {"r", "retry", "Convert the files again"}}
	case book.Ready:
		if len(q.Notes) > 0 {
			q.Notes[0] = strings.NewReplacer(" (fix in 040 Match)", "", " (fix in 050 Chapters)", "", " (fix in 020 Transform)", "").Replace(why)
		}
		switch {
		case strings.Contains(why, "already in the library:"):
			q.Question = "What should happen to the older recording?"
			q.Choices = []Choice{{"k", "keep", "Import as a separate book"}, {"r", "replace", "Replace the audio in the existing book"}}
		case strings.Contains(why, "050 Chapters"):
			q.Question = "Would you like to correct the chapters?"
			q.Choices = []Choice{{"e", "edit", "Edit the list and preview changes"}}
			if d.Document != nil && d.Document.FinalChapters != nil {
				for i := range d.Document.FinalChapters.List {
					q.Marks = append(q.Marks, chapterMark(d.Document, i))
				}
			}
		case strings.Contains(why, "040 Match"):
			q.Question = "Which details need correcting?"
			q.Choices = []Choice{{"c", "set", "Edit a field and repeat the checks"}}
			q.Fields = fields
		default:
			q.Question = "Try the checks again?"
			q.Choices = []Choice{{"r", "retry", "Repeat the checks before import"}}
		}
	case book.Import:
		if strings.HasPrefix(why, "this would rename the folder:") {
			q.Question = "Keep the current folder name and update the book?"
			q.Choices = []Choice{{"y", "yes", "Update the book in its current folder"}}
		} else {
			q.Question = "Try importing the book again?"
			q.Choices = []Choice{{"r", "retry", "Retry import"}}
		}
	case book.Publish:
		q.Notes = publishNotes(d, why)
		if strings.Contains(why, "can't reach") || strings.Contains(why, "book not found") || strings.Contains(why, "library file changed") {
			q.Question = "Check the library again?"
			q.Choices = []Choice{{"r", "retry", "Check again"}}
		} else {
			q.Question = "The library already contains this book. Accept these differences?"
			q.Notes = append(q.Notes, "Accepting records these differences and finishes the import. Checking again requests a new scan.")
			q.Choices = []Choice{{"y", "yes", "Accept differences and finish"}, {"r", "retry", "Check again"}}
		}
		q.Choices = append(q.Choices, Choice{"s", "skip", "Leave waiting"})
		return q
	default:
		q.Question = "Continue with this book?"
		q.Choices = []Choice{yes}
	}
	q.Choices = append(q.Choices, Choice{"s", "skip", "Leave waiting"})
	return q
}

func (q *Question) chapters(d *book.Document) {
	v := d.FinalChapters
	q.Question = "Are the chapters right?"
	q.Choices = []Choice{{"y", "yes", fmt.Sprintf("Accept all %d chapters and continue", len(v.List))}, {"p", "play", "Play around a mark"}, {"m", "move", "Move a mark"}, {"r", "rename", "Rename a chapter"}, {"e", "edit", "Edit the list and preview changes"}}
	var other []Mark
	for i := range v.List {
		m := chapterMark(d, i)
		if m.Doubt == "" {
			other = append(other, m)
		} else {
			q.Marks = append(q.Marks, m)
		}
	}
	source := chapters.SourceName(v.Origin)
	if v.Origin == "edition" {
		source = "Audible"
	}
	if v.Origin == "file_joins" {
		source = "the boundaries between files"
	}
	q.Notes = []string{fmt.Sprintf("%d chapters from %s · %d to check", len(v.List), source, len(q.Marks))}
	if v.Reason != "" {
		q.Notes = append(q.Notes, v.Reason)
	}
	q.Recommendation = "Automatic approval would accept this list."
	if len(q.Marks) > 0 {
		q.Recommendation = "Automatic approval would stop here. Check the flagged chapters or accept the list as shown."
	}
	if len(other) > 0 {
		if q.All {
			q.Choices = append(q.Choices, Choice{"a", "differences", "Hide other chapters"})
		} else {
			q.Choices = append(q.Choices, Choice{"a", "all", "Show all chapters"})
		}
	}
	q.Marks = append(q.Marks, other...)
}
