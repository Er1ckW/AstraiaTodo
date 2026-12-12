use std::cmp::Ordering;
use std::collections::HashMap;

use chrono::{DateTime, Duration, SecondsFormat, Timelike, Utc};
use rusqlite::{params, Row, Transaction};

use crate::error::Result;
use crate::fields::parse_ext_json;
use crate::models::{
    Attachment, CachedSubEvent, CalendarRangeResult, CalendarSubscription, ConflictCopy, Event,
    List, Tag, Task, TaskDependency, TimeBlock, TimeBlockWithTask, TodaySuggestions,
};
use crate::mutate::effective_blockers_tx;
use crate::rrule_util::expand_recurring_event;
use crate::Engine;

pub(crate) const TASK_SELECT_COLS: &str =
    "id, list_id, parent_id, title, notes, status, priority, sort_key,
     start_date, due_date, due_time, timezone, completed_at,
     is_template, series_id, occurrence_key, rrule, rrule_mode, ext_json, deleted";

pub(crate) const EVENT_SELECT_COLS: &str =
    "id, calendar_id, title, notes, location, url, is_all_day,
     start_at, end_at, timezone, status, color, rrule, exdates_json,
     series_id, original_start_at, ext_json, deleted";

pub(crate) fn scan_task(r: &Row<'_>) -> rusqlite::Result<Task> {
    let is_template: i64 = r.get(13)?;
    let ext_str: String = r.get(18)?;
    let deleted: i64 = r.get(19)?;
    Ok(Task {
        id: r.get(0)?,
        list_id: r.get(1)?,
        parent_id: r.get(2)?,
        title: r.get(3)?,
        notes: r.get(4)?,
        status: r.get(5)?,
        priority: r.get(6)?,
        sort_key: r.get(7)?,
        start_date: r.get(8)?,
        due_date: r.get(9)?,
        due_time: r.get(10)?,
        timezone: r.get(11)?,
        completed_at: r.get(12)?,
        is_template: is_template != 0,
        series_id: r.get(14)?,
        occurrence_key: r.get(15)?,
        rrule: r.get(16)?,
        rrule_mode: r.get(17)?,
        ext: parse_ext_json(&ext_str),
        deleted: deleted != 0,
    })
}

pub(crate) fn scan_event(r: &Row<'_>) -> rusqlite::Result<Event> {
    let is_all_day: i64 = r.get(6)?;
    let exdates_str: String = r.get(13)?;
    let ext_str: String = r.get(16)?;
    let deleted: i64 = r.get(17)?;
    let exdates: Vec<String> = if !exdates_str.is_empty() && exdates_str != "[]" {
        serde_json::from_str(&exdates_str).unwrap_or_default()
    } else {
        Vec::new()
    };
    Ok(Event {
        id: r.get(0)?,
        calendar_id: r.get(1)?,
        title: r.get(2)?,
        notes: r.get(3)?,
        location: r.get(4)?,
        url: r.get(5)?,
        is_all_day: is_all_day != 0,
        start_at: r.get(7)?,
        end_at: r.get(8)?,
        timezone: r.get(9)?,
        status: r.get(10)?,
        color: r.get(11)?,
        rrule: r.get(12)?,
        exdates,
        series_id: r.get(14)?,
        original_start_at: r.get(15)?,
        ext: parse_ext_json(&ext_str),
        deleted: deleted != 0,
    })
}

pub(crate) fn get_task_tx(tx: &Transaction<'_>, id: &str) -> Result<Task> {
    tx.query_row(
        &format!("SELECT {TASK_SELECT_COLS} FROM tasks WHERE id = ?1"),
        params![id],
        scan_task,
    )
    .map_err(Into::into)
}

fn scan_conflicts(stmt: &mut rusqlite::Statement<'_>, params_slice: &[&dyn rusqlite::ToSql]) -> Result<Vec<ConflictCopy>> {
    let rows = stmt
        .query_map(params_slice, |r| {
            let resolved: i64 = r.get(8)?;
            Ok(ConflictCopy {
                id: r.get(0)?,
                entity_type: r.get(1)?,
                entity_id: r.get(2)?,
                field: r.get(3)?,
                losing_value: r.get(4)?,
                losing_hlc: r.get(5)?,
                winning_hlc: r.get(6)?,
                created_at: r.get(7)?,
                resolved: resolved != 0,
            })
        })?
        .collect::<std::result::Result<Vec<_>, _>>()?;
    Ok(rows)
}

