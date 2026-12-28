package service

import (
	"context"

	"github.com/jdevera/audiobook-pipeline/internal/authors"
	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func (l *local) Authors(ctx context.Context) ([]book.Author, error) {
	list, err := l.r.Store.Authors(ctx)
	return list, translate(err, "internal")
}
func (l *local) Author(ctx context.Context, name string) (book.Author, error) {
	m := authors.Manager{Store: l.r.Store}
	a, err := m.Find(ctx, name)
	return a, translate(err, "refused")
}
func (l *local) SetAuthor(ctx context.Context, name, field, value string, photo []byte) error {
	if len(photo) > MaxCover {
		return &Error{"refused", "photo exceeds 20 MB"}
	}
	m := authors.Manager{Store: l.r.Store}
	return translate(m.Set(ctx, name, field, value, photo), "refused")
}
