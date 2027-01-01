package match

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/correct"
)

type Stage struct{ AutoApprove bool }

const ManualApproval = "No doubts. Please approve this match because auto-approval is off."

func (Stage) Number() book.Stage { return book.Match }
func sameRecording(rules *book.Credentials, a, b book.Edition) bool {
	year := func(date string) string {
		y, _, _ := strings.Cut(date, "-")
		return y
	}
	narrators := func(e book.Edition) []string {
		var names []string
		for _, c := range e.Credits {
			if c.Role == "narrator" {
				names = append(names, normalized(rules.CreditNames(c.Name)))
			}
		}
		return names
	}
	names := narrators(a)
	return a.Store != b.Store && a.Title != "" && normalized(a.Title) == normalized(b.Title) &&
		a.Publisher != "" && normalized(a.Publisher) == normalized(b.Publisher) &&
		year(a.ReleaseDate) != "" && year(a.ReleaseDate) == year(b.ReleaseDate) &&
		a.Language != "" && a.Language == b.Language && len(names) != 0 && slices.Equal(names, narrators(b))
}

func (s Stage) Inputs(d *book.Document) string {
	corrections := maps.Clone(d.Corrections)
	delete(corrections, "chapters")
	delete(corrections, "duplicate")
	if len(corrections) == 0 {
		corrections = nil
	}
	data, _ := json.Marshal(struct {
		Rules       int
		Title       string
		Tags        book.Clues
		Audio       *book.Audio
		Covers      []book.Cover
		Editions    []book.Edition
		Corrections map[string]book.Correction
		Auto        bool
		Credentials *book.Credentials
	}{17, d.TitleGuess, d.Source.Tags, d.Audio, d.Source.Covers, d.Editions, corrections, s.AutoApprove, d.Credentials})
	return string(data)
}
func editionLabel(e book.Edition) string {
	var parts []string
	if e.Publisher != "" {
		parts = append(parts, e.Publisher)
	}
	if e.ReleaseDate != "" {
		parts = append(parts, strings.SplitN(e.ReleaseDate, "-", 2)[0])
	}
	if len(parts) == 0 {
		return e.Store
	}
	return e.Store + " (" + strings.Join(parts, ", ") + ")"
}
func best(d *book.Document) (*book.Edition, []string) {
	asked := d.Corrections["edition"].Value
	if asked == "none" {
		return nil, nil
	}
	var winner *book.Edition
	var reasons []string
	var tied []string
	points := -1
	for i, e := range d.Editions {
		if asked != "" && asked != e.ASIN+":"+e.Store {
			continue
		}
		score, why := Score(d, e)
		if score < 0 && asked == "" {
			continue
		}
		if asked != "" {
			return &d.Editions[i], why
		}
		if score > points {
			winner = &d.Editions[i]
			points = score
			reasons = why
			tied = []string{editionLabel(e)}
		} else if score == points && !sameRecording(d.Credentials, *winner, e) {
			tied = append(tied, editionLabel(e))
		}
	}
	if len(tied) > 1 {
		reasons = append([]string{"these fit equally well: " + strings.Join(tied, ", ")}, reasons...)
	}
	return winner, reasons
}
func proposal(d *book.Document, e *book.Edition, reasons []string) *book.Details {
	v := &book.Details{Doubts: reasons}
	if e == nil {
		v.Title = sourceTitle(d)
		v.Language = d.Source.Tags.Language
		v.OriginalYear, _ = strconv.Atoi(d.Source.Tags.Year)
		tags := d.Source.Tags
		for _, c := range []book.Credit{
			{Name: cmp.Or(tags.AuthorCredit, tags.Author), Role: "author"},
			{Name: cmp.Or(tags.NarratorCredit, tags.Narrator), Role: "narrator"},
		} {
			if c.Name != "" {
				v.Credits = append(v.Credits, c)
			}
		}
		if d.Corrections["edition"].Value != "none" {
			v.Doubts = append(v.Doubts, "nothing fits")
		}
	} else {
		v.Audible = &book.Audible{ASIN: e.ASIN, Store: e.Store}
		v.Title = e.Title
		v.Subtitle = e.Subtitle
		v.Series = slices.Clone(e.Series)
		v.Credits = slices.Clone(e.Credits)
		v.Language = e.Language
		v.Publisher = e.Publisher
		v.ReleaseDate = e.ReleaseDate
		v.Description = e.Description
		v.Genres = slices.Clone(e.Genres)
		v.Tags = slices.Clone(e.Tags)
		v.Abridged = e.Abridged
		if e.FoundBy == "search" {
			_, _, complete := score(d, *e)
			if !complete {
				v.Doubts = append(v.Doubts, "found only by search, without an ID")
			}
		}
	}
	for _, credit := range v.Credits {
		if credit.Role == "author" {
			v.FileUnder = credit.Name
			break
		}
	}
	return v
}
func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	if err := ctx.Err(); err != nil {
		return book.Result{}, err
	}
	if approved && d.Details != nil {
		return book.Result{Outcome: book.Done, Message: message(d)}, nil
	}
	if err := Prepare(dir, d); err != nil {
		return book.Result{}, err
	}
	outcome := book.NeedsYou
	if s.AutoApprove && len(d.Details.Doubts) == 0 && d.Corrections["cover"].Value == "" {
		outcome = book.Done
	}
	msg := message(d)
	if outcome == book.NeedsYou {
		msg = "Is this the right book? " + msg
		if len(d.Details.Doubts) == 0 {
			if d.Corrections["cover"].Value != "" {
				msg += ". Confirm the chosen artwork before continuing."
			} else {
				msg += ". " + ManualApproval
			}
		}
	}
	return book.Result{Outcome: outcome, Message: msg}, nil
}

