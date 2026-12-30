package audible

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type person struct{ Name, ASIN string }
type product struct {
	ASIN, Title, Subtitle, Language string
	Publisher                       string                  `json:"publisher_name"`
	ReleaseDate                     string                  `json:"release_date"`
	Summary                         string                  `json:"publisher_summary"`
	Fallback                        string                  `json:"merchandising_summary"`
	Format                          string                  `json:"format_type"`
	Minutes                         int                     `json:"runtime_length_min"`
	Images                          map[string]string       `json:"product_images"`
	Assets                          []struct{ Name string } `json:"asset_details"`
	Authors, Narrators              []person
	Series                          []struct{ Title, Sequence string }
	Categories                      []struct {
		Root   string
		Ladder []person
	} `json:"category_ladders"`
}

const groups = "product_desc,always-returned,product_extended_attrs,contributors,series,media,category_ladders,product_attrs"

func (c *Client) Search(ctx context.Context, store, title, author string) ([]book.Edition, error) {
	q := url.Values{"title": {title}, "response_groups": {groups}, "image_sizes": {"500,2400"}, "num_results": {"10"}}
	if author != "" {
		q.Set("author", author)
	}
	data, ok, err := c.get(ctx, c.catalog(store)+"?"+q.Encode())
	if err != nil || !ok {
		return nil, err
	}
	var result struct{ Products []product }
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	var editions []book.Edition
	for _, p := range result.Products {
		if p.Title != "" && p.ASIN != "" {
			editions = append(editions, p.edition(store))
		}
	}
	return editions, nil
}
func (c *Client) Product(ctx context.Context, store, asin string) (book.Edition, bool, error) {
	data, ok, err := c.get(ctx, c.catalog(store)+"/"+url.PathEscape(asin)+"?image_sizes=500,2400&response_groups="+groups)
	if err != nil || !ok {
		return book.Edition{}, false, err
	}
	var result struct{ Product product }
	if err = json.Unmarshal(data, &result); err != nil {
		return book.Edition{}, false, err
	}
	if result.Product.Title == "" {
		return book.Edition{}, false, nil
	}
	if result.Product.ASIN != asin {
		return book.Edition{}, false, fmt.Errorf("unexpected ASIN %s", result.Product.ASIN)
	}
	return result.Product.edition(store), true, nil
}

var companionPDF = regexp.MustCompile(`(?i)\b(?:accompanying|companion|supplemental|downloadable|included|bonus)\s+pdf\b|\bpdf (?:is )?(?:included|available|provided)\b`)

func (p product) edition(store string) book.Edition {
	e := book.Edition{ASIN: p.ASIN, Store: store, Title: p.Title, Subtitle: p.Subtitle, Publisher: p.Publisher, ReleaseDate: p.ReleaseDate, Minutes: p.Minutes, Abridged: p.Format == "abridged", Language: strings.ToLower(p.Language)}
	e.Language = book.LanguageCode(e.Language)
	e.Description = PlainText(p.Summary)
	if e.Description == "" {
		e.Description = PlainText(p.Fallback)
	}
	e.CompanionPDF = companionPDF.MatchString(e.Description)
	for _, asset := range p.Assets {
		if strings.EqualFold(asset.Name, "pdf") {
			e.CompanionPDF = true
		}
	}
	for _, a := range p.Authors {
		n, r := ParseCredit(a.Name)
		e.Credits = append(e.Credits, book.Credit{Name: n, Role: r, ASIN: a.ASIN})
	}
	for _, a := range p.Narrators {
		name := strings.TrimSpace(a.Name)
		if plain := book.WithoutDoctorTitle(name); plain != name {
			name = "Dr. " + plain
		}
		e.Credits = append(e.Credits, book.Credit{Name: name, Role: "narrator", ASIN: a.ASIN})
	}
	for _, s := range p.Series {
		e.Series = append(e.Series, book.Series{Name: s.Title, Position: s.Sequence})
	}
	for _, series := range e.Series {
		if series.Name == "" || series.Position == "" {
			continue
		}
		for _, suffix := range []string{" (" + series.Name + " " + series.Position + ")", " [" + series.Name + " " + series.Position + "]"} {
			e.Title = strings.TrimSuffix(e.Title, suffix)
		}
	}
	for _, cat := range p.Categories {
		for _, item := range cat.Ladder {
			if !slices.Contains(e.Genres, item.Name) {
				e.Genres = append(e.Genres, item.Name)
			}
		}
	}
	size := 0
	for key, address := range p.Images {
		n, err := strconv.Atoi(key)
		if err == nil && n > size && address != "" {
			size = n
			e.ImageURL = address
		}
	}
	return e
}
