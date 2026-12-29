CREATE TABLE IF NOT EXISTS books (
 id TEXT PRIMARY KEY, title_guess TEXT, work_dir TEXT, status TEXT,
 stage INTEGER, pause_after INTEGER, created_at TEXT, updated_at TEXT, document TEXT
);
CREATE TABLE IF NOT EXISTS sources (
 book_id TEXT REFERENCES books(id), mode TEXT CHECK(mode IN ('copy','move')),
 path TEXT, added_at TEXT
);
CREATE TABLE IF NOT EXISTS events (
 id INTEGER PRIMARY KEY, book_id TEXT REFERENCES books(id),
 at TEXT, stage INTEGER, kind TEXT, message TEXT, actor TEXT
);
CREATE TABLE IF NOT EXISTS stage_progress (
 book_id TEXT REFERENCES books(id), stage INTEGER, line TEXT NOT NULL,
 PRIMARY KEY(book_id,stage)
);
CREATE TABLE IF NOT EXISTS stage_runs (
 book_id TEXT REFERENCES books(id), stage INTEGER, inputs TEXT,
 finished_at TEXT, PRIMARY KEY(book_id,stage)
);
CREATE TABLE IF NOT EXISTS imports (
 book_id TEXT PRIMARY KEY REFERENCES books(id), path TEXT NOT NULL,
 document BLOB NOT NULL, manifest BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS authors (
 id TEXT PRIMARY KEY, name TEXT, other_names TEXT, asin TEXT,
 store TEXT, bio TEXT, photo_file TEXT, corrected TEXT, photo BLOB, written TEXT
);
CREATE TABLE IF NOT EXISTS changes (
 book_id TEXT PRIMARY KEY REFERENCES books(id), target TEXT NOT NULL REFERENCES books(id),
 document BLOB, manifest BLOB
);
CREATE TABLE IF NOT EXISTS publish_results (
 book_id TEXT PRIMARY KEY REFERENCES books(id), differences TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS accepted (
 book_id TEXT PRIMARY KEY REFERENCES books(id), differences TEXT NOT NULL
);
