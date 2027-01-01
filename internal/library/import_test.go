package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unicode/utf8"

	"github.com/jdevera/audiobook-pipeline/internal/audible"
	"github.com/jdevera/audiobook-pipeline/internal/authors"
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media/mediatest"
	"github.com/jdevera/audiobook-pipeline/internal/pipeline"
	"github.com/jdevera/audiobook-pipeline/internal/service"
	"github.com/jdevera/audiobook-pipeline/internal/store"
	"github.com/jdevera/audiobook-pipeline/schema"
)

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"../A/B\\C": "-A-B-C", "..": "_", "foo.  ": "foo", "a<>:\"|?*\n": "a________", "꞉": "꞉", "e\u0301": "é", "...foo": "foo", "🎵": "🎵", "": "_"} {
		if got := safe(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for _, raw := range []string{strings.Repeat("x", 300), strings.Repeat("中", 300), strings.Repeat("é", 300)} {
		if got := safe(raw); len(got) > 180 || !utf8.ValidString(got) || len(got) < 178 {
			t.Fatal(got)
		}
	}
}

func setup(t *testing.T) (Stage, string, *book.Document) {
	t.Helper()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	dir := filepath.Join(root, "working")
	if err = os.MkdirAll(filepath.Join(dir, "source"), 0700); err != nil {
		t.Fatal(err)
	}
	mediatest.Tone(t, dir, "embedded.m4b", mediatest.ToneOpts{Seconds: 5})
	for name, data := range map[string]string{"pipeline.log": "log\n", "cover.jpg": "cover", "source/used.jpg": "cover", "source/other.png": "other", "source/book.pdf": "pdf", "source/book.epub": "epub", "source/skip.txt": "skip", "source/skip.url": "skip", "source/skip.nfo": "skip", "source/skip.m3u": "skip"} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d := &book.Document{Version: 1, ID: "book1", Audio: &book.Audio{File: "book.m4b", Duration: 5}, Details: &book.Details{Title: "Spin", SortTitle: "Series 001 - Spin", FileUnder: "Robert", Language: "en", ReleaseDate: "2008-03-05", OriginalYear: 2005, Series: []book.Series{{Name: "Series", Position: "01"}}, Description: "Full", Cover: &book.Cover{File: "gathered/covers/1", Width: 1200, Height: 1200}, Credits: []book.Credit{{Role: "author", Name: "Robert"}, {Role: "narrator", Name: "Scott"}}, Doubts: []string{"doubt"}}, FinalChapters: &book.FinalChapters{List: []book.FinalChapter{{Chapter: book.Chapter{Title: "One"}, Doubt: "doubt"}}}, Source: book.Source{Path: "private", Covers: []book.Cover{{File: "gathered/covers/1", From: "used.jpg"}}}}
	for _, name := range []string{"used.jpg", "other.png", "book.pdf", "book.epub", "skip.txt", "skip.url", "skip.nfo", "skip.m3u"} {
		kind := "other"
		switch filepath.Ext(name) {
		case ".jpg", ".png":
			kind = "image"
		case ".pdf":
			kind = "pdf"
		case ".epub":
			kind = "epub"
		case ".txt":
			kind = "text"
		}
		d.Source.Sides = append(d.Source.Sides, book.SideFile{Path: name, Kind: kind})
	}
	if err = d.Save(filepath.Join(dir, "pipeline.json")); err != nil {
		t.Fatal(err)
	}
	if err = db.CreateBook(t.Context(), book.Book{ID: d.ID, WorkDir: dir, Status: book.Queued}, "private", "copy"); err != nil {
		t.Fatal(err)
	}
	return Stage{Store: db, Root: filepath.Join(root, "library")}, dir, d
}

func TestImportAudioStorage(t *testing.T) {
	for _, tc := range []struct {
		name         string
		linkErr      error
		linked       bool
		existingLink bool
	}{
		{name: "same filesystem", linked: true},
		{name: "another link", linked: true, existingLink: true},
		{name: "different filesystem", linkErr: syscall.EXDEV},
		{name: "unsupported", linkErr: syscall.ENOTSUP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, dir, d := setup(t)
			audio := filepath.Join(dir, "embedded.m4b")
			if tc.existingLink {
				if err := os.Link(audio, filepath.Join(t.TempDir(), "other.m4b")); err != nil {
					t.Fatal(err)
				}
			}
			src, err := os.Stat(audio)
			if err != nil {
				t.Fatal(err)
			}
			if tc.linkErr != nil {
				s.link = func(string, string) error { return tc.linkErr }
			}
			result, err := s.Run(t.Context(), dir, d, false, nil)
			if err != nil || result.Outcome != book.Done {
				t.Fatal(result, err)
			}
			folder := filepath.Join(s.Root, "Robert", "2005 - Spin")
			dst, err := os.Stat(filepath.Join(folder, "Spin.m4b"))
			if err != nil || os.SameFile(src, dst) != tc.linked {
				t.Fatal(err)
			}
			if _, err = os.Stat(audio); !os.IsNotExist(err) {
				t.Fatal("working audio still present", err)
			}
			for _, name := range []string{"cover.jpg", "pipeline.log"} {
				src, err := os.Stat(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				dst, err := os.Stat(filepath.Join(folder, name))
				if err != nil || os.SameFile(src, dst) {
					t.Fatal(name, err)
				}
			}
			if err = s.Store.CheckImport(t.Context(), d.ID); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAfterImportHook(t *testing.T) {
	s, dir, d := setup(t)
	r := pipeline.Runner{Store: s.Store, Stages: []pipeline.Stage{s}}
	r.Hooks.Dir = t.TempDir()
	path := filepath.Join(r.Hooks.Dir, "080-import", "after")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
test ! -e embedded.m4b && test -f "$ABP_LIBRARY_DIR/Spin.m4b"
`
	if err := os.WriteFile(filepath.Join(path, "10-check"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	src, err := os.Stat(filepath.Join(dir, "embedded.m4b"))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.RunBook(t.Context(), d.ID); err != nil {
		t.Fatal(err)
	}
	dst, err := os.Stat(filepath.Join(s.Root, "Robert", "2005 - Spin", "Spin.m4b"))
	if err != nil || !os.SameFile(src, dst) {
		t.Fatal(err)
	}
}

func TestImport(t *testing.T) {
	s, dir, d := setup(t)
	d.Details.Series = append(d.Details.Series, book.Series{Name: "Other", Position: "3"})
	if err := d.Save(filepath.Join(dir, "pipeline.json")); err != nil {
		t.Fatal(err)
	}
	r := pipeline.Runner{Store: s.Store, Stages: []pipeline.Stage{s}}
	if err := r.RunBook(t.Context(), d.ID); err != nil {
		t.Fatal(err)
	}
	b, err := s.Store.FindBook(t.Context(), d.ID)
	if err != nil || b.Status != book.Imported {
		t.Fatal(b, err)
	}
	folder := filepath.Join(s.Root, "Robert", "2005 - Spin")
	for _, file := range []string{"Spin.m4b", "cover.jpg", "desc.txt", "reader.txt", "pipeline.log", "audiobook.json", "extras/book.pdf", "extras/book.epub", "extras/other.png"} {
		if _, err = os.Stat(filepath.Join(folder, file)); err != nil {
			t.Fatal(err)
		}
	}
	extra, err := os.ReadDir(filepath.Join(folder, "extras"))
	if err != nil || len(extra) != 3 {
		t.Fatal(extra, err)
	}
	raw, err := os.ReadFile(filepath.Join(folder, "audiobook.json"))
	if err != nil || schema.Validate(raw) != nil {
		t.Fatal(err, string(raw))
	}
	saved, err := book.Decode(raw)
	if err != nil || !slices.Equal(saved.Details.Series, d.Details.Series) {
		t.Fatal(err, saved)
	}
	var fields map[string]any
	json.Unmarshal(raw, &fields)
	if len(fields) != 5 || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "doubt") || strings.Contains(string(raw), "gathered") || !strings.Contains(string(raw), "Spin.m4b") {
		t.Fatal(string(raw))
	}
	if _, err = os.Stat(filepath.Join(dir, "embedded.m4b")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	record, err := s.Store.ImportRecord(t.Context(), d.ID)
	if err != nil || record.Path != folder || string(record.Document) != string(raw) {
		t.Fatal(err, record.Path)
	}
	mediatest.Tone(t, dir, "embedded.m4b", mediatest.ToneOpts{Seconds: 5})
	for i := range 2 {
		d.ID = string(rune('a' + i))
		if err = s.Store.CreateBook(t.Context(), book.Book{ID: d.ID, Status: book.Queued}, "x", "copy"); err != nil {
			t.Fatal(err)
		}
		result, err := s.Run(t.Context(), dir, d, false, nil)
		if err != nil || i == 0 && result.Outcome != book.Done || i == 1 && result.Outcome != book.NeedsYou {
			t.Fatal(result, err)
		}
	}
	if _, err = os.Stat(filepath.Join(folder+" (read by Scott)", "Spin (read by Scott).m4b")); err != nil {
		t.Fatal(err)
	}
}

func TestRestart(t *testing.T) {
	for _, step := range []string{"copy", "checked", "reserved", "renamed", "unlinked"} {
		t.Run(step, func(t *testing.T) {
			s, dir, d := setup(t)
			s.stop = func(at string) error {
				if at == step {
					return syscall.ENOSPC
				}
				return nil
			}
			_, err := s.Run(t.Context(), dir, d, false, nil)
			if !errors.Is(err, syscall.ENOSPC) {
				t.Fatal(err)
			}
			dest := filepath.Join(s.Root, "Robert", "2005 - Spin")
			if _, err = os.Stat(dest); (err == nil) != (step == "renamed" || step == "unlinked") {
				t.Fatal(err)
			}
			audio := filepath.Join(dir, "embedded.m4b")
			if _, err = os.Stat(audio); (err == nil) != (step != "unlinked") {
				t.Fatal(err)
			}
			s.stop = nil
			result, err := s.Run(t.Context(), dir, d, false, nil)
			if err != nil || result.Outcome != book.Done {
				t.Fatal(result, err)
			}
			if _, err = os.Stat(filepath.Join(dest, "Spin.m4b")); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Stat(audio); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if _, err = os.Stat(dest + " (read by Scott)"); !os.IsNotExist(err) {
				t.Fatal("second copy")
			}
		})
	}
}

func TestRecoveryKeepsAudioWhenVerificationFails(t *testing.T) {
	s, dir, d := setup(t)
	s.stop = func(step string) error {
		if step == "renamed" {
			return syscall.EIO
		}
		return nil
	}
	if _, err := s.Run(t.Context(), dir, d, false, nil); !errors.Is(err, syscall.EIO) {
		t.Fatal(err)
	}
	s.stop = nil
	if err := os.Remove(filepath.Join(s.Root, "Robert", "2005 - Spin", "Spin.m4b")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run(t.Context(), dir, d, false, nil); err == nil {
		t.Fatal("accepted incomplete library folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "embedded.m4b")); err != nil {
		t.Fatal(err)
	}
}

func TestRaceForFolder(t *testing.T) {
	s, dir, d := setup(t)
	dest := filepath.Join(s.Root, "Robert", "2005 - Spin")
	s.stop = func(at string) error {
		if at == "reserved" {
			return os.MkdirAll(dest, 0700)
		}
		return nil
	}
	_, err := s.Run(t.Context(), dir, d, false, nil)
	if err == nil {
		t.Fatal("overwrote existing folder")
	}
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestLeftover(t *testing.T) {
	s, dir, d := setup(t)
	tmp := filepath.Join(s.Root, ".abp-"+d.ID)
	if err := os.MkdirAll(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "foreign"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run(t.Context(), dir, d, false, nil); err == nil {
		t.Fatal("accepted foreign folder")
	}
	if _, err := os.Stat(filepath.Join(tmp, "foreign")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(tmp); err != nil {
		t.Fatal(err)
	}
	s.stop = func(at string) error {
		if at == "copy" {
			return syscall.ENOSPC
		}
		return nil
	}
	if _, err := s.Run(t.Context(), dir, d, false, nil); !errors.Is(err, syscall.ENOSPC) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "incomplete"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	s.stop = nil
	result, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || result.Outcome != book.Done {
		t.Fatal(result, err)
	}
}

func TestCorruptCopy(t *testing.T) {
	s, dir, d := setup(t)
	s.link = func(string, string) error { return syscall.EXDEV }
	s.stop = func(at string) error {
		if at == "copy" {
			return os.WriteFile(filepath.Join(s.Root, ".abp-"+d.ID, "Spin.m4b"), []byte("broken"), 0600)
		}
		return nil
	}
	if _, err := s.Run(t.Context(), dir, d, false, nil); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Root, "Robert")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestLibraryBoundary(t *testing.T) {
	s, dir, d := setup(t)
	s.Root = t.TempDir()
	s.stop = func(at string) error {
		if at == "reserved" {
			record, err := s.Store.ImportRecord(t.Context(), d.ID)
			if err != nil {
				return err
			}
			if !strings.HasPrefix(record.Path, s.Root+string(os.PathSeparator)) {
				return syscall.EXDEV
			}
			if _, err = os.Stat(filepath.Join(s.Root, ".abp-"+d.ID, "Spin.m4b")); err != nil {
				return err
			}
			if _, err = os.Stat(filepath.Join(dir, "embedded.m4b")); err != nil {
				return err
			}
		}
		return nil
	}
	r, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || r.Outcome != book.Done {
		t.Fatal(r, err)
	}
}

func TestParentLink(t *testing.T) {
	s, dir, d := setup(t)
	outside := t.TempDir()
	if err := os.MkdirAll(s.Root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(s.Root, "Robert")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run(t.Context(), dir, d, false, nil); err == nil {
		t.Fatal("followed a parent link")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestReadImported(t *testing.T) {
	s, dir, d := setup(t)
	r := pipeline.Runner{Store: s.Store, Stages: []pipeline.Stage{s}}
	if err := r.RunBook(t.Context(), d.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pipeline.json"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	local := service.NewLocal(&r, "me")
	detail, err := local.Show(t.Context(), d.ID)
	if err != nil || detail.Document.Audio.File != "Spin.m4b" {
		t.Fatal(detail, err)
	}
	cover, err := local.Cover(t.Context(), d.ID)
	if err != nil || string(cover) != "cover" {
		t.Fatal(err)
	}
	if err = local.Cancel(t.Context(), d.ID); err == nil {
		t.Fatal("cancelled an imported book")
	}
}

func TestExtraNames(t *testing.T) {
	s, dir, d := setup(t)
	for _, sub := range []string{"a", "b"} {
		path := filepath.Join(dir, "source", sub)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "notes.pdf"), []byte(sub), 0600); err != nil {
			t.Fatal(err)
		}
		d.Source.Sides = append(d.Source.Sides, book.SideFile{Kind: "pdf", Path: filepath.Join(sub, "notes.pdf")})
	}
	result, err := s.Run(t.Context(), dir, d, false, nil)
	if err != nil || result.Outcome != book.Done {
		t.Fatal(result, err)
	}
	rec, err := s.Store.ImportRecord(t.Context(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"notes.pdf", "notes (2).pdf"} {
		data, err := os.ReadFile(filepath.Join(rec.Path, "extras", name))
		if err != nil || string(data) != string(rune('a'+i)) {
			t.Fatal(err, string(data))
		}
	}
}

func TestSharedModes(t *testing.T) {
	s, dir, d := setup(t)
	ref := t.TempDir()
	os.Mkdir(filepath.Join(ref, "folder"), 0777)
	os.WriteFile(filepath.Join(ref, "file"), nil, 0666)
	folder, _ := os.Stat(filepath.Join(ref, "folder"))
	file, _ := os.Stat(filepath.Join(ref, "file"))
	if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil {
		t.Fatal(err)
	}
	err := filepath.Walk(s.Root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		want := file.Mode()
		if info.IsDir() {
			want = folder.Mode()
		}
		if info.Mode() != want {
			t.Errorf("%s: %v want %v", path, info.Mode(), want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSeriesIndependentPaths(t *testing.T) {
	d := &book.Details{Title: "Spin", FileUnder: "Robert", Series: []book.Series{{Name: "Series", Position: "01"}, {Name: "Other", Position: "2"}}}
	for _, year := range []string{"", "2008"} {
		d.ReleaseDate = year
		folder, file := paths(d, false)
		want := "Spin"
		if year != "" {
			want = year + " - " + want
		}
		if folder != filepath.Join("Robert", want) || file != "Spin.m4b" {
			t.Fatal(folder, file)
		}
	}
}

func TestAuthorUnavailable(t *testing.T) {
	s, dir, d := setup(t)
	s.Authors = &authors.Manager{Store: s.Store, Client: &audible.Client{Audnexus: "invalid"}}
	var notes []string
	r, err := s.Run(t.Context(), dir, d, false, func(msg string) { notes = append(notes, msg) })
	if err != nil || r.Outcome != book.Done || len(notes) != 1 || !strings.Contains(notes[0], "author:") {
		t.Fatal(r, err, notes)
	}
	if _, err = os.Stat(filepath.Join(s.Root, "Robert", "author.json")); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorRename(t *testing.T) {
	s, dir, d := setup(t)
	s.Authors = &authors.Manager{Store: s.Store}
	if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Authors.Set(t.Context(), "Robert", "name", "Rob", nil); err != nil {
		t.Fatal(err)
	}
	d.ID = "book2"
	d.Details.Title = "Other"
	mediatest.Tone(t, dir, "embedded.m4b", mediatest.ToneOpts{Seconds: 5})
	if err := s.Store.CreateBook(t.Context(), book.Book{ID: d.ID, Status: book.Queued}, "x", "copy"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Robert/2005 - Spin", "Rob/2005 - Other", "Rob/author.json"} {
		if _, err := os.Stat(filepath.Join(s.Root, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNoEmptyExtras(t *testing.T) {
	s, dir, d := setup(t)
	d.Source.Sides = nil
	if _, err := s.Run(t.Context(), dir, d, false, nil); err != nil {
		t.Fatal(err)
	}
	rec, err := s.Store.ImportRecord(t.Context(), d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(rec.Path, "extras")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
