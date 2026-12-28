package api

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/files"
	"github.com/jdevera/audiobook-pipeline/internal/service"
)

func allowed(name string, checkin bool) bool {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || strings.Contains(name, "\\") || name == "." || name == "source" || strings.HasPrefix(name, "source/") {
		return false
	}
	return !checkin || name == "audiobook.json" || strings.HasPrefix(name, "gathered/covers/")
}
func pack(ctx context.Context, dir string, out io.Writer, checkin bool) error {
	tw := tar.NewWriter(out)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		if !allowed(name, checkin) {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported file: %s", name)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if err = tw.WriteHeader(&tar.Header{Name: name, Mode: 0666, Size: info.Size()}); err != nil {
			return err
		}
		file, err := root.Open(name)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, file)
		return errors.Join(err, file.Close())
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

type meter struct {
	reader io.Reader
	n      int64
}

func (m *meter) Read(b []byte) (int, error) {
	n, err := m.reader.Read(b)
	m.n += int64(n)
	return n, err
}
func extract(ctx context.Context, in io.Reader, dir string, checkin bool) error {
	m := &meter{reader: in}
	tr := tar.NewReader(m)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		before := m.n
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			if m.n-before < 1024 {
				return io.ErrUnexpectedEOF
			}
			n, err := io.Copy(io.Discard, m)
			if err != nil {
				return err
			}
			if n != 0 {
				return errors.New("extra archive data")
			}
			return nil
		}
		if err != nil {
			return err
		}
		if !allowed(h.Name, checkin) || h.Typeflag != tar.TypeReg || h.Linkname != "" {
			return fmt.Errorf("invalid archive entry %q", h.Name)
		}
		path := filepath.Join(dir, h.Name) // #nosec G305 -- allowed rejects absolute and unclean paths.
		if err = os.MkdirAll(filepath.Dir(path), 0777); err != nil {
			return err
		} // #nosec G301 -- The umask controls shared folders.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0666) // #nosec G302 -- The umask controls shared files.
		if err != nil {
			return err
		}
		_, err = io.CopyN(f, tr, h.Size)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
}
func transfers(mux *http.ServeMux, newService func(string) service.Service) {
	mux.HandleFunc("POST "+prefix+"checkout", func(w http.ResponseWriter, r *http.Request) {
		var a action
		if !read(w, r, &a) {
			return
		}
		s := newService(r.Header.Get("Abp-Actor"))
		dir, err := os.MkdirTemp("", "abp-transfer-")
		if err != nil {
			reply(w, nil, err)
			return
		}
		defer func() { _ = os.RemoveAll(dir) }()
		path := filepath.Join(dir, "book")
		if err = s.Checkout(r.Context(), a.ID, path); err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/x-tar")
		if err = pack(r.Context(), path, w, false); err != nil {
			_ = s.Discard(context.WithoutCancel(r.Context()), a.ID)
		}
	})
	mux.HandleFunc("POST "+prefix+"checkin", func(w http.ResponseWriter, r *http.Request) {
		dir, err := os.MkdirTemp("", "abp-transfer-")
		if err != nil {
			reply(w, nil, err)
			return
		}
		defer func() { _ = os.RemoveAll(dir) }()
		if err = extract(r.Context(), r.Body, dir, true); err != nil {
			reply(w, nil, &service.Error{Code: "refused", Message: err.Error()})
			return
		}
		err = newService(r.Header.Get("Abp-Actor")).Checkin(r.Context(), dir)
		reply(w, struct{}{}, err)
	})
	mux.HandleFunc("POST "+prefix+"discard", func(w http.ResponseWriter, r *http.Request) {
		var a action
		if !read(w, r, &a) {
			return
		}
		err := newService(r.Header.Get("Abp-Actor")).Discard(r.Context(), a.ID)
		reply(w, struct{}{}, err)
	})
}
func (c *clientService) transfer(ctx context.Context, route string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", c.base+prefix+route, body) // #nosec G704 -- The caller selects the server.
	if err != nil {
		return nil, err
	}
	req.Header.Set("Abp-Actor", c.actor)
	if c.token != nil {
		token, err := c.token(ctx)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := *c.http
	client.Timeout = 0
	res, err := client.Do(req) // #nosec G704 -- The caller selects the server.
	if err != nil {
		return nil, c.noAnswer(true)
	}
	if res.Header.Get("Abp-Api") != version {
		_ = res.Body.Close()
		return nil, errors.New("API version mismatch")
	}
	if res.StatusCode != 200 {
		defer func() { _ = res.Body.Close() }()
		var result service.Error
		if err = json.NewDecoder(res.Body).Decode(&result); err != nil {
			return nil, err
		}
		return nil, &result
	}
	return res, nil
}
func (c *clientService) Checkout(ctx context.Context, id, dir string) error {
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		return fmt.Errorf("destination exists: %s", dir)
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0777); err != nil {
		return err
	} // #nosec G301 -- The umask controls shared folders.
	tmp, err := files.TempDir(parent, ".checkout-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	data, err := json.Marshal(action{ID: id})
	if err != nil {
		return err
	}
	res, err := c.transfer(ctx, "checkout", strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if err = extract(ctx, res.Body, tmp, false); err != nil {
		return err
	}
	return os.Rename(tmp, dir)
}
func (c *clientService) Checkin(ctx context.Context, dir string) error {
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	go func() { _ = writer.CloseWithError(pack(ctx, dir, writer, true)) }()
	res, err := c.transfer(ctx, "checkin", reader)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	var answer struct{}
	return json.NewDecoder(res.Body).Decode(&answer)
}
func (c *clientService) Discard(ctx context.Context, id string) error {
	return c.call(ctx, "discard", action{ID: id}, &struct{}{})
}
