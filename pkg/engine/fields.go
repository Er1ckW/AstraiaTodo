package engine

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"astraia-todo/pkg/protocol"
)

type entitySpec struct {
	table      string
	hasExtJSON bool
	columns    map[string]colKind
	// orderedCols is used for deterministic snapshot/read ordering.
	orderedCols []string
}

type colKind int

const (
	colString colKind = iota
	colNullableString
	colBool
	colInt
)

var entitySpecs = map[string]entitySpec{
	protocol.EntityList: {
		table:       "lists",
		hasExtJSON:  true,
		orderedCols: []string{"title", "icon", "color", "sort_key", "archived", "kind", protocol.FieldDeleted},
		columns: map[string]colKind{
			"title":               colString,
			"icon":                colNullableString,
			"color":               colNullableString,
			"sort_key":            colString,
			"archived":            colBool,
			"kind":                colString,
			protocol.FieldDeleted: colBool,
		},
	},
	protocol.EntityTask: {
		table:      "tasks",
		hasExtJSON: true,
		orderedCols: []string{
			"list_id", "parent_id", "title", "notes", "status", "priority", "sort_key",
			"start_date", "due_date", "due_time", "timezone", "completed_at",
			"is_template", "series_id", "occurrence_key", "rrule", "rrule_mode",
			protocol.FieldDeleted,
		},
		columns: map[string]colKind{
			"list_id":             colNullableString,
			"parent_id":           colNullableString,
			"title":               colString,
			"notes":               colString,
			"status":              colString,
			"priority":            colInt,
			"sort_key":            colString,
			"start_date":          colNullableString,
			"due_date":            colNullableString,
			"due_time":            colNullableString,
			"timezone":            colNullableString,
			"completed_at":        colNullableString,
			"is_template":         colBool,
			"series_id":           colNullableString,
			"occurrence_key":      colNullableString,
			"rrule":               colNullableString,
			"rrule_mode":          colNullableString,
			protocol.FieldDeleted: colBool,
		},
	},
	protocol.EntityTag: {
		table:       "tags",
		hasExtJSON:  true,
		orderedCols: []string{"name", "color", protocol.FieldDeleted},
		columns: map[string]colKind{
			"name":                colString,
			"color":               colNullableString,
			protocol.FieldDeleted: colBool,
		},
	},
	protocol.EntityTaskTag: {
		table:       "task_tags",
		hasExtJSON:  false,
		orderedCols: []string{"task_id", "tag_id", protocol.FieldDeleted},
		columns: map[string]colKind{
			"task_id":             colString,
			"tag_id":              colString,
			protocol.FieldDeleted: colBool,
		},
	},
	protocol.EntityTaskDependency: {
		table:       "task_dependencies",
		hasExtJSON:  false,
		orderedCols: []string{"task_id", "depends_on_id", protocol.FieldDeleted},
		columns: map[string]colKind{
			"task_id":             colString,
			"depends_on_id":       colString,
			protocol.FieldDeleted: colBool,
		},
	},
	protocol.EntityAttachment: {
		table:       "attachments",
		hasExtJSON:  false,
		orderedCols: []string{"task_id", "blob_sha256", "cipher_sha256", "file_name", "mime_type", "size_bytes", "sort_key", protocol.FieldDeleted},
		columns: map[string]colKind{
			"task_id":             colString,
			"blob_sha256":         colString,
			"cipher_sha256":       colString,
			"file_name":           colString,
			"mime_type":           colString,
			"size_bytes":          colInt,
			"sort_key":            colString,
			protocol.FieldDeleted: colBool,
		},
	},
	protocol.EntityEvent: {
		table:      "events",
		hasExtJSON: true,
		orderedCols: []string{
			"calendar_id", "title", "notes", "location", "url", "is_all_day",
			"start_at", "end_at", "timezone", "status", "color", "rrule",
			"exdates_json", "series_id", "original_start_at", protocol.FieldDeleted,
		},
		columns: map[string]colKind{
			"calendar_id":         colNullableString,
			"title":               colString,
			"notes":               colString,
			"location":            colNullableString,
			"url":                 colNullableString,
			"is_all_day":          colBool,
			"start_at":            colString,
			"end_at":              colString,
			"timezone":            colNullableString,
			"status":              colString,
			"color":               colNullableString,
			"rrule":               colNullableString,
			"exdates_json":        colString,
			"series_id":           colNullableString,
			"original_start_at":   colNullableString,
			protocol.FieldDeleted: colBool,
		},
	},
	protocol.EntityTimeBlock: {
		table:       "time_blocks",
		hasExtJSON:  true,
		orderedCols: []string{"task_id", "start_at", "end_at", "timezone", "notes", protocol.FieldDeleted},
		columns: map[string]colKind{
			"task_id":             colString,
			"start_at":            colString,
			"end_at":              colString,
			"timezone":            colNullableString,
			"notes":               colNullableString,
			protocol.FieldDeleted: colBool,
		},
	},
	protocol.EntityCalendarSubscription: {
		table:       "calendar_subscriptions",
		hasExtJSON:  true,
		orderedCols: []string{"title", "url", "color", "sync_interval_minutes", "enabled", "sort_key", protocol.FieldDeleted},
		columns: map[string]colKind{
			"title":                 colString,
			"url":                   colString,
			"color":                 colNullableString,
			"sync_interval_minutes": colInt,
			"enabled":               colBool,
			"sort_key":              colString,
			protocol.FieldDeleted:   colBool,
		},
	},
	protocol.EntityWorkdayProfile: {
		table:      "workday_profiles",
		hasExtJSON: true,
		orderedCols: []string{
			"name", "mode", "weekly_workdays_json", "shift_anchor_date", "shift_pattern",
			"ics_rules_json", "extra_holidays_json", "extra_workdays_json", "is_default",
			protocol.FieldDeleted,
		},
		columns: map[string]colKind{
			"name":                 colString,
			"mode":                 colString,
			"weekly_workdays_json": colString,
			"shift_anchor_date":    colString,
			"shift_pattern":        colString,
			"ics_rules_json":       colString,
			"extra_holidays_json":  colString,
			"extra_workdays_json":  colString,
			"is_default":           colBool,
			protocol.FieldDeleted:  colBool,
		},
	},
}

