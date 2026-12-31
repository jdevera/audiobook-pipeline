package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"

	"golang.org/x/text/unicode/norm"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

const prefix = "/api/v1/"
const version = "1"

type correction struct{ ID, Field, Value string }
type action struct {
	ID    string
	Stage book.Stage
}

func NewServer(newService func(string) service.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+prefix+"chapters/suggest", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID       string
			Feedback chapters.Feedback
		}
		if !read(w, r, &req) {
			return
		}
		result, err := newService("").SuggestChapters(r.Context(), req.ID, req.Feedback)
		reply(w, result, err)
	})
	mux.HandleFunc("GET "+prefix+"worker", func(w http.ResponseWriter, r *http.Request) {
		active, err := newService("").WorkerActive(r.Context())
		reply(w, active, err)
	})
	mux.HandleFunc("POST "+prefix+"clip", func(w http.ResponseWriter, r *http.Request) {
		var req clipRequest
		if !read(w, r, &req) {
			return
		}
		s := newService("")
		if req.At != nil {
			data, err := s.ClipAt(r.Context(), req.ID, *req.At)
			reply(w, data, err)
			return
		}
		data, err := s.Clip(r.Context(), req.ID, req.Mark)
		reply(w, data, err)
	})
	mux.HandleFunc("POST "+prefix+"cover/{id}", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, service.MaxCover))
		if err != nil {
			reply(w, nil, &service.Error{Code: "refused", Message: err.Error()})
			return
		}
		err = newService(r.Header.Get("Abp-Actor")).SetCover(r.Context(), r.PathValue("id"), data)
		reply(w, struct{}{}, err)
	})
	mux.HandleFunc("GET "+prefix+"cover/{id}/{number}", func(w http.ResponseWriter, r *http.Request) {
		number, err := strconv.Atoi(r.PathValue("number"))
		if err != nil {
			reply(w, nil, &service.Error{Code: "refused", Message: "invalid edition number"})
			return
		}
		data, err := newService("").EditionCover(r.Context(), r.PathValue("id"), number)
		reply(w, data, err)
	})
	mux.HandleFunc("GET "+prefix+"cover/{id}", func(w http.ResponseWriter, r *http.Request) {
		data, err := newService("").Cover(r.Context(), r.PathValue("id"))
		reply(w, data, err)
	})
	transfers(mux, newService)
	decisions(mux, newService)
	authorRoutes(mux, newService)
	mux.HandleFunc("GET "+prefix+"check", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		v, err := newService("").Check(r.Context(), q.Get("ref"), q.Get("quick") == "true")
		reply(w, v, err)
	})
	mux.HandleFunc("GET "+prefix+"check/last", func(w http.ResponseWriter, r *http.Request) {
		v, err := newService("").LastCheck(r.Context())
		reply(w, v, err)
	})
	mux.HandleFunc("GET "+prefix+"library/{id}/metadata", func(w http.ResponseWriter, r *http.Request) {
		data, err := newService("").LibraryJSON(r.Context(), r.PathValue("id"))
		reply(w, data, err)
	})
	mux.HandleFunc("GET "+prefix+"library", func(w http.ResponseWriter, r *http.Request) {
		list, err := newService("").Library(r.Context())
		reply(w, list, err)
	})
	mux.HandleFunc("GET "+prefix+"chapters/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := newService("").Chapters(r.Context(), r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("POST "+prefix+"chapters", func(w http.ResponseWriter, r *http.Request) {
		var a correction
		if !read(w, r, &a) {
			return
		}
		err := newService(r.Header.Get("Abp-Actor")).SetChapters(r.Context(), a.ID, a.Value)
		reply(w, struct{}{}, err)
	})
	mux.HandleFunc("GET "+prefix+"books", func(w http.ResponseWriter, r *http.Request) {
		v, err := newService("").List(r.Context(), r.URL.Query().Get("all") != "false")
		reply(w, v, err)
	})
	mux.HandleFunc("GET "+prefix+"books/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := newService("").Show(r.Context(), r.PathValue("id"))
		reply(w, v, err)
	})
	mux.HandleFunc("GET "+prefix+"resolve", func(w http.ResponseWriter, r *http.Request) {
		v, err := newService("").Resolve(r.Context(), r.URL.Query().Get("ref"))
		reply(w, v, err)
	})
	mux.HandleFunc("POST "+prefix+"add", func(w http.ResponseWriter, r *http.Request) {
		var req service.AddRequest
		if !read(w, r, &req) {
			return
		}
		if _, err := os.Stat(req.Path); os.IsNotExist(err) {
			for _, form := range []norm.Form{norm.NFC, norm.NFD} {
				path := form.String(req.Path)
				if _, err = os.Stat(path); err == nil {
					req.Path = path
					break
				}
			}
		}
		v, err := newService(r.Header.Get("Abp-Actor")).Add(r.Context(), req)
		reply(w, v, err)
	})
	mux.HandleFunc("POST "+prefix+"set", func(w http.ResponseWriter, r *http.Request) {
		var a correction
		if !read(w, r, &a) {
			return
		}
		err := newService(r.Header.Get("Abp-Actor")).Set(r.Context(), a.ID, a.Field, a.Value)
		reply(w, struct{}{}, err)
	})
	for _, name := range []string{"approve", "pause", "resume", "run", "cancel"} {
		mux.HandleFunc("POST "+prefix+name, func(w http.ResponseWriter, r *http.Request) {
			var a action
			if !read(w, r, &a) {
				return
			}
			s := newService(r.Header.Get("Abp-Actor"))
			ctx := r.Context()
			var err error
			switch name {
			case "approve":
				err = s.Approve(ctx, a.ID, a.Stage)
			case "pause":
				err = s.Pause(ctx, a.ID, a.Stage)
			case "resume":
				err = s.Resume(ctx, a.ID)
			case "run":
				err = s.RunFrom(ctx, a.ID, a.Stage)
			case "cancel":
				err = s.Cancel(ctx, a.ID)
			}
			reply(w, struct{}{}, err)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Abp-Api", version)
		w.Header().Set("Content-Type", "application/json")
		mux.ServeHTTP(w, r)
	})
}
func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		w.WriteHeader(400)
		reply(w, &service.Error{Code: "refused", Message: "invalid request"}, nil)
		return false
	}
	return true
}
func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		var e *service.Error
		if !errors.As(err, &e) {
			e = &service.Error{Code: "internal", Message: err.Error()}
		}
		status := 400
		switch e.Code {
		case "not_found", "no_such_path":
			status = 404
		case "ambiguous", "already_added":
			status = 409
		case "internal":
			status = 500
		}
		w.WriteHeader(status)
		v = e
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		return
	}
}
