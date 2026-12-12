package engine

import (
	"database/sql"
	_ "embed"
	"fmt"
	"sync"
	"time"

	"astraia-todo/pkg/protocol"
	_ "modernc.org/sqlite"
)

//go:embed schema_v1.sql
var schemaV1SQL string

const DefaultConflictMinRunes = 20

// Options configures an Engine instance.
type Options struct {
	ClientID         string
	ActiveKeyID      string
	Now              func() time.Time
	MaxClockDrift    time.Duration
	ConflictMinRunes int
}

// Engine manages local-first SQLite state, HLC field clocks, pending deltas,
// DAG cycle breaking, RRULE expansion, and ICS subscription caching.
type Engine struct {
	mu               sync.Mutex
	db               *sql.DB
	clock            *protocol.Clock
	clientID         string
	activeKeyID      string
	nowFn            func() time.Time
	conflictMinRunes int
}

// Open opens (or initializes) a local-first SQLite database at dbPath.
func Open(dbPath string, opts Options) (*Engine, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("dbPath cannot be empty")
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single connection prevents :memory: isolation bugs and WAL write contention.
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(schemaV1SQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema v1: %w", err)
	}

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}
	maxDrift := opts.MaxClockDrift
	if maxDrift <= 0 {
		maxDrift = protocol.DefaultMaxClockDrift
	}
	conflictMin := opts.ConflictMinRunes
	if conflictMin <= 0 {
		conflictMin = DefaultConflictMinRunes
	}
	activeKeyID := opts.ActiveKeyID
	if activeKeyID == "" {
		activeKeyID = "k_1"
	}

	var clientID, lastHLCStr, storedKeyID string
	err = db.QueryRow(`SELECT client_id, last_hlc, active_key_id FROM sync_state WHERE singleton_id = 1`).
		Scan(&clientID, &lastHLCStr, &storedKeyID)
	var lastHLC protocol.HLC
	if err == sql.ErrNoRows {
		clientID = opts.ClientID
		if clientID == "" {
			clientID = protocol.NewClientID()
		}
		if err := protocol.ValidateNodeID(clientID); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("invalid client_id: %w", err)
		}
		if _, err := db.Exec(
			`INSERT INTO sync_state (singleton_id, client_id, last_hlc, last_pulled_seq, active_key_id) VALUES (1, ?, '', 0, ?)`,
			clientID, activeKeyID,
		); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("init sync_state: %w", err)
		}
	} else if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("load sync_state: %w", err)
	} else {
		if lastHLCStr != "" {
			lastHLC, err = protocol.ParseHLC(lastHLCStr)
			if err != nil {
				_ = db.Close()
				return nil, fmt.Errorf("parse stored last_hlc: %w", err)
			}
		}
		if opts.ActiveKeyID != "" && opts.ActiveKeyID != storedKeyID {
			if _, err := db.Exec(`UPDATE sync_state SET active_key_id = ? WHERE singleton_id = 1`, opts.ActiveKeyID); err != nil {
				_ = db.Close()
				return nil, fmt.Errorf("update active_key_id: %w", err)
			}
			activeKeyID = opts.ActiveKeyID
		} else {
			activeKeyID = storedKeyID
		}
	}

	clock, err := protocol.NewClock(clientID, lastHLC, maxDrift)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("init clock: %w", err)
	}

	return &Engine{
		db:               db,
		clock:            clock,
		clientID:         clientID,
		activeKeyID:      activeKeyID,
		nowFn:            nowFn,
		conflictMinRunes: conflictMin,
	}, nil
}

// Close closes the underlying SQLite database.
func (e *Engine) Close() error {
	return e.db.Close()
}

// ClientID returns the persistent node ID of this local database.
func (e *Engine) ClientID() string {
	return e.clientID
}

// ActiveKeyID returns the active key identifier.
func (e *Engine) ActiveKeyID() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.activeKeyID
}

// SetNowFunc overrides the wall-clock source (useful for deterministic testing).
func (e *Engine) SetNowFunc(fn func() time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if fn != nil {
		e.nowFn = fn
	}
}

// LastPulledSeq returns the highest server_seq applied to this engine.
func (e *Engine) LastPulledSeq() (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var seq int64
	err := e.db.QueryRow(`SELECT last_pulled_seq FROM sync_state WHERE singleton_id = 1`).Scan(&seq)
	return seq, err
}

// PendingDeltaCount returns the number of queued local field changes waiting to be pushed.
func (e *Engine) PendingDeltaCount() (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var count int
	err := e.db.QueryRow(`SELECT COUNT(*) FROM pending_deltas`).Scan(&count)
	return count, err
}

// DB exposes the underlying *sql.DB for advanced inspection in tests.
func (e *Engine) DB() *sql.DB {
	return e.db
}
