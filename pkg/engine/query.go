package engine

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

func parseExtJSON(extStr string) map[string]json.RawMessage {
	if extStr == "" || extStr == "{}" {
		return nil
	}
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(extStr), &m); err != nil || len(m) == 0 {
		return nil
	}
	return m
}

func nsPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTask(s rowScanner) (Task, error) {
	var t Task
	var listID, parentID, startDate, dueDate, dueTime, timezone, completedAt, seriesID, occKey, rrule, rruleMode sql.NullString
	var isTemplate, deleted int64
	var extStr string
	err := s.Scan(
		&t.ID, &listID, &parentID, &t.Title, &t.Notes, &t.Status, &t.Priority, &t.SortKey,
		&startDate, &dueDate, &dueTime, &timezone, &completedAt,
		&isTemplate, &seriesID, &occKey, &rrule, &rruleMode, &extStr, &deleted,
	)
	if err != nil {
		return t, err
	}
	t.ListID = nsPtr(listID)
	t.ParentID = nsPtr(parentID)
	t.StartDate = nsPtr(startDate)
	t.DueDate = nsPtr(dueDate)
	t.DueTime = nsPtr(dueTime)
	t.Timezone = nsPtr(timezone)
	t.CompletedAt = nsPtr(completedAt)
	t.IsTemplate = isTemplate != 0
	t.SeriesID = nsPtr(seriesID)
	t.OccurrenceKey = nsPtr(occKey)
	t.RRule = nsPtr(rrule)
	t.RRuleMode = nsPtr(rruleMode)
	t.Ext = parseExtJSON(extStr)
	t.Deleted = deleted != 0
	return t, nil
}

const taskSelectCols = `id, list_id, parent_id, title, notes, status, priority, sort_key,
	start_date, due_date, due_time, timezone, completed_at,
	is_template, series_id, occurrence_key, rrule, rrule_mode, ext_json, deleted`

func getTaskTx(tx *sql.Tx, id string) (Task, error) {
	return scanTask(tx.QueryRow(`SELECT `+taskSelectCols+` FROM tasks WHERE id = ?`, id))
}

func (e *Engine) GetTask(id string) (Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return scanTask(e.db.QueryRow(`SELECT `+taskSelectCols+` FROM tasks WHERE id = ?`, id))
}

func (e *Engine) GetList(id string) (List, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var l List
	var icon, color sql.NullString
	var archived, deleted int64
	var extStr string
	err := e.db.QueryRow(
		`SELECT id, title, icon, color, sort_key, archived, kind, ext_json, deleted FROM lists WHERE id = ?`, id,
	).Scan(&l.ID, &l.Title, &icon, &color, &l.SortKey, &archived, &l.Kind, &extStr, &deleted)
	l.Icon = nsPtr(icon)
	l.Color = nsPtr(color)
	l.Archived = archived != 0
	l.Ext = parseExtJSON(extStr)
	l.Deleted = deleted != 0
	return l, err
}

