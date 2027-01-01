package check

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/publish"
	"github.com/jdevera/audiobook-pipeline/internal/store"
	"github.com/jdevera/audiobook-pipeline/internal/tags"
)

type Report struct {
	Books, Different int
	Items            []Item
	Unknown          []string
}
type Item struct {
	ID, Title                      string
	Differences, Accepted, Pending []string
}
type Checker struct {
	Store   *store.Store
	Root    string
	Servers []publish.Server
	Marks   interface {
		Read(context.Context, string, string) ([]book.Chapter, error)
	}
}

func invariants(d *book.LibraryDocument) []string {
	issues := d.Details.Problems()
	if d.Details.Cover == nil || d.Details.Cover.File != "cover.jpg" {
		issues = append(issues, "missing or invalid cover reference")
	}
	if d.Audio.Duration <= 0 {
		issues = append(issues, "invalid audio duration")
	}
	return append(issues, d.FinalChapters.Problems(d.Audio.Duration)...)
}

func (c Checker) inspect(ctx context.Context, b book.Book, quick bool) Item {
	item := Item{ID: b.ID, Title: b.TitleGuess}
	add := func(msg string) { item.Differences = append(item.Differences, msg) }
	rec, err := c.Store.ImportRecord(ctx, b.ID)
	if err != nil {
		add(err.Error())
		return item
	}
	var d book.LibraryDocument
	if err = json.Unmarshal(rec.Document, &d); err != nil {
		add(err.Error())
		return item
	}
	item.Title = d.Details.Title
	if b.Status != book.Imported {
		item.Pending = append(item.Pending, string(b.Status))
		if line, err := c.Store.LastLine(ctx, b.ID); err == nil {
			item.Pending = append(item.Pending, line)
		}
		return item
	}
	for _, issue := range invariants(&d) {
		add("audiobook.json: " + issue)
	}
	if db, err := c.Store.Document(ctx, b.ID); err != nil || !reflect.DeepEqual(db.Details, &d.Details) || !reflect.DeepEqual(db.FinalChapters, &d.FinalChapters) || !reflect.DeepEqual(db.Audio, &d.Audio) {
		add("library record differs from the DB")
	}
	if _, err = os.Stat(rec.Path); err != nil {
		add("missing folder " + rec.Path)
		return item
	}
	var hashes map[string]files.Digest
	if err = json.Unmarshal(rec.Manifest, &hashes); err != nil {
		add(err.Error())
		return item
	}
	for name, want := range hashes {
		path := filepath.Join(rec.Path, name)
		if _, err = os.Lstat(path); err != nil {
			add("missing " + name)
			continue
		}
		if !quick {
			got, err := files.Hash(ctx, path)
			if err != nil || got != want {
				add(name + ": size or checksum differs")
			}
		}
	}
	data, err := os.ReadFile(filepath.Join(rec.Path, "audiobook.json"))
	if err != nil || !bytes.Equal(data, rec.Document) {
		add("audiobook.json differs from the DB")
	}
	file := filepath.Join(rec.Path, d.Audio.File)
	found, cover, err := tags.Read(ctx, file)
	if err != nil {
		add("tags: " + err.Error())
	} else {
		if len(cover) == 0 {
			add("no embedded cover")
		}
		doc := &book.Document{ID: d.ID, Details: &d.Details}
		if notes := found["EDIT_NOTE"]; len(notes) > 0 {
			doc.Source.EditNote = notes[0]
		}
		for _, tag := range tags.For(doc) {
			if !slices.Equal(found[tag.Key()], []string{tag.Value}) {
				add("tag " + tag.Key() + " differs")
			}
			delete(found, tag.Key())
		}
		for key := range found {
			add("unexpected tag " + key)
		}
	}
	if c.Marks != nil {
		for _, format := range []string{"QuickTime", "Nero"} {
			marks, err := c.Marks.Read(ctx, file, format)
			if err != nil {
				add(format + ": " + err.Error())
				continue
			}
			if len(marks) != len(d.FinalChapters.List) {
				add(format + " chapter count differs")
				continue
			}
			for i, mark := range marks {
				want := d.FinalChapters.List[i]
				if mark.Title != want.Title || math.Abs(mark.Start-want.Start) > .001+1e-9 {
					add(fmt.Sprintf("%s chapter %d differs", format, i+1))
				}
			}
		}
	}
	accepted, err := c.Store.Accepted(ctx, b.ID)
	if err != nil {
		add(err.Error())
	}
	for _, server := range c.Servers {
		id, ok, err := server.Find(ctx, file)
		if err != nil || !ok {
			add(server.Name() + ": book not found")
			continue
		}
		got, err := server.Show(ctx, id)
		if err != nil {
			add("can't reach " + server.Name())
			continue
		}
		for _, diff := range publish.Compare(&d, got, server.Name()) {
			if slices.Contains(accepted, diff) {
				item.Accepted = append(item.Accepted, diff)
			} else {
				add(diff)
			}
		}
	}
	slices.Sort(item.Differences)
	return item
}

func (c Checker) Run(ctx context.Context, ref string, quick bool) (Report, error) {
	var report Report
	list, err := c.Store.ListBooks(ctx, true)
	if err != nil {
		return report, err
	}
	var books []book.Book
	known := map[string]bool{}
	for _, b := range list {
		if b.Status == book.Replaced || b.Status == book.Cancelled {
			continue
		}
		rec, err := c.Store.ImportRecord(ctx, b.ID)
		if err == store.ErrNotFound {
			if b.Status == book.Imported {
				if ref == "" || ref == b.ID {
					books = append(books, b)
				}
			}
			continue
		}
		if err != nil {
			return report, err
		}
		known[filepath.Clean(rec.Path)] = true
		if ref == "" || ref == b.ID {
			books = append(books, b)
		}
	}
	if ref != "" && len(books) == 0 {
		return report, store.ErrNotFound
	}
	report.Books = len(books)
	items := make([]Item, len(books))
	var wg sync.WaitGroup
	tasks := make(chan int)
	for range min(4, len(books)) {
		wg.Go(func() {
			for i := range tasks {
				items[i] = c.inspect(ctx, books[i], quick)
			}
		})
	}
	for i := range books {
		tasks <- i
	}
	close(tasks)
	wg.Wait()
	if err = ctx.Err(); err != nil {
		return report, err
	}
	for _, item := range items {
		if len(item.Differences) > 0 {
			report.Different++
		}
		if len(item.Differences)+len(item.Pending)+len(item.Accepted) > 0 {
			report.Items = append(report.Items, item)
		}
	}
	if ref == "" && c.Root != "" {
		err = filepath.WalkDir(c.Root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			if !entry.IsDir() {
				return nil
			}
			if path != c.Root && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			if known[path] {
				return filepath.SkipDir
			}
			children, err := os.ReadDir(path)
			if err != nil {
				return err
			}
			for _, child := range children {
				if child.Name() == "audiobook.json" || strings.EqualFold(filepath.Ext(child.Name()), ".m4b") {
					report.Unknown = append(report.Unknown, path)
					return filepath.SkipDir
				}
			}
			return nil
		})
	}
	return report, err
}
