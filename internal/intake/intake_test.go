package intake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
)

func setup(t *testing.T, mode string) (string, *book.Document) {
	root := t.TempDir()
	dir := root + "/work"
	os.Mkdir(dir, 0700)
	os.Mkdir(root+"/input", 0700)
	return dir, &book.Document{Version: 1, Source: book.Source{Mode: mode, Path: root + "/input"}}
}
func run(t *testing.T, dir string, d *book.Document, approved bool) book.Result {
	t.Helper()
	r, e := (Stage{}).Run(t.Context(), dir, d, approved, func(string) {})
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func snapshot(t *testing.T, path string) map[string]string {
	m := map[string]string{}
	err := filepath.WalkDir(path, func(p string, f fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		i, e := f.Info()
		if e != nil {
			return e
		}
		var data []byte
		if !f.IsDir() {
			data, e = os.ReadFile(p)
			if e != nil {
				return e
			}
		}
		m[p] = fmt.Sprintf("%d %d %x", i.Size(), i.ModTime().UnixNano(), sha256.Sum256(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func TestIntakeSingleFile(t *testing.T) {
	dir, d := setup(t, "copy")
	d.Source.Path = mediatest.Tone(t, d.Source.Path, "a.MP3", mediatest.ToneOpts{})
	before := snapshot(t, d.Source.Path)
	r := run(t, dir, d, false)
	f := d.Source.Files[0]
	if r.Outcome != book.Done || f.Codec != "mp3" || f.Size == 0 || f.SHA256 == "" || !reflect.DeepEqual(before, snapshot(t, d.Source.Path)) {
		t.Fatal(r, f)
	}
	a, _ := os.ReadFile(d.Source.Path)
	b, _ := os.ReadFile(dir + "/source/a.MP3")
	if !bytes.Equal(a, b) {
		t.Fatal("copy")
	}
}
func TestIntakeFolder(t *testing.T) {
	dir, d := setup(t, "copy")
	p := d.Source.Path
	mediatest.Tone(t, p, "a.mp3", mediatest.ToneOpts{})
	os.WriteFile(p+"/x.pdf", []byte("pdf"), 0600)
	before := snapshot(t, p)
	run(t, dir, d, false)
	if len(d.Source.Files) != 1 || len(d.Source.Sides) != 1 || d.Source.Sides[0].Kind != "pdf" || !reflect.DeepEqual(before, snapshot(t, p)) {
		t.Fatal(d.Source)
	}
	if b, e := os.ReadFile(dir + "/source/x.pdf"); e != nil || string(b) != "pdf" {
		t.Fatal(e)
	}
}
func TestIgnoresEmptyNestedCopy(t *testing.T) {
	dir, d := setup(t, "copy")
	p := d.Source.Path
	os.Mkdir(p+"/nested", 0700)
	for i := range 10 {
		name := fmt.Sprintf("%d.mp3", i)
		mediatest.Tone(t, p, name, mediatest.ToneOpts{Hz: 400 + i})
		os.WriteFile(p+"/nested/"+name, nil, 0600)
	}
	r := run(t, dir, d, false)
	used := 0
	for _, f := range d.Source.Files {
		if f.Ignored == "" {
			used++
		}
	}
	if used != 10 || len(d.Source.Files) != 20 || !strings.HasSuffix(r.Message, ", 10 ignored") {
		t.Fatal(r, used)
	}
}
func TestUnreadableFails(t *testing.T) {
	dir, d := setup(t, "copy")
	os.WriteFile(d.Source.Path+"/bad.mp3", []byte("bad"), 0600)
	_, e := (Stage{}).Run(t.Context(), dir, d, false, nil)
	if e == nil || !strings.Contains(e.Error(), "bad.mp3") {
		t.Fatal(e)
	}
}
func TestOrder(t *testing.T) {
	dir, d := setup(t, "copy")
	for i, name := range []string{"1.mp3", "2.mp3", "10.mp3"} {
		mediatest.Tone(t, d.Source.Path, name, mediatest.ToneOpts{Hz: 440 + i, Tags: map[string]string{"track": fmt.Sprint(3 - i)}})
	}
	r := run(t, dir, d, false)
	p := dir + "/order.txt"
	data, _ := os.ReadFile(p)
	if r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "track numbers disagree for 3 files") || string(data) != "1.mp3\n2.mp3\n10.mp3\n" {
		t.Fatal(r, string(data))
	}
	os.WriteFile(p, []byte("2.mp3\n10.mp3\n1.mp3\n"), 0600)
	if run(t, dir, d, true).Outcome != book.Done || d.Source.Files[0].Path != "2.mp3" {
		t.Fatal(d.Source)
	}
	os.WriteFile(p, []byte("1.mp3\n2.mp3\n"), 0600)
	if _, e := (Stage{}).Run(t.Context(), dir, d, true, nil); e == nil {
		t.Fatal("missing line")
	}
}
func TestSeveral(t *testing.T) {
	for _, albums := range [][]string{{"X, Disc 1", "X, Disc 2"}, {"X", "Y"}} {
		dir, d := setup(t, "copy")
		for i, a := range albums {
			mediatest.Tone(t, d.Source.Path, fmt.Sprintf("%d.mp3", i), mediatest.ToneOpts{Tags: map[string]string{"album": a}})
		}
		r := run(t, dir, d, false)
		if albums[1] == "Y" {
			if r.Outcome != book.NeedsYou || !strings.Contains(r.Message, "X") || !strings.Contains(r.Message, "Y") {
				t.Fatal(r)
			}
			r = run(t, dir, d, true)
		}
		if r.Outcome != book.Done {
			t.Fatal(r)
		}
	}
}
func TestMove(t *testing.T) {
	for _, single := range []bool{false, true} {
		dir, d := setup(t, "move")
		p := mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{})
		if single {
			d.Source.Path = p
		}
		i, _ := os.Stat(p)
		run(t, dir, d, false)
		j, e := os.Stat(dir + "/source/a.mp3")
		if e != nil || !os.SameFile(i, j) {
			t.Fatal(e)
		}
		if _, e = os.Stat(d.Source.Path); !os.IsNotExist(e) {
			t.Fatal(e)
		}
	}
}
func TestMoveRestart(t *testing.T) {
	for _, after := range []bool{false, true} {
		dir, d := setup(t, "move")
		mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{})
		if after {
			os.Rename(d.Source.Path, dir+"/source")
		} else {
			os.Mkdir(dir+"/source.partial", 0700)
		}
		run(t, dir, d, false)
		if len(d.Source.Files) != 1 {
			t.Fatal(d.Source)
		}
	}
}
func TestMoveOtherDisk(t *testing.T) {
	for _, bad := range []bool{false, true} {
		dir, d := setup(t, "move")
		p := mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{})
		d.Source.Path = p
		before, _ := os.ReadFile(p)
		ops := operations{rename: func(string, string) error { return syscall.EXDEV }, afterCopy: func(path string) {
			if bad {
				os.WriteFile(path, []byte("bad"), 0600)
			}
		}}
		var note string
		e := ops.transfer(t.Context(), dir, d.Source, func(s string) { note = s })
		if bad {
			if e == nil {
				t.Fatal("accepted bad copy")
			}
			data, _ := os.ReadFile(p)
			if !bytes.Equal(data, before) {
				t.Fatal("lost original")
			}
			continue
		}
		data, _ := os.ReadFile(dir + "/source/a.mp3")
		if e != nil || !bytes.Equal(data, before) || note == "" {
			t.Fatal(e, note)
		}
		if _, e = os.Stat(p); !os.IsNotExist(e) {
			t.Fatal(e)
		}
	}
}
func TestMoveReadOnly(t *testing.T) {
	dir, d := setup(t, "move")
	mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{})
	before := snapshot(t, d.Source.Path)
	ops := operations{rename: func(string, string) error { return syscall.EROFS }}
	e := ops.transfer(t.Context(), dir, d.Source, nil)
	if e == nil || !reflect.DeepEqual(before, snapshot(t, d.Source.Path)) {
		t.Fatal(e)
	}
	if _, e = os.Stat(dir + "/source"); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestMoveLinkCopies(t *testing.T) {
	dir, d := setup(t, "move")
	target := mediatest.Tone(t, t.TempDir(), "target.mp3", mediatest.ToneOpts{})
	before := snapshot(t, target)
	d.Source.Path += "/link.mp3"
	os.Symlink(target, d.Source.Path)
	run(t, dir, d, false)
	i, _ := os.Stat(target)
	j, e := os.Lstat(dir + "/source/link.mp3")
	if e != nil || !j.Mode().IsRegular() || os.SameFile(i, j) || !reflect.DeepEqual(before, snapshot(t, target)) {
		t.Fatal(e)
	}
}
func TestStillBeingWritten(t *testing.T) {
	dir, d := setup(t, "copy")
	p := mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{})
	ops := operations{afterCopy: func(string) { f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0600); f.WriteString("more"); f.Close() }}
	e := ops.transfer(t.Context(), dir, d.Source, nil)
	if e == nil || e.Error() != "still being written: a.mp3" {
		t.Fatal(e)
	}
	if _, e = os.Stat(dir + "/source"); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestDamagedCoverRecovered(t *testing.T) {
	dir, d := setup(t, "copy")
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 9, 7)), nil)
	p := mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{Cover: buf.Bytes()})
	data, _ := os.ReadFile(p)
	if !bytes.Contains(data, buf.Bytes()) {
		t.Fatal("missing picture")
	}
	data = bytes.Replace(data, buf.Bytes(), append([]byte("Album cover\x00"), buf.Bytes()...), 1)
	for _, offset := range []int{6, bytes.Index(data, []byte("APIC")) + 4} {
		data[offset+3] += 12
		for i := offset + 3; i > offset && data[i] >= 128; i-- {
			data[i] -= 128
			data[i-1]++
		}
	}
	os.WriteFile(p, data, 0600)
	run(t, dir, d, false)
	if len(d.Source.Covers) != 1 {
		t.Fatal(d.Source)
	}
	c := d.Source.Covers[0]
	b, e := os.ReadFile(filepath.Join(dir, c.File))
	if e != nil || !bytes.Equal(b, buf.Bytes()) || c.Width != 9 || c.Height != 7 || c.File != "gathered/covers/1.jpg" {
		t.Fatal(c, e)
	}
}
func TestRestartSingleMove(t *testing.T) {
	dir, d := setup(t, "move")
	d.Source.Path = mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{})
	os.Mkdir(dir+"/source.partial", 0700)
	os.Rename(d.Source.Path, dir+"/source.partial/a.mp3")
	run(t, dir, d, false)
	if len(d.Source.Files) != 1 {
		t.Fatal(d.Source)
	}
}
func TestOriginalTagsStayWithEachTrack(t *testing.T) {
	dir, d := setup(t, "copy")
	for _, name := range []string{"1.mp3", "2.mp3"} {
		mediatest.Tone(t, d.Source.Path, name, mediatest.ToneOpts{Tags: map[string]string{"description": name, "custom_field": "source only"}})
	}
	run(t, dir, d, false)
	for _, f := range d.Source.Files {
		if f.Tags["description"] != f.Path || f.Tags["custom_field"] != "source only" {
			t.Fatal(f.Tags)
		}
	}
}