func sqlColumnName(field string) string {
	if field == protocol.FieldDeleted {
		return "deleted"
	}
	return field
}

func ensureEntityRow(tx *sql.Tx, entityType, entityID string) error {
	spec, ok := entitySpecs[entityType]
	if !ok {
		return nil
	}
	if entityType == protocol.EntityTaskTag {
		taskID, tagID, err := protocol.ParseTaskTagID(entityID)
		if err != nil {
			// Fallback to empty task_id/tag_id if composite wasn't standard, preserving unknown/partial data.
			_, err = tx.Exec(`INSERT OR IGNORE INTO task_tags (id, task_id, tag_id) VALUES (?, '', '')`, entityID)
			return err
		}
		_, err = tx.Exec(`INSERT OR IGNORE INTO task_tags (id, task_id, tag_id) VALUES (?, ?, ?)`, entityID, taskID, tagID)
		return err
	}
	if entityType == protocol.EntityTaskDependency {
		taskID, depID, err := protocol.ParseTaskDependencyID(entityID)
		if err != nil {
			_, err = tx.Exec(`INSERT OR IGNORE INTO task_dependencies (id, task_id, depends_on_id) VALUES (?, '', '')`, entityID)
			return err
		}
		_, err = tx.Exec(`INSERT OR IGNORE INTO task_dependencies (id, task_id, depends_on_id) VALUES (?, ?, ?)`, entityID, taskID, depID)
		return err
	}
	_, err := tx.Exec(fmt.Sprintf(`INSERT OR IGNORE INTO %s (id) VALUES (?)`, spec.table), entityID)
	return err
}

