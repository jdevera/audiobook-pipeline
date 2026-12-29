package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jdevera/audiobook-pipeline/internal/files"

	"github.com/jdevera/audiobook-pipeline/internal/book"
)

type ImportRecord struct {
	Path               string
	Document, Manifest []byte
}

func (s *Store) ImportRecord(ctx context.Context, id string) (ImportRecord, error) {
	var r ImportRecord
	err := s.db.QueryRowContext(ctx, "SELECT path,document,manifest FROM imports WHERE book_id=?", id).Scan(&r.Path, &r.Document, &r.Manifest)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (s *Store) PlanImport(ctx context.Context, id string, r ImportRecord) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO imports VALUES(?,?,?,?) ON CONFLICT(book_id) DO UPDATE SET path=excluded.path,document=excluded.document,manifest=excluded.manifest", id, r.Path, r.Document, r.Manifest)
	return err
}

func (s *Store) Document(ctx context.Context, id string) (*book.Document, error) {
	var raw []byte
	if err := s.db.QueryRowContext(ctx, "SELECT document FROM books WHERE id=?", id).Scan(&raw); err != nil {
		return nil, err
	}
	return book.Decode(raw)
}

func (s *Store) CheckImport(ctx context.Context, id string) error {
	rec, err := s.ImportRecord(ctx, id)
	if err != nil {
		return err
	}
	var hashes map[string]files.Digest
	if err = json.Unmarshal(rec.Manifest, &hashes); err != nil {
		return err
	}
	return files.Verify(ctx, rec.Path, hashes)
}

func (s *Store) RecordDifferences(ctx context.Context, id string, diffs []book.Difference) error {
	data, err := json.Marshal(diffs)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT OR REPLACE INTO publish_results VALUES(?,?)", id, string(data))
	return err
}

func (s *Store) Differences(ctx context.Context, id string) ([]book.Difference, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, "SELECT differences FROM publish_results WHERE book_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var diff []book.Difference
	err = json.Unmarshal(raw, &diff)
	return diff, err
}

func (s *Store) Accept(ctx context.Context, id string, diff []string) error {
	raw, err := json.Marshal(diff)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT OR REPLACE INTO accepted VALUES(?,?)", id, string(raw))
	return err
}
func (s *Store) Accepted(ctx context.Context, id string) ([]string, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, "SELECT differences FROM accepted WHERE book_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	err = json.Unmarshal(raw, &out)
	return out, err
}

func (s *Store) RememberCheck(raw []byte) {
	s.checks.Lock()
	defer s.checks.Unlock()
	s.lastCheck = raw
}
func (s *Store) LastCheck() []byte {
	s.checks.Lock()
	defer s.checks.Unlock()
	return s.lastCheck
}

func (s *Store) DisplayTitle(ctx context.Context, id string) (string, error) {
	var title string
	err := s.db.QueryRowContext(ctx, `SELECT coalesce(nullif(json_extract(document, '$.details.title'), ''), title_guess)
		FROM books WHERE id=?`, id).Scan(&title)
	return title, err
}
