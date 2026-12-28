package intake

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func digit(c byte) bool { return c >= '0' && c <= '9' }
func digits(s string) int {
	i := 0
	for i < len(s) && digit(s[i]) {
		i++
	}
	return i
}
func natural(a, b string) int {
	left, right := a, b
	for len(a) > 0 && len(b) > 0 {
		if digit(a[0]) && digit(b[0]) {
			i, j := digits(a), digits(b)
			x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(x) != len(y) {
				return len(x) - len(y)
			}
			if x != y {
				return strings.Compare(x, y)
			}
			a, b = a[i:], b[j:]
			continue
		}
		if a[0] != b[0] {
			return int(a[0]) - int(b[0])
		}
		a, b = a[1:], b[1:]
	}
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(left, right)
}
func SortFiles(f []book.SourceFile) (ordered []book.SourceFile, clear bool) {
	ordered = slices.Clone(f)
	slices.SortFunc(ordered, func(a, b book.SourceFile) int { return natural(a.Path, b.Path) })
	seen := map[[2]int]bool{}
	conflict := false
	for i, file := range ordered {
		key := [2]int{file.Disc, file.Track}
		if file.Track <= 0 || seen[key] {
			return ordered, true
		}
		seen[key] = true
		if i > 0 {
			prev := ordered[i-1]
			if prev.Disc > file.Disc || prev.Disc == file.Disc && prev.Track > file.Track {
				conflict = true
			}
		}
	}
	return ordered, !conflict
}
func order(path string, files []book.SourceFile, approved bool) ([]book.SourceFile, error) {
	if approved {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return ParseOrder(files, string(data))
	}
	return files, book.WriteFile(path, []byte(OrderText(files)))
}
func orderName(name string) string {
	if strings.ContainsAny(name, "\r\n") || strings.HasPrefix(name, "\"") {
		return fmt.Sprintf("%q", name)
	}
	return name
}
func OrderText(files []book.SourceFile) string {
	var lines []string
	for _, f := range files {
		if f.Ignored != "" {
			continue
		}
		lines = append(lines, orderName(f.Path))
	}
	return strings.Join(lines, "\n") + "\n"
}
func ParseOrder(files []book.SourceFile, text string) ([]book.SourceFile, error) {
	byName := map[string]book.SourceFile{}
	for _, file := range files {
		if file.Ignored == "" {
			byName[orderName(file.Path)] = file
		}
	}
	var result []book.SourceFile
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		name := strings.TrimSuffix(line, "\r")
		f, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("order.txt: unexpected path %q", name)
		}
		result = append(result, f)
		delete(byName, name)
	}
	if len(byName) > 0 {
		return nil, errors.New("order.txt: missing files")
	}
	return result, nil
}