func (e *Engine) ListLists() ([]List, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(`SELECT id, title, icon, color, sort_key, archived, kind, ext_json, deleted FROM lists WHERE deleted = 0 ORDER BY sort_key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []List
	for rows.Next() {
		var l List
		var icon, color sql.NullString
		var archived, deleted int64
		var extStr string
		if err := rows.Scan(&l.ID, &l.Title, &icon, &color, &l.SortKey, &archived, &l.Kind, &extStr, &deleted); err != nil {
			return nil, err
		}
		l.Icon = nsPtr(icon)
		l.Color = nsPtr(color)
		l.Archived = archived != 0
		l.Ext = parseExtJSON(extStr)
		l.Deleted = deleted != 0
		out = append(out, l)
	}
	return out, rows.Err()
}

func (e *Engine) queryTasks(query string, args ...any) ([]Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (e *Engine) GetInboxTasks() ([]Task, error) {
	return e.queryTasks(`SELECT ` + taskSelectCols + ` FROM tasks WHERE deleted = 0 AND is_template = 0 AND list_id IS NULL ORDER BY sort_key ASC`)
}

func (e *Engine) GetTasksByList(listID string) ([]Task, error) {
	return e.queryTasks(`SELECT `+taskSelectCols+` FROM tasks WHERE deleted = 0 AND is_template = 0 AND list_id = ? ORDER BY sort_key ASC`, listID)
}

func (e *Engine) GetSubtasks(parentID string) ([]Task, error) {
	return e.queryTasks(`SELECT `+taskSelectCols+` FROM tasks WHERE deleted = 0 AND parent_id = ? ORDER BY sort_key ASC`, parentID)
}

// GetTodayTasks returns active tasks due or started on or before localDate (YYYY-MM-DD).
func (e *Engine) GetTodayTasks(localDate string) ([]Task, error) {
	return e.queryTasks(
		`SELECT `+taskSelectCols+` FROM tasks
		 WHERE deleted = 0 AND is_template = 0 AND status IN ('todo', 'doing')
		   AND ((due_date IS NOT NULL AND due_date <= ?) OR (start_date IS NOT NULL AND start_date <= ?))
		 ORDER BY COALESCE(due_date, start_date) ASC, priority DESC, sort_key ASC`, localDate, localDate,
	)
}

// GetMyDayTasks returns active tasks explicitly scheduled for localDate (due_date == localDate OR start_date == localDate).
func (e *Engine) GetMyDayTasks(localDate string) ([]Task, error) {
	return e.queryTasks(
		`SELECT `+taskSelectCols+` FROM tasks
		 WHERE deleted = 0 AND is_template = 0 AND status IN ('todo', 'doing')
		   AND (due_date = ? OR start_date = ?)
		 ORDER BY priority DESC, sort_key ASC`, localDate, localDate,
	)
}

func taskDateStr(ptr *string) string {
	if ptr == nil {
		return ""
	}
	return strings.TrimSpace(*ptr)
}

func minNonEmptyDate(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	if a < b {
		return a
	}
	return b
}

func sortSuggestionTasks(items []Task, byDate bool) {
	sort.Slice(items, func(i, j int) bool {
		if byDate {
			da := minNonEmptyDate(taskDateStr(items[i].DueDate), taskDateStr(items[i].StartDate))
			db := minNonEmptyDate(taskDateStr(items[j].DueDate), taskDateStr(items[j].StartDate))
			if da != db {
				return da < db
			}
		}
		if items[i].Priority != items[j].Priority {
			return items[i].Priority > items[j].Priority
		}
		if items[i].SortKey != items[j].SortKey {
			return items[i].SortKey < items[j].SortKey
		}
		return items[i].ID < items[j].ID
	})
}

// GetTodaySuggestions returns active non-template tasks not currently in My Day for localDate,
// partitioned cleanly into mutually exclusive Overdue, NoDate, and Upcoming buckets.
func (e *Engine) GetTodaySuggestions(localDate string) (*TodaySuggestions, error) {
	candidates, err := e.queryTasks(
		`SELECT `+taskSelectCols+` FROM tasks
		 WHERE deleted = 0 AND is_template = 0 AND status IN ('todo', 'doing')
		   AND (due_date IS NULL OR due_date != ?)
		   AND (start_date IS NULL OR start_date != ?)`,
		localDate, localDate,
	)
	if err != nil {
		return nil, err
	}

	res := &TodaySuggestions{}
	for _, t := range candidates {
		due := taskDateStr(t.DueDate)
		start := taskDateStr(t.StartDate)
		if (due != "" && due < localDate) || (start != "" && start < localDate) {
			res.Overdue = append(res.Overdue, t)
		} else if due == "" && start == "" {
			res.NoDate = append(res.NoDate, t)
		} else {
			res.Upcoming = append(res.Upcoming, t)
		}
	}
	sortSuggestionTasks(res.Overdue, true)
	sortSuggestionTasks(res.NoDate, false)
	sortSuggestionTasks(res.Upcoming, true)
	return res, nil
}

// GetAllActiveTasks returns all non-deleted, non-template tasks in todo/doing status.
func (e *Engine) GetAllActiveTasks() ([]Task, error) {
	return e.queryTasks(
		`SELECT ` + taskSelectCols + ` FROM tasks
		 WHERE deleted = 0 AND is_template = 0 AND status IN ('todo', 'doing')
		 ORDER BY sort_key ASC`,
	)
}

// GetAllNonDeletedTasks returns all non-deleted, non-template tasks across all statuses.
func (e *Engine) GetAllNonDeletedTasks() ([]Task, error) {
	return e.queryTasks(
		`SELECT ` + taskSelectCols + ` FROM tasks
		 WHERE deleted = 0 AND is_template = 0
		 ORDER BY sort_key ASC, id ASC`,
	)
}

// GetAllTaskDependencies returns all active (non-deleted) explicit task dependency edges.
func (e *Engine) GetAllTaskDependencies() ([]TaskDependency, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT id, task_id, depends_on_id, deleted
		 FROM task_dependencies
		 WHERE deleted = 0
		 ORDER BY id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskDependency
	for rows.Next() {
		var d TaskDependency
		var del int64
		if err := rows.Scan(&d.ID, &d.TaskID, &d.DependsOnID, &del); err != nil {
			return nil, err
		}
		d.Deleted = del != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetTaskPrerequisites returns all non-deleted in-scope explicit prerequisite tasks for taskID.
func (e *Engine) GetTaskPrerequisites(taskID string) ([]Task, error) {
	task, err := e.GetTask(taskID)
	if err != nil {
		return nil, err
	}
	raw, err := e.queryTasks(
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
	out := make([]Task, 0, len(raw))
	for _, dep := range raw {
		if TasksShareDependencyScope(task, dep) {
			out = append(out, dep)
		}
	}
	return out, nil
}

// GetTaskDependents returns all non-deleted in-scope tasks explicitly waiting on taskID.
func (e *Engine) GetTaskDependents(taskID string) ([]Task, error) {
	task, err := e.GetTask(taskID)
	if err != nil {
		return nil, err
	}
	raw, err := e.queryTasks(
		`SELECT t.id, t.list_id, t.parent_id, t.title, t.notes, t.status, t.priority, t.sort_key,
		        t.start_date, t.due_date, t.due_time, t.timezone, t.completed_at,
		        t.is_template, t.series_id, t.occurrence_key, t.rrule, t.rrule_mode, t.ext_json, t.deleted
		 FROM tasks t
		 INNER JOIN task_dependencies d ON d.task_id = t.id
		 WHERE d.depends_on_id = ? AND d.deleted = 0 AND t.deleted = 0
		 ORDER BY t.sort_key ASC, t.id ASC`, taskID,
	)
	if err != nil {
		return nil, err
	}
	out := make([]Task, 0, len(raw))
	for _, dep := range raw {
		if TasksShareDependencyScope(dep, task) {
			out = append(out, dep)
		}
	}
	return out, nil
}

// GetEffectiveBlockers returns all currently unresolved (todo/doing) direct prerequisites
// blocking taskID (both explicit task_dependencies and sequential sibling predecessor).
func (e *Engine) GetEffectiveBlockers(taskID string) ([]Task, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	return effectiveBlockersTx(tx, taskID, nil)
}

// GetCompletedTasks returns recently done or canceled tasks.
func (e *Engine) GetCompletedTasks(limit int) ([]Task, error) {
	if limit <= 0 {
		limit = 200
	}
	return e.queryTasks(
		`SELECT `+taskSelectCols+` FROM tasks
		 WHERE deleted = 0 AND is_template = 0 AND status IN ('done', 'canceled')
		 ORDER BY completed_at DESC, sort_key ASC LIMIT ?`, limit,
	)
}

// SearchTasks performs a case-insensitive substring search over task title and notes.
func (e *Engine) SearchTasks(query string) ([]Task, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return e.GetAllActiveTasks()
	}
	pat := "%" + strings.ToLower(q) + "%"
	return e.queryTasks(
		`SELECT `+taskSelectCols+` FROM tasks
		 WHERE deleted = 0 AND is_template = 0
		   AND (LOWER(title) LIKE ? OR LOWER(notes) LIKE ?)
		 ORDER BY status ASC, sort_key ASC`, pat, pat,
	)
}

// ListTags returns all non-deleted tags sorted by name.
func (e *Engine) ListTags() ([]Tag, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT id, name, color, ext_json, deleted FROM tags WHERE deleted = 0 ORDER BY name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tag
	for rows.Next() {
		var tag Tag
		var color sql.NullString
		var extStr string
		var deleted int64
		if err := rows.Scan(&tag.ID, &tag.Name, &color, &extStr, &deleted); err != nil {
			return nil, err
		}
		tag.Color = nsPtr(color)
		tag.Ext = parseExtJSON(extStr)
		tag.Deleted = deleted != 0
		out = append(out, tag)
	}
	return out, rows.Err()
}

// GetTasksByTag returns all non-deleted, non-template tasks tagged with tagID.
func (e *Engine) GetTasksByTag(tagID string) ([]Task, error) {
	return e.queryTasks(
		`SELECT t.id, t.list_id, t.parent_id, t.title, t.notes, t.status, t.priority, t.sort_key,
		        t.start_date, t.due_date, t.due_time, t.timezone, t.completed_at,
		        t.is_template, t.series_id, t.occurrence_key, t.rrule, t.rrule_mode, t.ext_json, t.deleted
		 FROM tasks t
		 INNER JOIN task_tags tt ON tt.task_id = t.id
		 WHERE tt.tag_id = ? AND tt.deleted = 0 AND t.deleted = 0 AND t.is_template = 0
		 ORDER BY t.status ASC, t.sort_key ASC`, tagID,
	)
}

func (e *Engine) GetTagsForTask(taskID string) ([]Tag, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT t.id, t.name, t.color, t.ext_json, t.deleted
		 FROM tags t
		 INNER JOIN task_tags tt ON tt.tag_id = t.id
		 WHERE tt.task_id = ? AND tt.deleted = 0 AND t.deleted = 0
		 ORDER BY t.name ASC`, taskID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tag
	for rows.Next() {
		var tag Tag
		var color sql.NullString
		var extStr string
		var deleted int64
		if err := rows.Scan(&tag.ID, &tag.Name, &color, &extStr, &deleted); err != nil {
			return nil, err
		}
		tag.Color = nsPtr(color)
		tag.Ext = parseExtJSON(extStr)
		tag.Deleted = deleted != 0
		out = append(out, tag)
	}
	return out, rows.Err()
}

// GetAllTaskTagMap returns all active tags grouped by task_id in a single SQL query.
func (e *Engine) GetAllTaskTagMap() (map[string][]Tag, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT tt.task_id, t.id, t.name, t.color, t.ext_json, t.deleted
		 FROM task_tags tt
		 INNER JOIN tags t ON t.id = tt.tag_id
		 WHERE tt.deleted = 0 AND t.deleted = 0
		 ORDER BY tt.task_id ASC, t.name ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]Tag)
	for rows.Next() {
		var taskID string
		var tag Tag
		var color sql.NullString
		var extStr string
		var deleted int64
		if err := rows.Scan(&taskID, &tag.ID, &tag.Name, &color, &extStr, &deleted); err != nil {
			return nil, err
		}
		tag.Color = nsPtr(color)
		tag.Ext = parseExtJSON(extStr)
		tag.Deleted = deleted != 0
		out[taskID] = append(out[taskID], tag)
	}
	return out, rows.Err()
}

