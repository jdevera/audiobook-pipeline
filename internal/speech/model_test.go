package speech

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jdevera/audiobook-pipeline/internal/media"
)

const sample = "small model for tests"

func fakeModel(t *testing.T, handler http.HandlerFunc) Model {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return Model{Dir: t.TempDir(), URL: server.URL, Size: int64(len(sample)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(sample)))}
}

func TestModelResume(t *testing.T) {
	var requests atomic.Int32
	m := fakeModel(t, func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Content-Length", fmt.Sprint(len(sample)))
			fmt.Fprint(w, sample[:5])
			return
		}
		if r.Header.Get("Range") != "bytes=5-" {
			t.Error(r.Header)
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 5-%d/%d", len(sample)-1, len(sample)))
		w.WriteHeader(http.StatusPartialContent)
		fmt.Fprint(w, sample[5:])
	})
	if _, err := m.Download(t.Context(), nil); err == nil {
		t.Fatal("accepted truncated model")
	}
	var progress []string
	m.Progress = func(msg string) { progress = append(progress, msg) }
	path, err := m.Download(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(progress, "\n"), fmt.Sprintf("5 of %d bytes", len(sample))) || !strings.Contains(strings.Join(progress, "\n"), "verifying") {
		t.Fatal(progress)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != sample {
		t.Fatal(err, string(data))
	}
	if _, err := os.Stat(path + ".partial"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := m.Download(t.Context(), nil); err != nil || requests.Load() != 2 {
		t.Fatal(err, requests.Load())
	}
	if err := os.WriteFile(path, []byte("short"), 0600); err != nil {
		t.Fatal(err)
	}
	m.URL = "http://127.0.0.1:1"
	if _, err := m.Download(t.Context(), nil); err == nil {
		t.Fatal("accepted wrong size")
	}
}

func TestModelBadChecksum(t *testing.T) {
	m := fakeModel(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, strings.Repeat("x", len(sample)))
	})
	if _, err := m.Download(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.path() + ".partial"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	m.Dir = filepath.Join(m.Dir, "file")
	if err := os.WriteFile(m.Dir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Download(t.Context(), nil); err == nil {
		t.Fatal("accepted unusable directory")
	}
}

func TestSharedModel(t *testing.T) {
	if dir := os.Getenv("ABP_TEST_MODEL_DIR"); dir != "" {
		m := Model{Dir: dir, URL: os.Getenv("ABP_TEST_MODEL_URL"), Size: int64(len(sample)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(sample)))}
		if _, err := m.Download(t.Context(), nil); err != nil {
			t.Fatal(err)
		}
		return
	}
	var calls atomic.Int32
	m := fakeModel(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, sample)
	})
	var children []*exec.Cmd
	for range 2 {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSharedModel$")
		cmd.Env = append(os.Environ(), "ABP_TEST_MODEL_DIR="+m.Dir, "ABP_TEST_MODEL_URL="+m.URL)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		children = append(children, cmd)
	}
	for _, cmd := range children {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

func TestModelOverride(t *testing.T) {
	m := fakeModel(t, func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected download")
	})
	file := filepath.Join(t.TempDir(), "local.bin")
	if err := os.WriteFile(file, []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := m.Open(t.Context(), "sh", file, media.Tools{}, nil)
	if err != nil || l.(parakeet).model != file {
		t.Fatal(l, err)
	}
	if _, err := m.Open(t.Context(), "missing-program", "", media.Tools{}, nil); err == nil || !strings.Contains(err.Error(), "speech program") {
		t.Fatal(err)
	}
}

func TestModelFirstUse(t *testing.T) {
	var calls atomic.Int32
	m := fakeModel(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, sample)
	})
	var notes []string
	for range 2 {
		l, err := m.Open(t.Context(), "sh", "", media.Tools{}, func(s string) { notes = append(notes, s) })
		if err != nil || l.(parakeet).model != m.path() {
			t.Fatal(l, err)
		}
	}
	if calls.Load() != 1 || len(notes) != 1 {
		t.Fatal(calls.Load(), notes)
	}
}
