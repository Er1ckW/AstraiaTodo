package engine

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"astraia-todo/pkg/protocol"
)

type localFieldChange struct {
	EntityType string
	EntityID   string
	Field      string
	Value      any
}

func mustRawJSON(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// applyLocalFieldChanges executes an atomic local write:
// 1) Ticks HLC, 2) Writes materialized columns/ext_json, 3) Updates sync_clocks,
// 4) Coalesces into pending_deltas where batch_id IS NULL, 5) Updates sync_state.last_hlc.
func (e *Engine) applyLocalFieldChanges(tx *sql.Tx, specs []localFieldChange) error {
	if len(specs) == 0 {
		return nil
	}
	now := e.nowFn()
	var lastHLC string
	var parentChangedIDs []string

	for _, s := range specs {
		raw, err := mustRawJSON(s.Value)
		if err != nil {
			return err
		}
		hlc, err := e.clock.Tick(now)
		if err != nil {
			return err
		}
		hlcStr := hlc.String()
		lastHLC = hlcStr

		if err := writeFieldToStorage(tx, s.EntityType, s.EntityID, s.Field, raw, false); err != nil {
			return err
		}

		if s.EntityType == protocol.EntityTask && s.Field == "parent_id" {
			parentChangedIDs = append(parentChangedIDs, s.EntityID)
		}

		if _, err := tx.Exec(
			`INSERT INTO sync_clocks (entity_type, entity_id, field, hlc)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(entity_type, entity_id, field) DO UPDATE SET hlc = excluded.hlc`,
			s.EntityType, s.EntityID, s.Field, hlcStr,
		); err != nil {
			return err
		}

		var existingSeq int64
		err = tx.QueryRow(
			`SELECT local_seq FROM pending_deltas
			 WHERE batch_id IS NULL AND entity_type = ? AND entity_id = ? AND field = ?
			 ORDER BY local_seq DESC LIMIT 1`,
			s.EntityType, s.EntityID, s.Field,
		).Scan(&existingSeq)
		if err == nil {
			if _, err := tx.Exec(
				`UPDATE pending_deltas SET value_json = ?, hlc = ? WHERE local_seq = ?`,
				string(raw), hlcStr, existingSeq,
			); err != nil {
				return err
			}
		} else if err == sql.ErrNoRows {
			if _, err := tx.Exec(
				`INSERT INTO pending_deltas (entity_type, entity_id, field, value_json, hlc)
				 VALUES (?, ?, ?, ?, ?)`,
				s.EntityType, s.EntityID, s.Field, string(raw), hlcStr,
			); err != nil {
				return err
			}
		} else {
			return err
		}
	}

	if len(parentChangedIDs) > 0 {
		if _, err := breakCycles(tx, parentChangedIDs); err != nil {
			return err
		}
	}

	if lastHLC != "" {
		if _, err := tx.Exec(`UPDATE sync_state SET last_hlc = ? WHERE singleton_id = 1`, lastHLC); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) withTx(fn func(tx *sql.Tx) error) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// CreateList creates a new list/calendar container.
func (e *Engine) CreateList(l List) (List, error) {
	if l.ID == "" {
		l.ID = protocol.NewEntityID()
	}
	if l.SortKey == "" {
		l.SortKey = protocol.InitialKey()
	}
	if l.Kind == "" {
		l.Kind = "hybrid"
	}
	changes := []localFieldChange{
		{protocol.EntityList, l.ID, "title", l.Title},
		{protocol.EntityList, l.ID, "sort_key", l.SortKey},
		{protocol.EntityList, l.ID, "archived", l.Archived},
		{protocol.EntityList, l.ID, "kind", l.Kind},
		{protocol.EntityList, l.ID, protocol.FieldDeleted, false},
	}
	if l.Icon != nil {
		changes = append(changes, localFieldChange{protocol.EntityList, l.ID, "icon", *l.Icon})
	}
	if l.Color != nil {
		changes = append(changes, localFieldChange{protocol.EntityList, l.ID, "color", *l.Color})
	}
	for k, v := range l.Ext {
		changes = append(changes, localFieldChange{protocol.EntityList, l.ID, protocol.ExtPrefix + k, v})
	}
	err := e.withTx(func(tx *sql.Tx) error { return e.applyLocalFieldChanges(tx, changes) })
	return l, err
}

func taskFieldChanges(t Task) []localFieldChange {
	changes := []localFieldChange{
		{protocol.EntityTask, t.ID, "title", t.Title},
		{protocol.EntityTask, t.ID, "notes", t.Notes},
		{protocol.EntityTask, t.ID, "status", t.Status},
		{protocol.EntityTask, t.ID, "priority", t.Priority},
		{protocol.EntityTask, t.ID, "sort_key", t.SortKey},
		{protocol.EntityTask, t.ID, "is_template", t.IsTemplate},
		{protocol.EntityTask, t.ID, protocol.FieldDeleted, false},
	}
	if t.ListID != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "list_id", *t.ListID})
	}
	if t.ParentID != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "parent_id", *t.ParentID})
	}
	if t.StartDate != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "start_date", *t.StartDate})
	}
	if t.DueDate != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "due_date", *t.DueDate})
	}
	if t.DueTime != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "due_time", *t.DueTime})
	}
	if t.Timezone != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "timezone", *t.Timezone})
	}
	if t.SeriesID != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "series_id", *t.SeriesID})
	}
	if t.OccurrenceKey != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "occurrence_key", *t.OccurrenceKey})
	}
	if t.RRule != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "rrule", *t.RRule})
	}
	if t.RRuleMode != nil {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, "rrule_mode", *t.RRuleMode})
	}
	for k, v := range t.Ext {
		changes = append(changes, localFieldChange{protocol.EntityTask, t.ID, protocol.ExtPrefix + k, v})
	}
	return changes
}

// CreateTask creates a new task (or recurring task template).
// If ParentID is set and ListID is nil, it automatically inherits the parent's list_id.
// If ParentID is set and SortKey is empty, it appends after existing siblings.
func (e *Engine) CreateTask(t Task) (Task, error) {
	if t.ID == "" {
		t.ID = protocol.NewEntityID()
	}
	if t.Status == "" {
		t.Status = "todo"
	}
	err := e.withTx(func(tx *sql.Tx) error {
		if t.ParentID != nil && *t.ParentID != "" {
			if t.ListID == nil {
				if parent, pErr := getTaskTx(tx, *t.ParentID); pErr == nil && !parent.Deleted && parent.ListID != nil {
					lid := *parent.ListID
					t.ListID = &lid
				}
			}
			if t.SortKey == "" {
				var maxKey sql.NullString
				if err := tx.QueryRow(
					`SELECT MAX(sort_key) FROM tasks WHERE deleted = 0 AND parent_id = ?`,
					*t.ParentID,
				).Scan(&maxKey); err == nil && maxKey.Valid && maxKey.String != "" {
					if nextKey, kErr := protocol.KeyBetween(maxKey.String, ""); kErr == nil {
						t.SortKey = nextKey
					}
				}
			}
		}
		if t.SortKey == "" {
			t.SortKey = protocol.InitialKey()
		}
		changes := taskFieldChanges(t)
		return e.applyLocalFieldChanges(tx, changes)
	})
	return t, err
}

func cloneExt(ext map[string]json.RawMessage) map[string]json.RawMessage {
	if len(ext) == 0 {
		return nil
	}
	out := make(map[string]json.RawMessage, len(ext))
	for k, v := range ext {
		if len(v) > 0 {
			cp := make(json.RawMessage, len(v))
			copy(cp, v)
			out[k] = cp
		}
	}
	return out
}

func withRecurrencePolicyExt(ext map[string]json.RawMessage, pol *RecurrencePolicy) map[string]json.RawMessage {
	out := cloneExt(ext)
	if pol == nil {
		if out != nil {
			delete(out, ExtKeyRecurrence)
		}
		return out
	}
	if out == nil {
		out = make(map[string]json.RawMessage, 1)
	}
	b, err := json.Marshal(pol)
	if err == nil {
		out[ExtKeyRecurrence] = json.RawMessage(b)
	}
	return out
}

