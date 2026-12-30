package audible

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func response(code int, data string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(data))}
}
func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func testClient(fn transport) *Client {
	return &Client{HTTP: &http.Client{Transport: fn}, Base: func(store string) string { return "https://catalog.test/" + store }, Audnexus: "https://nexus.test"}
}
func TestCompanionPDF(t *testing.T) {
	for _, tc := range []struct {
		summary string
		want    bool
	}{
		{"A companion PDF is included with this audiobook.", true},
		{"A guide to making PDF documents.", false},
		{"PLEASE NOTE: When you purchase this title, the accompanying PDF will be available in your Audible Library.", true},
	} {
		if got := (product{Summary: tc.summary}).edition("us").CompanionPDF; got != tc.want {
			t.Fatal(tc.summary, got)
		}
	}
}

func TestRepeatedDoctorTitle(t *testing.T) {
	p := product{Narrators: []person{{Name: "Dr. Dr. Alex Stone"}, {Name: "Sam Bell LPC"}}}
	credits := p.edition("us").Credits
	if credits[0].Name != "Dr. Alex Stone" || credits[1].Name != "Sam Bell LPC" {
		t.Fatal(credits)
	}
}
func TestSpinByID(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("User-Agent") != "abp" {
			t.Error("wrong agent")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/chapters"):
			return response(200, fixture(t, "audnexus-chapters-spin")), nil
		case r.URL.Host == "nexus.test":
			return response(200, fixture(t, "audnexus-spin")), nil
		case strings.HasSuffix(r.URL.Path, "/B002V0Q3UI"):
			return response(200, fixture(t, "product-spin-us")), nil
		default:
			return response(200, fixture(t, "search-spin-us")), nil
		}
	})
	e, ok, err := c.Product(t.Context(), "us", "B002V0Q3UI")
	if err != nil || !ok || e.Title != "Spin" || e.Minutes != 1048 || e.Credits[0].Name != "Robert Charles Wilson" || e.Series[0].Position != "1" || e.Language != "en" || !strings.Contains(e.ImageURL, "2400") {
		t.Fatal(e, ok, err)
	}
	ch, ok, err := c.Chapters(t.Context(), "us", e.ASIN)
	if err != nil || !ok || !ch.Accurate || ch.Seconds != 62921.85 || len(ch.List) != 30 || ch.List[1].Start != 445.965 {
		t.Fatal(ch, ok, err)
	}
	if err = c.Enrich(t.Context(), &e); err != nil || len(e.Genres) != 1 || len(e.Tags) != 3 || len(e.Chapters.List) != 30 {
		t.Fatal(e, err)
	}
	search, err := c.Search(t.Context(), "us", "Spin", "Robert Charles Wilson")
	if err != nil || len(search) != 2 || search[0].Title != "Vortex" || search[1].Title != "Axis" {
		t.Fatal(search, err)
	}
}
func TestStubIsNotFound(t *testing.T) {
	for _, name := range []string{"product-uk-id-in-us", "product-unknown-us"} {
		c := testClient(func(*http.Request) (*http.Response, error) { return response(200, fixture(t, name)), nil })
		if _, ok, err := c.Product(t.Context(), "us", "B0CFYLNWGG"); ok || err != nil {
			t.Fatal(ok, err)
		}
	}
}
func TestWrongStore404(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		name := "audnexus-wrong-region"
		if strings.HasSuffix(r.URL.Path, "/chapters") {
			name = "audnexus-chapters-wrong-region"
		}
		return response(404, fixture(t, name)), nil
	})
	if _, ok, err := c.Chapters(t.Context(), "us", "B0CFYLNWGG"); ok || err != nil {
		t.Fatal(ok, err)
	}
	e := book.Edition{ASIN: "B0CFYLNWGG", Store: "us", Genres: []string{"fallback"}}
	if err := c.Enrich(t.Context(), &e); err != nil || e.Genres[0] != "fallback" {
		t.Fatal(e, err)
	}
}
func TestRetryThenFail(t *testing.T) {
	var tries int
	c := testClient(func(r *http.Request) (*http.Response, error) {
		tries++
		res := response(503, "unavailable")
		if tries == 1 {
			res.StatusCode = 429
		}
		res.Header.Set("Retry-After", "0")
		return res, nil
	})
	if _, err := c.Search(t.Context(), "us", "Spin", ""); err == nil || tries != 3 {
		t.Fatal(tries, err)
	}
}
func TestOneRequestPerHost(t *testing.T) {
	var active atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if active.Add(1) != 1 {
			t.Error("overlapping requests")
		}
		defer active.Add(-1)
		time.Sleep(time.Millisecond)
		return response(200, `{"products":[]}`), nil
	})
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			if _, err := c.Search(t.Context(), "us", "A", "B"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}
func TestCredits(t *testing.T) {
	for _, v := range []struct{ name, clean, role string }{{"Dr. Kim TallBear - foreword", "Dr. Kim TallBear", "foreword"}, {"Alanis Morissette — Introduction", "Alanis Morissette", "introduction"}, {"Richard C. Schwartz PhD", "Richard C. Schwartz PhD", "author"}, {"Manuel Viciano Delibano - translator", "Manuel Viciano Delibano", "translator"}, {"X – prólogo", "X", "foreword"}, {"X - MD", "X - MD", "author"}, {"X - traductor", "X", "translator"}, {"X - ilustrador", "X", "illustrator"}} {
		n, r := ParseCredit(v.name)
		if n != v.clean || r != v.role {
			t.Fatal(v, n, r)
		}
	}
	if s := PlainText("<p>Hello &amp; <b>world</b></p><p>Again<br/>now</p>"); s != "Hello & world\n\nAgain\nnow" {
		t.Fatal(s)
	}
}
func TestSavedSearches(t *testing.T) {
	for _, name := range []string{"search-alien-us", "search-alien-uk", "search-juramentada-es"} {
		c := testClient(func(*http.Request) (*http.Response, error) { return response(200, fixture(t, name)), nil })
		v, err := c.Search(t.Context(), name[len(name)-2:], "x", "")
		if err != nil || len(v) != 1 || v[0].Title == "" {
			t.Fatal(v, err)
		}
		if name == "search-juramentada-es" && (v[0].Credits[1].Role != "translator" || v[0].Series[0].Position != "3") {
			t.Fatal(v)
		}
	}
	for _, name := range []string{"audnexus-author", "audnexus-authors"} {
		var v any
		if err := json.Unmarshal([]byte(fixture(t, name)), &v); err != nil {
			t.Fatal(err)
		}
	}
}
func TestImageSizes(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("image_sizes") != "500,2400" {
			t.Error(r.URL)
		}
		if strings.HasSuffix(r.URL.Path, "/B002V0Q3UI") {
			return response(200, fixture(t, "product-spin-us")), nil
		}
		if r.URL.Query().Get("num_results") != "10" {
			t.Error(r.URL)
		}
		return response(200, fixture(t, "search-spin-us")), nil
	})
	c.Search(t.Context(), "us", "Spin", "")
	c.Product(t.Context(), "us", "B002V0Q3UI")
}
func TestConnectionRetry(t *testing.T) {
	tries := 0
	c := testClient(func(*http.Request) (*http.Response, error) {
		tries++
		if tries < 3 {
			return nil, io.ErrUnexpectedEOF
		}
		return response(200, fixture(t, "search-spin-us")), nil
	})
	if _, err := c.Search(t.Context(), "us", "Spin", ""); err != nil || tries != 3 {
		t.Fatal(err, tries)
	}
}
func TestRetryCap(t *testing.T) {
	if delay := retryDelay("3600", 1); delay != time.Minute {
		t.Fatal(delay)
	}
}
func TestPodcast400(t *testing.T) {
	for _, code := range []string{"CONTENT_TYPE_MISMATCH", "OTHER"} {
		c := testClient(func(*http.Request) (*http.Response, error) {
			return response(400, `{"error":{"code":"`+code+`"}}`), nil
		})
		e := book.Edition{ASIN: "B002V0Q3UI", Store: "us"}
		err := c.Enrich(t.Context(), &e)
		if code == "CONTENT_TYPE_MISMATCH" && !errors.Is(err, ErrNotBook) || code == "OTHER" && (err == nil || errors.Is(err, ErrNotBook)) {
			t.Fatal(code, err)
		}
	}
}

func TestSeriesTitle(t *testing.T) {
	for title, want := range map[string]string{"Juramentada (El Archivo de las Tormentas 3)": "Juramentada", "Juramentada (El Archivo de las Tormentas 4)": "Juramentada (El Archivo de las Tormentas 4)", "Juramentada (Other 3)": "Juramentada (Other 3)"} {
		p := product{Title: title}
		p.Series = append(p.Series, struct{ Title, Sequence string }{Title: "El Archivo de las Tormentas", Sequence: "3"})
		if got := p.edition("es").Title; got != want {
			t.Error(got)
		}
	}
}
