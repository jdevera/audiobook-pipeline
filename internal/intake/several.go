package intake

import (
	"regexp"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

var suffix = regexp.MustCompile(`(?i)(^|[ ,:.\[(\-]+)(disc|cd|part)\s*\d+(\s+of\s+\d+)?[)\]]?$`)

func LooksLikeSeveral(f []book.SourceFile) (albums []string, several bool) {
	seen := map[string]bool{}
	for _, file := range f {
		album := strings.TrimSpace(suffix.ReplaceAllString(strings.TrimSpace(file.Album), ""))
		key := strings.ToLower(album)
		if key != "" && !seen[key] {
			albums = append(albums, album)
			seen[key] = true
		}
	}
	return albums, len(albums) > 1
}