// CreateRecurringTask atomically creates a recurring task template and its initial concrete instance.
// For SCHEDULE mode, occurrence_key is firstDueDate; for COMPLETION mode, occurrence_key is "seq_1".
// Preserves ParentID, ListID, SortKey, DueTime, Timezone, and Ext (including RecurrencePolicy).
func (e *Engine) CreateRecurringTask(tmpl Task, firstDueDate string) (Task, Task, error) {
	if tmpl.ID == "" {
		tmpl.ID = protocol.NewEntityID()
	}
	if tmpl.Status == "" {
		tmpl.Status = "todo"
	}
	if tmpl.SortKey == "" {
		tmpl.SortKey = protocol.InitialKey()
	}
	tmpl.IsTemplate = true
	if tmpl.RRuleMode == nil || *tmpl.RRuleMode == "" {
		m := "SCHEDULE"
		tmpl.RRuleMode = &m
	}
	if tmpl.RRule == nil || *tmpl.RRule == "" {
		return Task{}, Task{}, fmt.Errorf("rrule is required for CreateRecurringTask")
	}

	var inst Task
	err := e.withTx(func(tx *sql.Tx) error {
		if tmpl.ParentID != nil && *tmpl.ParentID != "" && tmpl.ListID == nil {
			if parent, pErr := getTaskTx(tx, *tmpl.ParentID); pErr == nil && !parent.Deleted && parent.ListID != nil {
				lid := *parent.ListID
				tmpl.ListID = &lid
			}
		}

		mode := *tmpl.RRuleMode
		startDue := firstDueDate
		if startDue == "" {
			startDue = e.nowFn().UTC().Format("2006-01-02")
		}
		nomDate := startDue
		pol := tmpl.RecurrencePolicy()
		if pol != nil {
			cal, cErr := loadWorkdayCalendarFromQuerier(tx, pol.ProfileID)
			if cErr != nil {
				return cErr
			}
			adjDue, adjNom, _, fErr := FirstTaskOccurrenceWithPolicy(*tmpl.RRule, pol, cal, startDue)
			if fErr != nil {
				return fmt.Errorf("first occurrence: %w", fErr)
			}
			if adjDue == "" {
				return fmt.Errorf("recurrence policy produced no valid occurrence on or after %s", startDue)
			}
			startDue = adjDue
			nomDate = adjNom
		}

		occKey := startDue
		if mode == "COMPLETION" {
			occKey = "seq_1"
		}
		instID, err := protocol.RecurringTaskInstanceID(tmpl.ID, occKey)
		if err != nil {
			return err
		}
		seriesID := tmpl.ID
		due := startDue

		tmplExt := cloneExt(tmpl.Ext)
		instExt := cloneExt(tmpl.Ext)
		if pol != nil {
			cleanTmplPol := *pol
			cleanTmplPol.OccurrenceIndex = 0
			cleanTmplPol.NominalDate = ""
			tmplExt = withRecurrencePolicyExt(tmplExt, &cleanTmplPol)
			tmpl.Ext = tmplExt

			instPol := cleanTmplPol
			instPol.OccurrenceIndex = 1
			instPol.NominalDate = nomDate
			instExt = withRecurrencePolicyExt(instExt, &instPol)
		}

		inst = Task{
			ID:            instID,
			ListID:        tmpl.ListID,
			ParentID:      tmpl.ParentID,
			Title:         tmpl.Title,
			Notes:         tmpl.Notes,
			Status:        "todo",
			Priority:      tmpl.Priority,
			SortKey:       tmpl.SortKey,
			StartDate:     tmpl.StartDate,
			DueDate:       &due,
			DueTime:       tmpl.DueTime,
			Timezone:      tmpl.Timezone,
			IsTemplate:    false,
			SeriesID:      &seriesID,
			OccurrenceKey: &occKey,
			Ext:           instExt,
		}

		var changes []localFieldChange
		changes = append(changes, taskFieldChanges(tmpl)...)
		changes = append(changes, taskFieldChanges(inst)...)
		return e.applyLocalFieldChanges(tx, changes)
	})
	return tmpl, inst, err
}

