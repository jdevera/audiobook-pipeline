package review

import (
	"strconv"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func publishNotes(d service.Detail, message string) []string {
	var notes []string
	var previous string
	parts := strings.NewReplacer("; Plex: ", "\nPlex: ", "; Audiobookshelf: ", "\nAudiobookshelf: ", "; can't reach ", "\ncan't reach ").Replace(message)
	for line := range strings.SplitSeq(parts, "\n") {
		server, rest, ok := strings.Cut(line, ": ")
		if !ok || (server != "Plex" && server != "Audiobookshelf") {
			notes = append(notes, line)
			continue
		}
		if server != previous {
			notes = append(notes, "", server)
			previous = server
		}
		if rest == "the narrators differ" && d.Document != nil && d.Document.Details != nil {
			notes = append(notes, "  Narrators", "    Shows     Not recorded. Check again to see the names.",
				"    Approved  "+names(d.Document.Details.Credits, "narrator"))
			continue
		}
		field, values, ok := strings.Cut(rest, ": shows ")
		if !ok {
			field, values, ok = strings.Cut(rest, " \u2014 shows ")
		}
		shown, approved, compared := strings.Cut(values, `" and approved `)
		if !compared {
			shown, approved, compared = strings.Cut(values, "\" \u00b7 approved ")
		}
		if !ok || !compared {
			notes = append(notes, "  "+rest)
			continue
		}
		notes = append(notes, "  "+field, "    Shows     "+unquote(shown+`"`), "    Approved  "+unquote(approved))
	}
	return notes
}

func unquote(text string) string {
	s, err := strconv.Unquote(text)
	if err != nil {
		return text
	}
	return s
}
