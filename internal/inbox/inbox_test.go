package inbox

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/intake"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

func setup(t *testing.T) (*Inbox, *pipeline.Runner, func(int)) {
	root := t.TempDir()
	dir := root + "/inbox"
	os.Mkdir(dir, 0777)
	db, err := store.Open(root + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	r := &pipeline.Runner{Root: root, Store: db, Stages: []pipeline.Stage{intake.Stage{}}}
	var now time.Time
	i := &Inbox{Dir: dir, Quiet: 60 * time.Second, Now: func() time.Time { return now }, Take: func(ctx context.Context, p string) error { _, err := r.Add(ctx, p, true, 0, "inbox"); return err }}
	return i, r, func(sec int) {
		t.Helper()
		now = time.Unix(int64(sec), 0)
		if err := i.Scan(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}
func books(t *testing.T, r *pipeline.Runner, n int) []book.Book {
	t.Helper()
	items, err := r.Store.ListBooks(t.Context(), false)
	if err != nil || len(items) != n {
		t.Fatal(items, err)
	}
	return items
}
func TestWaitsUntilQuiet(t *testing.T) {
	i, r, scan := setup(t)
	i.Quiet = 10 * time.Second
	dir := i.Dir + "/book"
	os.Mkdir(dir, 0777)
	p := dir + "/a.mp3"
	os.WriteFile(p, []byte("x"), 0666)
	os.Chtimes(p, time.Unix(1, 0), time.Unix(1, 0))
	scan(0)
	os.WriteFile(dir+"/b.mp3", nil, 0666)
	scan(5)
	scan(10)
	books(t, r, 0)
	scan(15)
	books(t, r, 1)
}
func TestLeavesAlone(t *testing.T) {
	i, r, scan := setup(t)
	for _, name := range []string{".hidden.mp3", "_later.mp3", "only.pdf"} {
		os.WriteFile(i.Dir+"/"+name, nil, 0666)
	}
	os.Mkdir(i.Dir+"/book", 0777)
	os.WriteFile(i.Dir+"/book/x.mp3.part", nil, 0666)
	os.WriteFile(i.Dir+"/book/x.mp3", nil, 0666)
	scan(0)
	scan(60)
	books(t, r, 0)
}
func TestTakenOnce(t *testing.T) {
	i, r, scan := setup(t)
	os.WriteFile(i.Dir+"/a.mp3", nil, 0666)
	scan(0)
	scan(60)
	scan(120)
	books(t, r, 1)
	*i = Inbox{Dir: i.Dir, Quiet: i.Quiet, Now: i.Now, Take: i.Take}
	scan(180)
	scan(240)
	books(t, r, 1)
	if err := r.Work(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	scan(300)
	scan(360)
	books(t, r, 1)
}
func TestCancelBeforeMove(t *testing.T) {
	i, r, scan := setup(t)
	os.WriteFile(i.Dir+"/a.mp3", []byte("x"), 0666)
	scan(0)
	scan(60)
	b := books(t, r, 1)[0]
	if err := r.Cancel(t.Context(), b.ID, "me"); err != nil {
		t.Fatal(err)
	}
	scan(120)
	scan(180)
	books(t, r, 0)
	if data, err := os.ReadFile(r.Root + "/returned/a.mp3"); err != nil || string(data) != "x" {
		t.Fatal(err)
	}
}
func TestSameNameTwice(t *testing.T) {
	i, r, scan := setup(t)
	for j := range 2 {
		mediatest.Tone(t, i.Dir, "a.mp3", mediatest.ToneOpts{Hz: 440 + j})
		scan(j * 120)
		scan(j*120 + 60)
		if err := r.Work(t.Context(), true); err != nil {
			t.Fatal(err)
		}
		books(t, r, j+1)
	}
}
func TestSameAsAddMove(t *testing.T) {
	i, r, scan := setup(t)
	p := mediatest.Tone(t, i.Dir, "a.mp3", mediatest.ToneOpts{})
	data, _ := os.ReadFile(p)
	scan(0)
	scan(60)
	other := t.TempDir() + "/a.mp3"
	os.WriteFile(other, data, 0666)
	if _, err := r.Add(t.Context(), other, true, 0, "me"); err != nil {
		t.Fatal(err)
	}
	if err := r.Work(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	var docs []book.Document
	for _, b := range books(t, r, 2) {
		d, err := book.Load(b.WorkDir + "/audiobook.json")
		if err != nil {
			t.Fatal(err)
		}
		d.ID = ""
		d.Source.Path = ""
		docs = append(docs, *d)
	}
	if !reflect.DeepEqual(docs[0], docs[1]) {
		t.Fatal(docs)
	}
}
func TestRetryErrors(t *testing.T) {
	i, r, scan := setup(t)
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	bad := i.Dir + "/bad"
	os.Mkdir(bad, 0777)
	os.WriteFile(bad+"/a.mp3", nil, 0666)
	os.Chmod(bad, 0)
	defer os.Chmod(bad, 0777)
	os.WriteFile(i.Dir+"/good.mp3", nil, 0666)
	os.WriteFile(i.Dir+"/retry.mp3", nil, 0666)
	take := i.Take
	attempts := 0
	i.Take = func(ctx context.Context, p string) error {
		if strings.HasSuffix(p, "retry.mp3") {
			attempts++
			if attempts <= 2 {
				return errors.New("busy")
			}
		}
		return take(ctx, p)
	}
	scan(0)
	scan(60)
	scan(61)
	books(t, r, 1)
	scan(62)
	books(t, r, 2)
	if strings.Count(logs.String(), "busy") != 1 || strings.Count(logs.String(), "permission denied") != 1 {
		t.Fatal(logs.String())
	}
	os.Chmod(bad, 0777)
	scan(63)
	scan(123)
	books(t, r, 3)
}
func TestRetryInbox(t *testing.T) {
	i, r, scan := setup(t)
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(old)
	os.Rename(i.Dir, i.Dir+".away")
	scan(0)
	scan(1)
	if strings.Count(logs.String(), "no such file or directory") != 1 {
		t.Fatal(logs.String())
	}
	os.Rename(i.Dir+".away", i.Dir)
	os.WriteFile(i.Dir+"/a.mp3", nil, 0666)
	scan(2)
	scan(62)
	books(t, r, 1)
}

func TestAdditionalUnfinished(t *testing.T) {
	i, r, scan := setup(t)
	extra, err := intake.ParseUnfinished(".tmp")
	if err != nil {
		t.Fatal(err)
	}
	i.Unfinished = extra
	dir := i.Dir + "/book"
	os.Mkdir(dir, 0700)
	os.WriteFile(dir+"/audio.mp3", nil, 0600)
	os.WriteFile(dir+"/note.TMP", nil, 0600)
	scan(0)
	scan(60)
	books(t, r, 0)
	os.Remove(dir + "/note.TMP")
	scan(90)
	scan(149)
	books(t, r, 0)
	scan(150)
	books(t, r, 1)
}
