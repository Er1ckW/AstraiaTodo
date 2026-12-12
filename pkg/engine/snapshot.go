package engine

import (
	"database/sql"
	"sort"
	"time"

	"astraia-todo/pkg/protocol"
)

// ExportSnapshot builds a deterministic SnapshotPayload containing every winning field
// tracked in sync_clocks (including tombstones, ext.*, and unknown entities/fields).
func (e *Engine) ExportSnapshot(baseSeq int64) (*protocol.SnapshotPayload, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	tx, err := e.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.Query(
		`SELECT entity_type, entity_id, field, hlc
		 FROM sync_clocks
		 ORDER BY entity_type ASC, entity_id ASC, field ASC`,
	)
	if err != nil {
		return nil, err
	}
	type clockRow struct {
		entityType string
		entityID   string
		field      string
		hlc        string
	}
	var clocks []clockRow
	for rows.Next() {
		var r clockRow
		if err := rows.Scan(&r.entityType, &r.entityID, &r.field, &r.hlc); err != nil {
			_ = rows.Close()
			return nil, err
		}
		clocks = append(clocks, r)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	state := make([]protocol.Change, 0, len(clocks))
	for _, r := range clocks {
		val, err := readFieldAsJSON(tx, r.entityType, r.entityID, r.field)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return nil, err
		}
		state = append(state, protocol.Change{
			EntityType: r.entityType,
			EntityID:   r.entityID,
			Field:      r.field,
			Value:      val,
			HLC:        r.hlc,
		})
	}

	sort.Slice(state, func(i, j int) bool {
		if state[i].EntityType != state[j].EntityType {
			return state[i].EntityType < state[j].EntityType
		}
		if state[i].EntityID != state[j].EntityID {
			return state[i].EntityID < state[j].EntityID
		}
		return state[i].Field < state[j].Field
	})

	return &protocol.SnapshotPayload{
		SchemaVersion: protocol.SchemaVersion,
		BaseSeq:       baseSeq,
		GeneratedAt:   e.nowFn().UTC().Format(time.RFC3339),
		State:         state,
	}, nil
}

// ApplySnapshot merges a full snapshot via LWW without discarding unpushed pending_deltas.
func (e *Engine) ApplySnapshot(snap *protocol.SnapshotPayload) (ApplyResult, error) {
	if snap == nil {
		return ApplyResult{}, nil
	}
	return e.ApplyRemoteBatch(snap.State, snap.BaseSeq)
}