func (e *Engine) GetAttachmentsForTask(taskID string) ([]Attachment, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT id, task_id, blob_sha256, cipher_sha256, file_name, mime_type, size_bytes, sort_key, deleted
		 FROM attachments WHERE task_id = ? AND deleted = 0 ORDER BY sort_key ASC`, taskID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Attachment
	for rows.Next() {
		var a Attachment
		var deleted int64
		if err := rows.Scan(&a.ID, &a.TaskID, &a.BlobSHA256, &a.CipherSHA256, &a.FileName, &a.MimeType, &a.SizeBytes, &a.SortKey, &deleted); err != nil {
			return nil, err
		}
		a.Deleted = deleted != 0
		out = append(out, a)
	}
	return out, rows.Err()
}

func scanEvent(s rowScanner) (Event, error) {
	var ev Event
	var calID, loc, url, tz, color, rrule, seriesID, origStart sql.NullString
	var isAllDay, deleted int64
	var exdatesStr, extStr string
	err := s.Scan(
		&ev.ID, &calID, &ev.Title, &ev.Notes, &loc, &url, &isAllDay,
		&ev.StartAt, &ev.EndAt, &tz, &ev.Status, &color, &rrule, &exdatesStr,
		&seriesID, &origStart, &extStr, &deleted,
	)
	if err != nil {
		return ev, err
	}
	ev.CalendarID = nsPtr(calID)
	ev.Location = nsPtr(loc)
	ev.URL = nsPtr(url)
	ev.IsAllDay = isAllDay != 0
	ev.Timezone = nsPtr(tz)
	ev.Color = nsPtr(color)
	ev.RRule = nsPtr(rrule)
	if exdatesStr != "" && exdatesStr != "[]" {
		_ = json.Unmarshal([]byte(exdatesStr), &ev.Exdates)
	}
	ev.SeriesID = nsPtr(seriesID)
	ev.OriginalStartAt = nsPtr(origStart)
	ev.Ext = parseExtJSON(extStr)
	ev.Deleted = deleted != 0
	return ev, nil
}

const eventSelectCols = `id, calendar_id, title, notes, location, url, is_all_day,
	start_at, end_at, timezone, status, color, rrule, exdates_json,
	series_id, original_start_at, ext_json, deleted`

func (e *Engine) GetEvent(id string) (Event, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return scanEvent(e.db.QueryRow(`SELECT `+eventSelectCols+` FROM events WHERE id = ?`, id))
}

func (e *Engine) GetCalendarSubscription(id string) (CalendarSubscription, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var sub CalendarSubscription
	var color sql.NullString
	var enabled, deleted int64
	var extStr string
	err := e.db.QueryRow(
		`SELECT id, title, url, color, sync_interval_minutes, enabled, sort_key, ext_json, deleted
		 FROM calendar_subscriptions WHERE id = ?`, id,
	).Scan(&sub.ID, &sub.Title, &sub.URL, &color, &sub.SyncIntervalMinutes, &enabled, &sub.SortKey, &extStr, &deleted)
	sub.Color = nsPtr(color)
	sub.Enabled = enabled != 0
	sub.Ext = parseExtJSON(extStr)
	sub.Deleted = deleted != 0
	return sub, err
}

// ListCalendarSubscriptions returns all non-deleted external ICS subscriptions.
func (e *Engine) ListCalendarSubscriptions() ([]CalendarSubscription, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT id, title, url, color, sync_interval_minutes, enabled, sort_key, ext_json, deleted
		 FROM calendar_subscriptions WHERE deleted = 0 ORDER BY sort_key ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CalendarSubscription
	for rows.Next() {
		var sub CalendarSubscription
		var color sql.NullString
		var enabled, deleted int64
		var extStr string
		if err := rows.Scan(&sub.ID, &sub.Title, &sub.URL, &color, &sub.SyncIntervalMinutes, &enabled, &sub.SortKey, &extStr, &deleted); err != nil {
			return nil, err
		}
		sub.Color = nsPtr(color)
		sub.Enabled = enabled != 0
		sub.Ext = parseExtJSON(extStr)
		sub.Deleted = deleted != 0
		out = append(out, sub)
	}
	return out, rows.Err()
}

// GetTimeBlocksForTask returns all active time-blocks scheduled for taskID.
func (e *Engine) GetTimeBlocksForTask(taskID string) ([]TimeBlock, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT id, task_id, start_at, end_at, timezone, notes, ext_json, deleted
		 FROM time_blocks WHERE deleted = 0 AND task_id = ? ORDER BY start_at ASC`, taskID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimeBlock
	for rows.Next() {
		var tb TimeBlock
		var tz, notes sql.NullString
		var extStr string
		var deleted int64
		if err := rows.Scan(&tb.ID, &tb.TaskID, &tb.StartAt, &tb.EndAt, &tz, &notes, &extStr, &deleted); err != nil {
			return nil, err
		}
		tb.Timezone = nsPtr(tz)
		tb.Notes = nsPtr(notes)
		tb.Ext = parseExtJSON(extStr)
		tb.Deleted = deleted != 0
		out = append(out, tb)
	}
	return out, rows.Err()
}

