package audible

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
)

type Author struct {
	ASIN, Name, Description, Image string
}

func (c *Client) authorURL(store, id, name string) string {
	base := c.Audnexus
	if base == "" {
		base = "https://api.audnex.us"
	}
	path := strings.TrimRight(base, "/") + "/authors"
	q := url.Values{"region": {store}}
	if id != "" {
		path += "/" + url.PathEscape(id)
	} else {
		q.Set("name", name)
	}
	return path + "?" + q.Encode()
}

func (c *Client) Author(ctx context.Context, store, id string) (Author, error) {
	var a Author
	data, ok, err := c.get(ctx, c.authorURL(store, id, ""))
	if err != nil || !ok {
		return a, err
	}
	err = json.Unmarshal(data, &a)
	a.Description = PlainText(a.Description)
	return a, err
}

func (c *Client) SearchAuthors(ctx context.Context, store, name string) ([]Author, error) {
	var out []Author
	data, ok, err := c.get(ctx, c.authorURL(store, "", name))
	if err != nil || !ok {
		return nil, err
	}
	err = json.Unmarshal(data, &out)
	return out, err
}
