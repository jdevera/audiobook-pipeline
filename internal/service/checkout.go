package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/chapters"
	"github.com/jdevera/audiobook-pipeline/internal/correct"
	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
	"github.com/jdevera/audiobook-pipeline/schema"
)

func (l *local) change(ctx context.Context, b book.Book, status book.Status, kind, msg string, forget book.Stage) error {
	expected := b.Status
	b.Status = status
	e := journal.Event{At: time.Now(), Stage: b.Stage, Kind: kind, Actor: l.name(), Message: msg}
	if err := l.r.Store.Transition(ctx, b, expected, e, forget); err != nil {
		return translate(err, "refused")
	}
	if err := journal.Append(filepath.Join(b.WorkDir, "pipeline.log"), e); err != nil {
		return translate(err, "internal")
	}
	return nil
}
func (l *local) Checkout(ctx context.Context, id, dir string) error {
	b, err := l.Resolve(ctx, id)
	if err != nil {
		return err
	}
	if b.ID != id || b.Status == book.Imported || b.Status == book.Running || b.Status == book.Cancelled || b.Status == book.Cancelling || b.Status == book.CheckedOut {
		return &Error{"refused", "book cannot be checked out"}
	}
	if err = l.change(ctx, b, book.CheckedOut, "checked_out", string(b.Status), 0); err != nil {
		return err
	}
	if err = copyTree(ctx, b.WorkDir, dir, false); err != nil {
		return errors.Join(err, l.Discard(context.WithoutCancel(ctx), id))
	}
	return nil
}
func (l *local) previous(ctx context.Context, id string) (book.Book, book.Status, error) {
	b, err := l.Resolve(ctx, id)
	if err != nil {
		return b, "", err
	}
	if b.ID != id || b.Status != book.CheckedOut {
		return b, "", &Error{"refused", "book is not checked out"}
	}
	events, err := l.r.Store.Events(ctx, id)
	if err != nil {
		return b, "", err
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == "checked_out" {
			return b, book.Status(events[i].Message), nil
		}
	}
	return b, "", errors.New("missing checkout event")
}
func (l *local) Discard(ctx context.Context, id string) error {
	b, status, err := l.previous(ctx, id)
	if err != nil {
		return err
	}
	return l.change(ctx, b, status, "checked_in", "discarded changes", 0)
}
func copyTree(ctx context.Context, src, dest string, coversOnly bool) error {
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return fmt.Errorf("destination exists: %s", dest)
	}
	root, err := os.OpenRoot(src)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	abs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	base, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	if strings.HasPrefix(abs, base+string(os.PathSeparator)) {
		return errors.New("destination inside source")
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0777); err != nil {
		return err
	} // #nosec G301 -- The umask controls shared folders.
	tmp, err := files.TempDir(parent, ".checkout-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	err = filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		name, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if name == "source" || coversOnly && name != "audiobook.json" && name != "gathered" && name != "gathered/covers" && !strings.HasPrefix(name, "gathered/covers/") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(tmp, name)
		if entry.IsDir() {
			return os.Mkdir(target, 0777)
		} // #nosec G301 -- The umask controls shared folders.
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported file: %s", name)
		}
		in, err := root.Open(name)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666) // #nosec G302 -- The umask controls shared files.
		if err != nil {
			return errors.Join(err, in.Close())
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, in.Close(), out.Close())
	})
	if err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}
