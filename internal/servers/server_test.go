package servers_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/abs"
	"github.com/jdevera/audiobook-pipeline/internal/plex"
	"github.com/jdevera/audiobook-pipeline/internal/servers"
)

func TestClients(t *testing.T) {
	for _, name := range []string{"Plex", "Audiobookshelf"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			token := filepath.Join(root, "token")
			os.WriteFile(token, []byte("secret\n"), 0600)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RawQuery != "" && strings.Contains(r.URL.RawQuery, "secret") {
					t.Error("token in query")
				}
				if name == "Plex" && r.Header.Get("X-Plex-Token") != "secret" || name == "Audiobookshelf" && r.Header.Get("Authorization") != "Bearer secret" {
					t.Error("missing header")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /library/sections":
					fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"7","title":"Audiobooks"}]}}`)
				case "GET /library/sections/7/refresh":
					if r.URL.RawQuery != "" {
						t.Error(r.URL)
					}
				case "GET /library/sections/7/all":
					if r.URL.Query().Get("type") != "10" {
						t.Error(r.URL)
					}
					fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"parentRatingKey":"abc","Media":[{"Part":[{"file":"/media/E\u0301lan/Book.m4b"}]}]}]}}`)
				case "PUT /library/metadata/abc/refresh":
				case "GET /library/metadata/abc":
					fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"title":"Élan","titleSort":"Sort Élan","parentTitle":"Author","studio":"Press","year":2024,"thumb":"/cover","Style":[{"tag":"Reader"}],"Genre":[{"tag":"Fiction"}]}]}}`)
				case "GET /api/libraries":
					fmt.Fprint(w, `{"libraries":[{"id":"7","name":"Audiobooks"}]}`)
				case "GET /library/metadata/abc/children":
					fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"duration":40000},{"duration":80000}]}}`)
				case "POST /api/libraries/7/scan", "POST /api/items/abc/scan":
				case "GET /api/libraries/7/items":
					if r.URL.Query().Get("limit") != "0" || r.URL.Query().Get("minified") != "0" {
						t.Error(r.URL)
					}
					fmt.Fprint(w, `{"results":[{"id":"abc","path":"/media/Élan"}]}`)
				case "GET /api/items/abc":
					if r.URL.Query().Get("expanded") != "1" {
						t.Error(r.URL)
					}
					fmt.Fprint(w, `{"media":{"duration":120,"metadata":{"title":"Élan","authors":[{"name":"Author"}],"narrators":["Reader"],"publisher":"Press","publishedYear":"2024-01-02","genres":["Fiction"]},"chapters":[{"start":0,"title":"Start"}]}}`)
				case "GET /api/items/abc/cover":
					if r.URL.Query().Get("raw") != "1" {
						t.Error(r.URL)
					}
					fmt.Fprint(w, "image")
				default:
					t.Error(r.Method, r.URL)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			cfg := servers.Config{URL: server.URL, Root: root, Path: "/media", TokenFile: token}
			var client servers.Server = plex.Client{Config: cfg}
			folder := filepath.Join(root, "Élan")
			if name != "Plex" {
				client = abs.Client{Config: cfg}
				folder = filepath.Join(root, "Élan")
			}
			if err := client.Scan(t.Context(), folder); err != nil {
				t.Fatal(err)
			}
			id, ok, err := client.Find(t.Context(), filepath.Join(folder, "Book.m4b"))
			if err != nil || !ok || id != "abc" {
				t.Fatal(id, ok, err)
			}
			if err = client.Refresh(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			shown, err := client.Show(t.Context(), id)
			if err != nil || shown.Author != "Author" || shown.Title != "Élan" || shown.Duration != 120 || shown.Narrators[0] != "Reader" || !shown.HasCover || shown.Year != 2024 {
				t.Fatal(shown, err)
			}
			if name == "Plex" && shown.SortTitle != "Sort Élan" {
				t.Fatal(shown)
			}
			if _, _, err = client.Find(t.Context(), root+"-other/Book.m4b"); err == nil {
				t.Fatal("matched partial folder")
			}
		})
	}
}
func TestLibraryErrors(t *testing.T) {
	for _, status := range []int{401, 404, 200} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			if status == 200 {
				fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"title":"Audiobooks","key":"1"},{"title":"Audiobooks","key":"2"}]},"libraries":[{"name":"Audiobooks","id":"1"},{"name":"Audiobooks","id":"2"}]}`)
			} else {
				fmt.Fprint(w, "secret")
			}
		}))
		defer srv.Close()
		root := t.TempDir()
		file := filepath.Join(root, "token")
		os.WriteFile(file, []byte("secret"), 0600)
		cfg := servers.Config{URL: srv.URL, Root: root, TokenFile: file}
		for _, client := range []servers.Server{plex.Client{Config: cfg}, abs.Client{Config: cfg}} {
			err := client.Scan(t.Context(), root)
			if err == nil || !strings.Contains(err.Error(), client.Name()) || strings.Contains(err.Error(), "secret") {
				t.Fatal(err)
			}
		}
	}
}

func TestMissingLibrary(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"libraries":[],"MediaContainer":{"Directory":[]}}`)
	}))
	defer server.Close()
	root := t.TempDir()
	cfg := servers.Config{Root: root, URL: server.URL}
	for _, client := range []servers.Server{plex.Client{Config: cfg}, abs.Client{Config: cfg}} {
		if err := client.Scan(t.Context(), root); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatal(err)
		}
	}
}
