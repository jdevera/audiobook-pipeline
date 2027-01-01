package web

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/api"
	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/authors"
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/history"
	"github.com/jdevera/audiobook-pipeline/internal/review"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

//go:embed page.html
var page string

//go:embed style.css
var style string

//go:embed app.js
var script string

//go:embed chapters.js
var chapterScript string

//go:embed ui.js
var ui string

var view = template.Must(template.New("page").Funcs(template.FuncMap{
	"duration":     duration,
	"editionLink":  audible.Link,
	"authorLink":   audible.AuthorLink,
	"bookDuration": bookDuration,
	"chapterMark":  detailsChapterMark,
	"creditGroups": creditGroups,
}).Parse(page))

func bookDuration(seconds float64) string {
	minutes := int(time.Duration(seconds*float64(time.Second)).Round(time.Minute) / time.Minute)
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	return fmt.Sprintf("%dh %dm", minutes/60, minutes%60)
}

func detailsChapterMark(doc *book.Document, index int) review.Mark {
	mark := review.ChapterMark(doc, index)
	mark.Time, _, _ = strings.Cut(mark.Time, ".")
	mark.Duration, _, _ = strings.Cut(mark.Duration, ".")
	return mark
}

func creditGroups(credits []book.Credit) map[string][]book.Credit {
	groups := make(map[string][]book.Credit)
	for _, credit := range credits {
		groups[credit.Role] = append(groups[credit.Role], credit)
	}
	return groups
}

func duration(seconds float64) string {
	return time.Duration(seconds * float64(time.Second)).Round(time.Second).String()
}

type phase struct {
	Name, Key, State, Class, Time string
	Progress                      string
	Number                        int
	Selected                      bool
}
type data struct {
	Status                         service.Status
	Books                          []service.Summary
	Completed, Cancelled, Replaced []service.Summary
	Authors                        []book.Author
	Shelf                          []service.LibraryBook
	View, Sort, Order              string
	All, Library, Review, Refresh  bool
	Detail                         *service.Detail
	Files                          service.Files
	Artwork                        service.Files
	Question                       review.Question
	Phases                         []phase
	Passed                         int
	Current, Selected, Tab         string
}

func (d data) AuthorID(credit book.Credit) string {
	if credit.Role != "author" {
		return ""
	}
	author, err := authors.Match(d.Authors, credit.Name, credit.ASIN)
	if err != nil {
		return ""
	}
	return author.ID
}

func (d *data) sortShelf() {
	key := func(b service.LibraryBook) string {
		switch d.Sort {
		case "author":
			return b.Author
		case "narrator":
			return b.Narrator
		case "release":
			return b.ReleaseDate
		default:
			return b.SortTitle
		}
	}
	slices.SortStableFunc(d.Shelf, func(a, b service.LibraryBook) int {
		order := cmp.Compare(strings.ToLower(key(a)), strings.ToLower(key(b)))
		if d.Sort == "duration" {
			order = cmp.Compare(a.Duration, b.Duration)
		}
		if order == 0 {
			order = cmp.Compare(strings.ToLower(a.SortTitle), strings.ToLower(b.SortTitle))
		}
		if d.Order == "desc" {
			return -order
		}
		return order
	})
}

func (d *data) loadArtwork(ctx context.Context, reader service.Artifacts) {
	if d.Tab != "details" || d.Detail.Book.Status != book.Imported || len(d.Files.Record.Covers) > 0 {
		return
	}
	for _, run := range d.Files.Runs {
		if run.ID == d.Files.Run {
			continue
		}
		files, err := reader.History(ctx, *d.Detail, run.ID)
		if err == nil && len(files.Record.Covers) > 0 {
			d.Artwork = files
			return
		}
	}
}

func (d data) Waiting() string { return review.Waiting(d.Books) }

func (d data) DetailsLabel() string {
	doc := d.Detail.Document
	if doc == nil {
		return ""
	}
	hasChapters := doc.FinalChapters != nil && len(doc.FinalChapters.List) > 0
	switch {
	case doc.Details != nil && hasChapters:
		return "Book details and chapters"
	case doc.Details != nil:
		return "Book details"
	case hasChapters:
		return "Chapters"
	default:
		return ""
	}
}

func (d data) Payload() any {
	return struct {
		Detail        *service.Detail
		Files         service.Files
		Question      review.Question
		Phases        []phase
		Tab, Selected string
	}{d.Detail, d.Files, d.Question, d.Phases, d.Tab, d.Selected}
}

func (d *data) submissions() {
	for _, item := range d.Books {
		switch item.Book.Status {
		case book.Imported, book.Finished:
			d.Completed = append(d.Completed, item)
		case book.Cancelled:
			d.Cancelled = append(d.Cancelled, item)
		case book.Replaced:
			d.Replaced = append(d.Replaced, item)
		}
	}
	for _, group := range [][]service.Summary{d.Completed, d.Cancelled, d.Replaced} {
		slices.SortStableFunc(group, func(a, b service.Summary) int {
			return b.Book.UpdatedAt.Compare(a.Book.UpdatedAt)
		})
	}
}

