package audible

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func (c *Client) nexus(store, asin, suffix string) string {
	base := c.Audnexus
	if base == "" {
		base = "https://api.audnex.us"
	}
	return strings.TrimRight(base, "/") + "/books/" + url.PathEscape(asin) + suffix + "?region=" + url.QueryEscape(store)
}
func (c *Client) Chapters(ctx context.Context, store, asin string) (book.EditionChapters, bool, error) {
	var result book.EditionChapters
	data, ok, err := c.get(ctx, c.nexus(store, asin, "/chapters"))
	if err != nil || !ok {
		return result, false, err
	}
	var reply struct {
		RuntimeLengthMs int64
		IsAccurate      bool
		Chapters        []struct {
			Title         string
			StartOffsetMs int64
		}
	}
	if err = json.Unmarshal(data, &reply); err != nil {
		return result, false, err
	}
	result.Accurate = reply.IsAccurate
	result.Seconds = float64(reply.RuntimeLengthMs) / 1000
	for _, chapter := range reply.Chapters {
		result.List = append(result.List, book.Chapter{Start: float64(chapter.StartOffsetMs) / 1000, Title: chapter.Title})
	}
	return result, true, nil
}
func (c *Client) Enrich(ctx context.Context, e *book.Edition) error {
	data, ok, err := c.get(ctx, c.nexus(e.Store, e.ASIN, ""))
	if err != nil {
		return err
	}
	if ok {
		var reply struct{ Genres []struct{ Name, Type string } }
		if err = json.Unmarshal(data, &reply); err != nil {
			return err
		}
		e.Genres = nil
		e.Tags = nil
		for _, g := range reply.Genres {
			switch g.Type {
			case "genre":
				e.Genres = append(e.Genres, g.Name)
			case "tag":
				e.Tags = append(e.Tags, g.Name)
			}
		}
	}
	ch, ok, err := c.Chapters(ctx, e.Store, e.ASIN)
	if ok {
		e.Chapters = ch
	}
	return err
}
