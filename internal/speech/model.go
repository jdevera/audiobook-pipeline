package speech

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

const modelName = "ggml-parakeet-tdt-0.6b-v3-q8_0.bin"

type Model struct {
	Dir, URL, SHA256 string
	Size             int64
	Progress         func(string)
}

func DefaultModel(dir string) Model {
	return Model{
		Dir:    dir,
		URL:    "https://huggingface.co/ggml-org/parakeet-GGUF/resolve/35156454d1a39de06863303dd209fd2bed6ee079/" + modelName,
		Size:   668757119,
		SHA256: "4d64e9e96c2792186d072fde0034df0ad670cf680a2f53069052ead827fd600e",
	}
}

func (m Model) path() string { return filepath.Join(m.Dir, modelName) }

func (m Model) ready() (bool, error) {
	info, err := os.Stat(m.path())
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("not a regular model file: %s", m.path())
	}
	return info.Size() == m.Size, nil
}

func lockModel(ctx context.Context, path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	for {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) // #nosec G115 -- A file descriptor fits in int.
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errors.Join(err, f.Close())
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(ctx.Err(), f.Close())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// Download returns a verified model path. Only the process holding the lock
// writes the partial file. Other processes recheck the finished file after waiting.
func (m Model) Download(ctx context.Context, note func(string)) (string, error) {
	if ok, err := m.ready(); ok || err != nil {
		return m.path(), err
	}
	if err := os.MkdirAll(m.Dir, 0700); err != nil {
		return "", err
	}
	lock, err := lockModel(ctx, m.path()+".lock")
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	if ok, err := m.ready(); ok || err != nil {
		return m.path(), err
	}
	tmp := m.path() + ".partial"
	if err := m.fetch(ctx, tmp, note); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, m.path()); err != nil {
		return "", err
	}
	log.Printf("Speech model ready: %s", m.path())
	return m.path(), nil
}

func (m Model) fetch(ctx context.Context, tmp string, note func(string)) (err error) {
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	offset, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if offset > m.Size {
		if err := f.Truncate(0); err != nil {
			return err
		}
		offset = 0
	}
	if note != nil {
		note("downloading speech model " + modelName)
	}
	if offset < m.Size {
		if m.Progress != nil {
			m.Progress(fmt.Sprintf("downloading speech model · %d of %d bytes", offset, m.Size))
		}
		if err := m.receive(ctx, f, offset); err != nil {
			return err
		}
	}
	if m.Progress != nil {
		m.Progress(fmt.Sprintf("verifying speech model · %d bytes", m.Size))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", h.Sum(nil)) != m.SHA256 {
		return errors.Join(errors.New("speech model checksum mismatch"), os.Remove(tmp))
	}
	return f.Sync()
}

func (m Model) receive(ctx context.Context, f *os.File, offset int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	client := http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
		if offset > 0 {
			if err := f.Truncate(0); err != nil {
				return err
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return err
			}
			offset = 0
		}
	case http.StatusPartialContent:
		want := fmt.Sprintf("bytes %d-%d/%d", offset, m.Size-1, m.Size)
		if resp.Header.Get("Content-Range") != want {
			return fmt.Errorf("unexpected model range %q", resp.Header.Get("Content-Range"))
		}
	default:
		return fmt.Errorf("model server returned %s", resp.Status)
	}
	log.Printf("Downloading speech model: %d of %d bytes", offset, m.Size)
	progress := &modelProgress{file: f, size: m.Size, written: offset, last: time.Now(), live: m.Progress}
	n, err := io.Copy(progress, io.LimitReader(resp.Body, m.Size-offset+1))
	if err != nil {
		return err
	}
	if offset+n != m.Size {
		return fmt.Errorf("speech model size %d, expected %d bytes", offset+n, m.Size)
	}
	return nil
}

type modelProgress struct {
	file          *os.File
	size, written int64
	last          time.Time
	live          func(string)
	lastUpdate    time.Time
}

func (p *modelProgress) Write(data []byte) (int, error) {
	n, err := p.file.Write(data)
	p.written += int64(n)
	if p.live != nil && time.Since(p.lastUpdate) >= 5*time.Second {
		p.live(fmt.Sprintf("downloading speech model · %d of %d bytes", p.written, p.size))
		p.lastUpdate = time.Now()
	}
	if time.Since(p.last) >= 30*time.Second {
		log.Printf("Downloading speech model: %d of %d bytes", p.written, p.size)
		p.last = time.Now()
	}
	return n, err
}