func (d *data) pipeline() {
	b := d.Detail.Book
	if b.Status == book.Cancelled && d.Files.Record.Stages == nil {
		d.Files.Record = history.Build(&book.Document{ID: b.ID, TitleGuess: b.TitleGuess}, d.Detail.Events, nil)
	}
	d.Current = strings.ToLower(b.Stage.Label())
	if n, err := book.ParseStage(d.Selected); err != nil {
		d.Selected = d.Current
	} else {
		d.Selected = strings.ToLower(n.Label())
	}
	for n := book.Intake; n <= book.Publish; n += 10 {
		name := n.Label()
		key := strings.ToLower(name)
		p := phase{Name: name[:1] + key[1:], Key: key, Number: int(n) / 10, State: "Waiting", Class: "pending", Selected: d.Selected == key}
		if stage := d.Files.Record.Stages[key]; stage != nil {
			if stage.Seconds > 0 {
				p.Time = duration(stage.Seconds)
			}
			if stage.Status == "passed" {
				p.State = "Passed"
				p.Class = "passed"
				d.Passed++
			}
		}
		p.Progress = d.Detail.Live[n]
		if p.Progress != "" && p.Class == "passed" {
			d.Passed--
		}
		if p.Progress != "" || n == b.Stage && b.Status != book.Imported && b.Status != book.Finished && b.Status != book.Replaced {
			p.Class = "current"
			switch b.Status {
			case book.NeedsApproval:
				p.State = "Needs you"
				p.Class += " review"
			case book.Running:
				p.State = "Running"
				if strings.Contains(p.Progress, "waiting for conversion slot") {
					p.State = "Waiting for encoder"
				}
			case book.Failed:
				p.State = "Failed"
				p.Class += " failed"
			case book.Paused:
				p.State = "Paused"
			case book.Cancelled:
				p.State = "Cancelled"
				p.Class += " cancelled"
			default:
				p.State = "Queued"
			}
		}
		d.Phases = append(d.Phases, p)
	}
}

func Handler(s service.Service) http.Handler {
	return WithAPI(s, api.NewServer(func(string) service.Service { return s }))
}

