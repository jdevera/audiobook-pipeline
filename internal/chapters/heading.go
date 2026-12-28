package chapters

import (
	"regexp"
	"strconv"
	"strings"
)

type Heading struct {
	Number    int
	Text      string
	Silent    bool
	interlude bool
}

var track = regexp.MustCompile(`^\s*(?:\d{3,}|0\d)\s*(?:[.\-–—]\s*|\s+)(.+)$`)
var divider = regexp.MustCompile(`\s+[-–—]\s+`)
var interlude = regexp.MustCompile(`(?i)^i[-.]\s*\d+\b`)
var romanPrefix = regexp.MustCompile(`(?i)^([ivxlcdm]+)\s*[-–—.:)]`)

func roman(word string) int {
	rest := strings.ToLower(word)
	value := 0
	for _, group := range []struct {
		unit  int
		forms []string
	}{
		{1000, []string{"m", "mm", "mmm"}},
		{100, []string{"c", "cc", "ccc", "cd", "d", "dc", "dcc", "dccc", "cm"}},
		{10, []string{"x", "xx", "xxx", "xl", "l", "lx", "lxx", "lxxx", "xc"}},
		{1, []string{"i", "ii", "iii", "iv", "v", "vi", "vii", "viii", "ix"}},
	} {
		for i := len(group.forms) - 1; i >= 0; i-- {
			if strings.HasPrefix(rest, group.forms[i]) {
				rest = strings.TrimPrefix(rest, group.forms[i])
				value += (i + 1) * group.unit
				break
			}
		}
	}
	if rest != "" {
		return 0
	}
	return value
}

func announcedAt(tokens []string) (int, int) {
	if len(tokens) != 0 {
		if n := roman(tokens[0]); n > 0 {
			return n, 1
		}
	}
	return numberAt(tokens)
}

var continued = regexp.MustCompile(`(?i)(?:^|\s)\(?(?:continued|continuaci[oó]n)\)?$`)
var silent = regexp.MustCompile(`^(?:(?:opening|end|closing|final) )?credits$|^(?:opening|end|closing|intro|introduction|outro|epigraph|dedication|apertura|inicio|final|cierre|introducci[oó]n|epigrafe|dedicatoria|creditos(?: (?:de )?(?:inicio|apertura|cierre|finales|iniciales))?)$`)
var words = func() map[string]int {
	result := map[string]int{}
	for i := 1; i < 100; i++ {
		for _, w := range numbers(i)[1:] {
			result[w] = i
		}
	}
	return result
}()

func dropTrack(title string) string {
	if m := track.FindStringSubmatch(title); m != nil {
		return strings.TrimSpace(m[1])
	}
	return title
}

func announcement(w string) bool {
	switch w {
	case "chapter", "part", "book", clean("capítulo"), "parte", "libro":
		return true
	}
	return false
}

func numberAt(tokens []string) (int, int) {
	if len(tokens) == 0 {
		return 0, 0
	}
	if n, err := strconv.Atoi(tokens[0]); err == nil && n > 0 {
		return n, 1
	}
	for count := min(3, len(tokens)); count > 0; count-- {
		if n := words[strings.Join(tokens[:count], " ")]; n != 0 {
			return n, count
		}
	}
	return 0, 0
}

func ParseHeading(title string) Heading {
	title = dropTrack(strings.TrimSpace(title))
	h := Heading{Silent: continued.MatchString(title)}
	title = strings.TrimSpace(continued.ReplaceAllString(title, ""))
	h.Silent = h.Silent || silent.MatchString(clean(title))
	h.interlude = interlude.MatchString(title)
	if h.interlude {
		title = title[2:]
	}
	parts := divider.Split(title, -1)
	for i, part := range parts {
		tokens := strings.Fields(clean(part))
		if len(tokens) == 0 {
			continue
		}
		n, count := numberAt(tokens)
		if announcement(tokens[0]) {
			tokens = tokens[1:]
			n, count = announcedAt(tokens)
		} else if i == 0 && romanPrefix.MatchString(title) {
			n, count = roman(tokens[0]), 1
		}
		if n == 0 {
			break
		}
		h.Number = n
		if count < len(tokens) {
			h.Text = strings.Join(tokens[count:], " ")
			if i+1 < len(parts) {
				h.Text += " " + strings.Join(parts[i+1:], " ")
			}
			return h
		}
		title = strings.Join(parts[i+1:], " ")
	}
	h.Text = title
	return h
}

func letters(s string) []rune {
	return []rune(strings.Map(func(r rune) rune {
		if r == ' ' || r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, clean(s)))
}

func similarity(target, heard []rune) float64 {
	return editScore(target, heard[:min(len(target), len(heard))])
}
func editScore(target, heard []rune) float64 {
	if len(target) == 0 {
		return 0
	}
	row := make([]int, len(heard)+1)
	for i := range row {
		row[i] = i
	}
	for i, a := range target {
		prev := row[0]
		row[0] = i + 1
		for j, b := range heard {
			cost := 0
			if a != b {
				cost = 1
			}
			prev, row[j+1] = row[j+1], min(row[j]+1, row[j+1]+1, prev+cost)
		}
	}
	return 1 - float64(row[len(heard)])/float64(len(target))
}

func Hear(heard string, h Heading) (float64, int) {
	score, word, _ := hear(heard, h)
	return score, word
}

func hear(heard string, h Heading) (score float64, word int, numbered bool) {
	tokens := strings.Fields(clean(heard))
	target := letters(h.Text)
	for i := range min(25, len(tokens)) {
		rest := tokens[i:]
		if i == 0 && h.interlude && (rest[0] == "primero" || rest[0] == "interludio" || rest[0] == "interlude" || rest[0] == "i") {
			rest = rest[1:]
			if len(rest) == 0 {
				break
			}
		}
		announced := announcement(rest[0])
		if announced {
			value := similarity(target, letters(strings.Join(rest, " ")))
			if value > score {
				score, word = value, i
			}
			rest = rest[1:]
		}
		n, count := numberAt(rest)
		if announced {
			n, count = announcedAt(rest)
		}
		matched := n != 0 && n == h.Number
		if i == 0 {
			numbered = matched
		}
		if matched {
			rest = rest[count:]
		}
		value := similarity(target, letters(strings.Join(rest, " ")))
		// A short name can gain a letter in transcription. Compare the whole word too.
		if matched && i == 0 && len(rest) > 0 && len(target) > 0 {
			value = max(value, editScore(target, letters(rest[0])))
		}
		if matched {
			if len(target) == 0 {
				value = 1
			} else if announced || i == 0 && value >= .2-1e-9 || i > 0 && value > 0 {
				value = (1 + value) / 2
			}
		}
		if value > score {
			score, word = value, i
		}
		if numbered && score >= .6 {
			break
		}
	}
	return score, word, numbered
}