fn min_non_empty_date<'a>(a: &'a str, b: &'a str) -> &'a str {
    match (a.is_empty(), b.is_empty()) {
        (true, _) => b,
        (_, true) => a,
        (false, false) => if a < b { a } else { b },
    }
}

fn sort_suggestion_tasks(items: &mut [Task], by_date: bool) {
    items.sort_by(|a, b| {
        if by_date {
            let da = min_non_empty_date(
                a.due_date.as_deref().map(str::trim).unwrap_or(""),
                a.start_date.as_deref().map(str::trim).unwrap_or(""),
            );
            let db = min_non_empty_date(
                b.due_date.as_deref().map(str::trim).unwrap_or(""),
                b.start_date.as_deref().map(str::trim).unwrap_or(""),
            );
            let cmp = da.cmp(db);
            if cmp != Ordering::Equal {
                return cmp;
            }
        }
        b.priority
            .cmp(&a.priority)
            .then_with(|| a.sort_key.cmp(&b.sort_key))
            .then_with(|| a.id.cmp(&b.id))
    });
}

impl Engine {
    pub fn get_task(&self, id: &str) -> Result<Task> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        inner
            .conn
            .query_row(
                &format!("SELECT {TASK_SELECT_COLS} FROM tasks WHERE id = ?1"),
                params![id],
                scan_task,
            )
            .map_err(Into::into)
    }

    pub fn get_list(&self, id: &str) -> Result<List> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        inner
            .conn
            .query_row(
                "SELECT id, title, icon, color, sort_key, archived, kind, ext_json, deleted FROM lists WHERE id = ?1",
                params![id],
                |r| {
                    let archived: i64 = r.get(5)?;
                    let ext_str: String = r.get(7)?;
                    let deleted: i64 = r.get(8)?;
                    Ok(List {
                        id: r.get(0)?,
                        title: r.get(1)?,
                        icon: r.get(2)?,
                        color: r.get(3)?,
                        sort_key: r.get(4)?,
                        archived: archived != 0,
                        kind: r.get(6)?,
                        ext: parse_ext_json(&ext_str),
                        deleted: deleted != 0,
                    })
                },
            )
            .map_err(Into::into)
    }

    pub fn list_lists(&self) -> Result<Vec<List>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(
            "SELECT id, title, icon, color, sort_key, archived, kind, ext_json, deleted FROM lists WHERE deleted = 0 ORDER BY sort_key ASC",
        )?;
        let rows = stmt
            .query_map([], |r| {
                let archived: i64 = r.get(5)?;
                let ext_str: String = r.get(7)?;
                let deleted: i64 = r.get(8)?;
                Ok(List {
                    id: r.get(0)?,
                    title: r.get(1)?,
                    icon: r.get(2)?,
                    color: r.get(3)?,
                    sort_key: r.get(4)?,
                    archived: archived != 0,
                    kind: r.get(6)?,
                    ext: parse_ext_json(&ext_str),
                    deleted: deleted != 0,
                })
            })?
            .collect::<std::result::Result<Vec<_>, _>>()?;
        Ok(rows)
    }

    fn query_tasks_with_params(
        &self,
        sql: &str,
        params_slice: &[&dyn rusqlite::ToSql],
    ) -> Result<Vec<Task>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(sql)?;
        let rows = stmt
            .query_map(params_slice, scan_task)?
            .collect::<std::result::Result<Vec<_>, _>>()?;
        Ok(rows)
    }

    pub fn get_inbox_tasks(&self) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            &format!("SELECT {TASK_SELECT_COLS} FROM tasks WHERE deleted = 0 AND is_template = 0 AND list_id IS NULL ORDER BY sort_key ASC"),
            &[],
        )
    }

    pub fn get_tasks_by_list(&self, list_id: &str) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            &format!("SELECT {TASK_SELECT_COLS} FROM tasks WHERE deleted = 0 AND is_template = 0 AND list_id = ?1 ORDER BY sort_key ASC"),
            &[&list_id],
        )
    }

    pub fn get_subtasks(&self, parent_id: &str) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            &format!("SELECT {TASK_SELECT_COLS} FROM tasks WHERE deleted = 0 AND parent_id = ?1 ORDER BY sort_key ASC"),
            &[&parent_id],
        )
    }

    pub fn get_today_tasks(&self, local_date: &str) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            &format!(
                "SELECT {TASK_SELECT_COLS} FROM tasks
                 WHERE deleted = 0 AND is_template = 0 AND status IN ('todo', 'doing')
                   AND ((due_date IS NOT NULL AND due_date <= ?1) OR (start_date IS NOT NULL AND start_date <= ?2))
                 ORDER BY COALESCE(due_date, start_date) ASC, priority DESC, sort_key ASC"
            ),
            &[&local_date, &local_date],
        )
    }

    pub fn get_my_day_tasks(&self, local_date: &str) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            &format!(
                "SELECT {TASK_SELECT_COLS} FROM tasks
                 WHERE deleted = 0 AND is_template = 0 AND status IN ('todo', 'doing')
                   AND (due_date = ?1 OR start_date = ?2)
                 ORDER BY priority DESC, sort_key ASC"
            ),
            &[&local_date, &local_date],
        )
    }

    pub fn get_today_suggestions(&self, local_date: &str) -> Result<TodaySuggestions> {
        let candidates = self.query_tasks_with_params(
            &format!(
                "SELECT {TASK_SELECT_COLS} FROM tasks
                 WHERE deleted = 0 AND is_template = 0 AND status IN ('todo', 'doing')
                   AND (due_date IS NULL OR due_date != ?1)
                   AND (start_date IS NULL OR start_date != ?2)"
            ),
            &[&local_date, &local_date],
        )?;

        let mut res = TodaySuggestions::default();
        for t in candidates {
            let due = t.due_date.as_deref().map(str::trim).unwrap_or("");
            let start = t.start_date.as_deref().map(str::trim).unwrap_or("");
            if (!due.is_empty() && due < local_date) || (!start.is_empty() && start < local_date) {
                res.overdue.push(t);
            } else if due.is_empty() && start.is_empty() {
                res.no_date.push(t);
            } else {
                res.upcoming.push(t);
            }
        }
        sort_suggestion_tasks(&mut res.overdue, true);
        sort_suggestion_tasks(&mut res.no_date, false);
        sort_suggestion_tasks(&mut res.upcoming, true);
        Ok(res)
    }

    pub fn get_all_active_tasks(&self) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            &format!(
                "SELECT {TASK_SELECT_COLS} FROM tasks
                 WHERE deleted = 0 AND is_template = 0 AND status IN ('todo', 'doing')
                 ORDER BY sort_key ASC"
            ),
            &[],
        )
    }

    pub fn get_all_non_deleted_tasks(&self) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            &format!(
                "SELECT {TASK_SELECT_COLS} FROM tasks
                 WHERE deleted = 0 AND is_template = 0
                 ORDER BY sort_key ASC, id ASC"
            ),
            &[],
        )
    }

    pub fn get_all_task_dependencies(&self) -> Result<Vec<TaskDependency>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(
            "SELECT id, task_id, depends_on_id, deleted FROM task_dependencies WHERE deleted = 0 ORDER BY id ASC",
        )?;
        let rows = stmt
            .query_map([], |r| {
                let del: i64 = r.get(3)?;
                Ok(TaskDependency {
                    id: r.get(0)?,
                    task_id: r.get(1)?,
                    depends_on_id: r.get(2)?,
                    deleted: del != 0,
                })
            })?
            .collect::<std::result::Result<Vec<_>, _>>()?;
        Ok(rows)
    }

    pub fn get_task_prerequisites(&self, task_id: &str) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            "SELECT t.id, t.list_id, t.parent_id, t.title, t.notes, t.status, t.priority, t.sort_key,
                    t.start_date, t.due_date, t.due_time, t.timezone, t.completed_at,
                    t.is_template, t.series_id, t.occurrence_key, t.rrule, t.rrule_mode, t.ext_json, t.deleted
             FROM tasks t
             INNER JOIN task_dependencies d ON d.depends_on_id = t.id
             WHERE d.task_id = ?1 AND d.deleted = 0 AND t.deleted = 0
             ORDER BY t.sort_key ASC, t.id ASC",
            &[&task_id],
        )
    }

    pub fn get_task_dependents(&self, task_id: &str) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            "SELECT t.id, t.list_id, t.parent_id, t.title, t.notes, t.status, t.priority, t.sort_key,
                    t.start_date, t.due_date, t.due_time, t.timezone, t.completed_at,
                    t.is_template, t.series_id, t.occurrence_key, t.rrule, t.rrule_mode, t.ext_json, t.deleted
             FROM tasks t
             INNER JOIN task_dependencies d ON d.task_id = t.id
             WHERE d.depends_on_id = ?1 AND d.deleted = 0 AND t.deleted = 0
             ORDER BY t.sort_key ASC, t.id ASC",
            &[&task_id],
        )
    }

    pub fn get_effective_blockers(&self, task_id: &str) -> Result<Vec<Task>> {
        self.with_tx(|_ctx, tx| effective_blockers_tx(tx, task_id, None))
    }

    pub fn get_completed_tasks(&self, limit: usize) -> Result<Vec<Task>> {
        let limit = if limit == 0 { 200 } else { limit } as i64;
        self.query_tasks_with_params(
            &format!(
                "SELECT {TASK_SELECT_COLS} FROM tasks
                 WHERE deleted = 0 AND is_template = 0 AND status IN ('done', 'canceled')
                 ORDER BY completed_at DESC, sort_key ASC LIMIT ?1"
            ),
            &[&limit],
        )
    }

    pub fn search_tasks(&self, query: &str) -> Result<Vec<Task>> {
        let q = query.trim();
        if q.is_empty() {
            return self.get_all_active_tasks();
        }
        let pat = format!("%{}%", q.to_lowercase());
        self.query_tasks_with_params(
            &format!(
                "SELECT {TASK_SELECT_COLS} FROM tasks
                 WHERE deleted = 0 AND is_template = 0
                   AND (LOWER(title) LIKE ?1 OR LOWER(notes) LIKE ?2)
                 ORDER BY status ASC, sort_key ASC"
            ),
            &[&pat, &pat],
        )
    }

    pub fn list_tags(&self) -> Result<Vec<Tag>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner
            .conn
            .prepare("SELECT id, name, color, ext_json, deleted FROM tags WHERE deleted = 0 ORDER BY name ASC")?;
        let rows = stmt
            .query_map([], |r| {
                let ext_str: String = r.get(3)?;
                let deleted: i64 = r.get(4)?;
                Ok(Tag {
                    id: r.get(0)?,
                    name: r.get(1)?,
                    color: r.get(2)?,
                    ext: parse_ext_json(&ext_str),
                    deleted: deleted != 0,
                })
            })?
            .collect::<std::result::Result<Vec<_>, _>>()?;
        Ok(rows)
    }

    pub fn get_tasks_by_tag(&self, tag_id: &str) -> Result<Vec<Task>> {
        self.query_tasks_with_params(
            "SELECT t.id, t.list_id, t.parent_id, t.title, t.notes, t.status, t.priority, t.sort_key,
                    t.start_date, t.due_date, t.due_time, t.timezone, t.completed_at,
                    t.is_template, t.series_id, t.occurrence_key, t.rrule, t.rrule_mode, t.ext_json, t.deleted
             FROM tasks t
             INNER JOIN task_tags tt ON tt.task_id = t.id
             WHERE tt.tag_id = ?1 AND tt.deleted = 0 AND t.deleted = 0 AND t.is_template = 0
             ORDER BY t.status ASC, t.sort_key ASC",
            &[&tag_id],
        )
    }

    pub fn get_tags_for_task(&self, task_id: &str) -> Result<Vec<Tag>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(
            "SELECT t.id, t.name, t.color, t.ext_json, t.deleted
             FROM tags t
             INNER JOIN task_tags tt ON tt.tag_id = t.id
             WHERE tt.task_id = ?1 AND tt.deleted = 0 AND t.deleted = 0
             ORDER BY t.name ASC",
        )?;
        let rows = stmt
            .query_map(params![task_id], |r| {
                let ext_str: String = r.get(3)?;
                let deleted: i64 = r.get(4)?;
                Ok(Tag {
                    id: r.get(0)?,
                    name: r.get(1)?,
                    color: r.get(2)?,
                    ext: parse_ext_json(&ext_str),
                    deleted: deleted != 0,
                })
            })?
            .collect::<std::result::Result<Vec<_>, _>>()?;
        Ok(rows)
    }

    pub fn get_attachments_for_task(&self, task_id: &str) -> Result<Vec<Attachment>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(
            "SELECT id, task_id, blob_sha256, cipher_sha256, file_name, mime_type, size_bytes, sort_key, deleted
             FROM attachments WHERE task_id = ?1 AND deleted = 0 ORDER BY sort_key ASC",
        )?;
        let rows = stmt
            .query_map(params![task_id], |r| {
                let deleted: i64 = r.get(8)?;
                Ok(Attachment {
                    id: r.get(0)?,
                    task_id: r.get(1)?,
                    blob_sha256: r.get(2)?,
                    cipher_sha256: r.get(3)?,
                    file_name: r.get(4)?,
                    mime_type: r.get(5)?,
                    size_bytes: r.get(6)?,
                    sort_key: r.get(7)?,
                    deleted: deleted != 0,
                })
            })?
            .collect::<std::result::Result<Vec<_>, _>>()?;
        Ok(rows)
    }

    pub fn get_event(&self, id: &str) -> Result<Event> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        inner
            .conn
            .query_row(
                &format!("SELECT {EVENT_SELECT_COLS} FROM events WHERE id = ?1"),
                params![id],
                scan_event,
            )
            .map_err(Into::into)
    }

    pub fn get_calendar_subscription(&self, id: &str) -> Result<CalendarSubscription> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        inner
            .conn
            .query_row(
                "SELECT id, title, url, color, sync_interval_minutes, enabled, sort_key, ext_json, deleted
                 FROM calendar_subscriptions WHERE id = ?1",
                params![id],
                |r| {
                    let enabled: i64 = r.get(5)?;
                    let ext_str: String = r.get(7)?;
                    let deleted: i64 = r.get(8)?;
                    Ok(CalendarSubscription {
                        id: r.get(0)?,
                        title: r.get(1)?,
                        url: r.get(2)?,
                        color: r.get(3)?,
                        sync_interval_minutes: r.get(4)?,
                        enabled: enabled != 0,
                        sort_key: r.get(6)?,
                        ext: parse_ext_json(&ext_str),
                        deleted: deleted != 0,
                    })
                },
            )
            .map_err(Into::into)
    }

    pub fn list_calendar_subscriptions(&self) -> Result<Vec<CalendarSubscription>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(
            "SELECT id, title, url, color, sync_interval_minutes, enabled, sort_key, ext_json, deleted
             FROM calendar_subscriptions WHERE deleted = 0 ORDER BY sort_key ASC",
        )?;
        let rows = stmt
            .query_map([], |r| {
                let enabled: i64 = r.get(5)?;
                let ext_str: String = r.get(7)?;
                let deleted: i64 = r.get(8)?;
                Ok(CalendarSubscription {
                    id: r.get(0)?,
                    title: r.get(1)?,
                    url: r.get(2)?,
                    color: r.get(3)?,
                    sync_interval_minutes: r.get(4)?,
                    enabled: enabled != 0,
                    sort_key: r.get(6)?,
                    ext: parse_ext_json(&ext_str),
                    deleted: deleted != 0,
                })
            })?
            .collect::<std::result::Result<Vec<_>, _>>()?;
        Ok(rows)
    }

    pub fn get_time_blocks_for_task(&self, task_id: &str) -> Result<Vec<TimeBlock>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(
            "SELECT id, task_id, start_at, end_at, timezone, notes, ext_json, deleted
             FROM time_blocks WHERE deleted = 0 AND task_id = ?1 ORDER BY start_at ASC",
        )?;
        let rows = stmt
            .query_map(params![task_id], |r| {
                let ext_str: String = r.get(6)?;
                let deleted: i64 = r.get(7)?;
                Ok(TimeBlock {
                    id: r.get(0)?,
                    task_id: r.get(1)?,
                    start_at: r.get(2)?,
                    end_at: r.get(3)?,
                    timezone: r.get(4)?,
                    notes: r.get(5)?,
                    ext: parse_ext_json(&ext_str),
                    deleted: deleted != 0,
                })
            })?
            .collect::<std::result::Result<Vec<_>, _>>()?;
        Ok(rows)
    }

    pub fn get_calendar_range(
        &self,
        range_start: DateTime<Utc>,
        range_end: DateTime<Utc>,
    ) -> Result<CalendarRangeResult> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut res = CalendarRangeResult::default();

        let start_iso = range_start.to_rfc3339_opts(SecondsFormat::Secs, true);
        let end_iso = range_end.to_rfc3339_opts(SecondsFormat::Secs, true);
        let start_date = range_start.format("%Y-%m-%d").to_string();
        let end_date = range_end.format("%Y-%m-%d").to_string();
        let all_day_end_exclusive = if range_end.hour() != 0
            || range_end.minute() != 0
            || range_end.second() != 0
            || range_end.nanosecond() != 0
        {
            (range_end + Duration::days(1)).format("%Y-%m-%d").to_string()
        } else {
            end_date.clone()
        };

        // 1. Non-recurring, non-exception events
        {
            let mut stmt = inner.conn.prepare(&format!(
                "SELECT {EVENT_SELECT_COLS} FROM events
                 WHERE deleted = 0 AND rrule IS NULL AND series_id IS NULL
                   AND ((is_all_day = 0 AND start_at < ?1 AND end_at > ?2)
                        OR (is_all_day = 1 AND start_at < ?3 AND end_at > ?4))"
            ))?;
            let rows = stmt.query_map(
                params![end_iso, start_iso, all_day_end_exclusive, start_date],
                scan_event,
            )?;
            for row in rows {
                let ev = row?;
                if let Ok(occs) = expand_recurring_event(&ev, range_start, range_end, &[]) {
                    res.events.extend(occs);
                }
            }
        }

        // 2. Recurring event templates + exceptions
        let mut exceptions_by_series: HashMap<String, Vec<Event>> = HashMap::new();
        {
            let mut stmt = inner
                .conn
                .prepare(&format!("SELECT {EVENT_SELECT_COLS} FROM events WHERE series_id IS NOT NULL"))?;
            let rows = stmt.query_map([], scan_event)?;
            for row in rows {
                let ex = row?;
                if let Some(ref sid) = ex.series_id {
                    exceptions_by_series
                        .entry(sid.clone())
                        .or_default()
                        .push(ex);
                }
            }
        }
        {
            let mut stmt = inner
                .conn
                .prepare(&format!("SELECT {EVENT_SELECT_COLS} FROM events WHERE deleted = 0 AND rrule IS NOT NULL"))?;
            let rows = stmt.query_map([], scan_event)?;
            for row in rows {
                let ev = row?;
                let exceptions = exceptions_by_series
                    .get(&ev.id)
                    .map(Vec::as_slice)
                    .unwrap_or(&[]);
                let occs = expand_recurring_event(&ev, range_start, range_end, exceptions)?;
                res.events.extend(occs);
            }
        }

        // 3. TimeBlocks joined with tasks
        {
            let mut stmt = inner.conn.prepare(
                "SELECT tb.id, tb.task_id, tb.start_at, tb.end_at, tb.timezone, tb.notes, tb.ext_json, tb.deleted,
                        COALESCE(t.title, ''), COALESCE(t.status = 'done', 0)
                 FROM time_blocks tb
                 LEFT JOIN tasks t ON t.id = tb.task_id
                 WHERE tb.deleted = 0 AND tb.start_at < ?1 AND tb.end_at > ?2
                 ORDER BY tb.start_at ASC",
            )?;
            let rows = stmt.query_map(params![end_iso, start_iso], |r| {
                let ext_str: String = r.get(6)?;
                let deleted: i64 = r.get(7)?;
                let task_title: String = r.get(8)?;
                let task_done: i64 = r.get(9)?;
                Ok(TimeBlockWithTask {
                    time_block: TimeBlock {
                        id: r.get(0)?,
                        task_id: r.get(1)?,
                        start_at: r.get(2)?,
                        end_at: r.get(3)?,
                        timezone: r.get(4)?,
                        notes: r.get(5)?,
                        ext: parse_ext_json(&ext_str),
                        deleted: deleted != 0,
                    },
                    task_title,
                    task_done: task_done != 0,
                })
            })?;
            for row in rows {
                res.time_blocks.push(row?);
            }
        }

        // 4. DueTasks within date range
        {
            let mut stmt = inner.conn.prepare(&format!(
                "SELECT {TASK_SELECT_COLS} FROM tasks
                 WHERE deleted = 0 AND is_template = 0 AND due_date IS NOT NULL
                   AND due_date >= ?1 AND due_date <= ?2
                 ORDER BY due_date ASC, sort_key ASC"
            ))?;
            let rows = stmt.query_map(params![start_date, end_date], scan_task)?;
            for row in rows {
                res.due_tasks.push(row?);
            }
        }

        // 5. Subscription events cache (enabled & non-deleted subscriptions only)
        {
            let mut stmt = inner.conn.prepare(
                "SELECT c.subscription_id, c.uid, c.recurrence_id, c.title, c.notes, c.location, c.url,
                        c.is_all_day, c.start_at, c.end_at, c.fetched_at
                 FROM subscription_events_cache c
                 INNER JOIN calendar_subscriptions s ON s.id = c.subscription_id
                 WHERE s.deleted = 0 AND s.enabled = 1
                   AND ((c.is_all_day = 0 AND c.start_at < ?1 AND c.end_at > ?2)
                        OR (c.is_all_day = 1 AND c.start_at < ?3 AND c.end_at > ?4))
                 ORDER BY c.start_at ASC",
            )?;
            let rows = stmt.query_map(
                params![end_iso, start_iso, all_day_end_exclusive, start_date],
                |r| {
                    let is_all_day: i64 = r.get(7)?;
                    Ok(CachedSubEvent {
                        subscription_id: r.get(0)?,
                        uid: r.get(1)?,
                        recurrence_id: r.get(2)?,
                        title: r.get(3)?,
                        notes: r.get(4)?,
                        location: r.get(5)?,
                        url: r.get(6)?,
                        is_all_day: is_all_day != 0,
                        start_at: r.get(8)?,
                        end_at: r.get(9)?,
                        fetched_at: r.get(10)?,
                    })
                },
            )?;
            for row in rows {
                res.subscription_events.push(row?);
            }
        }

        Ok(res)
    }

    pub fn get_unresolved_conflicts(&self, entity_id: &str) -> Result<Vec<ConflictCopy>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(
            "SELECT id, entity_type, entity_id, field, losing_value, losing_hlc, winning_hlc, created_at, resolved
             FROM conflict_copies WHERE entity_id = ?1 AND resolved = 0 ORDER BY created_at ASC",
        )?;
        scan_conflicts(&mut stmt, &[&entity_id])
    }

    pub fn get_all_unresolved_conflicts(&self) -> Result<Vec<ConflictCopy>> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let mut stmt = inner.conn.prepare(
            "SELECT id, entity_type, entity_id, field, losing_value, losing_hlc, winning_hlc, created_at, resolved
             FROM conflict_copies WHERE resolved = 0 ORDER BY created_at ASC",
        )?;
        scan_conflicts(&mut stmt, &[])
    }

    pub fn resolve_conflict(&self, conflict_id: &str) -> Result<()> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        inner.conn.execute(
            "UPDATE conflict_copies SET resolved = 1 WHERE id = ?1",
            params![conflict_id],
        )?;
        Ok(())
    }
}
