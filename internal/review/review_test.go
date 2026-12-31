package review

import (
	"context"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type chapterSink struct {
	service.Service
	text string
}

func (s *chapterSink) Set(_ context.Context, _, field, text string) error {
	if field != "approved_chapters" {
		panic(field)
	}
	s.text = text
	return nil
}

func TestQuestions(t *testing.T) {
	for _, tc := range []struct {
		stage          book.Stage
		reason, action string
	}{
		{book.ChaptersStage, "cannot download speech model: timeout", "retry"},
		{book.ChaptersStage, "can't find the speech program", "retry"},
		{book.Intake, "check order.txt, then approve", "order"},
		{book.Ready, "already in the library: Spin", "keep"},
		{book.Import, "this would rename the folder: A → B", "yes"},
		{book.Publish, "Plex: book not found", "retry"},
		{book.Publish, "Plex: the author differs", "yes"},
	} {
		d := service.Detail{Book: book.Book{ID: "b1", Stage: tc.stage, Status: book.NeedsApproval}, Document: &book.Document{},
			Events: []journal.Event{{Stage: tc.stage, Kind: "NEEDS YOU", Message: tc.reason}}}
		q := Ask(d, false)
		if !q.Offers(tc.action) || !q.Offers("skip") || tc.action == "retry" && q.Offers("yes") {
			t.Fatal(q)
		}
	}
}

func TestDecisionLabels(t *testing.T) {
	for _, stage := range []book.Stage{book.Intake, book.Transform, book.Match, book.ChaptersStage, book.Ready, book.Import, book.Publish} {
		d := service.Detail{Book: book.Book{Stage: stage, Status: book.NeedsApproval}, Document: &book.Document{Details: &book.Details{Title: "Spin"}}}
		q := Ask(d, false)
		for _, c := range q.Choices {
			if c.Label == "Yes" || c.Label == "Skip" || c.Label == "Try again" {
				t.Fatal(stage, c)
			}
		}
	}
}
func TestPublishReview(t *testing.T) {
	for _, format := range []struct{ field, separator string }{
		{": shows ", " and "},
		{" \u2014 shows ", " and "},
		{" \u2014 shows ", " \u00b7 "},
	} {
		d := service.Detail{Book: book.Book{ID: "b1", Stage: book.Publish, Status: book.NeedsApproval}, Events: []journal.Event{{Stage: book.Publish, Kind: "NEEDS YOU", Message: `Plex: Title` + format.field + `"Other"` + format.separator + `approved "Spin"; Audiobookshelf: Narrators` + format.field + `"Sam Brown"` + format.separator + `approved "Sam Bell"`}}}
		q := Ask(d, false)
		for _, want := range []string{"Plex\n", "Audiobookshelf\n", "Shows     Other", "Approved  Spin", "Shows     Sam Brown", "Approved  Sam Bell"} {
			if !strings.Contains(q.Text(), want) {
				t.Fatal(q.Text())
			}
		}
		if q.Choices[0].Label != "Accept differences and finish" || q.Choices[1].Label != "Check again" || q.Choices[2].Label != "Leave waiting" {
			t.Fatal(q.Choices)
		}
	}
}
func TestMatchPoints(t *testing.T) {
	d := &book.Document{TitleGuess: "Spin", Source: book.Source{Tags: book.Clues{Author: "A"}}, Audio: &book.Audio{Duration: 3600}, Editions: []book.Edition{{Title: "Spin", Minutes: 60, Credits: []book.Credit{{Role: "author", Name: "A"}}}, {Title: "Spin", Minutes: 80}, {Title: "Other", Minutes: 80}}, Details: &book.Details{Title: "Spin"}}
	q := Ask(service.Detail{Book: book.Book{Stage: book.Match, Status: book.NeedsApproval}, Document: d}, false)
	for _, candidate := range q.Editions[:2] {
		total := 0
		for _, clue := range candidate.Evidence {
			total += clue.Earned
			if clue.Field == "Narrator" && (clue.Earned != 0 || clue.Weight != 2) {
				t.Fatal(clue)
			}
		}
		if total != candidate.Points {
			t.Fatal(candidate)
		}
	}
	if q.Editions[0].Points != 11 || q.Editions[1].Points != 5 || q.Editions[2].Points != -1 || !strings.Contains(q.Text(), "11/13") || strings.Contains(q.Text(), "Rank 1") {
		t.Fatal(q.Text())
	}
}

func TestMatchLanguageAndTitleEvidence(t *testing.T) {
	d := &book.Document{TitleGuess: "The Scout Mindset", Source: book.Source{Tags: book.Clues{Title: "The Scout Mindset - Why Some People See Things Clearly and Others Don't", Language: "english"}}, Audio: &book.Audio{Duration: 23164}, Editions: []book.Edition{{Title: "The Scout Mindset", Subtitle: "Why Some People See Things Clearly and Others Don't", Language: "en", Minutes: 386, Store: "us", ASIN: "test"}}, Details: &book.Details{Title: "The Scout Mindset", Language: "en", Audible: &book.Audible{Store: "us", ASIN: "test"}}}
	q := Ask(service.Detail{Book: book.Book{Stage: book.Match, Status: book.NeedsApproval}, Document: d}, false)
	for _, clue := range q.Editions[0].Evidence {
		if (clue.Field == "Language" || clue.Field == "Length" || clue.Field == "Title") && clue.Result != "Agrees" {
			t.Fatal(clue)
		}
	}
	if strings.Contains(q.Text(), "Proposal: en") || strings.Contains(q.Text(), "Proposal: The Scout Mindset") {
		t.Fatal(q.Text())
	}
}

func TestMatchEditionsUpFront(t *testing.T) {
	e := book.Edition{Title: "Spin", Publisher: "Press", ReleaseDate: "2020-01-02", Language: "en", Store: "us", ASIN: "US1", Minutes: 282, Credits: []book.Credit{{Role: "narrator", Name: "Sam Bell"}}}
	uk, es := e, e
	uk.Store, uk.ASIN = "uk", "UK1"
	es.Store, es.ASIN, es.Minutes = "es", "ES1", 300
	d := service.Detail{Book: book.Book{ID: "b1", Stage: book.Match, Status: book.NeedsApproval}, Document: &book.Document{
		TitleGuess: "Spin", Audio: &book.Audio{Duration: 282 * 60}, Editions: []book.Edition{es, e, uk},
		Details: &book.Details{Title: "Spin", Audible: &book.Audible{Store: e.Store, ASIN: e.ASIN}, Credits: e.Credits},
	}, Events: []journal.Event{{Stage: book.Match, Kind: "NEEDS YOU", Message: "No doubts. Please approve this match because auto-approval is off."}}}
	for _, all := range []bool{false, true} {
		q := Ask(d, all)
		if q.Editions[0].Number != 2 || q.Editions[0].Rank != 1 || !q.Editions[0].Selected || q.Editions[1].Rank != 1 || q.Editions[2].Rank != 2 || q.Editions[2].Number != 1 {
			t.Fatal(q.Editions)
		}
		if !strings.Contains(q.Editions[1].Summary, "Same") || !strings.Contains(q.Editions[2].Summary, "300 min") {
			t.Fatal(q.Editions)
		}
		for _, want := range []string{"Selected", "US1", "UK1", "ES1", "282 min", "300 min", "first", "auto-approval is off"} {
			if !strings.Contains(q.Text(), want) {
				t.Fatal(q.Text())
			}
		}
	}
	d.Document.Details.Audible = &book.Audible{Store: uk.Store, ASIN: uk.ASIN}
	d.Document.Corrections = map[string]book.Correction{"edition": {Value: "UK1:uk"}}
	q := Ask(d, false)
	if !strings.Contains(q.Text(), "You chose") || q.Selected != 3 || !q.Editions[1].Selected {
		t.Fatal(q.Text())
	}
}

func TestEditionEvidenceAndDetails(t *testing.T) {
	e := book.Edition{Title: "Spin", Store: "uk", ASIN: "UK1", Minutes: 60, Description: "Full description", Cover: &book.Cover{Width: 2400, Height: 2400}, Chapters: book.EditionChapters{List: []book.Chapter{{Title: "Opening"}, {Start: 300, Title: "Second"}}}, Credits: []book.Credit{{Role: "author", Name: "KC Davis"}}}
	d := service.Detail{Book: book.Book{Stage: book.Match, Status: book.NeedsApproval}, Document: &book.Document{TitleGuess: "Spin", Source: book.Source{Tags: book.Clues{Author: "K D Davis"}}, Audio: &book.Audio{Duration: 3600}, Editions: []book.Edition{e}, Details: &book.Details{Title: "Spin", Audible: &book.Audible{Store: e.Store, ASIN: e.ASIN}}}}
	q := Ask(d, false)
	if !strings.Contains(q.Text(), "K D Davis") || !strings.Contains(q.Text(), "KC Davis") || strings.Contains(q.Text(), "Full description") || !strings.Contains(q.Text(), "2400") || !strings.Contains(q.Text(), "2 chapters") {
		t.Fatal(q.Text())
	}
	if text := Ask(d, true).Text(); !strings.Contains(text, "Full description") || !strings.Contains(text, "00:05:00.000") || !strings.Contains(text, "Second") {
		t.Fatal(text)
	}
}

func TestDifferencesAndAllFields(t *testing.T) {
	d := service.Detail{Book: book.Book{ID: "b1", Stage: book.Match, Status: book.NeedsApproval}, Document: &book.Document{
		Source:  book.Source{Tags: book.Clues{Author: "K D Davis", Title: "Spin", Narrator: "K C Davis"}},
		Details: &book.Details{Title: "Spin", Publisher: "Penguin", Description: "Long description", Credits: []book.Credit{{Role: "author", Name: "KC Davis"}, {Role: "narrator", Name: "KC Davis"}}},
	}}
	q := Ask(d, false)
	if q.Question != "Is this the right book?" || !q.Offers("all") || !strings.Contains(q.Text(), "K D Davis") || strings.Contains(q.Text(), "Long description") {
		t.Fatal(q)
	}
	if !strings.Contains(Ask(d, true).Text(), "Long description") {
		t.Fatal("missing full details")
	}
}

func TestSavedLastMark(t *testing.T) {
	d := &book.Document{Details: &book.Details{Title: "Spin"}, Audio: &book.Audio{Duration: 11010.640},
		FinalChapters: &book.FinalChapters{Origin: "edition", List: []book.FinalChapter{
			{Chapter: book.Chapter{Title: "One"}}, {Chapter: book.Chapter{Title: "Excerpt", Start: 11010.611}, Doubt: `heard "". no nearby pause`},
		}}}
	q := Ask(service.Detail{Book: book.Book{Stage: book.ChaptersStage, Status: book.NeedsApproval}, Document: d}, false)
	for _, text := range []string{q.Text(), ProposalText(d)} {
		if !strings.Contains(text, "29 ms") || !strings.Contains(text, "may be missing") || strings.Contains(text, "no nearby pause") || !strings.Contains(text, "00:00:00.029") {
			t.Fatal(text)
		}
	}
}
func TestChapterDraft(t *testing.T) {
	d := service.Detail{Book: book.Book{ID: "b1", Stage: book.ChaptersStage, Status: book.NeedsApproval}, Document: &book.Document{
		Audio: &book.Audio{Duration: 60}, FinalChapters: &book.FinalChapters{List: []book.FinalChapter{
			{Chapter: book.Chapter{Title: "Opening"}}, {Chapter: book.Chapter{Start: 20, Title: "Two"}}, {Chapter: book.Chapter{Start: 50, Title: "Excerpt"}},
		}},
	}}
	a := Answer{Action: "edit", Value: "00:00:00.000 Opening\n00:00:21.000 Second\n"}
	draft, err := a.ChapterDraft(d)
	if err != nil || len(draft.Removed) != 2 || len(draft.Added) != 1 || !strings.Contains(draft.Removed[1], "Excerpt") || !strings.Contains(draft.Added[0], "Second") {
		t.Fatal(draft, err)
	}
	if !draft.Question().Offers("apply") || !draft.Question().Offers("discard") || !draft.Question().Offers("edit") {
		t.Fatal(draft.Question())
	}
	if _, err := (Answer{Action: "rename", Mark: 2, Value: "Two"}).ChapterDraft(d); err == nil {
		t.Fatal("accepted unchanged draft")
	}
}
func TestChapterRecommendation(t *testing.T) {
	d := service.Detail{Book: book.Book{Stage: book.ChaptersStage, Status: book.NeedsApproval}, Document: &book.Document{
		Audio: &book.Audio{Duration: 60},
		FinalChapters: &book.FinalChapters{Origin: "file_joins", List: []book.FinalChapter{
			{Chapter: book.Chapter{Title: "Spin 001"}, Doubt: "chapter name is a placeholder", Heard: "Opening credits"},
			{Chapter: book.Chapter{Title: "Chapter 1", Start: 12}},
		}},
	}}
	q := Ask(d, false)
	if !strings.Contains(q.Text(), "Automatic approval would stop") || q.Marks[0].Heard != "Opening credits" || !strings.Contains(q.Marks[0].Doubt, "Rename") {
		t.Fatal(q)
	}
	d.Document.FinalChapters.List[0].Doubt = ""
	if !strings.Contains(Ask(d, false).Text(), "Automatic approval would accept") {
		t.Fatal("missing automatic decision")
	}
}

func TestChapterNumbers(t *testing.T) {
	d := service.Detail{Book: book.Book{ID: "b1", Stage: book.ChaptersStage, Status: book.NeedsApproval}, Document: &book.Document{
		FinalChapters: &book.FinalChapters{Origin: "edition", List: []book.FinalChapter{
			{Chapter: book.Chapter{Title: "One"}}, {Chapter: book.Chapter{Title: "Two", Start: 20}, Doubt: "no nearby pause"},
		}},
	}}
	q := Ask(d, false)
	if len(q.Marks) != 2 || q.Marks[0].Number != 2 || q.Marks[1].Number != 1 || q.Marks[1].Duration != "00:00:20.000" || q.Marks[0].Duration != "" {
		t.Fatal(q)
	}
	if !q.Offers("all") || !strings.Contains(q.Text(), "Check this chapter") || strings.Contains(q.Text(), "00:00:00.000") {
		t.Fatal(q.Text())
	}
	full := Ask(d, true)
	if !full.Offers("differences") || !strings.Contains(full.Text(), "Other chapters") || !strings.Contains(full.Text(), "00:00:00.000") {
		t.Fatal(full.Text())
	}
	s := &chapterSink{}
	for _, a := range []Answer{{Action: "move", Mark: 2, Value: "00:00:21.500"}, {Action: "rename", Mark: 2, Value: "Introduction"}} {
		if err := a.Apply(t.Context(), s, d); err != nil || !strings.HasPrefix(s.text, "00:00:00.000 One\n") || !strings.Contains(s.text, a.Value) {
			t.Fatal(s.text, err)
		}
	}
	if err := (Answer{Action: "move", Mark: 2, Value: "00:00:00.000"}).Apply(t.Context(), s, d); err == nil {
		t.Fatal("accepted overlapping marks")
	}
}
