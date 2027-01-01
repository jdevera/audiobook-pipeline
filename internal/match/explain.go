package match

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func SelectedEdition(d *book.Document) *book.Edition {
	if d.Details == nil || d.Details.Audible == nil {
		return nil
	}
	id := d.Details.Audible
	for i := range d.Editions {
		e := &d.Editions[i]
		if e.ASIN == id.ASIN && e.Store == id.Store {
			return e
		}
	}
	return nil
}

func SelectionReason(d *book.Document, selected *book.Edition) string {
	if d.Corrections["edition"].Value == selected.ASIN+":"+selected.Store {
		return "You chose this edition."
	}
	points, _ := Score(d, *selected)
	tied := false
	for i := range d.Editions {
		other := &d.Editions[i]
		if other == selected {
			continue
		}
		score, _ := Score(d, *other)
		if score == points {
			tied = true
			if !sameRecording(d.Credentials, *selected, *other) {
				return "Several editions tied. The first in search order is proposed. Compare their covers and chapter marks."
			}
		}
	}
	if tied {
		return "Several stores appear to list the same recording. The first equally good match in search order was selected."
	}
	if len(d.Editions) == 1 {
		return "This was the only edition found."
	}
	return "This edition ranks highest on the available clues. Title and length carry the most weight."
}

func creditNames(credits []book.Credit, role string) []string {
	var result []string
	for _, c := range credits {
		if c.Role == role && c.Name != "" {
			result = append(result, c.Name)
		}
	}
	return result
}

// A single shared narrator earns points, but it doesn't establish that
// the two recordings have the same cast.
func SameNarrators(rules *book.Credentials, files string, credits []book.Credit) bool {
	people := names.Split(rules.CreditNames(files), -1)
	narrators := creditNames(credits, "narrator")
	if files == "" || len(people) != len(narrators) {
		return false
	}
	key := func(name string) string {
		name = strings.TrimSpace(rules.CreditNames(name))
		return normalized(name)
	}
	for i, name := range people {
		people[i] = key(name)
	}
	for i, name := range narrators {
		narrators[i] = key(name)
	}
	slices.Sort(people)
	slices.Sort(narrators)
	return slices.Equal(people, narrators)
}

func likelyTypo(d *book.Document, e *book.Edition) bool {
	tags := d.Source.Tags
	year, _, _ := strings.Cut(e.ReleaseDate, "-")
	if tags.Title == "" || !sameName(tags.Title, *e) || tags.Year == "" || year != tags.Year ||
		d.Audio == nil || d.Audio.Duration <= 0 || e.Minutes <= 0 || !sameLength(d.Audio.Duration/60, e.Minutes) ||
		!SameNarrators(d.Credentials, tags.Narrator, e.Credits) {
		return false
	}
	authors := creditNames(e.Credits, "author")
	if len(authors) != 1 {
		return false
	}
	a, b := normalized(tags.Author), normalized(d.Credentials.AuthorNames(authors[0]))
	if len(a) != len(b) || len(a) < 2 {
		return false
	}
	differences := 0
	for i := range len(a) {
		if a[i] != b[i] {
			differences++
		}
	}
	return differences == 1
}

// Explain also handles proposals saved before the log included both names.
func Explain(d *book.Document, reason string) string {
	e := SelectedEdition(d)
	tags := d.Source.Tags
	switch {
	case strings.HasPrefix(reason, "the author differs"), reason == "the narrator differs":
		role, value, source := "author", tags.Author, "The files"
		if reason == "the narrator differs" {
			role, value = "narrator", tags.Narrator
		} else if _, author, ok := d.Query(); ok {
			value, source = author, "Your search"
		}
		credits := d.Details.Credits
		if e != nil {
			credits = e.Credits
		}
		other := strings.Join(creditNames(credits, role), "; ")
		if value == "" || other == "" {
			return reason
		}
		msg := fmt.Sprintf("%s say '%s' for the %s. Audible says '%s'.", source, value, role, other)
		if source == "Your search" {
			msg = fmt.Sprintf("You searched for '%s'. Audible says '%s'.", value, other)
		}
		if role == "author" && source == "The files" && e != nil && likelyTypo(d, e) {
			return msg + " The title, narrators, year and length agree, so this is probably a typo in the files."
		}
		if role == "narrator" {
			return msg + " This may be a different recording."
		}
		return msg + " Check that this is the right author."
	case reason == "the title differs":
		name, source := tags.Title, "The files"
		if name == "" {
			name = d.TitleGuess
		}
		if q, _, ok := d.Query(); ok {
			name, source = q, "Your search"
		}
		other := d.Details.Title
		if e != nil {
			other = e.Title
		}
		if source == "Your search" {
			return fmt.Sprintf("You searched for '%s'. Audible says '%s'. Check that this is the right book.", name, other)
		}
		return fmt.Sprintf("The files say '%s'. Audible says '%s'. Check that this is the right book.", name, other)
	case strings.HasPrefix(reason, "the length differs:"):
		return reason + ". This may be a different recording or some audio may be missing."
	case reason == "the abridged version differs":
		if e != nil && e.Abridged {
			return "Audible lists an abridged edition. The files don't say they are abridged. Check whether the recording is complete."
		}
		return "The filename says abridged. Audible lists the full book. Check which version you have."
	case reason == "found only by search, without an ID":
		return "The files have no Audible ID for this edition. A search found it, so check the recording before accepting it."
	case reason == "nothing fits":
		return "No Audible edition matched the files. Check the title and author or choose an edition yourself."
	case strings.HasPrefix(reason, "these fit equally well:"):
		return reason + ". Check the publisher and release year to choose the right edition."
	case reason == "no cover":
		return "Neither the files nor the selected edition supplied a usable cover. Add one before importing the book."
	case reason == "the cover is under 1000 px", reason == "the cover is not square":
		if c := d.Details.Cover; c != nil {
			return fmt.Sprintf("The cover is %d×%d px. A square image of at least 1000×1000 px works best.", c.Width, c.Height)
		}
	case reason == "the cover has Audible's banner":
		return "The cover has Audible's banner. It will appear on the book unless you replace the image."
	case reason == "no author", reason == "no narrator", reason == "no language":
		return "The proposal has " + reason + ". Add it before importing the book."
	}
	return reason
}
