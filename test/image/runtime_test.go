package image_test

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/hooks"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/internal/marks"
	"github.com/jdevera/audiobook-pipeline/internal/tags"
)

func TestX86Assembly(t *testing.T) {
	if os.Getenv("ABP_IMAGE_TEST") != "1" || runtime.GOARCH != "amd64" {
		t.Skip("requires the x86 image")
	}
	out, err := exec.Command("ffmpeg", "-version").Output()
	if err != nil || strings.Contains(string(out), "--disable-x86asm") {
		t.Fatal(string(out), err)
	}
}
func TestRuntime(t *testing.T) {
	if os.Getenv("ABP_IMAGE_TEST") == "" {
		t.Skip("requires the runtime filesystem")
	}
	if os.Getenv("HOME") != "/state" || os.Getuid() != 15555 {
		t.Fatal("wrong user or HOME")
	}
	if _, err := user.Current(); err == nil {
		t.Fatal("unexpected passwd entry")
	}
	if _, err := net.LookupHost("localhost"); err != nil {
		t.Fatal(err)
	}
	if got := (journal.Event{At: time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC), Stage: book.Intake}).Line(); !strings.HasPrefix(got, "2026-07-01 01:00") {
		t.Fatal(got)
	}
	dir := t.TempDir()
	if !strings.HasPrefix(dir, "/tmp/") {
		t.Fatal(dir)
	}
	cmd := exec.Command("abp", "ls", "--root", dir, "--db", dir+"/db")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	testTLS(t)
	testHooks(t, dir)
	testAudio(t, dir)
	testNotices(t)
}

func testNotices(t *testing.T) {
	t.Helper()
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join("/usr/share/doc/abp", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	rows := make(map[string]bool)
	for line := range strings.Lines(read("THIRD-PARTY.md")) {
		if name, _, ok := strings.Cut(strings.TrimPrefix(line, "| "), " |"); ok {
			rows[name] = true
		}
	}
	for _, file := range []string{"programs.tsv", "debian.tsv"} {
		for line := range strings.Lines(read(file)) {
			name, _, ok := strings.Cut(line, "\t")
			if !ok {
				t.Fatalf("invalid entry in %s: %q", file, line)
			}
			if file == "debian.tsv" && name != "atomicparsley" && name != "busybox-static" {
				continue
			}
			if !rows[name] {
				t.Errorf("missing row for %s in THIRD-PARTY.md", name)
			}
		}
	}
}

func testTLS(t *testing.T) {
	t.Helper()
	bundle, err := os.ReadFile("/etc/ssl/certs/ca-certificates.crt")
	if err != nil || !x509.NewCertPool().AppendCertsFromPEM(bundle) {
		t.Fatal("invalid certificate bundle", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		t.Fatal("missing system certificates", err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	pool.AddCert(server.Certificate())
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatal(resp.Status)
	}
}

func testHooks(t *testing.T, dir string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "audiobook.json"), []byte(`{"version":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	h := hooks.Runner{Dir: os.Getenv("ABP_HOOKS")}
	var notes []string
	run := func() {
		t.Helper()
		r, err := h.Run(t.Context(), dir, book.Match, "after", func(s string) { notes = append(notes, s) })
		if err != nil || r.Outcome != book.Done {
			t.Fatal(r, err)
		}
	}
	run()
	if len(notes) != 0 {
		t.Fatal(notes)
	}
	h.Dir = filepath.Join(dir, "hooks")
	folder := filepath.Join(h.Dir, "040-match", "after")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "check"), []byte("#!/bin/sh\nset -e\ntest -f audiobook.json\ncat audiobook.json | grep -q version\necho ok\n"), 0700); err != nil {
		t.Fatal(err)
	}
	run()
	if !slices.Contains(notes, "hook check: ok") {
		t.Fatal(notes)
	}
}

func testAudio(t *testing.T, dir string) {
	t.Helper()
	const title = "Élan mañana 東京"
	path := filepath.Join(dir, title+".m4b")
	cmd := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=duration=2", "-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if err := (tags.Writer{}).Write(t.Context(), path, []tags.Tag{{Atom: "©nam", Value: title}}, ""); err != nil {
		t.Fatal(err)
	}
	list := []book.Chapter{{Title: title}, {Title: "Deux", Start: 1}}
	w := marks.Writer{}
	if err := w.Write(t.Context(), path, list); err != nil {
		t.Fatal(err)
	}
	got, err := w.Read(t.Context(), path, "QuickTime")
	if err != nil || !slices.Equal(got, list) {
		t.Fatal(got, err)
	}
	values, _, err := tags.Read(t.Context(), path)
	if err != nil || !slices.Equal(values["©nam"], []string{title}) {
		t.Fatal(values, err)
	}
	if out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format_tags=title", "-of", "csv=p=0", path).Output(); err != nil || strings.TrimSpace(string(out)) != title {
		t.Fatalf("%q: %v", out, err)
	}
}
