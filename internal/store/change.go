package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

type Change struct {
	Publish            bool
	Target             string
	Document, Manifest []byte
}

func (s *Store) Pending(ctx context.Context, id string) (Change, error) {
	var c Change
	err := s.db.QueryRowContext(ctx, "SELECT target,document,manifest FROM changes WHERE book_id=?", id).Scan(&c.Target, &c.Document, &c.Manifest)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	return c, err
}

func (s *Store) QueueChange(ctx context.Context, b book.Book, d *book.Document, e journal.Event) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := transition(ctx, tx, b.ID, b.Status, book.Changing, book.Ready, e.At); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE books SET document=? WHERE id=?", string(raw), b.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM stage_runs WHERE book_id=? AND stage>=?", b.ID, book.Ready); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO changes(book_id,target) VALUES(?,?) ON CONFLICT(book_id) DO UPDATE SET document=NULL,manifest=NULL", b.ID, b.ID); err != nil {
			return err
		}
		return addEvent(ctx, tx, b.ID, e)
	})
}

func (s *Store) Replace(ctx context.Context, id, target string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO changes(book_id,target) VALUES(?,?) ON CONFLICT(book_id) DO UPDATE SET target=excluded.target", id, target)
	return err
}
func (s *Store) PlanChange(ctx context.Context, id string, rec ImportRecord) error {
	_, err := s.db.ExecContext(ctx, "UPDATE changes SET document=?,manifest=? WHERE book_id=?", rec.Document, rec.Manifest, id)
	return err
}

func finishChange(ctx context.Context, tx *sql.Tx, id string, c Change, e journal.Event) error {
	if _, err := tx.ExecContext(ctx, "UPDATE imports SET document=?,manifest=? WHERE book_id=?", c.Document, c.Manifest, c.Target); err != nil {
		return err
	}
	if c.Target != id {
		if c.Publish {
			if _, err := tx.ExecContext(ctx, "UPDATE books SET status=?,stage=? WHERE id=?", book.Queued, book.Publish, c.Target); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM stage_runs WHERE book_id=? AND stage=?", c.Target, book.Publish); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE books SET document=?,updated_at=? WHERE id=?", string(c.Document), stamp(e.At), c.Target); err != nil {
			return err
		}
		e.Message = "replaced by " + id
		if err := addEvent(ctx, tx, c.Target, e); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM changes WHERE book_id=?", id)
	return err
}
