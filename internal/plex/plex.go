package plex

import (
	"context"
	"fmt"
	"net/url"

	"github.com/jdevera/audiobook-pipeline/internal/servers"
)

type Client struct{ servers.Config }

func (Client) Name() string { return "Plex" }

type container struct {
	MediaContainer struct {
		Directory []struct{ Key, Title string }
		Metadata  []struct {
			RatingKey, ParentRatingKey, Title, TitleSort, ParentTitle, Studio, Summary, Thumb string
			Year                                                                              int
			Duration                                                                          float64
			Style, Genre                                                                      []struct{ Tag string }
			Media                                                                             []struct{ Part []struct{ File string } }
		}
	}
}

func (c Client) library(ctx context.Context) (string, error) {
	var reply container
	if err := c.Request(ctx, c.Name(), "GET", "/library/sections", &reply); err != nil {
		return "", err
	}
	var entries [][2]string
	for _, d := range reply.MediaContainer.Directory {
		entries = append(entries, [2]string{d.Title, d.Key})
	}
	return c.LibraryID(c.Name(), entries)
}

func (c Client) Scan(ctx context.Context, folder string) error {
	_, err := c.Translate(folder)
	if err != nil {
		return err
	}
	id, err := c.library(ctx)
	if err != nil {
		return err
	}
	return c.Request(ctx, c.Name(), "GET", "/library/sections/"+id+"/refresh", nil)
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
	var reply container
	if err = c.Request(ctx, c.Name(), "GET", "/library/sections/"+id+"/all?type=10", &reply); err != nil {
		return "", false, err
	}
	var fallback string
	for _, track := range reply.MediaContainer.Metadata {
		for _, media := range track.Media {
			for _, part := range media.Part {
				if part.File == path {
					return track.ParentRatingKey, track.ParentRatingKey != "", nil
				}
				if servers.Equal(part.File, path) {
					fallback = track.ParentRatingKey
				}
			}
		}
	}
	return fallback, fallback != "", nil
}
func (c Client) Refresh(ctx context.Context, id string) error {
	return c.Request(ctx, c.Name(), "PUT", "/library/metadata/"+url.PathEscape(id)+"/refresh", nil)
}
func (c Client) Show(ctx context.Context, id string) (servers.Shown, error) {
	var reply container
	if err := c.Request(ctx, c.Name(), "GET", "/library/metadata/"+url.PathEscape(id), &reply); err != nil {
		return servers.Shown{}, err
	}
	if len(reply.MediaContainer.Metadata) != 1 {
		return servers.Shown{}, fmt.Errorf("%s: missing album", c.Name())
	}
	a := reply.MediaContainer.Metadata[0]
	if a.Duration == 0 {
		var tracks container
		if err := c.Request(ctx, c.Name(), "GET", "/library/metadata/"+url.PathEscape(id)+"/children", &tracks); err != nil {
			return servers.Shown{}, err
		}
		for _, track := range tracks.MediaContainer.Metadata {
			a.Duration += track.Duration
		}
	}
	out := servers.Shown{ID: id, Title: a.Title, SortTitle: a.TitleSort, Author: a.ParentTitle, Publisher: a.Studio, Description: a.Summary, Year: a.Year, Duration: a.Duration / 1000, HasCover: a.Thumb != ""}
	for _, v := range a.Style {
		out.Narrators = append(out.Narrators, v.Tag)
	}
	for _, v := range a.Genre {
		out.Genres = append(out.Genres, v.Tag)
	}
	return out, nil
}
