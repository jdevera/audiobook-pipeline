package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/store"
)

func check(ctx context.Context, dir string, raw []byte) error {
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if len(m) == 0 {
		return errors.New("empty manifest")
	}
	return m.verify(ctx, dir)
}

func changed(err error) book.Result {
	return book.Result{Outcome: book.NeedsYou, Message: "library file changed: " + err.Error()}
}

func (s Stage) Prepare(ctx context.Context, work string, d *book.Document) (book.Result, error) {
	old, err := s.Store.ImportRecord(ctx, d.ID)
	if err != nil {
		return book.Result{}, err
	}
	if err = check(ctx, old.Path, old.Manifest); err != nil {
		return changed(err), nil
	}
	previous, err := book.Decode(old.Document)
	if err != nil {
		return book.Result{}, err
	}
	dir := filepath.Join(work, ".change")
	if err = files.MkdirAll(dir); err != nil {
		return book.Result{}, err
	}
	for _, pair := range [][2]string{{filepath.Join(old.Path, previous.Audio.File), "book.m4b"}, {filepath.Join(work, "pipeline.log"), "pipeline.log"}} {
		if err = copyInput(ctx, pair[0], filepath.Join(dir, pair[1])); err != nil {
			return book.Result{}, err
		}
	}
	if d.Details.Cover != nil {
		name := d.Details.Cover.File
		if !filepath.IsLocal(name) {
			return book.Result{}, errors.New("invalid cover")
		}
		src := filepath.Join(work, name)
		if name == "cover.jpg" {
			src = filepath.Join(old.Path, name)
		}
		if err = copyInput(ctx, src, filepath.Join(dir, name)); err != nil {
			return book.Result{}, err
		}
	}
	return book.Result{Outcome: book.Done}, d.Save(filepath.Join(dir, "audiobook.json"))
}

func copyInput(ctx context.Context, src, dest string) error {
	if err := files.MkdirAll(filepath.Dir(dest)); err != nil {
		return err
	}
	tmp := dest + ".partial"
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return err
	}
	if _, err := files.Copy(ctx, src, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func (s Stage) change(ctx context.Context, dir string, d *book.Document, c store.Change, approved bool) (book.Result, error) {
	old, err := s.Store.ImportRecord(ctx, c.Target)
	if err != nil {
		return book.Result{}, err
	}
	previous, err := book.Decode(old.Document)
	if err != nil {
		return book.Result{}, err
	}
	parent := filepath.Dir(old.Path)
	tmp := filepath.Join(parent, ".abp-"+c.Target)
	backup := tmp + "-old"
	done := book.Result{Outcome: book.Done, Message: "changed " + old.Path}
	if c.Target != d.ID {
		done.Message = "replaced by " + c.Target
	}
	finish := func(manifest []byte) (book.Result, error) {
		if err := s.releaseAudio(ctx, dir, old.Path, previous.Audio.File, manifest); err != nil {
			return book.Result{}, err
		}
		return done, nil
	}
	if _, err = os.Lstat(backup); err == nil {
		if err = check(ctx, backup, old.Manifest); err != nil {
			return changed(err), nil
		}
		if _, err = os.Lstat(old.Path); os.IsNotExist(err) {
			if err = files.RenameFolder(backup, old.Path, publish); err != nil {
				return book.Result{}, err
			}
		} else if err != nil {
			return book.Result{}, err
		} else {
			if err = check(ctx, old.Path, c.Manifest); err != nil {
				return changed(err), nil
			}
			if err = os.RemoveAll(backup); err != nil {
				return book.Result{}, err
			}
			if err = syncDir(parent); err != nil {
				return book.Result{}, err
			}
			return finish(c.Manifest)
		}
	} else if !os.IsNotExist(err) {
		return book.Result{}, err
	}
	if len(c.Manifest) > 0 && check(ctx, old.Path, c.Manifest) == nil {
		return finish(c.Manifest)
	}
	if err = check(ctx, old.Path, old.Manifest); err != nil {
		return changed(err), nil
	}
	folder, _ := paths(d.Details, false)
	original, _ := paths(previous.Details, false)
	if d.ID == c.Target && folder != original && !approved {
		return book.Result{Outcome: book.NeedsYou, Message: fmt.Sprintf("this would rename the folder: %s → %s", original, folder)}, nil
	}
	name := previous.Audio.File
	if info, statErr := os.Lstat(tmp); statErr == nil {
		if c.Document == nil || !info.IsDir() {
			return book.Result{}, fmt.Errorf("staging folder already exists: %s", tmp)
		}
		if err = os.RemoveAll(tmp); err != nil {
			return book.Result{}, err
		}
	} else if !os.IsNotExist(statErr) {
		return book.Result{}, statErr
	}
	if err = s.Store.PlanChange(ctx, d.ID, store.ImportRecord{Document: []byte{}, Manifest: []byte{}}); err != nil {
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
	copyDoc := *d
	copyDoc.ID = c.Target
	if d.ID == c.Target {
		var m manifest
		if err = json.Unmarshal(old.Manifest, &m); err != nil {
			return book.Result{}, err
		}
		for file := range m {
			if strings.HasPrefix(file, "extras/") {
				if err = copyInput(ctx, filepath.Join(old.Path, file), filepath.Join(dir, "source", filepath.Base(file))); err != nil {
					return book.Result{}, err
				}
				copyDoc.Source.Sides = append(copyDoc.Source.Sides, book.SideFile{Path: filepath.Base(file), Kind: "image"})
			}
		}
	}
	rec, err := s.build(ctx, dir, tmp, name, &copyDoc)
	if err != nil {
		return book.Result{}, err
	}
	if err = s.Store.PlanChange(ctx, d.ID, rec); err != nil {
		return book.Result{}, err
	}
	if err = check(ctx, old.Path, old.Manifest); err != nil {
		return changed(err), nil
	}
	if err = files.RenameFolder(old.Path, backup, publish); err != nil {
		return book.Result{}, err
	}
	if err = syncDir(parent); err != nil {
		return book.Result{}, err
	}
	if err = s.checkpoint("old"); err != nil {
		return book.Result{}, err
	}
	if err = files.RenameFolder(tmp, old.Path, publish); err != nil {
		return book.Result{}, errors.Join(err, files.RenameFolder(backup, old.Path, publish))
	}
	tmp = ""
	if err = syncDir(parent); err != nil {
		return book.Result{}, err
	}
	if err = s.checkpoint("new"); err != nil {
		return book.Result{}, err
	}
	if err = check(ctx, old.Path, rec.Manifest); err != nil {
		return book.Result{}, err
	}
	if err = s.checkpoint("verified"); err != nil {
		return book.Result{}, err
	}
	if err = os.RemoveAll(backup); err != nil {
		return book.Result{}, err
	}
	if err = syncDir(parent); err != nil {
		return book.Result{}, err
	}
	return finish(rec.Manifest)
}
