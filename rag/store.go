// Package rag provides the local RAG store for past-knowledge retrieval:
// a SQLite-backed entry store with FTS5 keyword search, an embedder client
// for OpenAI-compatible /embeddings endpoints, cosine similarity, and a
// hybrid score combining keyword and vector results.
package rag

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// schemaVersion 2: adds the entries.search_text column and rebuilds FTS on
// that single column.
const schemaVersion = 2

// schemaSQL is the v1 base schema (new DBs are created with it, then migrate
// upgrades them to v2).
const schemaSQL = `
CREATE TABLE IF NOT EXISTS entries (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	status TEXT NOT NULL,
	title TEXT NOT NULL,
	body TEXT NOT NULL,
	tags TEXT NOT NULL DEFAULT '[]',
	sources TEXT NOT NULL DEFAULT '[]',
	occurrences INTEGER NOT NULL DEFAULT 1,
	suspect_count INTEGER NOT NULL DEFAULT 0,
	fingerprint TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	approved_at INTEGER
);
CREATE INDEX IF NOT EXISTS idx_entries_fp ON entries(fingerprint, kind);
CREATE VIRTUAL TABLE IF NOT EXISTS entries_fts USING fts5(title, body, tokenize='trigram');
CREATE TABLE IF NOT EXISTS embeddings (
	entry_id TEXT NOT NULL,
	model TEXT NOT NULL,
	dims INTEGER NOT NULL,
	vector BLOB NOT NULL,
	PRIMARY KEY (entry_id, model)
);
CREATE TABLE IF NOT EXISTS injections (
	session_id TEXT NOT NULL,
	stage TEXT NOT NULL,
	entry_id TEXT NOT NULL,
	at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS schema_version (v INTEGER NOT NULL);
`

// outcomesSQL creates the per-task verification outcomes. It is a standalone
// table that nothing older reads, so it is created on every Open without a
// schema version bump: existing DBs gain it empty and older binaries keep
// working on the same file.
const outcomesSQL = `
CREATE TABLE IF NOT EXISTS verification_outcomes (
	work_id TEXT NOT NULL,
	entry_id TEXT NOT NULL,
	failed INTEGER NOT NULL,
	passed INTEGER NOT NULL,
	at INTEGER NOT NULL,
	PRIMARY KEY (work_id, entry_id)
);
CREATE INDEX IF NOT EXISTS idx_outcomes_entry ON verification_outcomes(entry_id);
`

// Store is the SQLite-backed knowledge store.
type Store struct {
	db *sql.DB
}

// Open opens the SQLite DB at path (creating it if missing) and ensures the
// schema.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("knowledge db dir: %w", err)
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open knowledge db: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.init(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) init() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("init knowledge db: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(schemaSQL); err != nil {
		return fmt.Errorf("init schema: %w", err)
	}
	if _, err := tx.Exec(outcomesSQL); err != nil {
		return fmt.Errorf("init outcomes: %w", err)
	}
	var n int
	if err := tx.QueryRow(`SELECT count(*) FROM schema_version`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		if _, err := tx.Exec(`INSERT INTO schema_version(v) VALUES (1)`); err != nil {
			return err
		}
	}
	var v int
	if err := tx.QueryRow(`SELECT max(v) FROM schema_version`).Scan(&v); err != nil {
		return err
	}
	if v < 2 {
		if err := migrateV2(tx); err != nil {
			return fmt.Errorf("migrate knowledge db to v2: %w", err)
		}
	}
	return tx.Commit()
}

