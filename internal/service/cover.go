package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/media"
)

const MaxCover = 20 << 20

func (l *local) SetCover(ctx context.Context, id string, data []byte) error {
	if len(data) > MaxCover {
		return &Error{"refused", "cover exceeds 20 MB"}
	}
	b, err := l.Resolve(ctx, id)
	if err != nil {
		return err
	}
	if b.ID != id || b.Status == book.Running || b.Status == book.Cancelled || b.Status == book.Cancelling || b.Status == book.CheckedOut {
		return &Error{"refused", "book cannot be edited"}
	}
	img, _, _, ext, err := media.RepairImage(data)
	if err != nil {
		return translate(err, "refused")
	}
	name := fmt.Sprintf("gathered/covers/%x%s", sha256.Sum256(img), ext)
	path := filepath.Join(b.WorkDir, name)
	if err = os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		return err
	} // #nosec G301 -- The umask controls shared folders.
	if err = book.WriteFile(path, img); err != nil {
		return err
	}
	return l.Set(ctx, id, "cover", name)
}
func (l *local) Cover(ctx context.Context, id string) ([]byte, error) {
	d, err := l.Show(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Document == nil || d.Document.Details == nil || d.Document.Details.Cover == nil {
		return nil, &Error{"not_found", "no cover"}
	}
	file := d.Document.Details.Cover.File
	if d.Book.Status == book.Imported || file == "cover.jpg" {
		record, err := l.r.Store.ImportRecord(ctx, d.Book.ID)
		if err != nil {
			return nil, translate(err, "internal")
		}
		return readCover(record.Path, "cover.jpg")
	}
	return workingCover(d.Book.WorkDir, file)
}

func (l *local) EditionCover(ctx context.Context, id string, number int) ([]byte, error) {
	d, err := l.Show(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Document == nil || number < 1 || number > len(d.Document.Editions) {
		return nil, &Error{"not_found", "no cover for this edition"}
	}
	cover := d.Document.Editions[number-1].Cover
	if v := d.Document.Proposal(number); v != nil {
		cover = v.Cover
	}
	if cover == nil {
		return nil, &Error{"not_found", "no cover for this edition"}
	}
	return workingCover(d.Book.WorkDir, cover.File)
}

func workingCover(dir, file string) ([]byte, error) {
	if !filepath.IsLocal(file) || filepath.Clean(file) != file || !strings.HasPrefix(file, "gathered/covers/") {
		return nil, &Error{"refused", "invalid cover path"}
	}
	return readCover(dir, file)
}
