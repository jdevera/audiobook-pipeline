package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func authorRoutes(mux *http.ServeMux, newService func(string) service.Service) {
	mux.HandleFunc("GET "+prefix+"authors", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		s := newService("")
		if name != "" {
			v, err := s.Author(r.Context(), name)
			reply(w, v, err)
			return
		}
		list, err := s.Authors(r.Context())
		reply(w, list, err)
	})
	mux.HandleFunc("POST "+prefix+"authors", func(w http.ResponseWriter, r *http.Request) {
		var a correction
		if !read(w, r, &a) {
			return
		}
		err := newService(r.Header.Get("Abp-Actor")).SetAuthor(r.Context(), a.ID, a.Field, a.Value, nil)
		reply(w, struct{}{}, err)
	})
	mux.HandleFunc("POST "+prefix+"author-photo", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, service.MaxCover))
		if err == nil {
			err = newService(r.Header.Get("Abp-Actor")).SetAuthor(r.Context(), r.URL.Query().Get("name"), "photo", "", raw)
		}
		reply(w, struct{}{}, err)
	})
}
func (c *clientService) Authors(ctx context.Context) ([]book.Author, error) {
	var list []book.Author
	err := c.call(ctx, "authors", nil, &list)
	return list, err
}
func (c *clientService) Author(ctx context.Context, name string) (book.Author, error) {
	var a book.Author
	err := c.call(ctx, "authors?name="+url.QueryEscape(name), nil, &a)
	return a, err
}
func (c *clientService) SetAuthor(ctx context.Context, name, field, value string, photo []byte) error {
	if field != "photo" {
		return c.call(ctx, "authors", correction{name, field, value}, &struct{}{})
	}
	if len(photo) > service.MaxCover {
		return &service.Error{Code: "refused", Message: "photo exceeds 20 MB"}
	}
	res, err := c.transfer(ctx, "author-photo?name="+url.QueryEscape(name), bytes.NewReader(photo))
	if err != nil {
		return err
	}
	return res.Body.Close()
}
