package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/contexts"
)

func TestMissingPathMessage(t *testing.T) {
	c := contexts.Context{Name: "remote"}
	path := "/Volumes/Media/Books/Example"
	want := path + " does not exist on remote.\nNo path mapping applies. If this is a path on this Mac, add one with:\n  abp context map remote /Volumes/Media /mnt/Media"
	if msg := missingPath(c, path, path); msg != want {
		t.Fatal(msg)
	}
	if msg := missingPath(c, path, "/mnt/book"); !strings.Contains(msg, "/mnt/book") || strings.Contains(msg, "map remote") {
		t.Fatal(msg)
	}
}
func TestQuestionNamesContext(t *testing.T) {
	if q := question("Example", "remote"); q != "Cancel \"Example\" on remote? [y/N]" {
		t.Fatal(q)
	}
	if q := question("Example", "local"); q != "Cancel \"Example\"? [y/N]" {
		t.Fatal(q)
	}
}
func TestCompletionTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	s := remoteService(contexts.Context{Name: "remote", Server: srv.URL}, "me")
	start := time.Now()
	items := completeBooks(t.Context(), s, "")
	if len(items) != 0 || time.Since(start) > 1500*time.Millisecond {
		t.Fatal(items, time.Since(start))
	}
}
func TestTokenOnlyForChanges(t *testing.T) {
	dir := t.TempDir()
	counter := dir + "/count"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Abp-Api", "1")
		if r.Method == "POST" && r.Header.Get("Authorization") != "Bearer xyz" {
			t.Error("wrong token")
		}
		if r.Method == "GET" {
			w.Write([]byte("[]"))
		} else {
			w.Write([]byte("{}"))
		}
	}))
	defer srv.Close()
	s := remoteService(contexts.Context{Name: "remote", Server: srv.URL, TokenCommand: []string{"sh", "-c", "echo run >> " + counter + "; echo xyz"}}, "me")
	if _, err := s.List(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(counter); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := s.Pause(t.Context(), "b", 10); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(counter); err != nil || string(data) != "run\n" {
		t.Fatal(err, string(data))
	}
}
func TestUnreachableMessage(t *testing.T) {
	c := contexts.Context{Name: "lab", Server: "http://127.0.0.1:1"}
	s := remoteService(c, "me")
	_, read := s.List(t.Context(), false)
	write := s.Cancel(t.Context(), "b")
	for _, err := range []error{read, write} {
		if err == nil || err.Error() != "Can't reach lab (http://127.0.0.1:1)." {
			t.Fatal(err)
		}
	}
}
func TestReplayURLs(t *testing.T) {
	t.Setenv("ABP_AUDIBLE_URL", "http://catalog.test/{store}")
	t.Setenv("ABP_AUDNEXUS_URL", "http://nexus.test")
	c := catalogClient()
	if c.Base("uk") != "http://catalog.test/uk" || c.Audnexus != "http://nexus.test" {
		t.Fatal(c)
	}
}
