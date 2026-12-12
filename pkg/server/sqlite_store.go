package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"astraia-todo/pkg/protocol"
	_ "modernc.org/sqlite"
)

const serverSchemaSQL = `
PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS server_meta (
    singleton_id      INTEGER PRIMARY KEY CHECK (singleton_id = 1),
    min_available_seq INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS server_deltas (
    server_seq      INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id        TEXT NOT NULL UNIQUE,
    client_id       TEXT NOT NULL,
    envelope_json   TEXT NOT NULL,
    created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS server_snapshots (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    base_seq        INTEGER NOT NULL,
    envelope_json   TEXT NOT NULL,
    created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS server_blobs (
    sha256          TEXT PRIMARY KEY NOT NULL,
    data            BLOB NOT NULL,
    created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS server_keybundle (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    bundle_json     TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
`

// SQLiteStore implements Store backed by pure-Go SQLite.
type SQLiteStore struct {
	mu sync.Mutex
	db *sql.DB
}

// NewSQLiteStore opens or creates a server SQLite database at dbPath.
func NewSQLiteStore(dbPath string) (*SQLiteStore, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("server dbPath cannot be empty")
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(serverSchemaSQL); err != nil {
		_ = db.Close()
		return nil, err
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO server_meta (singleton_id, min_available_seq) VALUES (1, 1)`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &SQLiteStore{db: db}, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) getInfoTx(tx *sql.Tx) (latestSeq, minAvailableSeq int64, err error) {
	if err := tx.QueryRow(`SELECT min_available_seq FROM server_meta WHERE singleton_id = 1`).Scan(&minAvailableSeq); err != nil {
		return 0, 0, err
	}
	var seq sql.NullInt64
	if err := tx.QueryRow(`SELECT MAX(server_seq) FROM server_deltas`).Scan(&seq); err != nil {
		return 0, 0, err
	}
	if seq.Valid {
		latestSeq = seq.Int64
	}
	if latestSeq < minAvailableSeq-1 {
		latestSeq = minAvailableSeq - 1
	}
	return latestSeq, minAvailableSeq, nil
}

func (s *SQLiteStore) GetInfo(ctx context.Context) (int64, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	return s.getInfoTx(tx)
}

func (s *SQLiteStore) AppendDelta(ctx context.Context, env protocol.EncryptedEnvelope) (int64, bool, error) {
	raw, err := json.Marshal(env)
	if err != nil {
		return 0, false, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback() }()

	var existingSeq int64
	err = tx.QueryRow(`SELECT server_seq FROM server_deltas WHERE batch_id = ?`, env.BatchID).Scan(&existingSeq)
	if err == nil {
		return existingSeq, true, tx.Commit()
	}
	if err != sql.ErrNoRows {
		return 0, false, err
	}

	res, err := tx.Exec(
		`INSERT INTO server_deltas (batch_id, client_id, envelope_json, created_at) VALUES (?, ?, ?, ?)`,
		env.BatchID, env.ClientID, string(raw), time.Now().UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return 0, false, err
	}
	seq, err := res.LastInsertId()
	if err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return seq, false, nil
}

func (s *SQLiteStore) ListDeltas(ctx context.Context, since int64, limit int) ([]protocol.ServerDeltaRecord, bool, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 200 {
		limit = 200
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	_, minAvailableSeq, err := s.getInfoTx(tx)
	if err != nil {
		return nil, false, err
	}
	// Crucial boundary: since == minAvailableSeq - 1 means the client has everything up to compaction.
	if since < minAvailableSeq-1 {
		return nil, false, ErrCompacted
	}

	rows, err := tx.Query(
		`SELECT server_seq, envelope_json FROM server_deltas
		 WHERE server_seq > ?
		 ORDER BY server_seq ASC
		 LIMIT ?`,
		since, limit+1,
	)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	var records []protocol.ServerDeltaRecord
	for rows.Next() {
		var seq int64
		var envJSON string
		if err := rows.Scan(&seq, &envJSON); err != nil {
			return nil, false, err
		}
		var env protocol.EncryptedEnvelope
		if err := json.Unmarshal([]byte(envJSON), &env); err != nil {
			return nil, false, err
		}
		records = append(records, protocol.ServerDeltaRecord{
			ServerSeq: seq,
			Envelope:  env,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	hasMore := false
	if len(records) > limit {
		hasMore = true
		records = records[:limit]
	}
	return records, hasMore, nil
}

func (s *SQLiteStore) SaveSnapshot(ctx context.Context, snap protocol.SnapshotEnvelope) error {
	raw, err := json.Marshal(snap.Envelope)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	latestSeq, _, err := s.getInfoTx(tx)
	if err != nil {
		return err
	}
	if snap.BaseSeq < 0 || snap.BaseSeq > latestSeq {
		return fmt.Errorf("%w: base_seq=%d, latest_seq=%d", ErrStaleSnapshot, snap.BaseSeq, latestSeq)
	}

	var curBaseSeq int64
	err = tx.QueryRow(`SELECT base_seq FROM server_snapshots WHERE id = 1`).Scan(&curBaseSeq)
	if err == nil && snap.BaseSeq < curBaseSeq {
		return fmt.Errorf("%w: base_seq=%d < current=%d", ErrStaleSnapshot, snap.BaseSeq, curBaseSeq)
	} else if err != nil && err != sql.ErrNoRows {
		return err
	}

	if _, err := tx.Exec(
		`INSERT INTO server_snapshots (id, base_seq, envelope_json, created_at)
		 VALUES (1, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET base_seq = excluded.base_seq, envelope_json = excluded.envelope_json, created_at = excluded.created_at`,
		snap.BaseSeq, string(raw), time.Now().UTC().Format(time.RFC3339Nano),
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) GetLatestSnapshot(ctx context.Context) (protocol.SnapshotEnvelope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var baseSeq int64
	var envJSON string
	err := s.db.QueryRowContext(ctx, `SELECT base_seq, envelope_json FROM server_snapshots WHERE id = 1`).
		Scan(&baseSeq, &envJSON)
	if err == sql.ErrNoRows {
		return protocol.SnapshotEnvelope{}, ErrNotFound
	}
	if err != nil {
		return protocol.SnapshotEnvelope{}, err
	}
	var env protocol.EncryptedEnvelope
	if err := json.Unmarshal([]byte(envJSON), &env); err != nil {
		return protocol.SnapshotEnvelope{}, err
	}
	return protocol.SnapshotEnvelope{
		BaseSeq:  baseSeq,
		Envelope: env,
	}, nil
}

func (s *SQLiteStore) Compact(ctx context.Context, upToSeq int64) error {
	if upToSeq <= 0 {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM server_deltas WHERE server_seq <= ?`, upToSeq); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE server_meta SET min_available_seq = MAX(min_available_seq, ?) WHERE singleton_id = 1`,
		upToSeq+1,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLiteStore) PutBlob(ctx context.Context, sha256Hex string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(
		ctx,
		`INSERT OR IGNORE INTO server_blobs (sha256, data, created_at) VALUES (?, ?, ?)`,
		sha256Hex, data, time.Now().UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *SQLiteStore) GetBlob(ctx context.Context, sha256Hex string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var data []byte
	err := s.db.QueryRowContext(ctx, `SELECT data FROM server_blobs WHERE sha256 = ?`, sha256Hex).Scan(&data)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return data, err
}

func (s *SQLiteStore) SaveKeyBundle(ctx context.Context, bundle protocol.KeyBundle) error {
	raw, err := json.Marshal(bundle)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.ExecContext(
		ctx,
		`INSERT INTO server_keybundle (id, bundle_json, updated_at) VALUES (1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET bundle_json = excluded.bundle_json, updated_at = excluded.updated_at`,
		string(raw), time.Now().UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (s *SQLiteStore) GetKeyBundle(ctx context.Context) (protocol.KeyBundle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT bundle_json FROM server_keybundle WHERE id = 1`).Scan(&raw)
	if err == sql.ErrNoRows {
		return protocol.KeyBundle{}, ErrNotFound
	}
	if err != nil {
		return protocol.KeyBundle{}, err
	}
	var b protocol.KeyBundle
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		return protocol.KeyBundle{}, err
	}
	return b, nil
}
