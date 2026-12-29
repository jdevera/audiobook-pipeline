package web

import (
	_ "embed"
	"html/template"
	"net/http"

	"github.com/jdevera/audiobook-pipeline/internal/api"
	"github.com/jdevera/audiobook-pipeline/internal/review"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

//go:embed page.html
var page string
var view = template.Must(template.New("page").Parse(page))

type data struct {
	Status service.Status
	Books  []service.Summary
	All    bool
	Detail *service.Detail
}

func (d data) Waiting() string { return review.Waiting(d.Books) }

func Handler(s service.Service) http.Handler {
	return WithAPI(s, api.NewServer(func(string) service.Service { return s }, ""))
}
func WithAPI(s service.Service, server http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /books/{id}/cover", func(w http.ResponseWriter, r *http.Request) {
		data, err := s.Cover(r.Context(), r.PathValue("id"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		mime := http.DetectContentType(data)
		if mime != "image/jpeg" && mime != "image/png" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if _, err = w.Write(data); err != nil { // #nosec G705 -- Only JPEG and PNG are served.
			return
		}
	})
	mux.HandleFunc("GET /check", func(w http.ResponseWriter, r *http.Request) {
		report, err := s.LastCheck(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := checkPage.Execute(w, report); err != nil {
			return
		}
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		all := r.URL.Query().Get("all") == "true"
		books, err := s.List(r.Context(), all)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		active, err := s.WorkerActive(r.Context())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		render(w, data{Books: books, All: all, Status: service.GroupStatus(books, active)})
	})
	mux.HandleFunc("GET /books/{id}", func(w http.ResponseWriter, r *http.Request) {
		detail, err := s.Show(r.Context(), r.PathValue("id"))
		if err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		books, err := s.List(r.Context(), false)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		render(w, data{Detail: &detail, Books: books})
	})
	mux.Handle("/api/v1/", server)
	return mux
}
func render(w http.ResponseWriter, d data) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := view.Execute(w, d); err != nil {
		http.Error(w, err.Error(), 500)
	}
}

var checkPage = template.Must(template.New("check").Parse(`<!doctype html><meta charset="utf-8"><title>Library check</title>
<h1>{{.Books}} books, {{.Different}} with differences</h1>
{{range .Unknown}}<p>Unknown folder: {{.}}</p>{{end}}
{{range .Items}}<h2>{{.ID}} {{.Title}}</h2>
{{range .Differences}}<p>Difference: {{.}}</p>{{end}}
{{range .Accepted}}<p>Accepted: {{.}}</p>{{end}}
{{range .Pending}}<p>Pending: {{.}}</p>{{end}}
{{end}}`))
