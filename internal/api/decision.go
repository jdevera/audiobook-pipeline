package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/review"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

type decision struct {
	ID        string
	UpdatedAt time.Time
	Answer    review.Answer
	Preview   bool
}

func decisions(mux *http.ServeMux, newService func(string) service.Service) {
	mux.HandleFunc("POST "+prefix+"review", func(w http.ResponseWriter, r *http.Request) {
		var req decision
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 29<<20)).Decode(&req); err != nil {
			reply(w, nil, &service.Error{Code: "refused", Message: "invalid review request"})
			return
		}
		s := newService(r.Header.Get("Abp-Actor"))
		ctx := r.Context()
		d, err := s.Show(ctx, req.ID)
		if err != nil {
			reply(w, nil, err)
			return
		}
		if d.Book.ID != req.ID || !d.Book.UpdatedAt.Equal(req.UpdatedAt) {
			reply(w, nil, &service.Error{Code: "refused", Message: "The book changed. Reload it before answering."})
			return
		}
		if req.Preview {
			if req.Answer.Action == "generate" {
				data, err := req.Answer.GeneratedCover(d)
				if err != nil {
					reply(w, nil, &service.Error{Code: "refused", Message: err.Error()})
					return
				}
				reply(w, data, nil)
				return
			}
			draft, err := req.Answer.ChapterDraft(d)
			if err != nil {
				reply(w, nil, &service.Error{Code: "refused", Message: err.Error()})
				return
			}
			reply(w, draft, nil)
			return
		}
		err = req.Answer.Apply(ctx, s, d)
		var refused *service.Error
		if err != nil && !errors.As(err, &refused) {
			err = &service.Error{Code: "refused", Message: err.Error()}
		}
		reply(w, struct{}{}, err)
	})
	mux.HandleFunc("POST "+prefix+"history/keep", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID, Run string
			Keep    bool
		}
		if !read(w, r, &req) {
			return
		}
		s, ok := newService(r.Header.Get("Abp-Actor")).(service.Artifacts)
		if !ok {
			reply(w, nil, &service.Error{Code: "refused", Message: "No history available"})
			return
		}
		reply(w, struct{}{}, s.KeepRun(r.Context(), req.ID, req.Run, req.Keep))
	})
}