// migrateV2 adds the search_text column (skipped when it already exists),
// backfills existing rows with title+body, and rebuilds FTS on search_text.
// It runs inside one transaction and is idempotent.
func migrateV2(tx *sql.Tx) error {
	has := false
	rows, err := tx.Query(`SELECT name FROM pragma_table_info('entries')`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		if name == "search_text" {
			has = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	stmts := []string{}
	if !has {
		stmts = append(stmts, `ALTER TABLE entries ADD COLUMN search_text TEXT NOT NULL DEFAULT ''`)
	}
	stmts = append(stmts,
		`UPDATE entries SET search_text = title || char(10) || body WHERE search_text = ''`,
		`DROP TABLE IF EXISTS entries_fts`,
		`CREATE VIRTUAL TABLE entries_fts USING fts5(search_text, tokenize='trigram')`,
		`INSERT INTO entries_fts(rowid, search_text) SELECT rowid, search_text FROM entries`,
		`DELETE FROM schema_version`,
		`INSERT INTO schema_version(v) VALUES (2)`,
	)
	for _, q := range stmts {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// searchTextOf is the text to index. When SearchText is empty, title+body is
// used.
func searchTextOf(e Entry) string {
	if strings.TrimSpace(e.SearchText) != "" {
		return e.SearchText
	}
	return e.Title + "\n" + e.Body
}

// Close closes the DB connection.
func (s *Store) Close() error { return s.db.Close() }

const entryCols = `id, kind, status, title, body, tags, sources, occurrences, suspect_count, fingerprint, created_at, updated_at, approved_at, search_text`

type scanner interface{ Scan(dest ...any) error }

func scanEntry(r scanner) (Entry, error) {
	var e Entry
	var kind, status, tags, sources string
	var created, updated int64
	var approved sql.NullInt64
	if err := r.Scan(&e.ID, &kind, &status, &e.Title, &e.Body, &tags, &sources,
		&e.Occurrences, &e.SuspectCount, &e.Fingerprint, &created, &updated, &approved, &e.SearchText); err != nil {
		return Entry{}, err
	}
	e.Kind, e.Status = Kind(kind), Status(status)
	if err := json.Unmarshal([]byte(tags), &e.Tags); err != nil {
		return Entry{}, fmt.Errorf("decode tags: %w", err)
	}
	if err := json.Unmarshal([]byte(sources), &e.Sources); err != nil {
		return Entry{}, fmt.Errorf("decode sources: %w", err)
	}
	e.CreatedAt, e.UpdatedAt = time.UnixMilli(created), time.UnixMilli(updated)
	if approved.Valid {
		t := time.UnixMilli(approved.Int64)
		e.ApprovedAt = &t
	}
	return e, nil
}

func marshalJSON[T any](v []T) (string, error) {
	if v == nil {
		return "[]", nil
	}
	b, err := json.Marshal(v)
	return string(b), err
}

// Add stores an entry. When e.Fingerprint is empty it is computed as
// Fingerprint(kind, title). If an entry with the same fingerprint exists and
// is rejected, it is left alone (only occurrences increase); otherwise the
// entries are merged.
func (s *Store) Add(e Entry) (Entry, AddOutcome, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Entry{}, 0, err
	}
	defer tx.Rollback()

	// When the caller set a Fingerprint (e.g. project entries include the
	// plan file name), keep it.
	fp := e.Fingerprint
	if fp == "" {
		fp = Fingerprint(e.Kind, e.Title)
	}
	now := time.Now()
	row := tx.QueryRow(`SELECT `+entryCols+` FROM entries WHERE fingerprint=? AND kind=? ORDER BY created_at LIMIT 1`, fp, string(e.Kind))
	existing, err := scanEntry(row)
	switch {
	case err == nil:
		existing.Occurrences++
		outcome := AddMerged
		if existing.Status == StatusRejected {
			outcome = AddSuppressed
		} else {
			existing.Sources = append(existing.Sources, e.Sources...)
		}
		src, err := marshalJSON(existing.Sources)
		if err != nil {
			return Entry{}, 0, err
		}
		existing.UpdatedAt = now
		if _, err := tx.Exec(`UPDATE entries SET occurrences=?, sources=?, updated_at=? WHERE id=?`,
			existing.Occurrences, src, now.UnixMilli(), existing.ID); err != nil {
			return Entry{}, 0, err
		}
		if err := tx.Commit(); err != nil {
			return Entry{}, 0, err
		}
		return existing, outcome, nil
	case !errors.Is(err, sql.ErrNoRows):
		return Entry{}, 0, err
	}

	e.ID = newEntryID()
	e.Fingerprint = fp
	if e.Status == "" {
		e.Status = StatusPending
	}
	e.Occurrences = 1
	e.CreatedAt, e.UpdatedAt = now, now
	if e.Status == StatusApproved {
		e.ApprovedAt = &now
	}
	tags, err := marshalJSON(e.Tags)
	if err != nil {
		return Entry{}, 0, err
	}
	src, err := marshalJSON(e.Sources)
	if err != nil {
		return Entry{}, 0, err
	}
	var approved any
	if e.ApprovedAt != nil {
		approved = e.ApprovedAt.UnixMilli()
	}
	e.SearchText = searchTextOf(e)
	res, err := tx.Exec(`INSERT INTO entries (`+entryCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.ID, string(e.Kind), string(e.Status), e.Title, e.Body, tags, src,
		e.Occurrences, e.SuspectCount, e.Fingerprint, now.UnixMilli(), now.UnixMilli(), approved, e.SearchText)
	if err != nil {
		return Entry{}, 0, err
	}
	rowid, err := res.LastInsertId()
	if err != nil {
		return Entry{}, 0, err
	}
	if _, err := tx.Exec(`INSERT INTO entries_fts(rowid, search_text) VALUES (?,?)`, rowid, e.SearchText); err != nil {
		return Entry{}, 0, err
	}
	if err := tx.Commit(); err != nil {
		return Entry{}, 0, err
	}
	return e, AddCreated, nil
}

// Get fetches an entry by id.
func (s *Store) Get(id string) (Entry, bool, error) {
	e, err := scanEntry(s.db.QueryRow(`SELECT `+entryCols+` FROM entries WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, err
	}
	return e, true, nil
}

// ListFilter is the condition for List/Count. An empty slice means "all".
type ListFilter struct {
	Kinds      []Kind
	Statuses   []Status
	MinSuspect int
}

func (f ListFilter) where() (string, []any) {
	var conds []string
	var args []any
	if len(f.Kinds) > 0 {
		conds = append(conds, "kind IN ("+placeholders(len(f.Kinds))+")")
		for _, k := range f.Kinds {
			args = append(args, string(k))
		}
	}
	if len(f.Statuses) > 0 {
		conds = append(conds, "status IN ("+placeholders(len(f.Statuses))+")")
		for _, st := range f.Statuses {
			args = append(args, string(st))
		}
	}
	if f.MinSuspect > 0 {
		conds = append(conds, "suspect_count >= ?")
		args = append(args, f.MinSuspect)
	}
	if len(conds) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func (s *Store) queryEntries(q string, args ...any) ([]Entry, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// List returns matching entries ordered by updated_at descending.
func (s *Store) List(f ListFilter) ([]Entry, error) {
	w, args := f.where()
	return s.queryEntries(`SELECT `+entryCols+` FROM entries`+w+` ORDER BY updated_at DESC, created_at DESC`, args...)
}

// Count returns the number of entries matching the filter.
func (s *Store) Count(f ListFilter) (int, error) {
	w, args := f.where()
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM entries`+w, args...).Scan(&n)
	return n, err
}

// Update refreshes title/body/tags/status/search_text and recomputes the
// fingerprint. When SearchText is empty, or the title/body changed while
// SearchText stayed at its stored value, it is rebuilt from title+body
// (guards against a stale index after editing).
func (s *Store) Update(e Entry) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var rowid int64
	var kind, oldStatus, oldTitle, oldBody, oldSearch string
	if err := tx.QueryRow(`SELECT rowid, kind, status, title, body, search_text FROM entries WHERE id=?`, e.ID).
		Scan(&rowid, &kind, &oldStatus, &oldTitle, &oldBody, &oldSearch); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("entry %s not found", e.ID)
		}
		return err
	}
	tags, err := marshalJSON(e.Tags)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	// If only the title/body changed and the search text stayed as it was
	// (Get→edit→Update), the index is stale — rebuild it.
	if e.SearchText == oldSearch && (e.Title != oldTitle || e.Body != oldBody) {
		e.SearchText = ""
	}
	st := searchTextOf(e)
	// Keep the existing fingerprint when the title is unchanged (it may be a
	// caller-provided value).
	if _, err := tx.Exec(`UPDATE entries SET title=?, body=?, tags=?, status=?,
		fingerprint = CASE WHEN title = ? THEN fingerprint ELSE ? END, updated_at=?, search_text=?,
		approved_at = CASE WHEN ?='approved' AND ?!='approved' THEN ? ELSE approved_at END WHERE id=?`,
		e.Title, e.Body, tags, string(e.Status), e.Title, Fingerprint(Kind(kind), e.Title), now, st,
		string(e.Status), oldStatus, now, e.ID); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM entries_fts WHERE rowid=?`, rowid); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO entries_fts(rowid, search_text) VALUES (?,?)`, rowid, st); err != nil {
		return err
	}
	return tx.Commit()
}

