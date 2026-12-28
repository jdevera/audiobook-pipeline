package authors

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

type replies struct {
	down  bool
	calls int
}

func (r *replies) RoundTrip(req *http.Request) (*http.Response, error) {
	r.calls++
	var body []byte
	var err error
	code := 200
	switch {
	case r.down:
		code = 403
	case req.URL.Host == "images-na.ssl-images-amazon.com":
		var buf bytes.Buffer
		err = jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 20, 20)), nil)
		body = buf.Bytes()
	case req.URL.Path == "/authors" && req.URL.Query().Get("name") == "Robert Charles Wilson":
		body, err = os.ReadFile("../audible/testdata/audnexus-authors.json")
	case req.URL.Path == "/authors/B000AP9AGU":
		body, err = os.ReadFile("../audible/testdata/audnexus-author.json")
	case req.URL.Path == "/authors/B001HMKG1S":
		body = []byte(`{"asin":"B001HMKG1S","name":"Robert Charles Wilson"}`)
	default:
		code = 404
	}
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body))}, err
}

func TestAuthor(t *testing.T) {
	for _, down := range []bool{false, true} {
		dir := t.TempDir()
		db, err := store.Open(filepath.Join(dir, "db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		r := &replies{down: down}
		m := Manager{Store: db, Client: &audible.Client{Audnexus: "https://nexus.test", HTTP: &http.Client{Transport: r}}}
		d := &book.Details{FileUnder: "Robert Charles Wilson", Credits: []book.Credit{{Role: "author", Name: "Robert Charles Wilson", ASIN: "B001HMKG1S"}}, Audible: &book.Audible{Store: "us"}}
		err = m.Record(t.Context(), dir, d)
		if (err != nil) != down {
			t.Fatal(err)
		}
		if down {
			if err = m.Set(t.Context(), d.FileUnder, "bio", "My correction", nil); err != nil {
				t.Fatal(err)
			}
			r.down = false
			if err = m.Record(t.Context(), dir, d); err != nil {
				t.Fatal(err)
			}
		}
		a, err := m.Find(t.Context(), d.FileUnder)
		if err != nil || a.ASIN != "B000AP9AGU" || a.Bio == "" || down && a.Bio != "My correction" {
			t.Fatal(a, err)
		}
		if _, err = os.Stat(filepath.Join(dir, "author.jpg")); err != nil {
			t.Fatal(err)
		}
		calls := r.calls
		if err = m.Record(t.Context(), dir, d); err != nil || r.calls != calls {
			t.Fatal(err, r.calls)
		}
		if err = m.Set(t.Context(), d.FileUnder, "other_names", "R. Wilson", nil); err != nil {
			t.Fatal(err)
		}
		if other, err := m.Find(t.Context(), "R. Wilson"); err != nil || other.ID != a.ID {
			t.Fatal(other, err)
		}
		path := filepath.Join(dir, "author.json")
		if err = os.WriteFile(path, []byte("manual"), 0600); err != nil {
			t.Fatal(err)
		}
		if err = m.Set(t.Context(), a.Name, "bio", "Changed", nil); err == nil {
			t.Fatal("overwrote a manual edit")
		}
		raw, err := os.ReadFile(path)
		if err != nil || strings.TrimSpace(string(raw)) != "manual" {
			t.Fatal(err, string(raw))
		}
		if _, err = m.Find(t.Context(), "unknown"); !errors.Is(err, store.ErrNotFound) {
			t.Fatal(err)
		}
	}
}
