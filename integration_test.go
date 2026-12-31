package abp_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/media"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func TestEndToEnd(t *testing.T) {
	root := t.TempDir()
	bin := root + "/abp"
	if b, err := exec.Command("go", "build", "-o", bin, "./cmd/abp").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := command(bin, root, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	dir := t.TempDir()
	before := map[string]string{}
	for i, name := range []string{"a.mp3", "b.mp3", "c.mp3"} {
		p := mediatest.Tone(t, dir, name, mediatest.ToneOpts{Hz: 440 + i})
		data, _ := os.ReadFile(p)
		before[p] = string(data)
	}
	id := run("add", dir, "--pause-after", "010")
	run("work")
	if out := run("ls"); !strings.Contains(out, "PAUSED") {
		t.Fatal(out)
	}
	run("resume", id)
	run("work")
	var d service.Detail
	if err := json.Unmarshal([]byte(run("show", id, "--json")), &d); err != nil || d.Document == nil || d.Document.Chapters == nil || d.Document.Chapters.Origin != "file_joins" || len(d.Document.Chapters.List) != 3 {
		t.Fatal(d, err)
	}
	if sec, err := (media.Tools{}).DecodedSeconds(t.Context(), d.Book.WorkDir+"/book.m4b"); err != nil || !validLength(sec, 3, 3) {
		t.Fatal(sec, err)
	}
	for p, data := range before {
		b, err := os.ReadFile(p)
		if err != nil || string(b) != data {
			t.Fatal(p, err)
		}
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 3 {
		t.Fatal(files)
	}
}
func TestOutputStreams(t *testing.T) {
	root := t.TempDir()
	bin := root + "/abp"
	if b, err := exec.Command("go", "build", "-o", bin, "./cmd/abp").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	run := func(args ...string) string {
		cmd := command(bin, root, args...)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil || stderr.Len() != 0 || stdout.Len() == 0 {
			t.Fatal(args, err, stdout.String(), stderr.String())
		}
		return strings.TrimSpace(stdout.String())
	}
	id := run("add", t.TempDir())
	for _, args := range [][]string{{"ls"}, {"show", id}, {"show", id, "--json"}} {
		if !strings.Contains(run(args...), id) {
			t.Fatal(args)
		}
	}
}
func TestEncoderPadding(t *testing.T) {
	if !validLength(3.065, 3, 3) || validLength(3.201, 3, 3) {
		t.Fatal("wrong tolerance")
	}
}
func validLength(seconds, want float64, n int) bool {
	tolerance := .1 + .05*float64(n-1)
	return seconds >= want-tolerance && seconds <= want+tolerance
}
func TestProcessCancel(t *testing.T) {
	root := t.TempDir()
	bin := root + "/abp"
	if b, err := exec.Command("go", "build", "-o", bin, "./cmd/abp").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	p := mediatest.Tone(t, t.TempDir(), "a.mp3", mediatest.ToneOpts{})
	fake := root + "/probe"
	os.WriteFile(fake, []byte("#!/bin/sh\ntouch "+root+"/started\nexec sleep 10\n"), 0700)
	command := func(args ...string) *exec.Cmd {
		cmd := command(bin, root, args...)
		cmd.Env = append(cmd.Env, "ABP_FFPROBE="+fake)
		return cmd
	}
	out, err := command("add", p).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	worker := command("work")
	if err = worker.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- worker.Wait() }()
	defer worker.Process.Kill()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err = os.Stat(root + "/started"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no stage")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if msg, err := command("cancel", strings.TrimSpace(string(out)), "--yes").CombinedOutput(); err != nil {
		t.Fatal(err, string(msg))
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("cancel delayed")
	}
	if msg, err := command("ls", "--all").CombinedOutput(); err != nil || !strings.Contains(string(msg), "cancelled") {
		t.Fatal(err, string(msg))
	}
}
func command(bin, root string, args ...string) *exec.Cmd {
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), "ABP_STORES=")
	cmd.Env = append(cmd.Env, "HOME="+root, "XDG_CONFIG_HOME="+root+"/config", "XDG_STATE_HOME="+root+"/state", "XDG_CACHE_HOME="+root+"/cache", "ABP_ROOT="+root, "ABP_DB="+root+"/db", "ABP_CONTEXT=")
	return cmd
}
func daemon(t *testing.T) (string, string, string) {
	t.Helper()
	root := t.TempDir()
	bin := root + "/abp"
	if b, err := exec.Command("go", "build", "-o", bin, "./cmd/abp").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cmd := command(bin, root, "serve", "--listen", addr, "--inbox-quiet", "1s", "--inbox-poll", "100ms")
	var logs bytes.Buffer
	cmd.Stderr = &logs
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Signal(syscall.SIGTERM)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err, logs.String())
			}
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			t.Error("daemon did not stop")
		}
	})
	url := "http://" + addr
	waitFor(t, url+"/health", "")
	return bin, root, url
}
func waitFor(t *testing.T, url, want string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		res, err := http.Get(url)
		if err == nil {
			data, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode == 200 && strings.Contains(string(data), want) {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal(url, want)
}
func TestServeEndToEnd(t *testing.T) {
	bin, root, url := daemon(t)
	dir := root + "/inbox/book"
	if err := os.Mkdir(dir, 0777); err != nil {
		t.Fatal(err)
	}
	mediatest.Tone(t, dir, "a.mp3", mediatest.ToneOpts{})
	var art bytes.Buffer
	if err := png.Encode(&art, image.NewRGBA(image.Rect(0, 0, 20, 20))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/cover.png", art.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, url+"/api/v1/books", "020 TRANSFORM  done")
	var books []service.Summary
	response, err := http.Get(url + "/api/v1/books")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if err := json.NewDecoder(response.Body).Decode(&books); err != nil || len(books) != 1 {
		t.Fatal(books, err)
	}
	path := url + "/books/" + books[0].Book.ID
	waitFor(t, path+"?phase=gather", `"covers":["1.png"]`)
	waitFor(t, path+"?tab=files", `"covers":["1.png"]`)
	res, err := http.Get(path + "/covers/0")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatal(res.StatusCode)
	}
	out, err := command(bin, root, "ls", "--log").Output()
	if err != nil || !strings.Contains(string(out), "020 TRANSFORM  done") {
		t.Fatal(err, string(out))
	}
}
func TestUnreachableNeverFallsBack(t *testing.T) {
	root := t.TempDir()
	bin := root + "/abp"
	if b, err := exec.Command("go", "build", "-o", bin, "./cmd/abp").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	if b, err := command(bin, root, "context", "add", "away", "http://127.0.0.1:1").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	if b, err := command(bin, root, "--context", "away", "add", t.TempDir()).CombinedOutput(); err == nil {
		t.Fatal(string(b))
	}
	if _, err := os.Stat(root + "/db"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
func TestRemoteEndToEnd(t *testing.T) {
	bin, server, url := daemon(t)
	root := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := command(bin, root, args...)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(args, err, string(err.(*exec.ExitError).Stderr))
		}
		return strings.TrimSpace(string(out))
	}
	run("context", "add", "remote", url)
	run("context", "map", "remote", "/client", server+"/files")
	run("context", "use", "remote")
	os.Mkdir(server+"/files", 0777)
	mediatest.Tone(t, server+"/files", "a.mp3", mediatest.ToneOpts{})
	id := run("add", "/client/a.mp3", "--pause-after", "010")
	if !strings.Contains(run("__complete", "show", ""), id) {
		t.Fatal("missing book completion")
	}
	if !strings.Contains(run("__complete", "context", "use", ""), "remote") {
		t.Fatal("missing context completion")
	}
	if !strings.Contains(run("__complete", "pause", id, "--after", ""), "transform") {
		t.Fatal("missing stage completion")
	}
	prompt, err := command(bin, root, "cancel", id).CombinedOutput()
	if err == nil || !strings.Contains(string(prompt), "on remote? [y/N]") {
		t.Fatal(err, string(prompt))
	}
	if !strings.Contains(run("ls"), id) {
		t.Fatal(id)
	}
	waitFor(t, url+"/api/v1/books", "PAUSED")
	run("pause", id, "--after", "020")
	run("resume", id)
	waitFor(t, url+"/api/v1/books", "020 TRANSFORM  PAUSED")
	run("cancel", id, "--yes")
	if !strings.Contains(run("ls", "--all"), "cancelled") {
		t.Fatal("cancel")
	}
	if _, err := os.Stat(root + "/db"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := os.Stat(server + "/db"); err != nil {
		t.Fatal(err)
	}
}
func TestCompletionContext(t *testing.T) {
	bin, server, url := daemon(t)
	root := t.TempDir()
	run := func(env string, args ...string) string {
		t.Helper()
		cmd := command(bin, root, args...)
		cmd.Env = append(cmd.Env, "ABP_CONTEXT="+env)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(args, err)
		}
		return string(out)
	}
	run("", "context", "add", "lab", url)
	local := strings.TrimSpace(run("", "add", t.TempDir()))
	remote := strings.TrimSpace(string(mustOutput(t, command(bin, server, "add", t.TempDir()))))
	for _, out := range []string{run("", "__complete", "--context", "lab", "cancel", ""), run("lab", "__complete", "cancel", "")} {
		if strings.Contains(out, local) || !strings.Contains(out, remote) {
			t.Fatal(out)
		}
	}
}
func TestDaemonWake(t *testing.T) {
	bin, server, url := daemon(t)
	root := t.TempDir()
	if b, err := command(bin, root, "context", "add", "lab", url).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	p := mediatest.Tone(t, server, "a.mp3", mediatest.ToneOpts{})
	if b, err := command(bin, root, "--context", "lab", "add", p, "--pause-after", "010").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	start := time.Now()
	waitFor(t, url+"/api/v1/books", "PAUSED")
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Fatal(elapsed)
	}
}
func mustOutput(t *testing.T, cmd *exec.Cmd) []byte {
	t.Helper()
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func TestBannerHook(t *testing.T) {
	root := t.TempDir()
	bin := root + "/abp"
	if b, err := exec.Command("go", "build", "-o", bin, "./cmd/abp").CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	img := image.NewRGBA(image.Rect(0, 0, 500, 500))
	for x := range 140 {
		for y := range 140 {
			if x+y >= 84 && x+y < 196 {
				img.Set(360+x, 360+y, color.RGBA{240, 200, 30, 255})
			}
		}
	}
	f, err := os.Create(root + "/cover.png")
	if err != nil {
		t.Fatal(err)
	}
	png.Encode(f, img)
	f.Close()
	os.WriteFile(root+"/pipeline.json", []byte(`{"version":1,"details":{"cover":{"file":"cover.png"}}}`), 0666)
	cmd := exec.Command("./hooks/040-match/after/10-banner")
	cmd.Env = append(os.Environ(), "PATH="+root+":"+os.Getenv("PATH"), "ABP_BOOK_DIR="+root, "HOME="+root, "XDG_CONFIG_HOME="+root+"/config", "XDG_STATE_HOME="+root+"/state", "XDG_CACHE_HOME="+root+"/cache")
	out, err := cmd.CombinedOutput()
	if err == nil || cmd.ProcessState.ExitCode() != 10 || strings.TrimSpace(string(out)) != "the cover has Audible's banner: replace it with abp set BOOK cover FILE" {
		t.Fatal(err, string(out))
	}
}

func TestUnfinishedSetting(t *testing.T) {
	root := t.TempDir()
	bin := root + "/abp"
	if out, err := exec.Command("go", "build", "-o", bin, "./cmd/abp").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := command(bin, root, args...)
		cmd.Env = append(cmd.Env, "ABP_UNFINISHED=tmp")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	for _, mode := range []string{"copy", "move"} {
		dir := t.TempDir()
		name := "audio.TMP"
		args := []string{"add", dir}
		work := []string{"work"}
		if mode == "move" {
			name = "audio.stage"
			args = append(args, "--move")
			work = append(work, "--unfinished", " .STAGE ")
		}
		os.WriteFile(dir+"/"+name, nil, 0600)
		id := run(args...)
		run(work...)
		if out := run("show", id, "--json"); !strings.Contains(out, "unfinished file: "+name) {
			t.Fatal(out)
		}
	}
	cmd := command(bin, root, "work", "--unfinished", "bad/name")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "path separator") {
		t.Fatal(err, string(out))
	}
}

func TestModelSettings(t *testing.T) {
	root := t.TempDir()
	bin := root + "/abp"
	if out, err := exec.Command("go", "build", "-o", bin, "./cmd/abp").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	run := func(env []string, args ...string) (string, error) {
		t.Helper()
		cmd := command(bin, root, args...)
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	if out, err := run(nil, "models", "download"); err == nil || !strings.Contains(out, "ABP_STORES") {
		t.Fatal(out, err)
	}
	env := []string{"ABP_STORES=us", "ABP_SPEECH=off"}
	if out, err := run(env, "models", "download"); err == nil || !strings.Contains(out, "listening is off") {
		t.Fatal(out, err)
	}
	path := root + "/local.bin"
	os.WriteFile(path, []byte("local"), 0600)
	env = append(env, "ABP_SPEECH_MODEL="+path)
	if out, err := run(env, "models", "download", "--speech", "sh"); err != nil || out != path {
		t.Fatal(out, err)
	}
	if _, err := os.Stat(root + "/models"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