// SetStatus changes the status. Switching to approved sets approved_at.
func (s *Store) SetStatus(id string, st Status) error {
	now := time.Now().UnixMilli()
	res, err := s.db.Exec(`UPDATE entries SET status=?, updated_at=?,
		approved_at = CASE WHEN ?='approved' THEN ? ELSE approved_at END WHERE id=?`,
		string(st), now, string(st), now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("entry %s not found", id)
	}
	return nil
}

// Remove deletes an entry together with its embedding, FTS and outcome rows.
func (s *Store) Remove(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var rowid int64
	if err := tx.QueryRow(`SELECT rowid FROM entries WHERE id=?`, id).Scan(&rowid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	}
	if _, err := tx.Exec(`DELETE FROM entries_fts WHERE rowid=?`, rowid); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM embeddings WHERE entry_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM verification_outcomes WHERE entry_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM entries WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// IncrementSuspect bumps suspect_count by 1 for the given entries.
func (s *Store) IncrementSuspect(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if _, err := tx.Exec(`UPDATE entries SET suspect_count = suspect_count + 1 WHERE id=?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ResetSuspect resets suspect_count to 0 and restarts the approval time (used
// when a re-review explicitly re-approves an entry), so the re-review trigger
// only looks at tasks from here on.
func (s *Store) ResetSuspect(id string) error {
	res, err := s.db.Exec(`UPDATE entries SET suspect_count = 0, approved_at = ? WHERE id=?`, time.Now().UnixMilli(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("entry %s not found", id)
	}
	return nil
}

// RecordInjection records, per session and stage, which entries were
// injected into the prompt.
func (s *Store) RecordInjection(sessionID, stage string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	for _, id := range ids {
		if _, err := tx.Exec(`INSERT INTO injections(session_id, stage, entry_id, at) VALUES (?,?,?,?)`,
			sessionID, stage, id, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PutEmbedding stores (replaces) the embedding for (entry, model) as
// little-endian float32.
func (s *Store) PutEmbedding(id, model string, vec []float32) error {
	buf := make([]byte, 4*len(vec))
	for i, v := range vec {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	_, err := s.db.Exec(`INSERT OR REPLACE INTO embeddings(entry_id, model, dims, vector) VALUES (?,?,?,?)`,
		id, model, len(vec), buf)
	return err
}

// Embeddings returns every embedding for model, keyed by entry id.
func (s *Store) Embeddings(model string) (map[string][]float32, error) {
	rows, err := s.db.Query(`SELECT entry_id, dims, vector FROM embeddings WHERE model=?`, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]float32{}
	for rows.Next() {
		var id string
		var dims int
		var buf []byte
		if err := rows.Scan(&id, &dims, &buf); err != nil {
			return nil, err
		}
		if len(buf) != dims*4 {
			return nil, fmt.Errorf("embedding %s: corrupt vector (%d bytes, dims %d)", id, len(buf), dims)
		}
		vec := make([]float32, dims)
		for i := range vec {
			vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(buf[i*4:]))
		}
		out[id] = vec
	}
	return out, rows.Err()
}

// MissingEmbeddings returns approved entries that have no embedding for
// model.
func (s *Store) MissingEmbeddings(model string) ([]Entry, error) {
	return s.queryEntries(`SELECT `+entryCols+` FROM entries
		WHERE status='approved' AND id NOT IN (SELECT entry_id FROM embeddings WHERE model=?)
		ORDER BY created_at`, model)
}