func decodeColumnValue(kind colKind, raw json.RawMessage) (any, error) {
	switch kind {
	case colString:
		if len(raw) == 0 || string(raw) == "null" {
			return "", nil
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		return s, nil
	case colNullableString:
		if len(raw) == 0 || string(raw) == "null" {
			return nil, nil
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		return s, nil
	case colBool:
		var b bool
		if err := json.Unmarshal(raw, &b); err == nil {
			if b {
				return int64(1), nil
			}
			return int64(0), nil
		}
		var n int64
		if err := json.Unmarshal(raw, &n); err == nil {
			if n != 0 {
				return int64(1), nil
			}
			return int64(0), nil
		}
		return nil, fmt.Errorf("expected bool for column, got %s", string(raw))
	case colInt:
		var n int64
		if err := json.Unmarshal(raw, &n); err != nil {
			return nil, err
		}
		return n, nil
	default:
		return nil, fmt.Errorf("unknown column kind %d", kind)
	}
}

// writeFieldToStorage persists a field value into its materialized table (or sync_unknown_fields).
// When isRemoteApply is true, non-_deleted updates NEVER resurrect a soft-deleted row (deleted remains 1).
func writeFieldToStorage(tx *sql.Tx, entityType, entityID, field string, value json.RawMessage, isRemoteApply bool) error {
	spec, knownEntity := entitySpecs[entityType]
	if !knownEntity {
		_, err := tx.Exec(
			`INSERT INTO sync_unknown_fields (entity_type, entity_id, field, value_json)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(entity_type, entity_id, field) DO UPDATE SET value_json = excluded.value_json`,
			entityType, entityID, field, string(value),
		)
		return err
	}

	if err := ensureEntityRow(tx, entityType, entityID); err != nil {
		return err
	}

	if strings.HasPrefix(field, protocol.ExtPrefix) {
		if err := protocol.ValidateExtField(field); err != nil {
			return err
		}
		if !spec.hasExtJSON {
			_, err := tx.Exec(
				`INSERT INTO sync_unknown_fields (entity_type, entity_id, field, value_json)
				 VALUES (?, ?, ?, ?)
				 ON CONFLICT(entity_type, entity_id, field) DO UPDATE SET value_json = excluded.value_json`,
				entityType, entityID, field, string(value),
			)
			return err
		}
		var extStr string
		if err := tx.QueryRow(fmt.Sprintf(`SELECT ext_json FROM %s WHERE id = ?`, spec.table), entityID).Scan(&extStr); err != nil {
			return err
		}
		extMap := map[string]json.RawMessage{}
		if extStr != "" && extStr != "{}" {
			if err := json.Unmarshal([]byte(extStr), &extMap); err != nil {
				extMap = map[string]json.RawMessage{}
			}
		}
		extKey := strings.TrimPrefix(field, protocol.ExtPrefix)
		extMap[extKey] = append(json.RawMessage(nil), value...)
		updatedExt, err := json.Marshal(extMap)
		if err != nil {
			return err
		}
		_, err = tx.Exec(fmt.Sprintf(`UPDATE %s SET ext_json = ? WHERE id = ?`, spec.table), string(updatedExt), entityID)
		return err
	}

	kind, knownCol := spec.columns[field]
	if !knownCol {
		_, err := tx.Exec(
			`INSERT INTO sync_unknown_fields (entity_type, entity_id, field, value_json)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(entity_type, entity_id, field) DO UPDATE SET value_json = excluded.value_json`,
			entityType, entityID, field, string(value),
		)
		return err
	}

	val, err := decodeColumnValue(kind, value)
	if err != nil {
		return fmt.Errorf("%s.%s: %w", entityType, field, err)
	}
	col := sqlColumnName(field)

	// Explicit tombstone rule: non-_deleted updates never clear deleted=1.
	// Only an explicit _deleted: false with winning HLC revives the entity.
	_ = isRemoteApply
	_, err = tx.Exec(fmt.Sprintf(`UPDATE %s SET %s = ? WHERE id = ?`, spec.table, col), val, entityID)
	return err
}

func readFieldAsJSON(tx *sql.Tx, entityType, entityID, field string) (json.RawMessage, error) {
	spec, knownEntity := entitySpecs[entityType]
	if !knownEntity {
		var raw string
		err := tx.QueryRow(
			`SELECT value_json FROM sync_unknown_fields WHERE entity_type = ? AND entity_id = ? AND field = ?`,
			entityType, entityID, field,
		).Scan(&raw)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	}

	if strings.HasPrefix(field, protocol.ExtPrefix) {
		if spec.hasExtJSON {
			var extStr string
			err := tx.QueryRow(fmt.Sprintf(`SELECT ext_json FROM %s WHERE id = ?`, spec.table), entityID).Scan(&extStr)
			if err != nil {
				return nil, err
			}
			extMap := map[string]json.RawMessage{}
			if err := json.Unmarshal([]byte(extStr), &extMap); err == nil {
				extKey := strings.TrimPrefix(field, protocol.ExtPrefix)
				if v, ok := extMap[extKey]; ok {
					return v, nil
				}
			}
		}
		var raw string
		err := tx.QueryRow(
			`SELECT value_json FROM sync_unknown_fields WHERE entity_type = ? AND entity_id = ? AND field = ?`,
			entityType, entityID, field,
		).Scan(&raw)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	}

	kind, knownCol := spec.columns[field]
	if !knownCol {
		var raw string
		err := tx.QueryRow(
			`SELECT value_json FROM sync_unknown_fields WHERE entity_type = ? AND entity_id = ? AND field = ?`,
			entityType, entityID, field,
		).Scan(&raw)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(raw), nil
	}

	col := sqlColumnName(field)
	query := fmt.Sprintf(`SELECT %s FROM %s WHERE id = ?`, col, spec.table)
	switch kind {
	case colString:
		var s string
		if err := tx.QueryRow(query, entityID).Scan(&s); err != nil {
			return nil, err
		}
		return json.Marshal(s)
	case colNullableString:
		var ns sql.NullString
		if err := tx.QueryRow(query, entityID).Scan(&ns); err != nil {
			return nil, err
		}
		if !ns.Valid {
			return json.RawMessage("null"), nil
		}
		return json.Marshal(ns.String)
	case colBool:
		var n int64
		if err := tx.QueryRow(query, entityID).Scan(&n); err != nil {
			return nil, err
		}
		return json.Marshal(n != 0)
	case colInt:
		var n int64
		if err := tx.QueryRow(query, entityID).Scan(&n); err != nil {
			return nil, err
		}
		return json.Marshal(n)
	default:
		return nil, fmt.Errorf("unknown column kind")
	}
}
