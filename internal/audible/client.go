package audible

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type Client struct {
	HTTP     *http.Client
	Base     func(string) string
	Audnexus string
}

var hosts sync.Map
var ErrNotBook = errors.New("not a book")

func retryDelay(value string, attempt int) time.Duration {
	delay := time.Duration(attempt+1) * time.Second
	if seconds, err := strconv.Atoi(value); err == nil {
		delay = time.Duration(min(seconds, 60)) * time.Second
	} else if date, err := http.ParseTime(value); err == nil {
		delay = time.Until(date)
	}
	return min(delay, time.Minute)
}

var domains = map[string]string{"us": "com", "uk": "co.uk", "es": "es", "ca": "ca", "au": "com.au", "de": "de", "fr": "fr", "it": "it", "in": "in", "jp": "co.jp"}

func Link(store, asin string) string {
	return profileLink(store, "pd", asin)
}

func AuthorLink(store, asin, name string) string {
	name = book.DefaultCredentials().LookupName(name)
	slug := strings.Join(strings.Fields(strings.ReplaceAll(name, ".", "")), "-")
	return profileLink(store, "author/"+url.PathEscape(slug), asin)
}

func profileLink(store, path, asin string) string {
	if !ValidStore(store) || asin == "" {
		return ""
	}
	return "https://www.audible." + domains[store] + "/" + path + "/" + url.PathEscape(asin)
}
func ValidStore(store string) bool { return domains[store] != "" }
func EditionLink(value string) (string, bool) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 || parts[0] != "pd" {
		return "", false
	}
	for store, domain := range domains {
		if host == "audible."+domain {
			return strings.ToUpper(parts[len(parts)-1]) + ":" + store, true
		}
	}
	return "", false
}
func (c *Client) catalog(store string) string {
	if c.Base != nil {
		return strings.TrimRight(c.Base(store), "/")
	}
	return "https://api.audible." + domains[store] + "/1.0/catalog/products"
}
func (c *Client) get(ctx context.Context, address string) ([]byte, bool, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, false, err
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return nil, false, errors.New("invalid request URL")
	}
	gate, _ := hosts.LoadOrStore(u.Hostname(), make(chan struct{}, 1))
	sem := gate.(chan struct{})
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
	client := http.Client{}
	if c.HTTP != nil {
		client = *c.HTTP
	}
	client.Jar = nil
	for attempt := range 3 {
		request, cancel := context.WithTimeout(ctx, 20*time.Second)
		req, err := http.NewRequestWithContext(request, "GET", address, nil)
		if err != nil {
			cancel()
			return nil, false, err
		}
		req.Header.Set("User-Agent", "abp")
		res, err := client.Do(req)
		if err != nil {
			cancel()
			if attempt < 2 && ctx.Err() == nil {
				select {
				case <-ctx.Done():
					return nil, false, ctx.Err()
				case <-time.After(retryDelay("", attempt)):
					continue
				}
			}
			return nil, false, err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 32<<20+1))
		err = errors.Join(err, res.Body.Close())
		cancel()
		if err != nil {
			return nil, false, err
		}
		if len(body) > 32<<20 {
			return nil, false, errors.New("reply too large")
		}
		switch {
		case res.StatusCode == 404:
			return nil, false, nil
		case res.StatusCode == 200:
			return body, true, nil
		case res.StatusCode == 400:
			var data struct{ Error struct{ Code string } }
			if json.Unmarshal(body, &data) == nil && data.Error.Code == "CONTENT_TYPE_MISMATCH" {
				return nil, false, ErrNotBook
			}
			return nil, false, fmt.Errorf("%s: HTTP 400", u.Host)
		case attempt < 2 && (res.StatusCode == 429 || res.StatusCode >= 500):
			delay := retryDelay(res.Header.Get("Retry-After"), attempt)
			select {
			case <-ctx.Done():
				return nil, false, ctx.Err()
			case <-time.After(delay):
			}
		default:
			return nil, false, fmt.Errorf("%s: HTTP %d", u.Host, res.StatusCode)
		}
	}
	return nil, false, errors.New("request failed")
}
func (c *Client) Cover(ctx context.Context, address string) ([]byte, bool, error) {
	return c.get(ctx, address)
}