func (l *local) Checkin(ctx context.Context, dir string) error {
	data, err := os.ReadFile(filepath.Join(dir, "audiobook.json"))
	if err != nil {
		return err
	}
	if err = schema.Validate(data); err != nil {
		return translate(err, "refused")
	}
	edit, err := book.Decode(data)
	if err != nil {
		return translate(err, "refused")
	}
	b, status, err := l.previous(ctx, edit.ID)
	if err != nil {
		return err
	}
	path := filepath.Join(b.WorkDir, "audiobook.json")
	original, err := book.Load(path)
	if err != nil {
		return err
	}
	if original.ID != edit.ID || !reflect.DeepEqual(original.Source, edit.Source) || !reflect.DeepEqual(original.Audio, edit.Audio) || !reflect.DeepEqual(original.Chapters, edit.Chapters) || !reflect.DeepEqual(original.Editions, edit.Editions) {
		return &Error{"refused", "changed source, audio, chapters or editions"}
	}
	tmp, err := os.MkdirTemp(b.WorkDir, ".checkin-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	staged := filepath.Join(tmp, "new")
	if err = copyTree(ctx, dir, staged, true); err != nil {
		return err
	}
	owner, err := edits(original, edit, l.name())
	if err != nil {
		return err
	}
	if edit.Details != nil && edit.Details.Cover != nil {
		file := edit.Details.Cover.File
		if !filepath.IsLocal(file) || !strings.HasPrefix(file, "gathered/covers/") {
			return errors.New("invalid cover path")
		}
		next, err := readCover(staged, file)
		if err != nil {
			return err
		}
		prev, err := readCover(b.WorkDir, file)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if !bytes.Equal(prev, next) {
			if _, err = correct.Set(original, "cover", file, l.name()); err != nil {
				return err
			}
			if owner == 0 || owner > book.Match {
				owner = book.Match
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	covers := filepath.Join(staged, "gathered", "covers")
	if _, err = os.Stat(covers); err == nil {
		target := filepath.Join(b.WorkDir, "gathered", "covers")
		if err = os.MkdirAll(filepath.Dir(target), 0777); err != nil {
			return err
		} // #nosec G301 -- The umask controls shared folders.
		backup := filepath.Join(tmp, "old")
		if err = os.Rename(target, backup); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err = os.Rename(covers, target); err != nil {
			if _, e := os.Stat(backup); e == nil {
				err = errors.Join(err, os.Rename(backup, target))
			}
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if owner == 0 {
		return l.change(ctx, b, status, "checked_in", "unchanged", 0)
	}
	if err = original.Save(path); err != nil {
		return err
	}
	b.Stage = owner
	return l.change(ctx, b, book.Queued, "corrected", "checked in changes", owner)
}
func edits(d, edit *book.Document, actor string) (book.Stage, error) {
	var owner book.Stage
	set := func(field, value string) error {
		s, err := correct.Set(d, field, value, actor)
		if err == nil && (owner == 0 || s < owner) {
			owner = s
		}
		return err
	}
	if !reflect.DeepEqual(d.Details, edit.Details) {
		if edit.Details == nil {
			return 0, errors.New("missing details")
		}
		var old book.Details
		if d.Details != nil {
			old = *d.Details
		}
		v := edit.Details
		if !reflect.DeepEqual(old.Audible, v.Audible) {
			value := "none"
			if v.Audible != nil {
				value = v.Audible.ASIN + ":" + v.Audible.Store
			}
			if err := set("edition", value); err != nil {
				return 0, err
			}
		}
		for _, field := range []struct{ name, prev, next string }{{"title", old.Title, v.Title}, {"subtitle", old.Subtitle, v.Subtitle}, {"sort_title", old.SortTitle, v.SortTitle}, {"language", old.Language, v.Language}, {"publisher", old.Publisher, v.Publisher}, {"release_date", old.ReleaseDate, v.ReleaseDate}, {"description", old.Description, v.Description}, {"file_under", old.FileUnder, v.FileUnder}, {"genres", strings.Join(old.Genres, "; "), strings.Join(v.Genres, "; ")}, {"tags", strings.Join(old.Tags, "; "), strings.Join(v.Tags, "; ")}, {"original_year", fmt.Sprint(old.OriginalYear), fmt.Sprint(v.OriginalYear)}, {"abridged", fmt.Sprint(old.Abridged), fmt.Sprint(v.Abridged)}} {
			if field.prev != field.next {
				if err := set(field.name, field.next); err != nil {
					return 0, err
				}
			}
		}
		if !reflect.DeepEqual(v.Series, old.Series) {
			var series []string
			for _, s := range v.Series {
				name := s.Name
				if s.Position != "" {
					name += " #" + s.Position
				}
				series = append(series, name)
			}
			if err := set("series", strings.Join(series, "; ")); err != nil {
				return 0, err
			}
		}
		if !reflect.DeepEqual(v.Credits, old.Credits) {
			var names []string
			for _, c := range v.Credits {
				names = append(names, c.Name+" ("+c.Role+")")
			}
			if err := set("credits", strings.Join(names, "; ")); err != nil {
				return 0, err
			}
		}
		if !reflect.DeepEqual(v.Cover, old.Cover) {
			file := ""
			if v.Cover != nil {
				file = v.Cover.File
			}
			if err := set("cover", file); err != nil {
				return 0, err
			}
		}
		d.Details = v
	}
	if !reflect.DeepEqual(d.FinalChapters, edit.FinalChapters) {
		if edit.FinalChapters == nil {
			return 0, errors.New("missing final chapters")
		}
		var list []book.Chapter
		for _, c := range edit.FinalChapters.List {
			list = append(list, c.Chapter)
		}
		if err := set("chapters", chapters.Format(list)); err != nil {
			return 0, err
		}
		d.FinalChapters = edit.FinalChapters
	}
	return owner, nil
}
func readCover(dir, name string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	data, err := root.ReadFile(name)
	return data, errors.Join(err, root.Close())
}