func calendarRangeDateBounds(rangeStart, rangeEnd time.Time) (startISO, endISO, startDate, endDate, allDayEndExclusive string) {
	startISO = rangeStart.UTC().Format(time.RFC3339)
	endISO = rangeEnd.UTC().Format(time.RFC3339)
	startDate = rangeStart.UTC().Format("2006-01-02")
	endUTC := rangeEnd.UTC()
	endDate = endUTC.Format("2006-01-02")
	allDayEndExclusive = endDate
	if endUTC.Hour() != 0 || endUTC.Minute() != 0 || endUTC.Second() != 0 || endUTC.Nanosecond() != 0 {
		allDayEndExclusive = endUTC.AddDate(0, 0, 1).Format("2006-01-02")
	}
	return startISO, endISO, startDate, endDate, allDayEndExclusive
}

func scanCachedSubEvents(rows *sql.Rows) ([]CachedSubEvent, error) {
	defer rows.Close()
	var out []CachedSubEvent
	for rows.Next() {
		var sev CachedSubEvent
		var loc, url sql.NullString
		var isAllDay int64
		if err := rows.Scan(
			&sev.SubscriptionID, &sev.UID, &sev.RecurrenceID, &sev.Title, &sev.Notes,
			&loc, &url, &isAllDay, &sev.StartAt, &sev.EndAt, &sev.FetchedAt,
		); err != nil {
			return nil, err
		}
		sev.Location = nsPtr(loc)
		sev.URL = nsPtr(url)
		sev.IsAllDay = isAllDay != 0
		out = append(out, sev)
	}
	return out, rows.Err()
}

