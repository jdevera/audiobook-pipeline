package library

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/jdevera/audiobook-pipeline/internal/authors"
	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/store"
	"github.com/jdevera/audiobook-pipeline/schema"
)

type Stage struct {
	Authors *authors.Manager
	Store   *store.Store
	Root    string
	link    func(string, string) error
	stop    func(string) error
}

func (Stage) Number() book.Stage { return book.Import }
func (s Stage) Inputs(d *book.Document) string {
	data, _ := json.Marshal(struct {
		Rules       int
		Root        string
		Details     *book.Details
		Audio       *book.Audio
		Chapters    *book.FinalChapters
		Sides       []book.SideFile
		Duplicate   string
		Credentials *book.Credentials
	}{5, s.Root, d.Details, d.Audio, d.FinalChapters, d.Source.Sides, d.Corrections["duplicate"].Value, d.Credentials})
	return string(data)
}

type detailsOnly struct {
	book.Details
	Doubts *string `json:"doubts,omitempty"`
}
type libraryChapter struct {
	Start float64 `json:"start"`
	Title string  `json:"title"`
	Lead  float64 `json:"lead"`
}
type chapterList struct {
	Origin string           `json:"origin"`
	List   []libraryChapter `json:"list"`
}

func finalDocument(d *book.Document, name string) ([]byte, error) {
	details := *d.Details
	if strings.TrimSpace(details.SortTitle) == "" {
		return nil, errors.New("missing sort title")
	}
	details.Doubts = nil
	cover := *details.Cover
	cover.File = "cover.jpg"
	cover.From = ""
	details.Cover = &cover
	audio := *d.Audio
	audio.File = name
	chapters := chapterList{Origin: d.FinalChapters.Origin}
	for _, mark := range d.FinalChapters.List {
		chapters.List = append(chapters.List, libraryChapter{mark.Start, mark.Title, mark.Lead})
	}
	data, err := json.MarshalIndent(struct {
		Version  int         `json:"version"`
		ID       string      `json:"id"`
		Details  detailsOnly `json:"details"`
		Audio    book.Audio  `json:"audio"`
		Chapters chapterList `json:"final_chapters"`
	}{d.Version, d.ID, detailsOnly{Details: details}, audio, chapters}, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	return data, schema.ValidateLibrary(data)
}

type manifest map[string]files.Digest

func (m manifest) verify(ctx context.Context, dir string) error { return files.Verify(ctx, dir, m) }

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(files.DirectorySyncError(f.Sync()), f.Close())
}

func (s Stage) checkpoint(name string) error {
	if s.stop != nil {
		return s.stop(name)
	}
	return nil
}

func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func (s Stage) stageAudio(ctx context.Context, src, dest string) (files.Digest, error) {
	info, err := os.Lstat(src)
	if err != nil {
		return files.Digest{}, err
	}
	if !info.Mode().IsRegular() {
		return files.Digest{}, errors.New("embedded audio is not a regular file")
	}
	link := s.link
	if link == nil {
		link = os.Link
	}
	err = link(src, dest)
	if errors.Is(err, syscall.EXDEV) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EMLINK) || files.Unsupported(err) {
		return files.Copy(ctx, src, dest)
	}
	if err != nil {
		return files.Digest{}, err
	}
	if err = syncFile(dest); err != nil {
		return files.Digest{}, err
	}
	return files.Hash(ctx, dest)
}

