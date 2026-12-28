package intake

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/files"
)

type operations struct {
	unfinished Endings
	rename     func(string, string) error
	afterCopy  func(string)
	sync       func(*os.File) error
	hashes     map[string]string
}
type entry struct {
	path, name string
	info       fs.FileInfo
	link       bool
}

func scan(path string) ([]entry, error) {
	var entries []entry
	var visit func(string, string) error
	visit = func(p, name string) error {
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		link := info.Mode()&os.ModeSymlink != 0
		if link {
			info, err = os.Stat(p)
			if err != nil {
				return err
			}
			if info.IsDir() {
				for _, parent := range entries {
					if parent.info.IsDir() && os.SameFile(info, parent.info) && strings.HasPrefix(p, parent.path+"/") {
						return fmt.Errorf("directory link cycle: %s", p)
					}
				}
			}
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file: %s", p)
		}
		entries = append(entries, entry{p, name, info, link})
		if info.IsDir() {
			children, err := os.ReadDir(p)
			if err != nil {
				return err
			}
			for _, child := range children {
				if err := visit(filepath.Join(p, child.Name()), filepath.Join(name, child.Name())); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := visit(path, filepath.Base(path)); err != nil {
		return nil, err
	}
	if entries[0].info.IsDir() {
		prefix := entries[0].name
		for i := range entries {
			entries[i].name = strings.TrimPrefix(strings.TrimPrefix(entries[i].name, prefix), "/")
		}
	}
	return entries, nil
}
func digest(ctx context.Context, path string, out io.Writer) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), contextReader{ctx, f})
	return fmt.Sprintf("%x", h.Sum(nil)), errors.Join(err, f.Close())
}
func (o operations) copyFile(ctx context.Context, e entry, dest string) (string, error) {
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666) // #nosec G302 G306 -- The umask controls access to shared working files.
	if err != nil {
		return "", err
	}
	sum, err := digest(ctx, e.path, f)
	if err == nil {
		err = o.flush(f)
	}
	return sum, errors.Join(err, f.Close())
}
func unchanged(e entry) error {
	i, err := os.Stat(e.path)
	if err != nil || !os.SameFile(i, e.info) || i.Size() != e.info.Size() || !i.ModTime().Equal(e.info.ModTime()) {
		return fmt.Errorf("still being written: %s", e.name)
	}
	return nil
}
func (o operations) transfer(ctx context.Context, dir string, src book.Source, note func(string)) error {
	dest := filepath.Join(dir, "source")
	tmp := dest + ".partial"
	// A copy can be rebuilt, but a renamed file may be the only copy.
	copyDir := tmp
	if src.Mode == "move" {
		copyDir = dest + ".copy.partial"
	}
	if _, err := os.Stat(dest); err == nil {
		if src.Mode == "move" {
			return o.retry(ctx, src.Path, dest)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if src.Mode != "move" && src.Mode != "copy" {
		return fmt.Errorf("invalid source mode %q", src.Mode)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := scan(src.Path)
	if os.IsNotExist(err) && src.Mode == "move" {
		if _, statErr := os.Stat(filepath.Join(tmp, filepath.Base(src.Path))); statErr == nil {
			return os.Rename(tmp, dest)
		}
	}
	if err != nil {
		return err
	}
	root := entries[0]
	for _, e := range entries {
		if o.unfinished.matches(filepath.Base(e.path)) {
			return fmt.Errorf("unfinished file: %s", filepath.Base(e.path))
		}
	}
	move := src.Mode == "move"
	if move {
		if err = checkLinks(entries); err != nil {
			return err
		}
	}
	// A single-file rename can leave the only copy here if the path is reused.
	if move && !root.info.IsDir() {
		if _, err := os.Lstat(filepath.Join(tmp, root.name)); err == nil {
			return fmt.Errorf("both original and partial move exist: %s", root.name)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	hasLink := false
	for _, e := range entries {
		hasLink = hasLink || e.link
	}
	if move && !hasLink {
		target := dest
		if !root.info.IsDir() {
			if err = os.MkdirAll(tmp, 0777); err != nil { // #nosec G301 -- The umask controls access to shared working folders.
				return err
			}
			target = filepath.Join(tmp, root.name)
		}
		err = o.rename(src.Path, target)
		if err == nil {
			if target == dest {
				return nil
			}
			return os.Rename(tmp, dest)
		}
		if !errors.Is(err, syscall.EXDEV) {
			return err
		}
		if target != dest {
			if err = os.Remove(tmp); err != nil {
				return err
			}
		}
		if note != nil {
			note("another disk: copying and checking before removing the original")
		}
	}
	if move {
		for _, e := range entries {
			if root.link && e.path != root.path {
				continue
			}
			if err = syscall.Access(filepath.Dir(e.path), 3); err != nil {
				return fmt.Errorf("%s: %w", e.path, err)
			}
		}
	}
	if err = os.RemoveAll(copyDir); err != nil {
		return err
	}
	if err = os.MkdirAll(copyDir, 0777); err != nil { // #nosec G301 -- The umask controls access to shared working folders.
		return err
	}
	for _, e := range entries {
		if err = ctx.Err(); err != nil {
			return err
		}
		path := filepath.Join(copyDir, e.name)
		if e.info.IsDir() {
			if err = os.MkdirAll(path, 0777); err != nil { // #nosec G301 -- The umask controls access to shared working folders.
				return err
			}
			continue
		}
		sum, err := o.copyFile(ctx, e, path)
		if err != nil {
			return err
		}
		if o.afterCopy != nil {
			o.afterCopy(path)
		}
		if o.hashes != nil {
			o.hashes[e.name] = sum
		}
		if err = unchanged(e); err != nil {
			return err
		}
		if move {
			got, err := digest(ctx, path, io.Discard)
			if err != nil {
				return err
			}
			if got != sum {
				return fmt.Errorf("checksum mismatch: %s", e.name)
			}
		}
	}
	for _, e := range entries {
		if err = unchanged(e); err != nil {
			return err
		}
	}
	if move {
		for i := len(entries) - 1; i >= 0; i-- {
			if entries[i].info.IsDir() {
				if err = o.syncDir(filepath.Join(copyDir, entries[i].name)); err != nil {
					return err
				}
			}
		}
		if !root.info.IsDir() {
			if err = o.syncDir(copyDir); err != nil {
				return err
			}
		}
	}
	if err = os.Rename(copyDir, dest); err != nil {
		return err
	}
	if move {
		if err = o.syncDir(dir); err != nil {
			return err
		}
		if root.link {
			return os.Remove(root.path)
		}
		for i := len(entries) - 1; i >= 0; i-- {
			if err = os.Remove(entries[i].path); err != nil {
				return err
			}
		}
	}
	return nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}
func (o operations) flush(f *os.File) error {
	if o.sync != nil {
		return o.sync(f)
	}
	return f.Sync()
}
func (o operations) syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(files.DirectorySyncError(o.flush(f)), f.Close())
}
func (o operations) retry(ctx context.Context, src, dest string) error {
	entries, err := scan(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = o.syncDir(filepath.Dir(dest)); err != nil {
		return err
	}
	root := entries[0]
	if err = checkLinks(entries); err != nil {
		return err
	}
	var mismatch error
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if err = ctx.Err(); err != nil {
			return err
		}
		if e.info.IsDir() {
			continue
		}
		path := filepath.Join(dest, e.name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			mismatch = fmt.Errorf("different file: %s", e.name)
			continue
		}
		a, err := digest(ctx, e.path, io.Discard)
		if err != nil {
			return err
		}
		b, err := digest(ctx, path, io.Discard)
		if err != nil {
			return err
		}
		if a != b {
			mismatch = fmt.Errorf("different file: %s", e.name)
			continue
		}
		if err = unchanged(e); err != nil {
			return err
		}
		if !root.link {
			if err = os.Remove(e.path); err != nil {
				return err
			}
		}
	}
	if mismatch != nil {
		return mismatch
	}
	if root.link {
		return os.Remove(src)
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].info.IsDir() {
			if err = os.Remove(entries[i].path); err != nil {
				return err
			}
		}
	}
	return nil
}
func checkLinks(entries []entry) error {
	if entries[0].link {
		return nil
	}
	for _, e := range entries {
		if e.link && e.info.IsDir() {
			return fmt.Errorf("cannot move a folder containing a directory link: %s", e.path)
		}
	}
	return nil
}

type Endings []string

func ParseUnfinished(raw string) (Endings, error) {
	var extra Endings
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if strings.ContainsAny(part, `/\`) {
			return nil, fmt.Errorf("unfinished ending %q contains a path separator", part)
		}
		part = strings.TrimPrefix(part, ".")
		if part != "" {
			extra = append(extra, "."+strings.ToLower(part))
		}
	}
	return extra, nil
}

func (extra Endings) matches(name string) bool {
	name = strings.ToLower(name)
	for _, suffix := range []string{".part", ".partial", ".crdownload"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	for _, suffix := range extra {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}
func (extra Endings) Inspect(path string) (string, bool, error) {
	entries, err := scan(path)
	if err != nil {
		return "", false, err
	}
	h := sha256.New()
	audio := false
	for _, e := range entries {
		if extra.matches(filepath.Base(e.path)) {
			return "", false, nil
		}
		if !e.info.IsDir() && Kind(e.name) == "audio" {
			audio = true
		}
		if _, err := fmt.Fprintf(h, "%q %d %d\n", e.name, e.info.Size(), e.info.ModTime().UnixNano()); err != nil {
			return "", false, err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), audio, nil
}