// ConvertTaskToRecurring converts an existing normal task (including a subtask) into a recurring
// template + initial instance atomically, preserving ParentID, ListID, SortKey, DueTime, Timezone,
// Ext, tags, dependencies, time blocks, and child subtasks.
func (e *Engine) ConvertTaskToRecurring(
	taskID, rruleStr, mode string,
	policy *RecurrencePolicy,
	firstDueDate string,
) (Task, Task, error) {
	if rruleStr == "" {
		return Task{}, Task{}, fmt.Errorf("rrule is required")
	}
	if mode == "" {
		mode = "SCHEDULE"
	}

	var tmpl, inst Task
	err := e.withTx(func(tx *sql.Tx) error {
		src, err := getTaskTx(tx, taskID)
		if err != nil {
			return err
		}
		if src.Deleted {
			return fmt.Errorf("cannot convert deleted task %s", taskID)
		}
		if src.IsTemplate {
			return fmt.Errorf("task %s is already a recurring template", taskID)
		}

		// If already a recurring instance, update its existing series rule in place.
		if src.SeriesID != nil && *src.SeriesID != "" {
			existingTmpl, tErr := getTaskTx(tx, *src.SeriesID)
			if tErr == nil && !existingTmpl.Deleted {
				changes := []localFieldChange{
					{protocol.EntityTask, existingTmpl.ID, "rrule", rruleStr},
					{protocol.EntityTask, existingTmpl.ID, "rrule_mode", mode},
				}
				if policy != nil {
					cleanTmpl := *policy
					cleanTmpl.OccurrenceIndex = 0
					cleanTmpl.NominalDate = ""
					rawTmpl, _ := mustRawJSON(cleanTmpl)
					changes = append(changes, localFieldChange{protocol.EntityTask, existingTmpl.ID, protocol.ExtPrefix + ExtKeyRecurrence, rawTmpl})

					instPol := cleanTmpl
					if oldPol := src.RecurrencePolicy(); oldPol != nil {
						instPol.OccurrenceIndex = oldPol.OccurrenceIndex
						instPol.NominalDate = oldPol.NominalDate
					}
					if instPol.OccurrenceIndex <= 0 {
						instPol.OccurrenceIndex = 1
					}
					if instPol.NominalDate == "" && src.DueDate != nil {
						instPol.NominalDate = *src.DueDate
					}
					rawInst, _ := mustRawJSON(instPol)
					changes = append(changes, localFieldChange{protocol.EntityTask, src.ID, protocol.ExtPrefix + ExtKeyRecurrence, rawInst})
				} else {
					changes = append(changes,
						localFieldChange{protocol.EntityTask, existingTmpl.ID, protocol.ExtPrefix + ExtKeyRecurrence, nil},
						localFieldChange{protocol.EntityTask, src.ID, protocol.ExtPrefix + ExtKeyRecurrence, nil},
					)
				}
				if err := e.applyLocalFieldChanges(tx, changes); err != nil {
					return err
				}
				tmpl, _ = getTaskTx(tx, existingTmpl.ID)
				inst, _ = getTaskTx(tx, src.ID)
				return nil
			}
		}

		startDue := firstDueDate
		if startDue == "" && src.DueDate != nil && *src.DueDate != "" {
			startDue = *src.DueDate
		}
		if startDue == "" {
			startDue = e.nowFn().UTC().Format("2006-01-02")
		}
		nomDate := startDue
		if policy != nil {
			cal, cErr := loadWorkdayCalendarFromQuerier(tx, policy.ProfileID)
			if cErr != nil {
				return cErr
			}
			adjDue, adjNom, _, fErr := FirstTaskOccurrenceWithPolicy(rruleStr, policy, cal, startDue)
			if fErr != nil {
				return fmt.Errorf("first occurrence: %w", fErr)
			}
			if adjDue == "" {
				return fmt.Errorf("recurrence policy produced no valid occurrence on or after %s", startDue)
			}
			startDue = adjDue
			nomDate = adjNom
		}

		tmplID := protocol.NewEntityID()
		occKey := startDue
		if mode == "COMPLETION" {
			occKey = "seq_1"
		}
		instID, err := protocol.RecurringTaskInstanceID(tmplID, occKey)
		if err != nil {
			return err
		}

		tmplExt := cloneExt(src.Ext)
		instExt := cloneExt(src.Ext)
		if policy != nil {
			cleanTmpl := *policy
			cleanTmpl.OccurrenceIndex = 0
			cleanTmpl.NominalDate = ""
			tmplExt = withRecurrencePolicyExt(tmplExt, &cleanTmpl)

			instPol := cleanTmpl
			instPol.OccurrenceIndex = 1
			instPol.NominalDate = nomDate
			instExt = withRecurrencePolicyExt(instExt, &instPol)
		} else {
			tmplExt = withRecurrencePolicyExt(tmplExt, nil)
			instExt = withRecurrencePolicyExt(instExt, nil)
		}

		rruleCopy := rruleStr
		modeCopy := mode
		dueCopy := startDue
		seriesID := tmplID

		tmpl = Task{
			ID:         tmplID,
			ListID:     src.ListID,
			ParentID:   src.ParentID,
			Title:      src.Title,
			Notes:      src.Notes,
			Status:     "todo",
			Priority:   src.Priority,
			SortKey:    src.SortKey,
			StartDate:  src.StartDate,
			DueTime:    src.DueTime,
			Timezone:   src.Timezone,
			IsTemplate: true,
			RRule:      &rruleCopy,
			RRuleMode:  &modeCopy,
			Ext:        tmplExt,
		}
		inst = Task{
			ID:            instID,
			ListID:        src.ListID,
			ParentID:      src.ParentID,
			Title:         src.Title,
			Notes:         src.Notes,
			Status:        src.Status,
			Priority:      src.Priority,
			SortKey:       src.SortKey,
			StartDate:     src.StartDate,
			DueDate:       &dueCopy,
			DueTime:       src.DueTime,
			Timezone:      src.Timezone,
			IsTemplate:    false,
			SeriesID:      &seriesID,
			OccurrenceKey: &occKey,
			Ext:           instExt,
		}

		// Collect relations to migrate before emitting local field changes.
		var tagIDs []string
		if rows, qErr := tx.Query(`SELECT tag_id FROM task_tags WHERE task_id = ? AND deleted = 0`, src.ID); qErr == nil {
			for rows.Next() {
				var tid string
				if rows.Scan(&tid) == nil {
					tagIDs = append(tagIDs, tid)
				}
			}
			_ = rows.Close()
		}

		type depRow struct {
			id, taskID, depID string
		}
		var deps []depRow
		if rows, qErr := tx.Query(
			`SELECT id, task_id, depends_on_id FROM task_dependencies WHERE deleted = 0 AND (task_id = ? OR depends_on_id = ?)`,
			src.ID, src.ID,
		); qErr == nil {
			for rows.Next() {
				var dr depRow
				if rows.Scan(&dr.id, &dr.taskID, &dr.depID) == nil {
					deps = append(deps, dr)
				}
			}
			_ = rows.Close()
		}

		var tbIDs []string
		if rows, qErr := tx.Query(`SELECT id FROM time_blocks WHERE task_id = ? AND deleted = 0`, src.ID); qErr == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					tbIDs = append(tbIDs, id)
				}
			}
			_ = rows.Close()
		}

		var childIDs []string
		if rows, qErr := tx.Query(`SELECT id FROM tasks WHERE parent_id = ? AND deleted = 0`, src.ID); qErr == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					childIDs = append(childIDs, id)
				}
			}
			_ = rows.Close()
		}

		var changes []localFieldChange
		changes = append(changes, taskFieldChanges(tmpl)...)
		changes = append(changes, taskFieldChanges(inst)...)

		for _, tid := range tagIDs {
			oldTTID := protocol.TaskTagID(src.ID, tid)
			newTTID := protocol.TaskTagID(inst.ID, tid)
			changes = append(changes,
				localFieldChange{protocol.EntityTaskTag, oldTTID, protocol.FieldDeleted, true},
				localFieldChange{protocol.EntityTaskTag, newTTID, "task_id", inst.ID},
				localFieldChange{protocol.EntityTaskTag, newTTID, "tag_id", tid},
				localFieldChange{protocol.EntityTaskTag, newTTID, protocol.FieldDeleted, false},
			)
		}
		for _, dr := range deps {
			newTaskID := dr.taskID
			newDepID := dr.depID
			if newTaskID == src.ID {
				newTaskID = inst.ID
			}
			if newDepID == src.ID {
				newDepID = inst.ID
			}
			changes = append(changes, localFieldChange{protocol.EntityTaskDependency, dr.id, protocol.FieldDeleted, true})
			if newTaskID != newDepID {
				newID := protocol.TaskDependencyID(newTaskID, newDepID)
				changes = append(changes,
					localFieldChange{protocol.EntityTaskDependency, newID, "task_id", newTaskID},
					localFieldChange{protocol.EntityTaskDependency, newID, "depends_on_id", newDepID},
					localFieldChange{protocol.EntityTaskDependency, newID, protocol.FieldDeleted, false},
				)
			}
		}
		for _, tbID := range tbIDs {
			changes = append(changes, localFieldChange{protocol.EntityTimeBlock, tbID, "task_id", inst.ID})
		}
		for _, cid := range childIDs {
			changes = append(changes, localFieldChange{protocol.EntityTask, cid, "parent_id", inst.ID})
		}
		changes = append(changes, localFieldChange{protocol.EntityTask, src.ID, protocol.FieldDeleted, true})

		return e.applyLocalFieldChanges(tx, changes)
	})
	return tmpl, inst, err
}

// UpdateRecurringSeriesRule updates the RRULE, mode, and RecurrencePolicy of a recurring task's template
// and synchronizes the policy onto the current instance (preserving its OccurrenceIndex & NominalDate).
func (e *Engine) UpdateRecurringSeriesRule(taskID, rruleStr, mode string, policy *RecurrencePolicy) error {
	if rruleStr == "" {
		return fmt.Errorf("rrule is required")
	}
	if mode == "" {
		mode = "SCHEDULE"
	}
	return e.withTx(func(tx *sql.Tx) error {
		t, err := getTaskTx(tx, taskID)
		if err != nil {
			return err
		}
		if t.SeriesID == nil || *t.SeriesID == "" {
			return fmt.Errorf("task %s is not a recurring instance", taskID)
		}
		tmplID := *t.SeriesID
		changes := []localFieldChange{
			{protocol.EntityTask, tmplID, "rrule", rruleStr},
			{protocol.EntityTask, tmplID, "rrule_mode", mode},
		}
		if policy != nil {
			cleanTmpl := *policy
			cleanTmpl.OccurrenceIndex = 0
			cleanTmpl.NominalDate = ""
			rawTmpl, _ := mustRawJSON(cleanTmpl)
			changes = append(changes, localFieldChange{protocol.EntityTask, tmplID, protocol.ExtPrefix + ExtKeyRecurrence, rawTmpl})

			instPol := cleanTmpl
			if oldPol := t.RecurrencePolicy(); oldPol != nil {
				instPol.OccurrenceIndex = oldPol.OccurrenceIndex
				instPol.NominalDate = oldPol.NominalDate
			}
			if instPol.OccurrenceIndex <= 0 {
				instPol.OccurrenceIndex = 1
			}
			if instPol.NominalDate == "" && t.DueDate != nil {
				instPol.NominalDate = *t.DueDate
			}
			rawInst, _ := mustRawJSON(instPol)
			changes = append(changes, localFieldChange{protocol.EntityTask, taskID, protocol.ExtPrefix + ExtKeyRecurrence, rawInst})
		} else {
			changes = append(changes,
				localFieldChange{protocol.EntityTask, tmplID, protocol.ExtPrefix + ExtKeyRecurrence, nil},
				localFieldChange{protocol.EntityTask, taskID, protocol.ExtPrefix + ExtKeyRecurrence, nil},
			)
		}
		return e.applyLocalFieldChanges(tx, changes)
	})
}

