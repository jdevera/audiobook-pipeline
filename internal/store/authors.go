package store

import (
	"context"
	"encoding/json"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

func (s *Store) Authors(ctx context.Context) ([]book.Author, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,other_names,asin,store,bio,photo_file,corrected,photo,written FROM authors ORDER BY name,id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []book.Author
	for rows.Next() {
		var a book.Author
		var names, corrected, written []byte
		if err = rows.Scan(&a.ID, &a.Name, &names, &a.ASIN, &a.Store, &a.Bio, &a.PhotoFile, &corrected, &a.Photo, &written); err != nil {
			return nil, err
		}
		for _, value := range []struct {
			raw    []byte
			target any
		}{{names, &a.OtherNames}, {corrected, &a.Corrected}, {written, &a.Written}} {
			if err = json.Unmarshal(value.raw, value.target); err != nil {
				return nil, err
			}
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) SaveAuthor(ctx context.Context, a book.Author) error {
	names, err := json.Marshal(a.OtherNames)
	if err != nil {
		return err
	}
	corrected, err := json.Marshal(a.Corrected)
	if err != nil {
		return err
	}
	written, err := json.Marshal(a.Written)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO authors VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,other_names=excluded.other_names,asin=excluded.asin,store=excluded.store,bio=excluded.bio,photo_file=excluded.photo_file,corrected=excluded.corrected,photo=excluded.photo,written=excluded.written", a.ID, a.Name, names, a.ASIN, a.Store, a.Bio, a.PhotoFile, corrected, a.Photo, written)
	return err
}

func (s *Store) LockAuthors() func() {
	s.authorLock.Lock()
	return s.authorLock.Unlock
}