func TestDuplicateAndSideCover(t *testing.T) {
	dir, d := setup(t, "copy")
	p := mediatest.Tone(t, d.Source.Path, "1.mp3", mediatest.ToneOpts{})
	data, _ := os.ReadFile(p)
	os.WriteFile(d.Source.Path+"/2.mp3", data, 0600)
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 9, 7)), nil)
	os.WriteFile(d.Source.Path+"/cover.jpg", buf.Bytes(), 0600)
	run(t, dir, d, false)
	if len(d.Source.Covers) != 1 || d.Source.Covers[0].Width != 9 || d.Source.Files[1].Ignored != "duplicate of 1.mp3" {
		t.Fatal(d.Source)
	}
}
func TestOrderWithoutConflict(t *testing.T) {
	files := []book.SourceFile{{Path: "10.mp3"}, {Path: "1.mp3"}, {Path: "2.mp3"}}
	got, clear := SortFiles(files)
	if !clear || got[0].Path != "1.mp3" || got[1].Path != "2.mp3" || got[2].Path != "10.mp3" {
		t.Fatal(got, clear)
	}
}
func TestSummary(t *testing.T) {
	files := make([]book.SourceFile, 14)
	for i := range files {
		files[i].Path = "a.mp3"
	}
	files[0].Duration = 7.2 * 3600
	src := book.Source{Files: make([]book.SourceFile, 24), Covers: []book.Cover{{}}}
	if msg := summary(src, files); msg != "14 MP3s, 7.2 h, no chapters, cover found, 10 ignored" {
		t.Fatal(msg)
	}
}
func TestRestartDoesNotDiscardMovedFile(t *testing.T) {
	dir, d := setup(t, "move")
	d.Source.Path = mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{})
	os.Mkdir(dir+"/source.partial", 0700)
	os.Rename(d.Source.Path, dir+"/source.partial/a.mp3")
	mediatest.Tone(t, filepath.Dir(d.Source.Path), "a.mp3", mediatest.ToneOpts{Hz: 550})
	before := snapshot(t, dir+"/source.partial")
	_, err := (Stage{}).Run(t.Context(), dir, d, false, nil)
	if err == nil || !reflect.DeepEqual(before, snapshot(t, dir+"/source.partial")) {
		t.Fatal(err)
	}
}
func TestLinkRemoved(t *testing.T) {
	dir, d := setup(t, "move")
	target := mediatest.Tone(t, t.TempDir(), "target.mp3", mediatest.ToneOpts{})
	d.Source.Path += "/link.mp3"
	os.Symlink(target, d.Source.Path)
	run(t, dir, d, false)
	if _, err := os.Lstat(d.Source.Path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
}
func TestRetryRemoval(t *testing.T) {
	for _, changed := range []bool{false, true} {
		dir, d := setup(t, "move")
		p := d.Source.Path
		os.Mkdir(dir+"/source", 0777)
		for _, name := range []string{"a", "b"} {
			os.WriteFile(p+"/"+name, []byte(name), 0666)
			os.WriteFile(dir+"/source/"+name, []byte(name), 0666)
		}
		if changed {
			os.WriteFile(p+"/b", []byte("x"), 0666)
		}
		err := (operations{}).transfer(t.Context(), dir, d.Source, nil)
		if _, e := os.Stat(p + "/a"); !os.IsNotExist(e) {
			t.Fatal("a left", err)
		}
		if changed {
			if err == nil || !strings.Contains(err.Error(), "b") {
				t.Fatal(err)
			}
			if data, _ := os.ReadFile(p + "/b"); string(data) != "x" {
				t.Fatal("changed file lost")
			}
		} else if err != nil {
			t.Fatal(err)
		} else if _, e := os.Stat(p); !os.IsNotExist(e) {
			t.Fatal(e)
		}
	}
}
func TestBadAndDuplicateCovers(t *testing.T) {
	dir, d := setup(t, "copy")
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 9, 7)), nil)
	for i, name := range []string{"a.mp3", "b.mp3", "bad.mp3"} {
		p := mediatest.Tone(t, d.Source.Path, name, mediatest.ToneOpts{Hz: 440 + i, Cover: buf.Bytes()})
		if i == 2 {
			data, _ := os.ReadFile(p)
			data = bytes.Replace(data, buf.Bytes(), bytes.Repeat([]byte{0}, buf.Len()), 1)
			os.WriteFile(p, data, 0666)
		}
	}
	os.WriteFile(d.Source.Path+"/bad.png", []byte("bad"), 0666)
	os.WriteFile(d.Source.Path+"/copy.jpg", buf.Bytes(), 0666)
	var notes string
	_, err := (Stage{}).Run(t.Context(), dir, d, false, func(s string) { notes += s })
	if err != nil || len(d.Source.Covers) != 1 || !strings.Contains(notes, "bad.png") || !strings.Contains(notes, "bad.mp3") {
		t.Fatal(err, notes, d.Source.Covers)
	}
	files, _ := os.ReadDir(dir + "/gathered/covers")
	if len(files) != 1 {
		t.Fatal(files)
	}
}
func TestWorkModes(t *testing.T) {
	old := syscall.Umask(002)
	defer syscall.Umask(old)
	dir, d := setup(t, "copy")
	mediatest.Tone(t, d.Source.Path, "a.mp3", mediatest.ToneOpts{})
	run(t, dir, d, false)
	d.Save(dir + "/a.json")
	for _, p := range []string{"source", "source/a.mp3", "gathered/covers", "a.json"} {
		i, e := os.Stat(dir + "/" + p)
		if e != nil || i.Mode().Perm()&0064 != 0064 {
			t.Fatal(p, i, e)
		}
	}
}
func TestBothWarnings(t *testing.T) {
	dir, d := setup(t, "copy")
	for i, a := range []string{"X", "Y"} {
		mediatest.Tone(t, d.Source.Path, fmt.Sprintf("%d.mp3", i), mediatest.ToneOpts{Tags: map[string]string{"album": a, "track": fmt.Sprint(2 - i)}})
	}
	r := run(t, dir, d, false)
	if !strings.Contains(r.Message, "X, Y") || !strings.Contains(r.Message, "order.txt") {
		t.Fatal(r)
	}
}
func TestAlbumEndings(t *testing.T) {
	for _, a := range []string{"X (Disc 1)", "X [CD 2 of 3]", "X - Part 1 of 2"} {
		if albums, many := LooksLikeSeveral([]book.SourceFile{{Album: "X"}, {Album: a}}); many {
			t.Fatal(albums)
		}
	}
}
func TestUnfinished(t *testing.T) {
	for _, name := range []string{"a.part", "a.partial", "a.crdownload"} {
		dir, d := setup(t, "move")
		os.WriteFile(d.Source.Path+"/"+name, nil, 0666)
		_, err := (Stage{}).Run(t.Context(), dir, d, false, nil)
		if err == nil || err.Error() != "unfinished file: "+name {
			t.Fatal(err)
		}
		if _, err = os.Stat(d.Source.Path + "/" + name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSyncBeforeRemoval(t *testing.T) {
	dir, d := setup(t, "move")
	p := d.Source.Path + "/a"
	os.WriteFile(p, []byte("a"), 0666)
	ops := operations{rename: func(string, string) error { return syscall.EXDEV }, sync: func(f *os.File) error { return syscall.EIO }}
	if err := ops.transfer(t.Context(), dir, d.Source, nil); !errors.Is(err, syscall.EIO) {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}
func TestCancelInsideFile(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := t.TempDir() + "/big"
	f, _ := os.Create(p)
	f.Truncate(1 << 30)
	f.Close()
	writer := cancelWriter{cancel}
	if _, err := digest(ctx, p, writer); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type cancelWriter struct{ cancel context.CancelFunc }

func (w cancelWriter) Write(b []byte) (int, error) { w.cancel(); return io.Discard.Write(b) }
func TestCopyDirectoryLink(t *testing.T) {
	dir, d := setup(t, "copy")
	target := t.TempDir()
	mediatest.Tone(t, target, "a.mp3", mediatest.ToneOpts{})
	os.Symlink(target, d.Source.Path+"/linked")
	run(t, dir, d, false)
	if len(d.Source.Files) != 1 || d.Source.Files[0].Path != "linked/a.mp3" {
		t.Fatal(d.Source)
	}
}
func TestShortSummary(t *testing.T) {
	files := []book.SourceFile{{Path: "a.mp3", Duration: 150}}
	if msg := summary(book.Source{Files: files}, files); !strings.Contains(msg, "2.5 min") {
		t.Fatal(msg)
	}
}
func TestContextReaderPartialReads(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 1<<17)
	reader := contextReader{t.Context(), iotest.DataErrReader(iotest.HalfReader(bytes.NewReader(data)))}
	var out bytes.Buffer
	n, err := io.Copy(&out, reader)
	if err != nil || n != int64(len(data)) || !bytes.Equal(data, out.Bytes()) {
		t.Fatal(n, err)
	}
}

func TestAdditionalUnfinished(t *testing.T) {
	extra, err := ParseUnfinished(" , TMP, .StAgE, , tmp, ")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"copy", "move"} {
		for _, name := range []string{"a.TmP", "a.stage", "a.PART", "a.partial", "a.CRDownload"} {
			dir, d := setup(t, mode)
			path := filepath.Join(d.Source.Path, name)
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
			_, err := (Stage{Unfinished: extra}).Run(t.Context(), dir, d, false, nil)
			if err == nil || err.Error() != "unfinished file: "+name {
				t.Fatal(mode, name, err)
			}
			if _, err = os.Stat(path); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, name := range []string{"a.tmp.mp3", "attempt", "a."} {
		if extra.matches(name) {
			t.Fatal(name)
		}
	}
	for _, raw := range []string{"tmp,foo/bar", `tmp,foo\bar`} {
		if _, err := ParseUnfinished(raw); err == nil || !strings.Contains(err.Error(), "path separator") {
			t.Fatal(raw, err)
		}
	}
}