func (s Stage) build(ctx context.Context, dir, tmp, name string, d *book.Document) (store.ImportRecord, error) {
	var rec store.ImportRecord
	data, err := finalDocument(d, name)
	if err != nil {
		return rec, err
	}
	rec.Document = data
	m := manifest{}
	m[name], err = s.stageAudio(ctx, filepath.Join(dir, "embedded.m4b"), filepath.Join(tmp, name))
	if err != nil {
		return rec, err
	}
	if err = s.checkpoint("copy"); err != nil {
		return rec, err
	}
	copyFile := func(src, dest string) error {
		target := filepath.Join(tmp, dest)
		sum, err := files.Copy(ctx, src, target)
		if err != nil {
			return err
		}
		m[dest] = sum
		return s.checkpoint("copy")
	}
	for _, pair := range [][2]string{{"cover.jpg", "cover.jpg"}, {"pipeline.log", "pipeline.log"}} {
		if err = copyFile(filepath.Join(dir, pair[0]), pair[1]); err != nil {
			return rec, err
		}
	}
	for key, value := range map[string][]byte{"audiobook.json": data, "reader.txt": []byte(narrators(d.Details) + "\n"), "desc.txt": []byte(d.Details.Description + "\n")} {
		path := filepath.Join(tmp, key)
		if err = book.WriteFile(path, value); err != nil {
			return rec, err
		}
		if err = syncFile(path); err != nil {
			return rec, err
		}
		m[key] = files.Digest{Size: int64(len(value)), SHA256: fmt.Sprintf("%x", sha256.Sum256(value))}
	}
	used := ""
	for _, c := range d.Source.Covers {
		if c.File == d.Details.Cover.File {
			used = c.From
		}
	}
	extras := filepath.Join(tmp, "extras")
	for _, side := range d.Source.Sides {
		if side.Kind != "pdf" && side.Kind != "epub" && side.Kind != "image" || side.Path == used {
			continue
		}
		if !filepath.IsLocal(side.Path) {
			return rec, errors.New("invalid extra path")
		}
		if err = files.MkdirAll(extras); err != nil {
			return rec, err
		}
		src := filepath.Join(dir, "source", side.Path)
		base := safe(filepath.Base(side.Path))
		dest := filepath.Join("extras", base)
		for n := 2; ; n++ {
			if _, err = os.Lstat(filepath.Join(tmp, dest)); os.IsNotExist(err) {
				break
			} else if err != nil {
				return rec, err
			}
			ext := filepath.Ext(base)
			suffix := fmt.Sprintf(" (%d)%s", n, ext)
			dest = filepath.Join("extras", limit(strings.TrimSuffix(base, ext), 180-len(suffix))+suffix)
		}
		if err = copyFile(src, dest); err != nil {
			return rec, err
		}
	}
	if err = syncDir(extras); err != nil && !os.IsNotExist(err) {
		return rec, err
	}
	if err = syncDir(tmp); err != nil {
		return rec, err
	}
	if err = m.verify(ctx, tmp); err != nil {
		return rec, err
	}
	if err = s.checkpoint("checked"); err != nil {
		return rec, err
	}
	rec.Manifest, err = json.Marshal(m)
	return rec, err
}

func parents(root, dest string) error {
	rel, err := filepath.Rel(root, filepath.Dir(dest))
	if err != nil || !filepath.IsLocal(rel) {
		return errors.New("invalid library destination")
	}
	path := root
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		path = filepath.Join(path, part)
		if err = files.Mkdir(path); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("unsafe library folder: %s", path)
		}
		if err = syncDir(filepath.Dir(path)); err != nil {
			return err
		}
	}
	return nil
}

