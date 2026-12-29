package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/service"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

func setup(t *testing.T) (*pipeline.Runner, func(string) service.Service) {
	root := t.TempDir()
	db, err := store.Open(root + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := &pipeline.Runner{Root: root, Store: db}
	return r, func(actor string) service.Service { return service.NewLocal(r, actor) }
}
func client(t *testing.T, handler http.Handler) service.Service {
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, "me", func(context.Context) (string, error) { return "secret", nil })
}
func TestLibraryJSON(t *testing.T) {
	r, factory := setup(t)
	s := client(t, NewServer(factory, "secret"))
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte("{\"version\":1,\"id\":\"" + b.ID + "\"}\n")
	if err = r.Store.PlanImport(t.Context(), b.ID, store.ImportRecord{Document: raw, Manifest: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	data, err := s.LibraryJSON(t.Context(), b.ID)
	if err != nil || string(data) != string(raw) {
		t.Fatal(string(data), err)
	}
}
func TestWorkerStatus(t *testing.T) {
	r, factory := setup(t)
	s := client(t, NewServer(factory, "secret"))
	if active, err := s.WorkerActive(t.Context()); err != nil || active {
		t.Fatal(active, err)
	}
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	b.Status = book.Running
	if err = r.Store.UpdateBook(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	if active, err := s.WorkerActive(t.Context()); err != nil || active {
		t.Fatal(active, err)
	}
}
func TestSameBehaviour(t *testing.T) {
	for _, remote := range []bool{false, true} {
		r, makeService := setup(t)
		s := makeService("me")
		if remote {
			s = client(t, NewServer(makeService, "secret"))
		}
		ctx := t.Context()
		req := service.AddRequest{Path: t.TempDir()}
		b, err := s.Add(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		list, err := s.List(ctx, false)
		if err != nil || len(list) != 1 || list[0].Book.ID != b.ID {
			t.Fatal(list, err)
		}
		if err = s.Set(ctx, b.ID, "title", "Spin"); err != nil {
			t.Fatal(err)
		}
		detail, err := s.Show(ctx, b.ID)
		if err != nil || detail.Document.ID != b.ID || detail.Document.Corrections["title"].Value != "Spin" {
			t.Fatal(detail, err)
		}
		item, err := s.Resolve(ctx, b.ID[:5])
		if err != nil || item.ID != b.ID {
			t.Fatal(item, err)
		}
		check := func(err error, code string) {
			t.Helper()
			var e *service.Error
			if !errors.As(err, &e) || e.Code != code {
				t.Fatal(err, code)
			}
		}
		_, err = s.Add(ctx, req)
		check(err, "already_added")
		_, err = s.Resolve(ctx, "nothing")
		check(err, "not_found")
		check(s.Approve(ctx, b.ID, 10), "refused")
		if err = s.Pause(ctx, b.ID, 10); err != nil {
			t.Fatal(err)
		}
		b, err = s.Resolve(ctx, b.ID)
		if err != nil || b.PauseAfter != 10 {
			t.Fatal(b, err)
		}
		b.Status = book.Paused
		r.Store.UpdateBook(ctx, b)
		if err = s.Resume(ctx, b.ID); err != nil {
			t.Fatal(err)
		}
		if err = s.RunFrom(ctx, b.ID, 10); err != nil {
			t.Fatal(err)
		}
		b, err = s.Resolve(ctx, b.ID)
		if err != nil || b.Stage != 10 {
			t.Fatal(b, err)
		}
		b.Status = book.NeedsApproval
		r.Store.UpdateBook(ctx, b)
		if err = s.Approve(ctx, b.ID, 10); err != nil {
			t.Fatal(err)
		}
		if err = s.Cancel(ctx, b.ID); err != nil {
			t.Fatal(err)
		}
		list, err = s.List(ctx, true)
		if err != nil || len(list) != 1 || list[0].Book.Status != book.Cancelled {
			t.Fatal(list, err)
		}
	}
}
func TestTokenRules(t *testing.T) {
	r, makeService := setup(t)
	for _, token := range []string{"secret", ""} {
		h := NewServer(makeService, token)
		for _, auth := range []string{"", "Bearer wrong"} {
			for _, path := range []string{"add", "approve", "pause", "resume", "run", "cancel", "set"} {
				w := httptest.NewRecorder()
				req := httptest.NewRequest("POST", "/api/v1/"+path, strings.NewReader("{}"))
				req.Header.Set("Authorization", auth)
				h.ServeHTTP(w, req)
				if w.Code != 401 && w.Code != 403 {
					t.Fatal(path, w.Code)
				}
			}
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/books", nil))
		if w.Code != 200 || w.Header().Get("Abp-Api") != "1" {
			t.Fatal(w.Code)
		}
	}
	list, err := r.Store.ListBooks(t.Context(), true)
	if err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}
func TestActorRecorded(t *testing.T) {
	r, f := setup(t)
	s := client(t, NewServer(f, "secret"))
	b, err := s.Add(t.Context(), service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	events, err := r.Store.Events(t.Context(), b.ID)
	if err != nil || events[0].Actor != "me" {
		t.Fatal(events, err)
	}
}
func TestApiVersionMismatch(t *testing.T) {
	for version, older := range map[string]string{"0": "server", "2": "client"} {
		s := client(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Abp-Api", version); w.WriteHeader(200) }))
		if _, err := s.List(t.Context(), false); err == nil || !strings.Contains(err.Error(), older) {
			t.Fatal(err)
		}
	}
}
func TestLostAnswer(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		c, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			c.Close()
		}
	}))
	defer srv.Close()
	s := NewNamedClient("lab", srv.URL, "me", nil)
	_, err := s.Add(t.Context(), service.AddRequest{Path: "x"})
	if err == nil || err.Error() != "No answer from lab. The change may have been made: check with abp ls." || requests.Load() != 1 {
		t.Fatal(err, requests.Load())
	}
}
func TestAddAccents(t *testing.T) {
	_, f := setup(t)
	s := client(t, NewServer(f, "secret"))
	dir := t.TempDir()
	os.Mkdir(dir+"/Café", 0777)
	b, err := s.Add(t.Context(), service.AddRequest{Path: dir + "/Cafe\u0301"})
	if err != nil || b.ID == "" {
		t.Fatal(b, err)
	}
}

type slow struct{ start chan struct{} }

func (s slow) Number() book.Stage           { return 10 }
func (s slow) Inputs(*book.Document) string { return "x" }
func (s slow) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	close(s.start)
	<-ctx.Done()
	return book.Result{}, ctx.Err()
}
func TestCancelRunning(t *testing.T) {
	r, f := setup(t)
	s := client(t, NewServer(f, "secret"))
	stage := slow{make(chan struct{})}
	r.Stages = []pipeline.Stage{stage}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	b, err := s.Add(ctx, service.AddRequest{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Work(ctx, true) }()
	select {
	case <-stage.start:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err = s.Cancel(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	b, err = s.Resolve(ctx, b.ID)
	if err != nil || b.Status != book.Cancelled {
		t.Fatal(b, err)
	}
}

func TestAuthorCommands(t *testing.T) {
	r, makeService := setup(t)
	a := book.Author{ID: "x", Name: "Alex Stone", Corrected: map[string]bool{}, Written: map[string]string{}}
	if err := r.Store.SaveAuthor(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	s := client(t, NewServer(makeService, "secret"))
	if err := s.SetAuthor(t.Context(), a.Name, "bio", "Corrected", nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.Author(t.Context(), a.Name)
	if err != nil || got.Bio != "Corrected" || !got.Corrected["bio"] {
		t.Fatal(got, err)
	}
	list, err := s.Authors(t.Context())
	if err != nil || len(list) != 1 || list[0].Name != a.Name {
		t.Fatal(list, err)
	}
}

func TestCheckAPI(t *testing.T) {
	_, newService := setup(t)
	s := client(t, NewServer(newService, "secret"))
	report, err := s.Check(t.Context(), "", true)
	if err != nil || report.Books != 0 {
		t.Fatal(report, err)
	}
	if _, err = s.LastCheck(t.Context()); err != nil {
		t.Fatal(err)
	}
}