// GetCalendarRange returns cleanly separated Events (expanded), TimeBlocks, DueTasks, and cached SubscriptionEvents.
func (e *Engine) GetCalendarRange(rangeStart, rangeEnd time.Time) (*CalendarRangeResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	res := &CalendarRangeResult{}
	startISO, endISO, startDate, endDate, allDayEndExclusive := calendarRangeDateBounds(rangeStart, rangeEnd)

	// 1. Non-recurring, non-exception events overlapping range
	rows, err := e.db.Query(
		`SELECT `+eventSelectCols+` FROM events
		 WHERE deleted = 0 AND rrule IS NULL AND series_id IS NULL
		   AND ((is_all_day = 0 AND start_at < ? AND end_at > ?)
		        OR (is_all_day = 1 AND start_at < ? AND end_at > ?))`,
		endISO, startISO, allDayEndExclusive, startDate,
	)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		occs, err := ExpandRecurringEvent(ev, rangeStart, rangeEnd, nil)
		if err == nil {
			res.Events = append(res.Events, occs...)
		}
	}
	_ = rows.Close()

	// 2. Recurring event templates + exceptions
	exRows, err := e.db.Query(`SELECT ` + eventSelectCols + ` FROM events WHERE series_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	exceptionsBySeries := map[string][]Event{}
	for exRows.Next() {
		ex, err := scanEvent(exRows)
		if err != nil {
			_ = exRows.Close()
			return nil, err
		}
		if ex.SeriesID != nil {
			exceptionsBySeries[*ex.SeriesID] = append(exceptionsBySeries[*ex.SeriesID], ex)
		}
	}
	_ = exRows.Close()

	recRows, err := e.db.Query(`SELECT ` + eventSelectCols + ` FROM events WHERE deleted = 0 AND rrule IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	for recRows.Next() {
		ev, err := scanEvent(recRows)
		if err != nil {
			_ = recRows.Close()
			return nil, err
		}
		occs, err := ExpandRecurringEvent(ev, rangeStart, rangeEnd, exceptionsBySeries[ev.ID])
		if err != nil {
			_ = recRows.Close()
			return nil, err
		}
		res.Events = append(res.Events, occs...)
	}
	_ = recRows.Close()

	// 3. TimeBlocks joined with tasks
	tbRows, err := e.db.Query(
		`SELECT tb.id, tb.task_id, tb.start_at, tb.end_at, tb.timezone, tb.notes, tb.ext_json, tb.deleted,
		        COALESCE(t.title, ''), COALESCE(t.status = 'done', 0)
		 FROM time_blocks tb
		 LEFT JOIN tasks t ON t.id = tb.task_id
		 WHERE tb.deleted = 0 AND tb.start_at < ? AND tb.end_at > ?
		 ORDER BY tb.start_at ASC`,
		endISO, startISO,
	)
	if err != nil {
		return nil, err
	}
	for tbRows.Next() {
		var tb TimeBlock
		var tz, notes sql.NullString
		var extStr string
		var deleted int64
		var taskTitle string
		var taskDone int64
		if err := tbRows.Scan(
			&tb.ID, &tb.TaskID, &tb.StartAt, &tb.EndAt, &tz, &notes, &extStr, &deleted,
			&taskTitle, &taskDone,
		); err != nil {
			_ = tbRows.Close()
			return nil, err
		}
		tb.Timezone = nsPtr(tz)
		tb.Notes = nsPtr(notes)
		tb.Ext = parseExtJSON(extStr)
		tb.Deleted = deleted != 0
		res.TimeBlocks = append(res.TimeBlocks, TimeBlockWithTask{
			TimeBlock: tb,
			TaskTitle: taskTitle,
			TaskDone:  taskDone != 0,
		})
	}
	_ = tbRows.Close()

	// 4. DueTasks within date range
	taskRows, err := e.db.Query(
		`SELECT `+taskSelectCols+` FROM tasks
		 WHERE deleted = 0 AND is_template = 0 AND due_date IS NOT NULL
		   AND due_date >= ? AND due_date <= ?
		 ORDER BY due_date ASC, sort_key ASC`,
		startDate, endDate,
	)
	if err != nil {
		return nil, err
	}
	for taskRows.Next() {
		t, err := scanTask(taskRows)
		if err != nil {
			_ = taskRows.Close()
			return nil, err
		}
		res.DueTasks = append(res.DueTasks, t)
	}
	_ = taskRows.Close()

	// 5. Subscription events cache (only enabled, non-deleted subscriptions)
	subRows, err := e.db.Query(
		`SELECT c.subscription_id, c.uid, c.recurrence_id, c.title, c.notes, c.location, c.url,
		        c.is_all_day, c.start_at, c.end_at, c.fetched_at
		 FROM subscription_events_cache c
		 INNER JOIN calendar_subscriptions s ON s.id = c.subscription_id
		 WHERE s.deleted = 0 AND s.enabled = 1
		   AND ((c.is_all_day = 0 AND c.start_at < ? AND c.end_at > ?)
		        OR (c.is_all_day = 1 AND c.start_at < ? AND c.end_at > ?))
		 ORDER BY c.start_at ASC`,
		endISO, startISO, allDayEndExclusive, startDate,
	)
	if err != nil {
		return nil, err
	}
	subEvents, err := scanCachedSubEvents(subRows)
	if err != nil {
		return nil, err
	}
	res.SubscriptionEvents = subEvents

	return res, nil
}

