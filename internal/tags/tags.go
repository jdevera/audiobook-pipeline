package tags

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type Tag struct{ Atom, Name, Value string }

func (t Tag) Key() string {
	if t.Atom == "----" {
		return t.Name
	}
	return t.Atom
}

func For(d *book.Document) []Tag { return WithNotes(d, nil) }

func WithNotes(d *book.Document, note func(string)) []Tag {
	v := d.Details
	var tags []Tag
	add := func(atom, value string) {
		if value != "" {
			tags = append(tags, Tag{Atom: atom, Value: value})
		}
	}
	free := func(name, value string) {
		if value != "" {
			tags = append(tags, Tag{"----", name, value})
		}
	}
	list := func(atom string, names []string, sep string) {
		value := strings.Join(names, sep)
		if utf8.RuneCountInString(value) > 255 && len(names) > 1 {
			for len(names) > 1 && utf8.RuneCountInString(value) > 255 {
				names = names[:len(names)-1]
				value = strings.Join(names, sep)
			}
			if note != nil {
				note("shortened " + atom + " at a whole name")
			}
		}
		add(atom, value)
	}
	credits := map[string][]string{}
	for _, c := range v.Credits {
		if c.Name != "" {
			credits[c.Role] = append(credits[c.Role], c.Name)
		}
	}
	add("©nam", v.Title)
	add("©alb", v.Title)
	add("aART", v.FileUnder)
	list("©ART", credits["author"], ", ")
	list("©wrt", credits["narrator"], "; ")
	list("©gen", v.Genres, "; ")
	add("©day", v.ReleaseDate)
	add("ldes", v.Description)
	sort := v.SortTitle
	if len(v.Series) > 0 {
		series := v.Series[0]
		group := series.Name
		if series.Position != "" {
			group += ", Book #" + series.Position
		}
		if utf8.RuneCountInString(group) <= 255 {
			add("©grp", group)
		}
		if sort == "" {
			sort = strings.TrimSpace(series.Name+" "+series.Position) + " - " + v.Title
		}
	}
	add("soal", sort)
	add("trkn", "1/1")
	add("disk", "1/1")
	add("stik", "audiobook")
	add("pgap", "on")
	free("SUBTITLE", v.Subtitle)
	if v.Audible != nil {
		free("ASIN", v.Audible.ASIN)
		free("WWWAUDIOFILE", audible.Link(v.Audible.Store, v.Audible.ASIN))
	}
	lang := v.Language
	if tag, err := language.Parse(lang); err == nil {
		lang = display.English.Tags().Name(tag)
	}
	free("LANGUAGE", lang)
	free("PUBLISHER", v.Publisher)
	free("TRANSLATOR", strings.Join(credits["translator"], "; "))
	if v.OriginalYear != 0 {
		free("ORIGINALDATE", strconv.Itoa(v.OriginalYear))
	}
	free("EDIT_NOTE", d.Source.EditNote)
	free("ABP_ID", d.ID)
	if len(v.Series) > 0 {
		free("SERIES", v.Series[0].Name)
		free("SERIES-PART", v.Series[0].Position)
	}
	return tags
}
