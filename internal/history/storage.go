package history

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
)

const Retention = 90 * 24 * time.Hour
const runFormat = "20060102T150405.000000000Z"

type Run struct {
	ID      string
	Saved   time.Time
	Expires time.Time
	Keep    bool
}

var archiveMu sync.Mutex

func path(root, id, run string) (string, error) {
	if !filepath.IsLocal(id) || filepath.Base(id) != id || strings.HasPrefix(id, ".") {
		return "", errors.New("invalid book ID")
	}
	if run != "" {
		if _, err := time.Parse(runFormat, run); err != nil {
			return "", errors.New("invalid run ID")
		}
	}
	return filepath.Join(root, "history", id, run), nil
}

func Covers(dir string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "gathered", "covers"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && !strings.HasSuffix(entry.Name(), ".partial") {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func Save(ctx context.Context, root, work string, rec Record, when time.Time) error {
	dir, err := path(root, rec.ID, when.UTC().Format(runFormat))
	if err != nil {
		return err
	}
	if err = files.MkdirAll(filepath.Dir(dir)); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".partial-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	rec.Covers, err = Covers(work)
	if err != nil {
		return err
	}
	for _, name := range rec.Covers {
		rel := filepath.Join("gathered", "covers", name)
		if err = files.MkdirAll(filepath.Join(tmp, "gathered", "covers")); err != nil {
			return err
		}
		if _, err = files.Copy(ctx, filepath.Join(work, rel), filepath.Join(tmp, rel)); err != nil {
			return err
		}
	}
	const heard = "gathered/heard.json"
	if info, err := os.Lstat(filepath.Join(work, heard)); err == nil && info.Mode().IsRegular() {
		if err = files.MkdirAll(filepath.Join(tmp, "gathered")); err != nil {
			return err
		}
		if _, err = files.Copy(ctx, filepath.Join(work, heard), filepath.Join(tmp, heard)); err != nil {
			return err
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err = book.WriteFile(filepath.Join(tmp, "pipeline.json"), append(data, '\n')); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}

func Read(root, id, run string) (Record, error) {
	var rec Record
	dir, err := path(root, id, run)
	if err != nil || run == "" {
		return rec, errors.New("invalid run")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "pipeline.json"))
	if err != nil {
		return rec, err
	}
	if err = json.Unmarshal(raw, &rec); err != nil {
		return rec, err
	}
	if rec.Version != 1 || rec.ID != id {
		return rec, errors.New("invalid pipeline record")
	}
	return rec, nil
}

func List(root, id string, now time.Time) ([]Run, error) {
	dir, err := path(root, id, "")
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, entry := range entries {
		when, err := time.Parse(runFormat, entry.Name())
		if err != nil || !entry.IsDir() {
			continue
		}
		_, err = os.Stat(filepath.Join(dir, entry.Name(), ".keep"))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		run := Run{ID: entry.Name(), Saved: when, Expires: when.Add(Retention), Keep: err == nil}
		if run.Keep || now.Before(run.Expires) {
			runs = append(runs, run)
		}
	}
	slices.Reverse(runs)
	return runs, nil
}

func Keep(root, id, run string, keep bool) error {
	archiveMu.Lock()
	defer archiveMu.Unlock()
	if _, err := Read(root, id, run); err != nil {
		return err
	}
	dir, err := path(root, id, run)
	if err != nil {
		return err
	}
	flag := filepath.Join(dir, ".keep")
	if keep {
		return book.WriteFile(flag, []byte("keep\n"))
	}
	if err = os.Remove(flag); os.IsNotExist(err) {
		return nil
	}
	return err
}

func Expire(root string, now time.Time) error {
	archiveMu.Lock()
	defer archiveMu.Unlock()
	base := filepath.Join(root, "history")
	books, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, b := range books {
		if !b.IsDir() || strings.HasPrefix(b.Name(), ".") {
			continue
		}
		dir := filepath.Join(base, b.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			when, err := time.Parse(runFormat, entry.Name())
			if err != nil || !entry.IsDir() || now.Before(when.Add(Retention)) {
				continue
			}
			run := filepath.Join(dir, entry.Name())
			if _, err = os.Stat(filepath.Join(run, ".keep")); err == nil {
				continue
			}
			if !os.IsNotExist(err) {
				return err
			}
			if _, err = Read(root, b.Name(), entry.Name()); err != nil {
				return err
			}
			if err = os.RemoveAll(run); err != nil {
				return err
			}
		}
	}
	return nil
}

func File(root, id, run, work string, cover int) ([]byte, error) {
	dir := work
	if run != "" {
		var err error
		dir, err = path(root, id, run)
		if err != nil {
			return nil, err
		}
	}
	name := "gathered/heard.json"
	if cover >= 0 {
		names, err := Covers(dir)
		if err != nil {
			return nil, err
		}
		if cover >= len(names) {
			return nil, os.ErrNotExist
		}
		name = filepath.Join("gathered", "covers", names[cover])
	}
	base, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = base.Close() }()
	return base.ReadFile(name)
}
