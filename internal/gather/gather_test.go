package gather

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type transport func(*http.Request) (*http.Response, error)

func TestSelectingSavedEditionDoesNotRepeatSearch(t *testing.T) {
	d := &book.Document{TitleGuess: "Spin", Editions: []book.Edition{{Store: "uk", ASIN: "B002V0Q3UI", FoundBy: "search"}}}
	s := Stage{}
	key := s.Inputs(d)
	d.Corrections = map[string]book.Correction{"edition": {Value: "B002V0Q3UI:uk"}}
	if s.Inputs(d) != key {
		t.Fatal("saved edition needs no new search")
	}
	d.Corrections["edition"] = book.Correction{Value: "B002V0Q3UI:us"}
	if s.Inputs(d) == key {
		t.Fatal("new store requires lookup")
	}
}

func TestRankByPlayableDuration(t *testing.T) {
	d := &book.Document{TitleGuess: "Spin", Source: book.Source{Files: []book.SourceFile{{Duration: 300}, {Duration: 300}, {Duration: 600, Ignored: "duplicate"}}}}
	editions := []book.Edition{{Title: "Spin", Minutes: 20}, {Title: "Spin", Minutes: 10}}
	key := (Stage{}).Inputs(d)
	d.Audio = &book.Audio{Duration: 1200}
	if ranked(d, editions)[0] != 1 || (Stage{}).Inputs(d) != key {
		t.Fatal("ranking should depend on playable source tracks")
	}
}

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGatherStage(t *testing.T) {
	var calls []string
	var covers int
	var img bytes.Buffer
	jpeg.Encode(&img, image.NewRGBA(image.Rect(0, 0, 20, 20)), nil)
	c := &audible.Client{Base: func(store string) string { return "https://catalog.test/" + store }, Audnexus: "https://nexus.test", HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		code := 200
		var body string
		switch r.URL.Host {
		case "images.test":
			covers++
			body = img.String()
			if !strings.HasSuffix(r.URL.Path, "/large") {
				t.Error(r.URL)
			}
		case "nexus.test":
			code = 404
		case "catalog.test":
			calls = append(calls, r.URL.Path+" "+r.URL.Query().Get("author"))
			switch {
			case strings.HasSuffix(r.URL.Path, "/B002V0Q3UI"):
				body = `{"product":{"asin":"B002V0Q3UI","title":"Spin"}}`
			case r.URL.Query().Get("author") != "":
				body = `{"products":[]}`
			default:
				var items []string
				for i := range 7 {
					items = append(items, fmt.Sprintf(`{"asin":"B%09d","title":"Spin","product_images":{"500":"https://images.test/small","2400":"https://images.test/large"}}`, i))
				}
				body = `{"products":[` + strings.Join(items, ",") + `]}`
			}
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}}
	s := Stage{Client: c, Stores: []string{"us", "uk"}}
	d := &book.Document{TitleGuess: "Spin", Source: book.Source{Tags: book.Clues{Author: "Wilson", ASIN: "B002V0Q3UI", Store: "uk"}}}
	dir := t.TempDir()
	r, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Message != "10 editions, 9 covers" || len(d.Editions) != 10 || covers != 9 || !strings.HasPrefix(calls[0], "/uk/") || !strings.Contains(calls[1], "Wilson") {
		t.Fatal(r, err, calls, covers)
	}
	for _, e := range d.Editions {
		if e.Cover != nil {
			if e.Cover.File != "gathered/covers/edition-"+e.Store+"-"+e.ASIN+".jpg" {
				t.Fatal(e.Cover.File)
			}
			if _, err = os.Stat(dir + "/" + e.Cover.File); err != nil {
				t.Fatal(err)
			}
		}
	}
}
func TestQueryAuthorInitials(t *testing.T) {
	for _, name := range []string{"K C Davis", "K.C. Davis", "K. C. Davis", "KC Davis"} {
		d := &book.Document{TitleGuess: name + " - Spin", Source: book.Source{Tags: book.Clues{Author: "KC Davis"}}}
		titles, author := queries(d)
		if titles[0] != "Spin" || author != "KC Davis" {
			t.Fatal(titles, author)
		}
	}
}
func TestQueryDecorations(t *testing.T) {
	for _, name := range []string{"Alice - Spin [B002V0Q3UI] (Unabridged)", "Alice - Spin (Spin, Book 1) (MP3)", "Alice - Spin [M4B]"} {
		titles, author := queries(&book.Document{TitleGuess: name})
		if titles[0] != "Spin" || author != "Alice" {
			t.Fatal(titles, author)
		}
	}
	titles, _ := queries(&book.Document{TitleGuess: "TheFirst90Days", Source: book.Source{Tags: book.Clues{Title: "The First 90 Days"}}})
	if titles[0] != "The First 90 Days" {
		t.Fatal(titles)
	}
}
func TestEnrichLimitAndBrokenCovers(t *testing.T) {
	var requests int
	client := &audible.Client{Base: func(string) string { return "https://catalog.test" }, Audnexus: "https://nexus.test", HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		body := ""
		code := 200
		switch r.URL.Host {
		case "catalog.test":
			if strings.HasSuffix(r.URL.Path, "B002V0Q3UI") {
				body = `{"product":{"asin":"B002V0Q3UI","title":"Spin"}}`
			} else {
				var items []string
				for i := range 30 {
					items = append(items, fmt.Sprintf(`{"asin":"B%09d","title":"Spin","product_images":{"2400":"https://images.test/%d"}}`, i, i))
				}
				body = `{"products":[` + strings.Join(items, ",") + `]}`
			}
		case "nexus.test":
			requests++
			code = 404
		case "images.test":
			body = "broken"
			if r.URL.Path == "/1" {
				code = 404
			}
		}
		return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	d := &book.Document{TitleGuess: "Spin", Source: book.Source{Tags: book.Clues{ASIN: "B002V0Q3UI", Store: "us"}}}
	var notes string
	result, err := (Stage{Client: client, Stores: []string{"us"}}).Run(t.Context(), t.TempDir(), d, false, func(s string) { notes += s })
	if err != nil || requests != 20 || len(d.Editions) != 10 || result.Message != "10 editions, 0 covers" || !strings.Contains(notes, "B000000000") || !strings.Contains(notes, "B000000001") || !strings.Contains(notes, "B000000008") {
		t.Fatal(err, requests, result, notes)
	}
}

func TestSubtitleSearch(t *testing.T) {
	for _, title := range []string{"Sapiens - A Brief History of Humankind", "Sapiens: A Brief History of Humankind"} {
		var calls []string
		client := &audible.Client{Base: func(string) string { return "https://catalog.test" }, Audnexus: "https://nexus.test", HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			code := 404
			body := ""
			if r.URL.Host == "catalog.test" {
				code = 200
				q := r.URL.Query()
				calls = append(calls, q.Get("title")+"|"+q.Get("author"))
				body = `{"products":[]}`
				if q.Get("title") == "Sapiens" {
					body = `{"products":[{"asin":"B000000001","title":"Sapiens"}]}`
				}
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})}}
		d := &book.Document{TitleGuess: title, Source: book.Source{Tags: book.Clues{Author: "Harari"}}}
		_, err := (Stage{Client: client, Stores: []string{"us"}}).Run(t.Context(), t.TempDir(), d, false, nil)
		if err != nil || len(d.Editions) != 1 || strings.Join(calls, ",") != title+"|Harari,A Brief History of Humankind|Harari,Sapiens|Harari" {
			t.Fatal(err, calls)
		}
	}
}