// ClearRecurringSeries detaches a task from its recurring series and soft-deletes the template.
func (e *Engine) ClearRecurringSeries(taskID string) error {
	return e.withTx(func(tx *sql.Tx) error {
		t, err := getTaskTx(tx, taskID)
		if err != nil {
			return err
		}
		changes := []localFieldChange{
			{protocol.EntityTask, taskID, "series_id", nil},
			{protocol.EntityTask, taskID, "occurrence_key", nil},
			{protocol.EntityTask, taskID, protocol.ExtPrefix + ExtKeyRecurrence, nil},
		}
		if t.SeriesID != nil && *t.SeriesID != "" {
			changes = append(changes, localFieldChange{protocol.EntityTask, *t.SeriesID, protocol.FieldDeleted, true})
		}
		return e.applyLocalFieldChanges(tx, changes)
	})
}

// UpdateEntityFields applies a set of named field mutations on any entity in one atomic transaction.
func (e *Engine) UpdateEntityFields(entityType, entityID string, fields map[string]any) error {
	changes := make([]localFieldChange, 0, len(fields))
	for f, v := range fields {
		changes = append(changes, localFieldChange{
			EntityType: entityType,
			EntityID:   entityID,
			Field:      f,
			Value:      v,
		})
	}
	return e.withTx(func(tx *sql.Tx) error { return e.applyLocalFieldChanges(tx, changes) })
}

// UpdateTaskFields applies a set of named field mutations on an existing task in one atomic transaction.
// When list_id is updated on a parent task, non-deleted descendants automatically follow into the same list.
// UpdateListFields updates fields (including ext.*) on a List/Project atomically.
func (e *Engine) UpdateListFields(listID string, fields map[string]any) error {
	return e.UpdateEntityFields(protocol.EntityList, listID, fields)
}

// UpdateTaskFields applies a set of named field mutations on an existing task in one atomic transaction.
// When list_id is updated on a parent task, non-deleted descendants automatically follow into the same list.
// When list_id or parent_id changes, any explicit task_dependencies that violate ValidateTaskDependencyScope
// are automatically soft-deleted in the same transaction.
func (e *Engine) UpdateTaskFields(taskID string, fields map[string]any) error {
	listVal, hasList := fields["list_id"]
	_, hasParent := fields["parent_id"]
	if hasList || hasParent {
		return e.withTx(func(tx *sql.Tx) error {
			var changes []localFieldChange
			for f, v := range fields {
				changes = append(changes, localFieldChange{
					EntityType: protocol.EntityTask,
					EntityID:   taskID,
					Field:      f,
					Value:      v,
				})
			}
			affectedIDs := []string{taskID}
			if hasList {
				subtree, err := collectSubtreeTx(tx, taskID)
				if err != nil {
					return err
				}
				for _, desc := range subtree {
					if desc.ID == taskID {
						continue
					}
					affectedIDs = append(affectedIDs, desc.ID)
					changes = append(changes, localFieldChange{
						EntityType: protocol.EntityTask,
						EntityID:   desc.ID,
						Field:      "list_id",
						Value:      listVal,
					})
				}
			}
			if err := e.applyLocalFieldChanges(tx, changes); err != nil {
				return err
			}
			return e.pruneOutOfScopeDependenciesTx(tx, affectedIDs)
		})
	}
	return e.UpdateEntityFields(protocol.EntityTask, taskID, fields)
}