// GetSubscriptionEventsInRange returns read-only cached events for subscriptionID in [rangeStart, rangeEnd)
// even when enabled = 0, so solo-viewing a hidden subscription still displays its schedule.
func (e *Engine) GetSubscriptionEventsInRange(subscriptionID string, rangeStart, rangeEnd time.Time) ([]CachedSubEvent, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	startISO, endISO, startDate, _, allDayEndExclusive := calendarRangeDateBounds(rangeStart, rangeEnd)
	rows, err := e.db.Query(
		`SELECT c.subscription_id, c.uid, c.recurrence_id, c.title, c.notes, c.location, c.url,
		        c.is_all_day, c.start_at, c.end_at, c.fetched_at
		 FROM subscription_events_cache c
		 INNER JOIN calendar_subscriptions s ON s.id = c.subscription_id
		 WHERE s.deleted = 0 AND c.subscription_id = ?
		   AND ((c.is_all_day = 0 AND c.start_at < ? AND c.end_at > ?)
		        OR (c.is_all_day = 1 AND c.start_at < ? AND c.end_at > ?))
		 ORDER BY c.start_at ASC`,
		subscriptionID, endISO, startISO, allDayEndExclusive, startDate,
	)
	if err != nil {
		return nil, err
	}
	return scanCachedSubEvents(rows)
}

