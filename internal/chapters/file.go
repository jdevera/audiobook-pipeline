package chapters

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

var line = regexp.MustCompile(`^(\d{2,}):([0-5]\d):([0-5]\d)\.(\d{3}) (.+)$`)

func ParseFile(b []byte) ([]book.Chapter, error) {
	var list []book.Chapter
	for i, row := range strings.Split(strings.TrimSuffix(string(b), "\n"), "\n") {
		match := line.FindStringSubmatch(strings.TrimSuffix(row, "\r"))
		if match == nil {
			return nil, fmt.Errorf("invalid chapter on line %d", i+1)
		}
		hours, err := strconv.ParseInt(match[1], 10, 32)
		if err != nil {
			return nil, err
		}
		minutes, _ := strconv.Atoi(match[2])
		seconds, _ := strconv.Atoi(match[3])
		ms, _ := strconv.Atoi(match[4])
		list = append(list, book.Chapter{Start: float64(hours*3600+int64(minutes*60+seconds)) + float64(ms)/1000, Title: match[5]})
	}
	return list, nil
}
func ValidateList(text string, duration float64) ([]book.Chapter, error) {
	list, err := ParseFile([]byte(text))
	if err != nil {
		return nil, err
	}
	if list[0].Start != 0 {
		return nil, errors.New("the first chapter must start at zero")
	}
	for i, m := range list {
		if i > 0 && m.Start <= list[i-1].Start {
			return nil, errors.New("each chapter must start after the previous one")
		}
		if duration > 0 && m.Start >= duration {
			return nil, errors.New("a chapter starts at or after the end of the book")
		}
	}
	return list, nil
}
func Timestamp(seconds float64) string {
	ms := int64(math.Round(seconds * 1000))
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
func Format(list []book.Chapter) string {
	var out strings.Builder
	for _, c := range list {
		fmt.Fprintf(&out, "%s %s\n", Timestamp(c.Start), c.Title)
	}
	return out.String()
}