func Prepare(dir string, d *book.Document) error {
	e, reasons := best(d)
	checked := make(map[string]inspectedCover)
	d.Proposals = make([]*book.Details, len(d.Editions))
	for i := range d.Editions {
		candidate := &d.Editions[i]
		_, why := Score(d, *candidate)
		if candidate == e {
			why = reasons
		}
		v, err := prepare(d, dir, candidate, why, checked)
		if err != nil {
			return err
		}
		d.Proposals[i] = v
		if candidate == e {
			d.Details = v
		}
	}
	if e == nil {
		v, err := prepare(d, dir, nil, reasons, checked)
		if err != nil {
			return err
		}
		d.Details = v
	}
	return nil
}

func prepare(d *book.Document, dir string, e *book.Edition, reasons []string, checked map[string]inspectedCover) (*book.Details, error) {
	v := proposal(d, e, reasons)
	var candidates []book.Cover
	if e != nil && e.Cover != nil {
		candidates = append(candidates, *e.Cover)
	}
	if len(candidates) == 0 {
		candidates = append(candidates, d.Source.Covers...)
	}
	candidate := *d
	candidate.Details = v
	if err := correct.Apply(&candidate, book.Match); err != nil {
		return nil, err
	}
	if _, ok := d.Corrections["cover"]; ok {
		candidates = nil
		if v.Cover != nil {
			candidates = append(candidates, *v.Cover)
		}
	}
	for _, role := range []string{"author", "narrator"} {
		if !slices.ContainsFunc(v.Credits, func(c book.Credit) bool { return c.Role == role && c.Name != "" }) {
			v.Doubts = append(v.Doubts, "no "+role)
		}
	}
	if v.Language == "" {
		v.Doubts = append(v.Doubts, "no language")
	}
	cover, issues, err := chooseCover(dir, candidates, checked)
	if err != nil {
		return nil, err
	}
	v.Cover = cover
	if v.Cover != nil {
		v.Cover.From = ""
		if e != nil && e.Cover == nil && d.Corrections["cover"].Value == "" {
			v.Doubts = append(v.Doubts, "this edition has no cover. Confirm the artwork from the files or choose another image")
		}
	}
	v.Doubts = append(v.Doubts, issues...)
	return v, nil
}
func message(d *book.Document) string {
	v := d.Details
	name := v.Title
	if v.Audible != nil {
		name += fmt.Sprintf(" (%s %s)", v.Audible.Store, v.Audible.ASIN)
	}
	if d.Audio != nil {
		name += fmt.Sprintf(", %.1f h", d.Audio.Duration/3600)
	}
	if len(v.Doubts) == 0 {
		return name
	}
	var doubts []string
	for _, reason := range v.Doubts {
		doubts = append(doubts, Explain(d, reason))
	}
	return name + ". " + strings.Join(doubts, " ")
}