func scanConflicts(rows *sql.Rows) ([]ConflictCopy, error) {
	var out []ConflictCopy
	for rows.Next() {
		var c ConflictCopy
		var resolved int64
		if err := rows.Scan(&c.ID, &c.EntityType, &c.EntityID, &c.Field, &c.LosingValue, &c.LosingHLC, &c.WinningHLC, &c.CreatedAt, &resolved); err != nil {
			return nil, err
		}
		c.Resolved = resolved != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

func (e *Engine) GetUnresolvedConflicts(entityID string) ([]ConflictCopy, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT id, entity_type, entity_id, field, losing_value, losing_hlc, winning_hlc, created_at, resolved
		 FROM conflict_copies WHERE entity_id = ? AND resolved = 0 ORDER BY created_at ASC`, entityID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanConflicts(rows)
}

// GetAllUnresolvedConflicts returns all unresolved local conflict copies across all entities.
func (e *Engine) GetAllUnresolvedConflicts() ([]ConflictCopy, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.db.Query(
		`SELECT id, entity_type, entity_id, field, losing_value, losing_hlc, winning_hlc, created_at, resolved
		 FROM conflict_copies WHERE resolved = 0 ORDER BY created_at ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanConflicts(rows)
}

func (e *Engine) ResolveConflict(conflictID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.db.Exec(`UPDATE conflict_copies SET resolved = 1 WHERE id = ?`, conflictID)
	return err
}
