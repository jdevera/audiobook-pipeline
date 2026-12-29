package store

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // Register the SQLite driver with database/sql.

	"github.com/jdevera/audiobook-pipeline/internal/book"
	"github.com/jdevera/audiobook-pipeline/internal/journal"
)

//go:embed schema.sql
var schema string
var ErrNotFound = errors.New("book not found")

type Store struct {
	checks     sync.Mutex
	lastCheck  []byte
	authorLock sync.Mutex
	db         *sql.DB
	path       string
}

func Open(path string) (*Store, error) {
	if path != ":memory:" {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		if err = f.Close(); err != nil {
			return nil, err
		}
	}
	dsn := "file:" + strings.ReplaceAll(url.PathEscape(path), "%2F", "/") + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if _, err = db.Exec(schema); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Store{db: db, path: path}, nil
}
func (s *Store) Close() error  { return s.db.Close() }
func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000000Z") }
func (s *Store) transaction(ctx context.Context, run func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err = run(tx); err != nil {
		if rollback := tx.Rollback(); rollback != nil && !errors.Is(rollback, sql.ErrTxDone) {
			return errors.Join(err, rollback)
		}
		return err
	}
	return tx.Commit()
}
func (s *Store) CreateBook(ctx context.Context, b book.Book, sourcePath, mode string) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO books VALUES(?,?,?,?,?,?,?,?,NULL)", b.ID, b.TitleGuess, b.WorkDir, b.Status, b.Stage, b.PauseAfter, stamp(b.CreatedAt), stamp(b.UpdatedAt))
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO sources VALUES(?,?,?,?)", b.ID, mode, sourcePath, stamp(b.CreatedAt))
		return err
	})
}

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func update(ctx context.Context, q executor, b book.Book) error {
	res, err := q.ExecContext(ctx, "UPDATE books SET title_guess=?,work_dir=?,status=?,stage=?,pause_after=?,updated_at=? WHERE id=?", b.TitleGuess, b.WorkDir, b.Status, b.Stage, b.PauseAfter, stamp(b.UpdatedAt), b.ID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
func (s *Store) UpdateBook(ctx context.Context, b book.Book) error { return update(ctx, s.db, b) }
func addEvent(ctx context.Context, q executor, id string, e journal.Event) error {
	switch e.Kind {
	case "started", "rechecking", "finalizing":
		if _, err := q.ExecContext(ctx, "INSERT OR REPLACE INTO stage_progress VALUES(?,?,?)", id, e.Stage, e.Line()); err != nil {
			return err
		}
	case "done", "failed", "NEEDS YOU":
		if _, err := q.ExecContext(ctx, "DELETE FROM stage_progress WHERE book_id=? AND stage=?", id, e.Stage); err != nil {
			return err
		}
	case "cancelled":
		if _, err := q.ExecContext(ctx, "DELETE FROM stage_progress WHERE book_id=?", id); err != nil {
			return err
		}
	}
	_, err := q.ExecContext(ctx, "INSERT INTO events(book_id,at,stage,kind,message,actor) VALUES(?,?,?,?,?,?)", id, stamp(e.At), e.Stage, e.Kind, e.Message, e.Actor)
	return err
}
func (s *Store) AddEvent(ctx context.Context, id string, e journal.Event) error {
	return addEvent(ctx, s.db, id, e)
}
func (s *Store) SaveStage(ctx context.Context, b book.Book, doc *book.Document, inputs string, e journal.Event) error {
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := transition(ctx, tx, b.ID, b.Status, b.Status, b.Stage, e.At); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE books SET document=? WHERE id=?", string(data), b.ID); err != nil {
			return err
		}
		if e.Kind == "done" {
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO stage_runs VALUES(?,?,?,?)", b.ID, e.Stage, inputs, stamp(e.At)); err != nil {
				return err
			}
		}
		return addEvent(ctx, tx, b.ID, e)
	})
}
func (s *Store) ForgetFrom(ctx context.Context, id string, from book.Stage) error {
	return forgetFrom(ctx, s.db, id, from)
}
func forgetFrom(ctx context.Context, q executor, id string, from book.Stage) error {
	_, err := q.ExecContext(ctx, "DELETE FROM stage_runs WHERE book_id=? AND stage>=? AND NOT (stage=? AND ?=?)", id, from, book.Gather, from, book.Transform)
	return err
}
func (s *Store) StageInputs(ctx context.Context, id string) (map[book.Stage]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT stage,inputs FROM stage_runs WHERE book_id=?", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	m := map[book.Stage]string{}
	for rows.Next() {
		var stage book.Stage
		var inputs string
		if err := rows.Scan(&stage, &inputs); err != nil {
			return nil, err
		}
		m[stage] = inputs
	}
	return m, rows.Err()
}
func (s *Store) Events(ctx context.Context, id string) ([]journal.Event, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT at,stage,kind,message,actor FROM events WHERE book_id=? ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []journal.Event
	for rows.Next() {
		var e journal.Event
		var at string
		if err := rows.Scan(&at, &e.Stage, &e.Kind, &e.Message, &e.Actor); err != nil {
			return nil, err
		}
		e.At, err = time.Parse(time.RFC3339Nano, at)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

const selectBook = "SELECT id,title_guess,work_dir,status,stage,pause_after,created_at,updated_at FROM books "

func scan(row interface{ Scan(...any) error }) (book.Book, error) {
	var b book.Book
	var created, updated string
	err := row.Scan(&b.ID, &b.TitleGuess, &b.WorkDir, &b.Status, &b.Stage, &b.PauseAfter, &created, &updated)
	if err != nil {
		return b, err
	}
	b.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return b, err
	}
	b.UpdatedAt, err = time.Parse(time.RFC3339Nano, updated)
	return b, err
}
func (s *Store) first(ctx context.Context, query string, args ...any) (book.Book, bool, error) {
	b, err := scan(s.db.QueryRowContext(ctx, selectBook+query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return b, false, nil
	}
	return b, err == nil, err
}
func (s *Store) NextQueued(ctx context.Context, busy map[string]bool) (book.Book, bool, error) {
	const queue = "WHERE status IN ('queued','changing') ORDER BY created_at,books.rowid"
	if len(busy) == 0 {
		return s.first(ctx, queue+" LIMIT 1")
	}
	rows, err := s.db.QueryContext(ctx, selectBook+queue)
	if err != nil {
		return book.Book{}, false, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		b, err := scan(rows)
		if err != nil {
			return book.Book{}, false, err
		}
		if !busy[b.ID] {
			return b, true, nil
		}
	}
	return book.Book{}, false, rows.Err()
}
func (s *Store) BookForSource(ctx context.Context, path string) (book.Book, bool, error) {
	return s.first(ctx, "JOIN sources ON id=book_id WHERE mode='copy' AND path=? AND status!='cancelled' ORDER BY created_at,books.rowid LIMIT 1", path)
}
func (s *Store) ListBooks(ctx context.Context, all bool) ([]book.Book, error) {
	rows, err := s.db.QueryContext(ctx, selectBook+"WHERE ? OR status NOT IN ('cancelled','imported','replaced') ORDER BY created_at,books.rowid", all)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var books []book.Book
	for rows.Next() {
		b, err := scan(rows)
		if err != nil {
			return nil, err
		}
		books = append(books, b)
	}
	return books, rows.Err()
}

type AmbiguousError struct {
	Ref   string
	Books []book.Book
}

func (e *AmbiguousError) Error() string {
	var ids []string
	for _, b := range e.Books {
		ids = append(ids, b.ID)
	}
	return fmt.Sprintf("ambiguous book %q: %s", e.Ref, strings.Join(ids, ", "))
}
func (s *Store) FindBook(ctx context.Context, ref string) (book.Book, error) {
	books, err := s.ListBooks(ctx, true)
	if err != nil {
		return book.Book{}, err
	}
	for _, b := range books {
		if b.ID == ref {
			return b, nil
		}
	}
	for _, cancelled := range []bool{false, true} {
		var prefixes, titles []book.Book
		for _, b := range books {
			if (b.Status == book.Cancelled) != cancelled || ref == "" {
				continue
			}
			if b.ID == ref {
				return b, nil
			}
			if strings.HasPrefix(b.ID, ref) {
				prefixes = append(prefixes, b)
			}
			if strings.Contains(strings.ToLower(b.TitleGuess), strings.ToLower(ref)) {
				titles = append(titles, b)
			}
		}
		matches := prefixes
		if len(matches) == 0 {
			matches = titles
		}
		if len(matches) == 1 {
			return matches[0], nil
		}
		if len(matches) > 1 {
			return book.Book{}, &AmbiguousError{ref, matches}
		}
	}
	return book.Book{}, ErrNotFound
}
func (s *Store) Path() string { return s.path }

var ErrChanged = errors.New("book status changed")

func transition(ctx context.Context, tx *sql.Tx, id string, from, to book.Status, stage book.Stage, at time.Time) error {
	res, err := tx.ExecContext(ctx, "UPDATE books SET status=?,stage=?,updated_at=? WHERE id=? AND status=?", to, stage, stamp(at), id, from)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return ErrChanged
	}
	return err
}
func (s *Store) Transition(ctx context.Context, b book.Book, expected book.Status, e journal.Event, forget book.Stage) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if err := transition(ctx, tx, b.ID, expected, b.Status, b.Stage, e.At); err != nil {
			return err
		}
		if b.Status == book.Queued {
			if _, err := tx.ExecContext(ctx, "DELETE FROM stage_progress WHERE book_id=?", b.ID); err != nil {
				return err
			}
		}
		if forget != 0 {
			if err := forgetFrom(ctx, tx, b.ID, forget); err != nil {
				return err
			}
		}
		if e.Kind == "resumed" {
			if _, err := tx.ExecContext(ctx, "UPDATE books SET pause_after=0 WHERE id=? AND (pause_after<=stage OR (stage=20 AND pause_after=30))", b.ID); err != nil {
				return err
			}
		}
		return addEvent(ctx, tx, b.ID, e)
	})
}
func (s *Store) Pause(ctx context.Context, b book.Book, after book.Stage, e journal.Event) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE books SET pause_after=?,updated_at=? WHERE id=? AND status=? AND NOT EXISTS (SELECT 1 FROM stage_runs WHERE book_id=? AND stage=?)", after, stamp(e.At), b.ID, b.Status, b.ID, after)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("stage already finished or book status changed")
		}
		return addEvent(ctx, tx, b.ID, e)
	})
}
func (s *Store) Finish(ctx context.Context, b book.Book, doc *book.Document, inputs string, e journal.Event) (book.Status, error) {
	data, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	change, err := s.Pending(ctx, b.ID)
	if err != nil {
		return "", err
	}
	if e.Stage == book.Publish {
		rec, err := s.ImportRecord(ctx, b.ID)
		if err != nil {
			return "", err
		}
		data = rec.Document
		if e.Kind == "done" {
			b.Status = book.Imported
		}
	}
	if e.Stage == book.Import && e.Kind == "done" {
		if b.Status != book.Queued {
			b.Status = book.Imported
		}
		if change.Target != "" {
			if len(change.Document) == 0 {
				return "", errors.New("missing change document")
			}
			data = change.Document
			if change.Target != b.ID {
				if b.Status == book.Queued {
					change.Publish = true
				}
				b.Status = book.Replaced
				e.Message = "replaced by " + change.Target
			}
		} else {
			record, err := s.ImportRecord(ctx, b.ID)
			if err != nil {
				return "", err
			}
			data = record.Document
		}
	} else if change.Target == b.ID {
		var raw string
		if err = s.db.QueryRowContext(ctx, "SELECT document FROM books WHERE id=?", b.ID).Scan(&raw); err != nil {
			return "", err
		}
		data = []byte(raw)
	}
	var status book.Status
	err = s.transaction(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `UPDATE books SET document=?,updated_at=?,stage=?,
			status=CASE WHEN ?='done' AND ? IN ('queued','done') AND pause_after NOT IN (80,90) AND (pause_after=? OR
			(pause_after IN (20,30) AND ? IN (20,30) AND EXISTS
			(SELECT 1 FROM stage_runs WHERE book_id=id AND stage=pause_after))) THEN 'paused' ELSE ? END
			WHERE id=? AND status='running' RETURNING status`, string(data), stamp(e.At), b.Stage, e.Kind, b.Status, b.Stage, b.Stage, b.Status, b.ID).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChanged
		}
		if err != nil {
			return err
		}
		if e.Kind == "done" {
			if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO stage_runs VALUES(?,?,?,?)", b.ID, e.Stage, inputs, stamp(e.At)); err != nil {
				return err
			}
		}
		if e.Stage == book.Import && e.Kind == "done" && change.Target != "" {
			if err = finishChange(ctx, tx, b.ID, change, e); err != nil {
				return err
			}
		}
		if err = addEvent(ctx, tx, b.ID, e); err != nil {
			return err
		}
		if status == book.Paused {
			e.Kind = "PAUSED"
			e.Message = ""
			return addEvent(ctx, tx, b.ID, e)
		}
		return nil
	})
	return status, err
}
func (s *Store) Status(ctx context.Context, id string) (book.Status, error) {
	var status book.Status
	err := s.db.QueryRowContext(ctx, "SELECT status FROM books WHERE id=?", id).Scan(&status)
	return status, err
}
func (s *Store) SetProgress(ctx context.Context, id string, stage book.Stage, message string) error {
	line := journal.Event{At: time.Now(), Stage: stage, Kind: "running", Message: message}.Line()
	_, err := s.db.ExecContext(ctx, `INSERT INTO stage_progress(book_id,stage,line)
		SELECT id,?,? FROM books WHERE id=? AND status=? AND (stage=? OR EXISTS
		(SELECT 1 FROM stage_progress WHERE book_id=id AND stage=?))
		ON CONFLICT(book_id,stage) DO UPDATE SET line=excluded.line`, stage, line, id, book.Running, stage, stage)
	return err
}
func (s *Store) Progress(ctx context.Context, id string) (map[book.Stage]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.stage,p.line FROM stage_progress p JOIN books b ON p.book_id=b.id
		WHERE b.id=? AND b.status=? AND (p.stage=b.stage OR (b.stage IN (20,30) AND p.stage IN (20,30)))`, id, book.Running)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	lines := map[book.Stage]string{}
	for rows.Next() {
		var number book.Stage
		var line string
		if err := rows.Scan(&number, &line); err != nil {
			return nil, err
		}
		lines[number] = line
	}
	return lines, rows.Err()
}
func (s *Store) LastLine(ctx context.Context, id string) (string, error) {
	var e journal.Event
	var at string
	err := s.db.QueryRowContext(ctx, "SELECT at,stage,kind,message,actor FROM events WHERE book_id=? ORDER BY id DESC LIMIT 1", id).Scan(&at, &e.Stage, &e.Kind, &e.Message, &e.Actor)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	e.At, err = time.Parse(time.RFC3339Nano, at)
	return e.Line(), err
}
func (s *Store) PendingMove(ctx context.Context, path string) (book.Book, bool, error) {
	return s.first(ctx, "JOIN sources ON id=book_id WHERE mode='move' AND path=? AND status!='cancelled' AND NOT EXISTS (SELECT 1 FROM stage_runs WHERE book_id=id AND stage=10) ORDER BY created_at,books.rowid LIMIT 1", path)
}
func (s *Store) Source(ctx context.Context, id string) (book.Source, error) {
	var src book.Source
	err := s.db.QueryRowContext(ctx, "SELECT path,mode FROM sources WHERE book_id=? ORDER BY added_at DESC,rowid DESC LIMIT 1", id).Scan(&src.Path, &src.Mode)
	return src, err
}
func (s *Store) ForgetStage(ctx context.Context, id string, n book.Stage) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM stage_runs WHERE book_id=? AND stage=?", id, n)
	return err
}

func (s *Store) Imported(ctx context.Context) ([]*book.Document, error) {
	return s.documents(ctx, false)
}

// A book already installed in the library can still be waiting for server verification.
func (s *Store) DuplicateCandidates(ctx context.Context) ([]*book.Document, error) {
	return s.documents(ctx, true)
}

func (s *Store) documents(ctx context.Context, includePending bool) ([]*book.Document, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT document FROM books
		WHERE status=? OR (? AND stage>=? AND status NOT IN (?,?)
			AND EXISTS (SELECT 1 FROM stage_runs WHERE book_id=books.id AND stage=?))
		ORDER BY rowid`, book.Imported, includePending, book.Import, book.Cancelled, book.Replaced, book.Import)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var docs []*book.Document
	for rows.Next() {
		var data []byte
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		d, err := book.Decode(data)
		if err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	return docs, rows.Err()
}
