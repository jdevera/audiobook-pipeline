package files

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

type Digest struct {
	Size   int64
	SHA256 string
}

type reader struct {
	ctx  context.Context
	file *os.File
}

func (r reader) Read(data []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(data)
}

func digest(ctx context.Context, path string, out io.Writer) (Digest, error) {
	f, err := os.Open(path)
	if err != nil {
		return Digest{}, err
	}
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(out, h), reader{ctx, f})
	return Digest{size, fmt.Sprintf("%x", h.Sum(nil))}, errors.Join(err, f.Close())
}

func Hash(ctx context.Context, path string) (Digest, error) { return digest(ctx, path, io.Discard) }

func Copy(ctx context.Context, src, dest string) (Digest, error) {
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666) // #nosec G302 G306 -- Shared files use the umask.
	if err != nil {
		return Digest{}, err
	}
	sum, err := digest(ctx, src, f)
	if err == nil {
		err = f.Sync()
	}
	return sum, errors.Join(err, f.Close())
}

func Mkdir(path string) error {
	return os.Mkdir(path, 0777) // #nosec G301 -- The umask controls shared directories.
}
func MkdirAll(path string) error {
	return os.MkdirAll(path, 0777) // #nosec G301 -- The umask controls shared directories.
}
func TempDir(parent, prefix string) (string, error) {
	path := filepath.Join(parent, prefix+rand.Text())
	return path, Mkdir(path)
}
func Unsupported(err error) bool {
	return errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENOSYS) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP)
}
func DirectorySyncError(err error) error {
	if Unsupported(err) {
		return nil
	}
	return err
}
func RenameFolder(src, dest string, exclusive func(string, string) error) error {
	err := exclusive(src, dest)
	if !Unsupported(err) {
		return err
	}
	if _, err = os.Lstat(dest); err == nil {
		return os.ErrExist
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(src, dest)
}

func Verify(ctx context.Context, dir string, hashes map[string]Digest) error {
	if len(hashes) == 0 {
		return errors.New("empty manifest")
	}
	for name, want := range hashes {
		if !filepath.IsLocal(name) {
			return errors.New("invalid manifest path")
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() != want.Size {
			return fmt.Errorf("%s: size or checksum differs", name)
		}
		got, err := Hash(ctx, path)
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s: size or checksum differs", name)
		}
	}
	return nil
}
