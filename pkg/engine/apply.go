package engine

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
	"unicode/utf8"

	"astraia-todo/pkg/protocol"
)

// ApplyRemoteChanges applies remote field-level changes atomically without updating last_pulled_seq.
func (e *Engine) ApplyRemoteChanges(changes []protocol.Change) (ApplyResult, error) {
	return e.ApplyRemoteBatch(changes, -1)
}

// ApplyRemoteBatch applies remote changes and, if newPulledSeq >= 0, advances last_pulled_seq
// in the exact same SQLite transaction.
func (e *Engine) ApplyRemoteBatch(changes []protocol.Change, newPulledSeq int64) (ApplyResult, error) {
	var res ApplyResult
	err := e.withTx(func(tx *sql.Tx) error {
		var err error
		res, err = e.applyChangesTx(tx, changes)
		if err != nil {
			return err
		}
		if newPulledSeq >= 0 {
			if _, err := tx.Exec(
				`UPDATE sync_state SET last_pulled_seq = MAX(last_pulled_seq, ?) WHERE singleton_id = 1`,
				newPulledSeq,
			); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

func (e *Engine) applyChangesTx(tx *sql.Tx, changes []protocol.Change) (ApplyResult, error) {
	var res ApplyResult
	now := e.nowFn()

	// Phase 1: Validate every incoming HLC & drift BEFORE mutating any state.
	parsed := make([]protocol.HLC, len(changes))
	for i, ch := range changes {
		if ch.EntityType == "" || ch.EntityID == "" || ch.Field == "" {
			return res, fmt.Errorf("change %d missing entity_type, entity_id, or field", i)
		}
		h, err := protocol.ParseHLC(ch.HLC)
		if err != nil {
			return res, fmt.Errorf("change %d: %w", i, err)
		}
		if err := e.clock.ValidateDrift(h, now); err != nil {
			return res, err
		}
		parsed[i] = h
	}

	parentTouchedSet := make(map[string]struct{})
	var parentTouched []string
	depTouchedSet := make(map[string]struct{})
	var depTouched []string
	var lastHLC string

	// Phase 2: Apply field-level LWW merges.
	for i, ch := range changes {
		nextClock, err := e.clock.Receive(parsed[i], now)
		if err != nil {
			return res, err
		}
		lastHLC = nextClock.String()

		var existingHLC string
		err = tx.QueryRow(
			`SELECT hlc FROM sync_clocks WHERE entity_type = ? AND entity_id = ? AND field = ?`,
			ch.EntityType, ch.EntityID, ch.Field,
		).Scan(&existingHLC)
		if err != nil && err != sql.ErrNoRows {
			return res, err
		}

		// Handle notes conflict copy check BEFORE overwriting (or when incoming loses).
		if ch.EntityType == protocol.EntityTask && ch.Field == "notes" && existingHLC != "" && ch.HLC != existingHLC {
			existingParsed, parseErr := protocol.ParseHLC(existingHLC)
			if parseErr == nil && existingParsed.NodeID != parsed[i].NodeID {
				stored, err := e.maybeStoreNotesConflict(tx, ch.EntityID, existingHLC, ch.HLC, ch.Value, now)
				if err != nil {
					return res, err
				}
				if stored {
					res.ConflictsStored++
				}
			}
		}

		if existingHLC != "" && protocol.CompareHLC(ch.HLC, existingHLC) <= 0 {
			res.Skipped++
			continue
		}

		if err := writeFieldToStorage(tx, ch.EntityType, ch.EntityID, ch.Field, ch.Value, true); err != nil {
			return res, err
		}
		if _, err := tx.Exec(
			`INSERT INTO sync_clocks (entity_type, entity_id, field, hlc)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(entity_type, entity_id, field) DO UPDATE SET hlc = excluded.hlc`,
			ch.EntityType, ch.EntityID, ch.Field, ch.HLC,
		); err != nil {
			return res, err
		}

		if ch.EntityType == protocol.EntityTask && ch.Field == "parent_id" {
			if _, seen := parentTouchedSet[ch.EntityID]; !seen {
				parentTouchedSet[ch.EntityID] = struct{}{}
				parentTouched = append(parentTouched, ch.EntityID)
			}
		}
		if ch.EntityType == protocol.EntityTaskDependency {
			if tid, _, pErr := protocol.ParseTaskDependencyID(ch.EntityID); pErr == nil {
				if _, seen := depTouchedSet[tid]; !seen {
					depTouchedSet[tid] = struct{}{}
					depTouched = append(depTouched, tid)
				}
			}
		}
		res.Applied++
	}

	// Phase 3: Break any DAG cycles deterministically without touching sync_clocks.
	if len(parentTouched) > 0 {
		broken, err := breakCycles(tx, parentTouched)
		if err != nil {
			return res, err
		}
		res.CyclesBroken += broken
	}
	if len(depTouched) > 0 {
		broken, err := breakDependencyCycles(tx, depTouched)
		if err != nil {
			return res, err
		}
		res.CyclesBroken += broken
	}

	if lastHLC != "" {
		if _, err := tx.Exec(`UPDATE sync_state SET last_hlc = ? WHERE singleton_id = 1`, lastHLC); err != nil {
			return res, err
		}
	}

	return res, nil
}

func (e *Engine) maybeStoreNotesConflict(
	tx *sql.Tx,
	taskID string,
	existingHLC string,
	incomingHLC string,
	incomingRaw json.RawMessage,
	now time.Time,
) (bool, error) {
	var existingNotes string
	err := tx.QueryRow(`SELECT notes FROM tasks WHERE id = ?`, taskID).Scan(&existingNotes)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var incomingNotes string
	if err := json.Unmarshal(incomingRaw, &incomingNotes); err != nil {
		return false, nil
	}
	if existingNotes == "" || incomingNotes == "" || existingNotes == incomingNotes {
		return false, nil
	}
	if utf8.RuneCountInString(existingNotes) < e.conflictMinRunes ||
		utf8.RuneCountInString(incomingNotes) < e.conflictMinRunes {
		return false, nil
	}

	var losingText, losingHLC, winningHLC string
	if protocol.CompareHLC(incomingHLC, existingHLC) > 0 {
		losingText = existingNotes
		losingHLC = existingHLC
		winningHLC = incomingHLC
	} else {
		losingText = incomingNotes
		losingHLC = incomingHLC
		winningHLC = existingHLC
	}

	id := protocol.NewEntityID()
	result, err := tx.Exec(
		`INSERT OR IGNORE INTO conflict_copies
		 (id, entity_type, entity_id, field, losing_value, losing_hlc, winning_hlc, created_at, resolved)
		 VALUES (?, ?, ?, 'notes', ?, ?, ?, ?, 0)`,
		id, protocol.EntityTask, taskID, losingText, losingHLC, winningHLC, now.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return false, err
	}
	affected, _ := result.RowsAffected()
	return affected > 0, nil
}
