package servers

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type Shown struct {
	ID, Title, SortTitle, Author string
	Authors, Narrators, Genres   []string
	Publisher, Description       string
	Year                         int
	Duration                     float64
	Chapters                     []book.Chapter
	HasCover                     bool
	CoverSum                     string
}

type Server interface {
	Name() string
	Scan(context.Context, string) error
	Find(context.Context, string) (string, bool, error)
	Refresh(context.Context, string) error
	Show(context.Context, string) (Shown, error)
}

type Config struct {
	URL, Root, Path, Library, TokenFile string
}

func (c Config) Translate(path string) (string, error) {
	rel, err := filepath.Rel(c.Root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("file outside the library")
	}
	base := c.Path
	if base == "" {
		base = c.Root
	}
	return filepath.ToSlash(filepath.Join(base, rel)), nil
}

func Equal(a, b string) bool { return a == b || norm.NFC.String(a) == norm.NFC.String(b) }

func (c Config) LibraryID(server string, entries [][2]string) (string, error) {
	title := c.Library
	if title == "" {
		title = "Audiobooks"
	}
	var id string
	for _, entry := range entries {
		if entry[0] != title {
			continue
		}
		if id != "" {
			return "", fmt.Errorf("%s: ambiguous library %q", server, title)
		}
		id = entry[1]
	}
	if id == "" {
		return "", fmt.Errorf("%s: library %q not found", server, title)
	}
	return url.PathEscape(id), nil
}

func (c Config) Request(ctx context.Context, server, method, path string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.URL, "/")+path, nil)
	if err != nil {
		return fmt.Errorf("%s: invalid request", server)
	}
	req.Header.Set("Accept", "application/json")
	if c.TokenFile != "" {
		raw, err := os.ReadFile(c.TokenFile)
		if err != nil {
			return fmt.Errorf("%s: cannot read token file", server)
		}
		token := strings.TrimSpace(string(raw))
		if server == "Plex" {
			req.Header.Set("X-Plex-Token", token)
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(next *http.Request, prev []*http.Request) error {
		if next.URL.Host != prev[0].URL.Host || next.URL.Scheme != prev[0].URL.Scheme || len(prev) >= 10 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("can't reach %s", server)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("%s: HTTP %d", server, res.StatusCode)
	}
	const limit = 64 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(body) > limit {
		return fmt.Errorf("%s: unreadable or oversized reply", server)
	}
	if dest == nil {
		return nil
	}
	if data, ok := dest.(*[]byte); ok {
		*data = body
		return nil
	}
	if json.Unmarshal(body, dest) != nil {
		return fmt.Errorf("%s: invalid JSON", server)
	}
	return nil
}
