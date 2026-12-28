package files

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestShareFallback(t *testing.T) {
	for _, code := range []error{syscall.EINVAL, syscall.ENOSYS, syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.EIO} {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		os.Mkdir(a, 0700)
		fail := func(string, string) error { return code }
		err := RenameFolder(a, b, fail)
		if code == syscall.EIO {
			if !errors.Is(err, code) || !errors.Is(DirectorySyncError(code), code) {
				t.Fatal(err)
			}
			continue
		}
		if err != nil || DirectorySyncError(code) != nil {
			t.Fatal(err)
		}
		os.Mkdir(a, 0700)
		if err = RenameFolder(a, b, fail); !errors.Is(err, os.ErrExist) {
			t.Fatal(err)
		}
	}
}