// The final folder has been verified. A retry may find the working name already gone.
func (s Stage) releaseAudio(ctx context.Context, dir, folder, name string, raw []byte) error {
	src := filepath.Join(dir, "embedded.m4b")
	info, err := os.Lstat(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || !filepath.IsLocal(name) {
		return errors.New("unsafe embedded audio path")
	}
	dst, err := os.Lstat(filepath.Join(folder, name))
	if err != nil {
		return err
	}
	if !dst.Mode().IsRegular() {
		return errors.New("unsafe library audio path")
	}
	if !os.SameFile(info, dst) {
		var m manifest
		if err = json.Unmarshal(raw, &m); err != nil {
			return err
		}
		if err = files.Verify(ctx, dir, manifest{"embedded.m4b": m[name]}); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Remove(src); err != nil {
		return err
	}
	if err = syncDir(dir); err != nil {
		return err
	}
	return s.checkpoint("unlinked")
}

func (s Stage) imported(ctx context.Context, dir string, rec store.ImportRecord, d *book.Document, note func(string)) (book.Result, error) {
	saved, err := book.Decode(rec.Document)
	if err != nil {
		return book.Result{}, err
	}
	if saved.Audio == nil {
		return book.Result{}, errors.New("missing imported audio")
	}
	path := rec.Path
	if err = s.releaseAudio(ctx, dir, path, saved.Audio.File, rec.Manifest); err != nil {
		return book.Result{}, err
	}
	if s.Authors != nil {
		rel, err := filepath.Rel(s.Root, path)
		if err != nil {
			if note != nil {
				note("author: " + err.Error())
			}
			return book.Result{Outcome: book.Done, Message: "imported " + path}, nil
		}
		folder := filepath.Join(s.Root, strings.Split(rel, string(os.PathSeparator))[0])
		if err := s.Authors.Record(ctx, folder, d.Details); err != nil && note != nil {
			note("author: " + err.Error())
		}
	}
	return book.Result{Outcome: book.Done, Message: "imported " + path}, nil
}
func (s Stage) Run(ctx context.Context, dir string, d *book.Document, approved bool, note func(string)) (book.Result, error) {
	if s.Root == "" {
		return book.Result{Outcome: book.NeedsYou, Message: "no library is set"}, nil
	}
	if !filepath.IsLocal(d.ID) || filepath.Base(d.ID) != d.ID || d.Details == nil || d.Details.Cover == nil || d.Audio == nil || d.FinalChapters == nil {
		return book.Result{}, errors.New("incomplete book")
	}
	pending, err := s.Store.Pending(ctx, d.ID)
	if err != nil {
		return book.Result{}, err
	}
	if pending.Target != "" {
		return s.change(ctx, dir, d, pending, approved)
	}
	if d.Corrections["duplicate"].Value == "replace" {
		return book.Result{Outcome: book.NeedsYou, Message: "replacement needs a library change"}, nil
	}
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return book.Result{}, err
	}
	if err = files.MkdirAll(root); err != nil {
		return book.Result{}, err
	}
	tmp := filepath.Join(root, ".abp-"+d.ID)
	rec, err := s.Store.ImportRecord(ctx, d.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return book.Result{}, err
	}
	if err == nil {
		if !strings.HasPrefix(rec.Path, root+string(os.PathSeparator)) || filepath.Clean(rec.Path) != rec.Path {
			return book.Result{}, errors.New("library changed during import")
		}
		if _, err = os.Lstat(rec.Path); err == nil && len(rec.Manifest) > 0 {
			var m manifest
			if err = json.Unmarshal(rec.Manifest, &m); err != nil {
				return book.Result{}, err
			}
			if err = parents(root, rec.Path); err != nil {
				return book.Result{}, err
			}
			if info, err := os.Lstat(rec.Path); err != nil || !info.IsDir() {
				return book.Result{}, errors.New("unsafe imported folder")
			}
			if err = m.verify(ctx, rec.Path); err != nil {
				return book.Result{}, err
			}
			return s.imported(ctx, dir, rec, d, note)
		} else if err != nil && !os.IsNotExist(err) {
			return book.Result{}, err
		}
	}
	details := *d.Details
	if s.Authors != nil {
		if a, err := s.Authors.Find(ctx, details.FileUnder); err == nil {
			details.FileUnder = a.Name
		}
	}
	var dest, name string
	for _, alt := range []bool{false, true} {
		folder, file := paths(&details, alt)
		dest = filepath.Join(root, folder)
		name = file
		if _, err = os.Lstat(dest); os.IsNotExist(err) {
			break
		} else if err != nil {
			return book.Result{}, err
		} else if alt {
			return book.Result{Outcome: book.NeedsYou, Message: "folder already exists: " + dest}, nil
		}
	}
	if info, statErr := os.Lstat(tmp); statErr == nil {
		if rec.Path == "" || !info.IsDir() {
			return book.Result{}, fmt.Errorf("staging folder already exists: %s", tmp)
		}
		if err = os.RemoveAll(tmp); err != nil {
			return book.Result{}, err
		}
	} else if !os.IsNotExist(statErr) {
		return book.Result{}, statErr
	}
	if err = s.Store.PlanImport(ctx, d.ID, store.ImportRecord{Path: dest, Document: []byte{}, Manifest: []byte{}}); err != nil {
		return book.Result{}, err
	}
	if err = files.Mkdir(tmp); err != nil {
		return book.Result{}, err
	}
	defer func() {
		if tmp != "" {
			_ = os.RemoveAll(tmp)
		}
	}()
	rec, err = s.build(ctx, dir, tmp, name, d)
	if err != nil {
		return book.Result{}, err
	}
	rec.Path = dest
	if err = s.Store.PlanImport(ctx, d.ID, rec); err != nil {
		return book.Result{}, err
	}
	if err = parents(root, dest); err != nil {
		return book.Result{}, err
	}
	if err = s.checkpoint("reserved"); err != nil {
		return book.Result{}, err
	}
	if err = ctx.Err(); err != nil {
		return book.Result{}, err
	}
	if err = files.RenameFolder(tmp, dest, publish); err != nil {
		return book.Result{}, err
	}
	tmp = ""
	if err = syncDir(filepath.Dir(dest)); err != nil {
		return book.Result{}, err
	}
	if err = syncDir(root); err != nil {
		return book.Result{}, err
	}
	if err = s.checkpoint("renamed"); err != nil {
		return book.Result{}, err
	}
	return s.imported(ctx, dir, rec, d, note)
}

func (s Stage) LibraryRoot() string { return s.Root }