// pruneOutOfScopeDependenciesTx soft-deletes any active explicit task_dependencies touching
// affectedTaskIDs that no longer satisfy ValidateTaskDependencyScope.
func (e *Engine) pruneOutOfScopeDependenciesTx(tx *sql.Tx, affectedTaskIDs []string) error {
	if len(affectedTaskIDs) == 0 {
		return nil
	}
	seenEdge := make(map[string]bool)
	var pruneChanges []localFieldChange
	for _, tid := range affectedTaskIDs {
		rows, err := tx.Query(
			`SELECT id, task_id, depends_on_id FROM task_dependencies
			 WHERE deleted = 0 AND (task_id = ? OR depends_on_id = ?)`,
			tid, tid,
		)
		if err != nil {
			return err
		}
		type depEdgeRow struct{ id, taskID, depID string }
		var edges []depEdgeRow
		for rows.Next() {
			var ed depEdgeRow
			if err := rows.Scan(&ed.id, &ed.taskID, &ed.depID); err != nil {
				_ = rows.Close()
				return err
			}
			edges = append(edges, ed)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, ed := range edges {
			if seenEdge[ed.id] {
				continue
			}
			seenEdge[ed.id] = true
			t, errT := getTaskTx(tx, ed.taskID)
			d, errD := getTaskTx(tx, ed.depID)
			if errT != nil || errD != nil || t.Deleted || d.Deleted || ValidateTaskDependencyScope(t, d) != nil {
				pruneChanges = append(pruneChanges, localFieldChange{
					EntityType: protocol.EntityTaskDependency,
					EntityID:   ed.id,
					Field:      protocol.FieldDeleted,
					Value:      true,
				})
			}
		}
	}
	if len(pruneChanges) == 0 {
		return nil
	}
	return e.applyLocalFieldChanges(tx, pruneChanges)
}

// SetTaskSequential toggles sequential subtask execution (1->2->3) on a parent task via ext.astraia.sequential.
func (e *Engine) SetTaskSequential(taskID string, sequential bool) error {
	if taskID == "" {
		return fmt.Errorf("taskID is required")
	}
	return e.UpdateTaskFields(taskID, map[string]any{
		protocol.ExtPrefix + ExtKeySequentialSubtasks: sequential,
	})
}

func collectSubtreeTx(tx *sql.Tx, rootID string) ([]Task, error) {
	root, err := getTaskTx(tx, rootID)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`SELECT ` + taskSelectCols + ` FROM tasks WHERE deleted = 0 AND is_template = 0 ORDER BY sort_key ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	childrenOf := make(map[string][]Task)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		if t.ParentID != nil && *t.ParentID != "" {
			childrenOf[*t.ParentID] = append(childrenOf[*t.ParentID], t)
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	out := []Task{root}
	seen := map[string]bool{root.ID: true}
	queue := []string{root.ID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range childrenOf[cur] {
			if seen[ch.ID] {
				continue
			}
			seen[ch.ID] = true
			out = append(out, ch)
			queue = append(queue, ch.ID)
		}
	}
	return out, nil
}

func isTaskUnresolved(t Task) bool {
	return !t.Deleted && (t.Status == "todo" || t.Status == "doing")
}

// effectiveBlockersTx returns all unresolved (todo/doing) direct prerequisites of taskID,
// combining explicit task_dependencies and sequential parent sibling ordering.
// Tasks whose IDs appear in excludeSet are ignored (used when completing an entire parent subtree).
func effectiveBlockersTx(tx *sql.Tx, taskID string, excludeSet map[string]bool) ([]Task, error) {
	t, err := getTaskTx(tx, taskID)
	if err != nil {
		return nil, err
	}
	var blockers []Task
	seen := map[string]bool{}

	// 1. Explicit task_dependencies
	rows, err := tx.Query(
		`SELECT t.id, t.list_id, t.parent_id, t.title, t.notes, t.status, t.priority, t.sort_key,
		        t.start_date, t.due_date, t.due_time, t.timezone, t.completed_at,
		        t.is_template, t.series_id, t.occurrence_key, t.rrule, t.rrule_mode, t.ext_json, t.deleted
		 FROM tasks t
		 INNER JOIN task_dependencies d ON d.depends_on_id = t.id
		 WHERE d.task_id = ? AND d.deleted = 0 AND t.deleted = 0
		 ORDER BY t.sort_key ASC, t.id ASC`, taskID,
	)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		dep, err := scanTask(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		if excludeSet[dep.ID] || seen[dep.ID] || !isTaskUnresolved(dep) || !TasksShareDependencyScope(t, dep) {
			continue
		}
		seen[dep.ID] = true
		blockers = append(blockers, dep)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// 2. Implicit sequential predecessor when parent has sequential mode enabled
	if t.ParentID != nil && *t.ParentID != "" {
		parent, pErr := getTaskTx(tx, *t.ParentID)
		if pErr == nil && !parent.Deleted && parent.SequentialSubtasks() {
			sibRows, err := tx.Query(
				`SELECT `+taskSelectCols+` FROM tasks
				 WHERE deleted = 0 AND is_template = 0 AND parent_id = ?
				 ORDER BY sort_key ASC, id ASC`, parent.ID,
			)
			if err != nil {
				return nil, err
			}
			var siblings []Task
			for sibRows.Next() {
				sib, err := scanTask(sibRows)
				if err != nil {
					_ = sibRows.Close()
					return nil, err
				}
				siblings = append(siblings, sib)
			}
			if err := sibRows.Close(); err != nil {
				return nil, err
			}
			var prevUnresolved *Task
			for i := range siblings {
				if siblings[i].ID == taskID {
					if prevUnresolved != nil && !excludeSet[prevUnresolved.ID] && !seen[prevUnresolved.ID] {
						seen[prevUnresolved.ID] = true
						blockers = append(blockers, *prevUnresolved)
					}
					break
				}
				if isTaskUnresolved(siblings[i]) {
					cp := siblings[i]
					prevUnresolved = &cp
				}
			}
		}
	}

	return blockers, nil
}

func isAncestorOrDescendantTx(tx *sql.Tx, a, b string) (bool, error) {
	rows, err := tx.Query(`SELECT id, parent_id FROM tasks WHERE deleted = 0 AND parent_id IS NOT NULL`)
	if err != nil {
		return false, err
	}
	parentOf := map[string]string{}
	for rows.Next() {
		var id, pid string
		if err := rows.Scan(&id, &pid); err != nil {
			_ = rows.Close()
			return false, err
		}
		parentOf[id] = pid
	}
	if err := rows.Close(); err != nil {
		return false, err
	}

	walkUp := func(start, target string) bool {
		seen := map[string]bool{}
		cur := parentOf[start]
		for cur != "" && !seen[cur] {
			if cur == target {
				return true
			}
			seen[cur] = true
			cur = parentOf[cur]
		}
		return false
	}
	return walkUp(a, b) || walkUp(b, a), nil
}

func wouldCreateDepCycleTx(tx *sql.Tx, taskID, dependsOnID string) (bool, error) {
	if taskID == dependsOnID {
		return true, nil
	}
	adj := map[string][]string{}

	// Explicit edges
	depRows, err := tx.Query(`SELECT task_id, depends_on_id FROM task_dependencies WHERE deleted = 0`)
	if err != nil {
		return false, err
	}
	for depRows.Next() {
		var from, to string
		if err := depRows.Scan(&from, &to); err != nil {
			_ = depRows.Close()
			return false, err
		}
		adj[from] = append(adj[from], to)
	}
	if err := depRows.Close(); err != nil {
		return false, err
	}

	// Sequential sibling edges (child[i] depends on child[i-1])
	taskRows, err := tx.Query(`SELECT ` + taskSelectCols + ` FROM tasks WHERE deleted = 0 AND is_template = 0 ORDER BY sort_key ASC, id ASC`)
	if err != nil {
		return false, err
	}
	seqParents := map[string]bool{}
	childrenByParent := map[string][]string{}
	for taskRows.Next() {
		t, err := scanTask(taskRows)
		if err != nil {
			_ = taskRows.Close()
			return false, err
		}
		if t.SequentialSubtasks() {
			seqParents[t.ID] = true
		}
		if t.ParentID != nil && *t.ParentID != "" {
			childrenByParent[*t.ParentID] = append(childrenByParent[*t.ParentID], t.ID)
		}
	}
	if err := taskRows.Close(); err != nil {
		return false, err
	}
	for pid := range seqParents {
		kids := childrenByParent[pid]
		for i := 1; i < len(kids); i++ {
			adj[kids[i]] = append(adj[kids[i]], kids[i-1])
		}
	}

	// Adding taskID -> dependsOnID creates a cycle iff taskID is reachable from dependsOnID.
	visited := map[string]bool{dependsOnID: true}
	queue := []string{dependsOnID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, nxt := range adj[cur] {
			if nxt == taskID {
				return true, nil
			}
			if !visited[nxt] {
				visited[nxt] = true
				queue = append(queue, nxt)
			}
		}
	}
	return false, nil
}

// AddTaskDependency adds a prerequisite edge: taskID cannot complete until dependsOnID completes.
func (e *Engine) AddTaskDependency(taskID, dependsOnID string) (TaskDependency, error) {
	if taskID == "" || dependsOnID == "" {
		return TaskDependency{}, fmt.Errorf("taskID and dependsOnID are required")
	}
	if taskID == dependsOnID {
		return TaskDependency{}, fmt.Errorf("任务不能依赖自身")
	}
	id := protocol.TaskDependencyID(taskID, dependsOnID)
	dep := TaskDependency{ID: id, TaskID: taskID, DependsOnID: dependsOnID}
	err := e.withTx(func(tx *sql.Tx) error {
		t, err := getTaskTx(tx, taskID)
		if err != nil || t.Deleted {
			return fmt.Errorf("目标任务不存在")
		}
		d, err := getTaskTx(tx, dependsOnID)
		if err != nil || d.Deleted {
			return fmt.Errorf("前置任务不存在")
		}
		if err := ValidateTaskDependencyScope(t, d); err != nil {
			return err
		}
		rel, err := isAncestorOrDescendantTx(tx, taskID, dependsOnID)
		if err != nil {
			return err
		}
		if rel {
			return fmt.Errorf("父任务与子任务之间不能互设前置依赖")
		}
		cycle, err := wouldCreateDepCycleTx(tx, taskID, dependsOnID)
		if err != nil {
			return err
		}
		if cycle {
			return fmt.Errorf("无法添加循环依赖")
		}
		changes := []localFieldChange{
			{protocol.EntityTaskDependency, id, "task_id", taskID},
			{protocol.EntityTaskDependency, id, "depends_on_id", dependsOnID},
			{protocol.EntityTaskDependency, id, protocol.FieldDeleted, false},
		}
		return e.applyLocalFieldChanges(tx, changes)
	})
	return dep, err
}

// RemoveTaskDependency soft-deletes an explicit prerequisite edge between taskID and dependsOnID.
func (e *Engine) RemoveTaskDependency(taskID, dependsOnID string) error {
	id := protocol.TaskDependencyID(taskID, dependsOnID)
	return e.DeleteEntity(protocol.EntityTaskDependency, id)
}

// AddTaskToToday schedules a task into My Day by setting start_date = localDate
// without overwriting its original due_date.
func (e *Engine) AddTaskToToday(taskID, localDate string) error {
	if taskID == "" || localDate == "" {
		return fmt.Errorf("taskID and localDate are required")
	}
	return e.UpdateTaskFields(taskID, map[string]any{"start_date": localDate})
}

// RemoveTaskFromToday removes a task from My Day by clearing start_date
// without altering its due_date.
func (e *Engine) RemoveTaskFromToday(taskID string) error {
	if taskID == "" {
		return fmt.Errorf("taskID is required")
	}
	return e.UpdateTaskFields(taskID, map[string]any{"start_date": nil})
}

// ReorderTaskSortKey computes a fractional-index sort_key between prevSortKey and nextSortKey
// and updates the task atomically.
func (e *Engine) ReorderTaskSortKey(taskID, prevSortKey, nextSortKey string) (string, error) {
	newKey, err := protocol.KeyBetween(prevSortKey, nextSortKey)
	if err != nil {
		return "", err
	}
	if err := e.UpdateTaskFields(taskID, map[string]any{"sort_key": newKey}); err != nil {
		return "", err
	}
	return newKey, nil
}

// CompleteTask marks a task as done and atomically cascades completion to all unfinished
// descendant subtasks. If the task or any unfinished descendant is blocked by an unresolved
// prerequisite outside the subtree, CompleteTask rejects with *BlockedError.
// CompleteTaskOptions configures completion behavior for tasks with subtasks.
type CompleteTaskOptions struct {
	CascadeSubtasks bool
}

// CompleteTask marks a task as done and atomically cascades completion to unfinished descendants.
// If the task is an instance of a recurring task template (or recurring series), it
// deterministically derives and inserts the next occurrence in the same atomic transaction.
func (e *Engine) CompleteTask(taskID string, completedAt time.Time) (*Task, error) {
	return e.CompleteTaskWithOptions(taskID, completedAt, CompleteTaskOptions{CascadeSubtasks: true})
}

// CompleteTaskWithOptions marks a task as done with explicit control over whether unfinished
// descendants are cascade-completed in the same atomic transaction.
func (e *Engine) CompleteTaskWithOptions(taskID string, completedAt time.Time, opts CompleteTaskOptions) (*Task, error) {
	var nextTask *Task
	completedISO := completedAt.UTC().Format(time.RFC3339)

	err := e.withTx(func(tx *sql.Tx) error {
		subtree, err := collectSubtreeTx(tx, taskID)
		if err != nil {
			return err
		}
		t := subtree[0]

		inSubtree := make(map[string]bool, len(subtree))
		if opts.CascadeSubtasks {
			for _, item := range subtree {
				inSubtree[item.ID] = true
			}
		} else {
			inSubtree[taskID] = true
		}

		// Hard blocking check: when cascading, reject if root or any unfinished descendant
		// has an unresolved prerequisite outside the subtree; when completing only the parent,
		// reject only if the parent itself has unresolved prerequisites.
		var externalBlockers []Task
		seenBlocker := map[string]bool{}
		itemsToCheck := subtree[:1]
		if opts.CascadeSubtasks {
			itemsToCheck = subtree
		}
		for _, item := range itemsToCheck {
			if item.ID != taskID && !isTaskUnresolved(item) {
				continue
			}
			blockers, bErr := effectiveBlockersTx(tx, item.ID, inSubtree)
			if bErr != nil {
				return bErr
			}
			for _, b := range blockers {
				if !seenBlocker[b.ID] {
					seenBlocker[b.ID] = true
					externalBlockers = append(externalBlockers, b)
				}
			}
		}
		if len(externalBlockers) > 0 {
			return &BlockedError{TaskID: taskID, Blockers: externalBlockers}
		}

		changes := []localFieldChange{
			{protocol.EntityTask, taskID, "status", "done"},
			{protocol.EntityTask, taskID, "completed_at", completedISO},
		}
		if opts.CascadeSubtasks {
			// Cascade completion to all unfinished descendants in the same transaction.
			for _, desc := range subtree[1:] {
				if isTaskUnresolved(desc) {
					changes = append(changes,
						localFieldChange{protocol.EntityTask, desc.ID, "status", "done"},
						localFieldChange{protocol.EntityTask, desc.ID, "completed_at", completedISO},
					)
				}
			}
		}

		// Check if linked to a recurring template
		if t.SeriesID != nil && *t.SeriesID != "" && !t.IsTemplate {
			tmpl, err := getTaskTx(tx, *t.SeriesID)
			if err == nil && !tmpl.Deleted && tmpl.RRule != nil && *tmpl.RRule != "" {
				mode := "SCHEDULE"
				if tmpl.RRuleMode != nil && *tmpl.RRuleMode != "" {
					mode = *tmpl.RRuleMode
				}
				curDue := ""
				if t.DueDate != nil {
					curDue = *t.DueDate
				}

				// Merge template policy with instance's occurrence index & nominal date
				var effPol *RecurrencePolicy
				if tp := tmpl.RecurrencePolicy(); tp != nil {
					cp := *tp
					effPol = &cp
				}
				if ip := t.RecurrencePolicy(); ip != nil {
					if effPol == nil {
						cp := *ip
						effPol = &cp
					} else {
						if ip.OccurrenceIndex > 0 {
							effPol.OccurrenceIndex = ip.OccurrenceIndex
						}
						if ip.NominalDate != "" {
							effPol.NominalDate = ip.NominalDate
						}
					}
				}

				var nextDue, nextNom string
				if effPol != nil {
					cal, cErr := loadWorkdayCalendarFromQuerier(tx, effPol.ProfileID)
					if cErr != nil {
						return fmt.Errorf("load workday calendar: %w", cErr)
					}
					nextDue, nextNom, _, err = NextTaskOccurrenceWithPolicy(*tmpl.RRule, mode, effPol, cal, curDue, completedAt)
				} else {
					nextDue, err = NextTaskOccurrence(*tmpl.RRule, mode, curDue, completedAt)
					nextNom = nextDue
				}
				if err != nil {
					return fmt.Errorf("next occurrence: %w", err)
				}
				if nextDue != "" {
					curKey := ""
					if t.OccurrenceKey != nil {
						curKey = *t.OccurrenceKey
					}
					nextKey := NextOccurrenceKey(mode, curKey, nextDue)
					nextID, err := protocol.RecurringTaskInstanceID(*t.SeriesID, nextKey)
					if err != nil {
						return err
					}
					seriesID := *t.SeriesID
					parentID := t.ParentID
					if parentID == nil {
						parentID = tmpl.ParentID
					}
					listID := t.ListID
					if listID == nil {
						listID = tmpl.ListID
					}
					nextExt := cloneExt(tmpl.Ext)
					if effPol != nil {
						nextPol := *effPol
						curIdx := effPol.OccurrenceIndex
						if curIdx <= 0 {
							curIdx = 1
						}
						nextPol.OccurrenceIndex = curIdx + 1
						nextPol.NominalDate = nextNom
						nextExt = withRecurrencePolicyExt(nextExt, &nextPol)
					}
					nt := Task{
						ID:            nextID,
						ListID:        listID,
						ParentID:      parentID,
						Title:         tmpl.Title,
						Notes:         tmpl.Notes,
						Status:        "todo",
						Priority:      tmpl.Priority,
						SortKey:       tmpl.SortKey,
						StartDate:     tmpl.StartDate,
						DueDate:       &nextDue,
						DueTime:       tmpl.DueTime,
						Timezone:      tmpl.Timezone,
						IsTemplate:    false,
						SeriesID:      &seriesID,
						OccurrenceKey: &nextKey,
						Ext:           nextExt,
					}
					nextTask = &nt
					changes = append(changes, taskFieldChanges(nt)...)
				}
			}
		}

		return e.applyLocalFieldChanges(tx, changes)
	})
	return nextTask, err
}

// CreateTag creates a new tag.
func (e *Engine) CreateTag(tag Tag) (Tag, error) {
	if tag.ID == "" {
		tag.ID = protocol.NewEntityID()
	}
	changes := []localFieldChange{
		{protocol.EntityTag, tag.ID, "name", tag.Name},
		{protocol.EntityTag, tag.ID, protocol.FieldDeleted, false},
	}
	if tag.Color != nil {
		changes = append(changes, localFieldChange{protocol.EntityTag, tag.ID, "color", *tag.Color})
	}
	for k, v := range tag.Ext {
		changes = append(changes, localFieldChange{protocol.EntityTag, tag.ID, protocol.ExtPrefix + k, v})
	}
	err := e.withTx(func(tx *sql.Tx) error { return e.applyLocalFieldChanges(tx, changes) })
	return tag, err
}

// AddTaskTag associates a tag with a task.
func (e *Engine) AddTaskTag(taskID, tagID string) (TaskTag, error) {
	id := protocol.TaskTagID(taskID, tagID)
	tt := TaskTag{ID: id, TaskID: taskID, TagID: tagID}
	changes := []localFieldChange{
		{protocol.EntityTaskTag, id, "task_id", taskID},
		{protocol.EntityTaskTag, id, "tag_id", tagID},
		{protocol.EntityTaskTag, id, protocol.FieldDeleted, false},
	}
	err := e.withTx(func(tx *sql.Tx) error { return e.applyLocalFieldChanges(tx, changes) })
	return tt, err
}

// RemoveTaskTag soft-deletes a task-tag association.
func (e *Engine) RemoveTaskTag(taskID, tagID string) error {
	id := protocol.TaskTagID(taskID, tagID)
	return e.DeleteEntity(protocol.EntityTaskTag, id)
}

// CreateAttachment registers an attachment metadata record for a task.
func (e *Engine) CreateAttachment(att Attachment) (Attachment, error) {
	if att.ID == "" {
		att.ID = protocol.NewEntityID()
	}
	if att.SortKey == "" {
		att.SortKey = protocol.InitialKey()
	}
	if att.MimeType == "" {
		att.MimeType = "application/octet-stream"
	}
	changes := []localFieldChange{
		{protocol.EntityAttachment, att.ID, "task_id", att.TaskID},
		{protocol.EntityAttachment, att.ID, "blob_sha256", att.BlobSHA256},
		{protocol.EntityAttachment, att.ID, "cipher_sha256", att.CipherSHA256},
		{protocol.EntityAttachment, att.ID, "file_name", att.FileName},
		{protocol.EntityAttachment, att.ID, "mime_type", att.MimeType},
		{protocol.EntityAttachment, att.ID, "size_bytes", att.SizeBytes},
		{protocol.EntityAttachment, att.ID, "sort_key", att.SortKey},
		{protocol.EntityAttachment, att.ID, protocol.FieldDeleted, false},
	}
	err := e.withTx(func(tx *sql.Tx) error { return e.applyLocalFieldChanges(tx, changes) })
	return att, err
}

func marshalExdatesJSON(exdates []string) (string, error) {
	if len(exdates) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(exdates)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CreateEvent creates a calendar event (first-class entity separate from tasks).
func (e *Engine) CreateEvent(ev Event) (Event, error) {
	if ev.ID == "" {
		ev.ID = protocol.NewEntityID()
	}
	if ev.Status == "" {
		ev.Status = "confirmed"
	}
	exdatesJSON, err := marshalExdatesJSON(ev.Exdates)
	if err != nil {
		return ev, err
	}
	changes := []localFieldChange{
		{protocol.EntityEvent, ev.ID, "title", ev.Title},
		{protocol.EntityEvent, ev.ID, "notes", ev.Notes},
		{protocol.EntityEvent, ev.ID, "is_all_day", ev.IsAllDay},
		{protocol.EntityEvent, ev.ID, "start_at", ev.StartAt},
		{protocol.EntityEvent, ev.ID, "end_at", ev.EndAt},
		{protocol.EntityEvent, ev.ID, "status", ev.Status},
		{protocol.EntityEvent, ev.ID, "exdates_json", exdatesJSON},
		{protocol.EntityEvent, ev.ID, protocol.FieldDeleted, false},
	}
	if ev.CalendarID != nil {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, "calendar_id", *ev.CalendarID})
	}
	if ev.Location != nil {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, "location", *ev.Location})
	}
	if ev.URL != nil {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, "url", *ev.URL})
	}
	if ev.Timezone != nil {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, "timezone", *ev.Timezone})
	}
	if ev.Color != nil {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, "color", *ev.Color})
	}
	if ev.RRule != nil {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, "rrule", *ev.RRule})
	}
	if ev.SeriesID != nil {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, "series_id", *ev.SeriesID})
	}
	if ev.OriginalStartAt != nil {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, "original_start_at", *ev.OriginalStartAt})
	}
	for k, v := range ev.Ext {
		changes = append(changes, localFieldChange{protocol.EntityEvent, ev.ID, protocol.ExtPrefix + k, v})
	}
	err = e.withTx(func(tx *sql.Tx) error { return e.applyLocalFieldChanges(tx, changes) })
	return ev, err
}

// ExcludeEventOccurrence atomically appends occurrenceStartAt to a recurring event's exdates_json
// and soft-deletes any matching active exception row for that occurrence.
func (e *Engine) ExcludeEventOccurrence(seriesEventID, occurrenceStartAt string) error {
	if seriesEventID == "" || occurrenceStartAt == "" {
		return fmt.Errorf("seriesEventID and occurrenceStartAt are required")
	}
	return e.withTx(func(tx *sql.Tx) error {
		ev, err := scanEvent(tx.QueryRow(`SELECT `+eventSelectCols+` FROM events WHERE id = ?`, seriesEventID))
		if err != nil {
			return err
		}
		found := false
		for _, d := range ev.Exdates {
			if d == occurrenceStartAt {
				found = true
				break
			}
		}
		if !found {
			ev.Exdates = append(ev.Exdates, occurrenceStartAt)
		}
		exdatesJSON, err := marshalExdatesJSON(ev.Exdates)
		if err != nil {
			return err
		}
		changes := []localFieldChange{
			{protocol.EntityEvent, seriesEventID, "exdates_json", exdatesJSON},
		}

		rows, err := tx.Query(
			`SELECT id FROM events WHERE series_id = ? AND original_start_at = ? AND deleted = 0`,
			seriesEventID, occurrenceStartAt,
		)
		if err != nil {
			return err
		}
		var exIDs []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return err
			}
			exIDs = append(exIDs, id)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, exID := range exIDs {
			changes = append(changes, localFieldChange{protocol.EntityEvent, exID, protocol.FieldDeleted, true})
		}

		return e.applyLocalFieldChanges(tx, changes)
	})
}

// RestoreEventOccurrence removes occurrenceStartAt from a recurring event's exdates_json.
func (e *Engine) RestoreEventOccurrence(seriesEventID, occurrenceStartAt string) error {
	if seriesEventID == "" || occurrenceStartAt == "" {
		return fmt.Errorf("seriesEventID and occurrenceStartAt are required")
	}
	return e.withTx(func(tx *sql.Tx) error {
		ev, err := scanEvent(tx.QueryRow(`SELECT `+eventSelectCols+` FROM events WHERE id = ?`, seriesEventID))
		if err != nil {
			return err
		}
		filtered := make([]string, 0, len(ev.Exdates))
		for _, d := range ev.Exdates {
			if d != occurrenceStartAt {
				filtered = append(filtered, d)
			}
		}
		exdatesJSON, err := marshalExdatesJSON(filtered)
		if err != nil {
			return err
		}
		return e.applyLocalFieldChanges(tx, []localFieldChange{
			{protocol.EntityEvent, seriesEventID, "exdates_json", exdatesJSON},
		})
	})
}

// CreateOrUpdateEventException atomically creates or updates a single-occurrence exception event
// linked to seriesEventID via series_id and original_start_at.
func (e *Engine) CreateOrUpdateEventException(seriesEventID, originalStartAt string, override Event) (Event, error) {
	if seriesEventID == "" || originalStartAt == "" {
		return Event{}, fmt.Errorf("seriesEventID and originalStartAt are required")
	}
	if override.StartAt == "" || override.EndAt == "" {
		return Event{}, fmt.Errorf("override StartAt and EndAt are required")
	}

	err := e.withTx(func(tx *sql.Tx) error {
		tmpl, err := scanEvent(tx.QueryRow(`SELECT `+eventSelectCols+` FROM events WHERE id = ?`, seriesEventID))
		if err != nil {
			return err
		}

		existing, findErr := scanEvent(tx.QueryRow(
			`SELECT `+eventSelectCols+` FROM events
			 WHERE series_id = ? AND original_start_at = ?
			 ORDER BY deleted ASC, id ASC LIMIT 1`,
			seriesEventID, originalStartAt,
		))
		if findErr == nil {
			override.ID = existing.ID
		} else if findErr != sql.ErrNoRows {
			return findErr
		} else if override.ID == "" {
			override.ID = protocol.NewEntityID()
		}

		if override.Title == "" {
			override.Title = tmpl.Title
		}
		if override.Status == "" {
			if tmpl.Status != "" {
				override.Status = tmpl.Status
			} else {
				override.Status = "confirmed"
			}
		}
		if override.CalendarID == nil {
			override.CalendarID = tmpl.CalendarID
		}
		if override.Timezone == nil {
			override.Timezone = tmpl.Timezone
		}
		if override.Color == nil {
			override.Color = tmpl.Color
		}
		if override.Location == nil {
			override.Location = tmpl.Location
		}
		if override.URL == nil {
			override.URL = tmpl.URL
		}

		sid := seriesEventID
		orig := originalStartAt
		override.SeriesID = &sid
		override.OriginalStartAt = &orig
		override.RRule = nil
		override.Exdates = nil
		override.Deleted = false

		changes := []localFieldChange{
			{protocol.EntityEvent, override.ID, "title", override.Title},
			{protocol.EntityEvent, override.ID, "notes", override.Notes},
			{protocol.EntityEvent, override.ID, "is_all_day", override.IsAllDay},
			{protocol.EntityEvent, override.ID, "start_at", override.StartAt},
			{protocol.EntityEvent, override.ID, "end_at", override.EndAt},
			{protocol.EntityEvent, override.ID, "status", override.Status},
			{protocol.EntityEvent, override.ID, "exdates_json", "[]"},
			{protocol.EntityEvent, override.ID, "rrule", nil},
			{protocol.EntityEvent, override.ID, "series_id", sid},
			{protocol.EntityEvent, override.ID, "original_start_at", orig},
			{protocol.EntityEvent, override.ID, protocol.FieldDeleted, false},
		}

		nullableStr := func(field string, ptr *string) {
			if ptr != nil {
				changes = append(changes, localFieldChange{protocol.EntityEvent, override.ID, field, *ptr})
			} else {
				changes = append(changes, localFieldChange{protocol.EntityEvent, override.ID, field, nil})
			}
		}
		nullableStr("calendar_id", override.CalendarID)
		nullableStr("location", override.Location)
		nullableStr("url", override.URL)
		nullableStr("timezone", override.Timezone)
		nullableStr("color", override.Color)

		for k, v := range override.Ext {
			changes = append(changes, localFieldChange{protocol.EntityEvent, override.ID, protocol.ExtPrefix + k, v})
		}

		// Ensure originalStartAt is not suppressed in tmpl.Exdates when overridden cleanly.
		filteredEx := make([]string, 0, len(tmpl.Exdates))
		removedEx := false
		for _, d := range tmpl.Exdates {
			if d == originalStartAt {
				removedEx = true
				continue
			}
			filteredEx = append(filteredEx, d)
		}
		if removedEx {
			exJSON, err := marshalExdatesJSON(filteredEx)
			if err != nil {
				return err
			}
			changes = append(changes, localFieldChange{protocol.EntityEvent, seriesEventID, "exdates_json", exJSON})
		}

		return e.applyLocalFieldChanges(tx, changes)
	})
	return override, err
}

// CreateTimeBlock creates a scheduled time-block linked to a task.
func (e *Engine) CreateTimeBlock(tb TimeBlock) (TimeBlock, error) {
	if tb.ID == "" {
		tb.ID = protocol.NewEntityID()
	}
	changes := []localFieldChange{
		{protocol.EntityTimeBlock, tb.ID, "task_id", tb.TaskID},
		{protocol.EntityTimeBlock, tb.ID, "start_at", tb.StartAt},
		{protocol.EntityTimeBlock, tb.ID, "end_at", tb.EndAt},
		{protocol.EntityTimeBlock, tb.ID, protocol.FieldDeleted, false},
	}
	if tb.Timezone != nil {
		changes = append(changes, localFieldChange{protocol.EntityTimeBlock, tb.ID, "timezone", *tb.Timezone})
	}
	if tb.Notes != nil {
		changes = append(changes, localFieldChange{protocol.EntityTimeBlock, tb.ID, "notes", *tb.Notes})
	}
	for k, v := range tb.Ext {
		changes = append(changes, localFieldChange{protocol.EntityTimeBlock, tb.ID, protocol.ExtPrefix + k, v})
	}
	err := e.withTx(func(tx *sql.Tx) error { return e.applyLocalFieldChanges(tx, changes) })
	return tb, err
}

// CreateCalendarSubscription registers a synchronized external ICS feed configuration.
func (e *Engine) CreateCalendarSubscription(sub CalendarSubscription) (CalendarSubscription, error) {
	if sub.ID == "" {
		sub.ID = protocol.NewEntityID()
	}
	if sub.SyncIntervalMinutes <= 0 {
		sub.SyncIntervalMinutes = 720
	}
	if sub.SortKey == "" {
		sub.SortKey = protocol.InitialKey()
	}
	changes := []localFieldChange{
		{protocol.EntityCalendarSubscription, sub.ID, "title", sub.Title},
		{protocol.EntityCalendarSubscription, sub.ID, "url", sub.URL},
		{protocol.EntityCalendarSubscription, sub.ID, "sync_interval_minutes", sub.SyncIntervalMinutes},
		{protocol.EntityCalendarSubscription, sub.ID, "enabled", sub.Enabled},
		{protocol.EntityCalendarSubscription, sub.ID, "sort_key", sub.SortKey},
		{protocol.EntityCalendarSubscription, sub.ID, protocol.FieldDeleted, false},
	}
	if sub.Color != nil {
		changes = append(changes, localFieldChange{protocol.EntityCalendarSubscription, sub.ID, "color", *sub.Color})
	}
	for k, v := range sub.Ext {
		changes = append(changes, localFieldChange{protocol.EntityCalendarSubscription, sub.ID, protocol.ExtPrefix + k, v})
	}
	err := e.withTx(func(tx *sql.Tx) error { return e.applyLocalFieldChanges(tx, changes) })
	return sub, err
}

// SetExtension sets a namespaced extension key ext.<namespace>.<key> on any extensible entity.
func (e *Engine) SetExtension(entityType, entityID, namespace, key string, value any) error {
	field := protocol.ExtPrefix + namespace + "." + key
	if err := protocol.ValidateExtField(field); err != nil {
		return err
	}
	return e.withTx(func(tx *sql.Tx) error {
		return e.applyLocalFieldChanges(tx, []localFieldChange{{
			EntityType: entityType,
			EntityID:   entityID,
			Field:      field,
			Value:      value,
		}})
	})
}

// DeleteEntity soft-deletes any entity by emitting _deleted = true.
func (e *Engine) DeleteEntity(entityType, entityID string) error {
	return e.withTx(func(tx *sql.Tx) error {
		return e.applyLocalFieldChanges(tx, []localFieldChange{{
			EntityType: entityType,
			EntityID:   entityID,
			Field:      protocol.FieldDeleted,
			Value:      true,
		}})
	})
}

// RestoreEntity explicitly resurrects a soft-deleted entity by emitting _deleted = false.
func (e *Engine) RestoreEntity(entityType, entityID string) error {
	return e.withTx(func(tx *sql.Tx) error {
		return e.applyLocalFieldChanges(tx, []localFieldChange{{
			EntityType: entityType,
			EntityID:   entityID,
			Field:      protocol.FieldDeleted,
			Value:      false,
		}})
	})
}