func serveImage(w http.ResponseWriter, data []byte, err error) {
	mime := http.DetectContentType(data)
	if err != nil || mime != "image/jpeg" && mime != "image/png" {
		http.Error(w, "Cover unavailable", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err = w.Write(data); err != nil {
		return
	} // #nosec G705 -- Only JPEG and PNG are served.
}

func WithAPI(s service.Service, server http.Handler) http.Handler {
	mux := http.NewServeMux()
	for path, asset := range map[string]string{"/style.css": style, "/app.js": script, "/chapters.js": chapterScript, "/ui.js": ui} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			mime := "text/css"
			if strings.HasSuffix(path, ".js") {
				mime = "text/javascript"
			}
			w.Header().Set("Content-Type", mime+"; charset=utf-8")
			if _, err := w.Write([]byte(asset)); err != nil {
				return
			}
		})
	}
	authorPage := func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Authors(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		active, err := s.WorkerActive(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		d := data{Tab: "authors", Authors: list, View: "covers"}
		if r.URL.Query().Get("view") == "table" {
			d.View = "table"
		}
		d.Status.Worker = active
		if id := r.PathValue("id"); id != "" {
			index := slices.IndexFunc(list, func(a book.Author) bool { return a.ID == id })
			if index < 0 {
				http.NotFound(w, r)
				return
			}
			books, err := s.Library(r.Context())
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			for _, item := range books {
				if slices.ContainsFunc(item.Authors, func(c book.Credit) bool { return d.AuthorID(c) == id }) {
					d.Shelf = append(d.Shelf, item)
				}
			}
			d.sortShelf()
			d.Authors = list[index : index+1]
			d.Selected = id
		}
		render(w, d)
	}
	mux.HandleFunc("GET /authors", authorPage)
	mux.HandleFunc("GET /authors/{id}", authorPage)
	mux.HandleFunc("GET /authors/{id}/photo", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Authors(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		for _, author := range list {
			if author.ID == r.PathValue("id") && len(author.Photo) > 0 {
				w.Header().Set("Cache-Control", "no-store")
				serveImage(w, author.Photo, nil)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /books/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		raw, err := s.Cover(r.Context(), r.PathValue("id"))
		if e, ok := err.(*service.Error); ok && e.Code == "not_found" && e.Message == "no cover" {
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 70 70"><rect width="70" height="70" fill="#e5ecee"/><text x="35" y="41" fill="#253f53" font-family="Georgia,serif" font-size="21" text-anchor="middle">abp</text></svg>`))
			return
		}
		serveImage(w, raw, err)
	})
	mux.HandleFunc("GET /books/{id}/edition/{number}/cover", func(w http.ResponseWriter, r *http.Request) {
		number, err := strconv.Atoi(r.PathValue("number"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		raw, err := s.EditionCover(r.Context(), r.PathValue("id"), number)
		serveImage(w, raw, err)
	})
	mux.HandleFunc("GET /books/{id}/covers/{index}", func(w http.ResponseWriter, r *http.Request) {
		files, ok := s.(service.Artifacts)
		index, err := strconv.Atoi(r.PathValue("index"))
		if !ok || err != nil {
			http.NotFound(w, r)
			return
		}
		raw, err := files.HistoryCover(r.Context(), r.PathValue("id"), r.URL.Query().Get("run"), index)
		serveImage(w, raw, err)
	})
	mux.HandleFunc("GET /check", func(w http.ResponseWriter, r *http.Request) {
		report, err := s.LastCheck(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err = checkPage.Execute(w, report); err != nil {
			return
		}
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /library", func(w http.ResponseWriter, r *http.Request) {
		list, err := s.Library(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		active, err := s.WorkerActive(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		q := r.URL.Query()
		d := data{Library: true, Shelf: list, View: "covers", Sort: "title", Order: "asc"}
		d.Status.Worker = active
		if q.Get("view") == "table" {
			d.View = "table"
		}
		switch q.Get("sort") {
		case "author", "narrator", "release", "duration":
			d.Sort = q.Get("sort")
		}
		if q.Get("order") == "desc" {
			d.Order = "desc"
		}
		d.Authors, err = s.Authors(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		d.sortShelf()
		render(w, d)
	})
	for _, path := range []string{"/{$}", "/review"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			all := path != "/review" && r.URL.Query().Get("active") != "true"
			items, err := s.List(r.Context(), all)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			active, err := s.WorkerActive(r.Context())
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			d := data{Books: items, All: all, Review: path == "/review", Refresh: true, Status: service.GroupStatus(items, active)}
			if all {
				d.submissions()
			}
			render(w, d)
		})
	}
	mux.HandleFunc("GET /books/{id}", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		detail, err := s.Show(ctx, r.PathValue("id"))
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		q := r.URL.Query()
		d := data{Detail: &detail, Tab: q.Get("tab"), Selected: q.Get("phase")}
		d.Status.Worker, err = s.WorkerActive(ctx)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if reader, ok := s.(service.Artifacts); ok {
			d.Files, err = reader.History(ctx, detail, q.Get("run"))
			if err != nil {
				http.Error(w, err.Error(), 404)
				return
			}
		} else if detail.Document != nil {
			d.Files.Record = history.Build(detail.Document, detail.Events, detail.Differences)
		}
		if reader, ok := s.(service.Artifacts); ok {
			d.loadArtwork(ctx, reader)
		}
		if detail.Document != nil && detail.Document.Details != nil && (d.Tab == "details" || d.Tab == "pipeline" || d.Tab == "") {
			d.Authors, _ = s.Authors(ctx)
		}
		if detail.Book.Status == book.NeedsApproval {
			d.Question = review.Ask(detail, q.Get("all") == "true")
			d.Review = d.Tab == "review"
		}
		if d.Tab == "" {
			d.Tab = "pipeline"
		}
		d.Refresh = d.Tab == "pipeline" && (detail.Book.Status == book.Running || detail.Book.Status == book.Queued || detail.Book.Status == book.Changing)
		d.pipeline()
		render(w, d)
	})
	mux.Handle("/api/v1/", server)
	return mux
}

func render(w http.ResponseWriter, d data) {
	var buf bytes.Buffer
	if err := view.Execute(&buf, d); err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; media-src 'self' blob:")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if _, err := w.Write(buf.Bytes()); err != nil {
		return
	} // #nosec G705 -- html/template escapes untrusted data.
}

var checkPage = template.Must(template.New("check").Parse(`<!doctype html><meta charset="utf-8"><title>Library check</title><link rel="stylesheet" href="/style.css"><main><a class="link back" href="/library">Library</a>
<h1>{{.Books}} books, {{.Different}} with differences</h1>
{{range .Unknown}}<p>Unknown folder: {{.}}</p>{{end}}
{{range .Items}}<section class="section"><h2><a href="/books/{{.ID}}">{{.Title}}</a></h2>
{{range .Differences}}<p>Difference: {{.}}</p>{{end}}
{{range .Accepted}}<p>Accepted: {{.}}</p>{{end}}
{{range .Pending}}<p>Pending: {{.}}</p>{{end}}</section>
{{end}}</main>`))