func TestSearchOrder(t *testing.T) {
	for _, sep := range []string{" - ", ": ", ". ", ", 3. "} {
		clue := "Series" + sep + "Book"
		name := "Collection" + sep + "Title"
		d := &book.Document{TitleGuess: name, Source: book.Source{Tags: book.Clues{Author: "Author", Title: clue}}}
		var calls []string
		client := &audible.Client{Base: func(string) string { return "https://catalog.test" }, Audnexus: "https://nexus.test", HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			code := 404
			body := ""
			if r.URL.Host == "catalog.test" {
				code = 200
				q := r.URL.Query()
				calls = append(calls, q.Get("title")+"|"+q.Get("author"))
				body = `{"products":[]}`
				if q.Get("title") == "Title" {
					body = `{"products":[{"asin":"B000000001","title":"Title"}]}`
				}
			}
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})}}
		_, err := (Stage{Client: client, Stores: []string{"us"}}).Run(t.Context(), t.TempDir(), d, false, nil)
		if err != nil || len(d.Editions) != 1 || strings.Join(calls, ";") != clue+"|Author;"+name+"|Author;Book|Author;Title|Author" {
			t.Fatal(err, calls)
		}
	}
}

func TestSpanishStoreFirst(t *testing.T) {
	var calls []string
	c := &audible.Client{Base: func(store string) string { return "https://catalog.test/" + store }, HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"products":[]}`))}, nil
	})}}
	s := Stage{Client: c, Stores: []string{"us", "uk", "es"}}
	d := &book.Document{TitleGuess: "Juramentada", Source: book.Source{Tags: book.Clues{Language: "es"}}}
	_, err := s.Run(t.Context(), t.TempDir(), d, false, nil)
	if err != nil || strings.Join(calls, ",") != "/es,/us,/uk" {
		t.Fatal(err, calls)
	}
}
