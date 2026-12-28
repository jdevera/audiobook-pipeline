package abs

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/servers"
)

type Client struct{ servers.Config }

func (Client) Name() string { return "Audiobookshelf" }

func (c Client) library(ctx context.Context) (string, error) {
	var reply struct{ Libraries []struct{ ID, Name string } }
	if err := c.Request(ctx, c.Name(), "GET", "/api/libraries", &reply); err != nil {
		return "", err
	}
	var entries [][2]string
	for _, d := range reply.Libraries {
		entries = append(entries, [2]string{d.Name, d.ID})
	}
	return c.LibraryID(c.Name(), entries)
}
func (c Client) Scan(ctx context.Context, folder string) error {
	if _, err := c.Translate(folder); err != nil {
		return err
	}
	id, err := c.library(ctx)
	if err != nil {
		return err
	}
	return c.Request(ctx, c.Name(), "POST", "/api/libraries/"+id+"/scan", nil)
}
func (c Client) Find(ctx context.Context, file string) (string, bool, error) {
	path, err := c.Translate(file)
	if err != nil {
		return "", false, err
	}
	id, err := c.library(ctx)
	if err != nil {
		return "", false, err
	}
	var reply struct{ Results []struct{ ID, Path string } }
	if err = c.Request(ctx, c.Name(), "GET", "/api/libraries/"+id+"/items?limit=0&minified=0", &reply); err != nil {
		return "", false, err
	}
	var fallback string
	for _, item := range reply.Results {
		if item.Path == path || item.Path == filepath.Dir(path) {
			return item.ID, item.ID != "", nil
		}
		if servers.Equal(item.Path, path) || servers.Equal(item.Path, filepath.Dir(path)) {
			fallback = item.ID
		}
	}
	return fallback, fallback != "", nil
}
func (c Client) Refresh(ctx context.Context, id string) error {
	return c.Request(ctx, c.Name(), "POST", "/api/items/"+url.PathEscape(id)+"/scan", nil)
}
func (c Client) Show(ctx context.Context, id string) (servers.Shown, error) {
	var reply struct {
		Media struct {
			Duration float64
			Chapters []book.Chapter
			Metadata struct {
				Title, Publisher, Description string
				PublishedYear                 json.RawMessage
				Authors                       []struct{ Name string }
				Narrators, Genres             []string
			}
		}
	}
	path := "/api/items/" + url.PathEscape(id)
	if err := c.Request(ctx, c.Name(), "GET", path+"?expanded=1", &reply); err != nil {
		return servers.Shown{}, err
	}
	m := reply.Media.Metadata
	published := strings.Trim(string(m.PublishedYear), "\"")
	year, _ := strconv.Atoi(published)
	if date, err := time.Parse(time.DateOnly, published); err == nil {
		year = date.Year()
	}
	out := servers.Shown{ID: id, Title: m.Title, Publisher: m.Publisher, Description: m.Description, Year: year, Duration: reply.Media.Duration, Chapters: reply.Media.Chapters, Narrators: m.Narrators, Genres: m.Genres}
	for _, a := range m.Authors {
		out.Authors = append(out.Authors, a.Name)
	}
	if len(out.Authors) > 0 {
		out.Author = out.Authors[0]
	}
	var image []byte
	if err := c.Request(ctx, c.Name(), "GET", path+"/cover?raw=1", &image); err != nil {
		if err.Error() == c.Name()+": HTTP 404" {
			return out, nil
		}
		return out, err
	}
	if len(image) > 0 {
		out.HasCover = true
		out.CoverSum = fmt.Sprintf("%x", sha256.Sum256(image))
	}
	return out, nil
}
