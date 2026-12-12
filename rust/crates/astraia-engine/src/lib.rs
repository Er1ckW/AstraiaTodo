pub mod apply;
pub mod dag;
pub mod error;
pub mod fields;
pub mod ics;
pub mod models;
pub mod mutate;
pub mod query;
pub mod rrule_util;
pub mod snapshot;
pub mod workday;

use std::sync::{Arc, Mutex};

use astraia_protocol::{
    new_batch_id, new_client_id, parse_hlc, validate_node_id, Change, Clock,
    DEFAULT_MAX_CLOCK_DRIFT_MS,
};
use chrono::{DateTime, Utc};
use rusqlite::{params, Connection, OptionalExtension, Transaction};

pub use error::{BlockedError, EngineError, Result};
pub use models::*;

const SCHEMA_V1_SQL: &str = include_str!("schema_v1.sql");
pub const DEFAULT_CONFLICT_MIN_RUNES: usize = 20;

pub type NowFn = Arc<dyn Fn() -> DateTime<Utc> + Send + Sync>;

#[derive(Clone, Default)]
pub struct EngineOptions {
    pub client_id: Option<String>,
    pub active_key_id: Option<String>,
    pub now: Option<NowFn>,
    pub max_clock_drift_ms: Option<i64>,
    pub conflict_min_runes: Option<usize>,
}

pub(crate) struct EngineContext {
    pub(crate) clock: Clock,
    pub(crate) client_id: String,
    pub(crate) active_key_id: String,
    pub(crate) now_fn: NowFn,
    pub(crate) conflict_min_runes: usize,
}

pub(crate) struct EngineInner {
    pub(crate) conn: Connection,
    pub(crate) ctx: EngineContext,
}

/// Local-first SQLite engine managing atomic field-level LWW writes, `pending_deltas`,
/// DAG cycle breaking, RRULE expansion, and ICS subscription caching.
pub struct Engine {
    pub(crate) inner: Mutex<EngineInner>,
}

impl Engine {
    /// Opens (or initializes) a local-first SQLite database at `db_path` (`":memory:"` supported).
    pub fn open(db_path: &str, opts: EngineOptions) -> Result<Self> {
        if db_path.is_empty() {
            return Err(EngineError::InvalidInput(
                "db_path cannot be empty".to_owned(),
            ));
        }

        let conn = if db_path == ":memory:" {
            Connection::open_in_memory()?
        } else {
            Connection::open(db_path)?
        };
        conn.execute_batch(SCHEMA_V1_SQL)?;

        let now_fn: NowFn = opts.now.unwrap_or_else(|| Arc::new(Utc::now));
        let max_drift = opts
            .max_clock_drift_ms
            .filter(|&v| v > 0)
            .unwrap_or(DEFAULT_MAX_CLOCK_DRIFT_MS);
        let conflict_min = opts
            .conflict_min_runes
            .filter(|&v| v > 0)
            .unwrap_or(DEFAULT_CONFLICT_MIN_RUNES);
        let opt_key_id = opts.active_key_id.filter(|s| !s.is_empty());
        let mut active_key_id = opt_key_id.clone().unwrap_or_else(|| "k_1".to_owned());

        let existing: Option<(String, String, String)> = conn
            .query_row(
                "SELECT client_id, last_hlc, active_key_id FROM sync_state WHERE singleton_id = 1",
                [],
                |r| Ok((r.get(0)?, r.get(1)?, r.get(2)?)),
            )
            .optional()?;

        let (client_id, last_hlc) = match existing {
            None => {
                let cid = opts
                    .client_id
                    .filter(|s| !s.is_empty())
                    .unwrap_or_else(new_client_id);
                validate_node_id(&cid)?;
                conn.execute(
                    "INSERT INTO sync_state (singleton_id, client_id, last_hlc, last_pulled_seq, active_key_id)
                     VALUES (1, ?1, '', 0, ?2)",
                    params![cid, active_key_id],
                )?;
                (cid, None)
            }
            Some((cid, last_hlc_str, stored_key_id)) => {
                let parsed = if last_hlc_str.is_empty() {
                    None
                } else {
                    Some(parse_hlc(&last_hlc_str)?)
                };
                if let Some(ref req_key) = opt_key_id {
                    if *req_key != stored_key_id {
                        conn.execute(
                            "UPDATE sync_state SET active_key_id = ?1 WHERE singleton_id = 1",
                            params![req_key],
                        )?;
                    }
                    active_key_id = req_key.clone();
                } else {
                    active_key_id = stored_key_id;
                }
                (cid, parsed)
            }
        };

        let clock = Clock::new(client_id.clone(), last_hlc, max_drift)?;

        Ok(Self {
            inner: Mutex::new(EngineInner {
                conn,
                ctx: EngineContext {
                    clock,
                    client_id,
                    active_key_id,
                    now_fn,
                    conflict_min_runes: conflict_min,
                },
            }),
        })
    }

    pub fn client_id(&self) -> String {
        self.inner
            .lock()
            .expect("engine mutex poisoned")
            .ctx
            .client_id
            .clone()
    }

    pub fn active_key_id(&self) -> String {
        self.inner
            .lock()
            .expect("engine mutex poisoned")
            .ctx
            .active_key_id
            .clone()
    }

    pub fn now(&self) -> DateTime<Utc> {
        let now_fn = self
            .inner
            .lock()
            .expect("engine mutex poisoned")
            .ctx
            .now_fn
            .clone();
        (now_fn)()
    }

    pub fn set_now_fn(&self, fn_val: NowFn) {
        self.inner
            .lock()
            .expect("engine mutex poisoned")
            .ctx
            .now_fn = fn_val;
    }

    pub fn last_pulled_seq(&self) -> Result<i64> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let seq: i64 = inner.conn.query_row(
            "SELECT last_pulled_seq FROM sync_state WHERE singleton_id = 1",
            [],
            |r| r.get(0),
        )?;
        Ok(seq)
    }

    pub fn pending_delta_count(&self) -> Result<usize> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        let count: i64 = inner
            .conn
            .query_row("SELECT COUNT(*) FROM pending_deltas", [], |r| r.get(0))?;
        Ok(count as usize)
    }

    /// Executes a closure with direct mutable access to the SQLite connection (tests & diagnostics).
    pub fn with_connection<F, T>(&self, f: F) -> Result<T>
    where
        F: FnOnce(&mut Connection) -> Result<T>,
    {
        let mut inner = self.inner.lock().expect("engine mutex poisoned");
        f(&mut inner.conn)
    }

    pub(crate) fn with_tx<F, T>(&self, f: F) -> Result<T>
    where
        F: FnOnce(&EngineContext, &Transaction<'_>) -> Result<T>,
    {
        let mut inner = self.inner.lock().expect("engine mutex poisoned");
        let EngineInner {
            ref mut conn,
            ref ctx,
        } = *inner;
        let tx = conn.transaction()?;
        let res = f(ctx, &tx)?;
        tx.commit()?;
        Ok(res)
    }

    /// Prepares the next batch of pending local deltas for upload.
    /// Reuses an already-assigned in-flight `batch_id` first so retries remain strictly idempotent.
    pub fn prepare_pending_batch(&self, limit: usize) -> Result<Option<(String, Vec<Change>)>> {
        self.with_tx(|_ctx, tx| {
            let existing_batch: Option<Option<String>> = tx
                .query_row(
                    "SELECT batch_id FROM pending_deltas WHERE batch_id IS NOT NULL ORDER BY local_seq ASC LIMIT 1",
                    [],
                    |r| r.get(0),
                )
                .optional()?;

            let batch_id = match existing_batch.flatten().filter(|s| !s.is_empty()) {
                Some(b) => b,
                None => {
                    let cnt: i64 =
                        tx.query_row("SELECT COUNT(*) FROM pending_deltas", [], |r| r.get(0))?;
                    if cnt == 0 {
                        return Ok(None);
                    }
                    let bid = new_batch_id();
                    tx.execute(
                        "UPDATE pending_deltas SET batch_id = ?1 WHERE local_seq IN (
                            SELECT local_seq FROM pending_deltas WHERE batch_id IS NULL ORDER BY local_seq ASC LIMIT ?2
                         )",
                        params![bid, limit as i64],
                    )?;
                    bid
                }
            };

            let mut changes = Vec::new();
            let mut stmt = tx.prepare(
                "SELECT entity_type, entity_id, field, value_json, hlc
                 FROM pending_deltas WHERE batch_id = ?1 ORDER BY local_seq ASC",
            )?;
            let rows = stmt.query_map(params![batch_id], |r| {
                Ok((
                    r.get::<_, String>(0)?,
                    r.get::<_, String>(1)?,
                    r.get::<_, String>(2)?,
                    r.get::<_, String>(3)?,
                    r.get::<_, String>(4)?,
                ))
            })?;
            for row in rows {
                let (entity_type, entity_id, field, val_str, hlc) = row?;
                let value = serde_json::from_str(&val_str)?;
                changes.push(Change {
                    entity_type,
                    entity_id,
                    field,
                    value,
                    hlc,
                });
            }
            if changes.is_empty() {
                Ok(None)
            } else {
                Ok(Some((batch_id, changes)))
            }
        })
    }

    /// Removes acknowledged `pending_deltas` belonging to `batch_id`.
    pub fn ack_pending_batch(&self, batch_id: &str) -> Result<()> {
        let inner = self.inner.lock().expect("engine mutex poisoned");
        inner
            .conn
            .execute("DELETE FROM pending_deltas WHERE batch_id = ?1", params![batch_id])?;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use astraia_protocol::{
        recurring_task_instance_id, task_dependency_id, Change, ProtocolError, ENTITY_TAG,
        ENTITY_TASK, ENTITY_TASK_DEPENDENCY, FIELD_DELETED,
    };
    use chrono::{Duration, NaiveDate, TimeZone};
    use serde_json::{json, Map, Value};

    fn open_test_engine(client_id: &str, now: DateTime<Utc>) -> Engine {
        Engine::open(
            ":memory:",
            EngineOptions {
                client_id: Some(client_id.to_owned()),
                active_key_id: Some("k_1".to_owned()),
                now: Some(Arc::new(move || now)),
                ..Default::default()
            },
        )
        .expect("open test engine")
    }

    #[test]
    fn local_atomic_write_and_coalesce_pending_deltas() {
        let now = Utc.with_ymd_and_hms(2026, 12, 12, 10, 0, 0).unwrap();
        let eng = open_test_engine("clientaa", now);

        let task = eng
            .create_task(Task {
                title: "Draft v1".to_owned(),
                ..Default::default()
            })
            .unwrap();

        let mut f1 = Map::new();
        f1.insert("title".to_owned(), json!("Draft v2"));
        eng.update_task_fields(&task.id, &f1).unwrap();

        let mut f2 = Map::new();
        f2.insert("title".to_owned(), json!("Draft v3"));
        eng.update_task_fields(&task.id, &f2).unwrap();

        let got = eng.get_task(&task.id).unwrap();
        assert_eq!(got.title, "Draft v3");

        let title_pending: i64 = eng
            .with_connection(|c| {
                c.query_row(
                    "SELECT COUNT(*) FROM pending_deltas WHERE entity_id = ?1 AND field = 'title'",
                    params![task.id],
                    |r| r.get(0),
                )
                .map_err(Into::into)
            })
            .unwrap();
        assert_eq!(title_pending, 1);
    }

    #[test]
    fn recurring_task_completion_determinism() {
        let now = Utc.with_ymd_and_hms(2026, 12, 14, 9, 0, 0).unwrap();
        let eng_a = open_test_engine("clientaa", now);
        let eng_b = open_test_engine("clientbb", now);

        let series_id = "019b0e50-1000-7000-8000-000000000010";
        let rrule = "FREQ=WEEKLY;INTERVAL=1;BYDAY=MO";
        let mode = "SCHEDULE";
        let due = "2026-12-14";
        let occ_key = "2026-12-14";
        let inst_id = recurring_task_instance_id(series_id, occ_key).unwrap();

        let seed = vec![
            Change { entity_type: ENTITY_TASK.into(), entity_id: series_id.into(), field: "title".into(), value: json!("Weekly report"), hlc: "2026-12-01T08:00:00.000Z-0000-seednode".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: series_id.into(), field: "is_template".into(), value: json!(true), hlc: "2026-12-01T08:00:00.001Z-0000-seednode".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: series_id.into(), field: "rrule".into(), value: json!(rrule), hlc: "2026-12-01T08:00:00.002Z-0000-seednode".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: series_id.into(), field: "rrule_mode".into(), value: json!(mode), hlc: "2026-12-01T08:00:00.003Z-0000-seednode".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: inst_id.clone(), field: "title".into(), value: json!("Weekly report"), hlc: "2026-12-01T08:00:00.004Z-0000-seednode".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: inst_id.clone(), field: "due_date".into(), value: json!(due), hlc: "2026-12-01T08:00:00.005Z-0000-seednode".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: inst_id.clone(), field: "series_id".into(), value: json!(series_id), hlc: "2026-12-01T08:00:00.006Z-0000-seednode".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: inst_id.clone(), field: "occurrence_key".into(), value: json!(occ_key), hlc: "2026-12-01T08:00:00.007Z-0000-seednode".into() },
        ];
        eng_a.apply_remote_changes(&seed).unwrap();
        eng_b.apply_remote_changes(&seed).unwrap();

        let next_a = eng_a.complete_task(&inst_id, now).unwrap().unwrap();
        let next_b = eng_b
            .complete_task(&inst_id, now + Duration::minutes(1))
            .unwrap()
            .unwrap();
        assert_eq!(next_a.id, next_b.id);
        assert_eq!(next_a.due_date.as_deref(), Some("2026-12-21"));
    }

    #[test]
    fn dag_cycle_breaking_commutativity() {
        let now = Utc.with_ymd_and_hms(2026, 12, 12, 10, 0, 0).unwrap();
        let c1 = Change { entity_type: ENTITY_TASK.into(), entity_id: "t1".into(), field: "parent_id".into(), value: json!("t2"), hlc: "2026-12-12T10:00:00.000Z-0000-clientaa".into() };
        let c2 = Change { entity_type: ENTITY_TASK.into(), entity_id: "t2".into(), field: "parent_id".into(), value: json!("t3"), hlc: "2026-12-12T10:00:01.000Z-0000-clientbb".into() };
        let c3 = Change { entity_type: ENTITY_TASK.into(), entity_id: "t3".into(), field: "parent_id".into(), value: json!("t1"), hlc: "2026-12-12T10:00:02.000Z-0000-clientcc".into() };

        let eng1 = open_test_engine("node1111", now);
        eng1.apply_remote_changes(&[c1.clone(), c2.clone(), c3.clone()]).unwrap();

        let eng2 = open_test_engine("node2222", now);
        eng2.apply_remote_changes(&[c3, c1, c2]).unwrap();

        for eng in [&eng1, &eng2] {
            let t1 = eng.get_task("t1").unwrap();
            let t2 = eng.get_task("t2").unwrap();
            let t3 = eng.get_task("t3").unwrap();
            assert_eq!(t1.parent_id, None);
            assert_eq!(t2.parent_id.as_deref(), Some("t3"));
            assert_eq!(t3.parent_id.as_deref(), Some("t1"));
        }
    }

    #[test]
    fn explicit_tombstone_and_notes_conflict_and_drift() {
        let now = Utc.with_ymd_and_hms(2026, 12, 12, 10, 0, 0).unwrap();
        let eng = open_test_engine("clientaa", now);

        let drift_res = eng.apply_remote_changes(&[Change {
            entity_type: ENTITY_TASK.into(),
            entity_id: "t-drift".into(),
            field: "title".into(),
            value: json!("future"),
            hlc: "2026-12-12T10:10:00.000Z-0000-clientbb".into(),
        }]);
        assert!(matches!(
            drift_res,
            Err(EngineError::Protocol(ProtocolError::ClockDrift(_)))
        ));

        eng.apply_remote_changes(&[
            Change { entity_type: ENTITY_TASK.into(), entity_id: "t1".into(), field: "title".into(), value: json!("Initial"), hlc: "2026-12-12T09:00:00.000Z-0000-clientbb".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: "t1".into(), field: FIELD_DELETED.into(), value: json!(true), hlc: "2026-12-12T09:01:00.000Z-0000-clientbb".into() },
            Change { entity_type: ENTITY_TASK.into(), entity_id: "t1".into(), field: "title".into(), value: json!("Edited while deleted"), hlc: "2026-12-12T09:02:00.000Z-0000-clientcc".into() },
        ])
        .unwrap();
        let t1 = eng.get_task("t1").unwrap();
        assert!(t1.deleted);
        assert_eq!(t1.title, "Edited while deleted");

        eng.apply_remote_changes(&[Change {
            entity_type: ENTITY_TASK.into(),
            entity_id: "t1".into(),
            field: FIELD_DELETED.into(),
            value: json!(false),
            hlc: "2026-12-12T09:03:00.000Z-0000-clientcc".into(),
        }])
        .unwrap();
        assert!(!eng.get_task("t1").unwrap().deleted);

        let long_a = "This is a detailed note from client B with more than twenty characters.";
        let long_b = "This is a competing detailed note from client C with more than twenty characters.";
        let res = eng
            .apply_remote_changes(&[
                Change { entity_type: ENTITY_TASK.into(), entity_id: "t1".into(), field: "notes".into(), value: json!(long_a), hlc: "2026-12-12T09:04:00.000Z-0000-clientbb".into() },
                Change { entity_type: ENTITY_TASK.into(), entity_id: "t1".into(), field: "notes".into(), value: json!(long_b), hlc: "2026-12-12T09:05:00.000Z-0000-clientcc".into() },
            ])
            .unwrap();
        assert_eq!(res.conflicts_stored, 1);
        let conflicts = eng.get_unresolved_conflicts("t1").unwrap();
        assert_eq!(conflicts.len(), 1);
        assert_eq!(conflicts[0].losing_value, long_a);
    }

    #[test]
    fn events_time_blocks_and_ics_isolation() {
        let now = Utc.with_ymd_and_hms(2026, 12, 12, 10, 0, 0).unwrap();
        let eng = open_test_engine("clientaa", now);

        let task = eng
            .create_task(Task {
                title: "Write protocol spec".into(),
                due_date: Some("2026-12-15".into()),
                ..Default::default()
            })
            .unwrap();
        eng.create_time_block(TimeBlock {
            task_id: task.id.clone(),
            start_at: "2026-12-14T14:00:00Z".into(),
            end_at: "2026-12-14T16:00:00Z".into(),
            ..Default::default()
        })
        .unwrap();
        eng.create_event(Event {
            title: "Team Sync".into(),
            start_at: "2026-12-07T09:00:00Z".into(),
            end_at: "2026-12-07T10:00:00Z".into(),
            rrule: Some("FREQ=WEEKLY;INTERVAL=1;BYDAY=MO".into()),
            exdates: vec!["2026-12-21T09:00:00Z".into()],
            ..Default::default()
        })
        .unwrap();
        let sub = eng
            .create_calendar_subscription(CalendarSubscription {
                title: "F1 Schedule".into(),
                url: "https://example.com/f1.ics".into(),
                enabled: true,
                ..Default::default()
            })
            .unwrap();

        let pending_before = eng.pending_delta_count().unwrap();
        let ics_data = "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:f1-2026-abu\r\nDTSTART:20261215T130000Z\r\nDTEND:20261215T150000Z\r\nSUMMARY:Abu Dhabi GP\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n";
        let parsed = ics::parse_ics(
            ics_data,
            &sub.id,
            Some(Utc.with_ymd_and_hms(2026, 12, 1, 0, 0, 0).unwrap()),
            Some(Utc.with_ymd_and_hms(2026, 12, 31, 0, 0, 0).unwrap()),
            now,
        )
        .unwrap();
        assert_eq!(parsed.len(), 1);
        eng.replace_subscription_cache(&sub.id, &parsed).unwrap();
        assert_eq!(pending_before, eng.pending_delta_count().unwrap());

        let cal = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2026, 12, 14, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2026, 12, 23, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert_eq!(cal.events.len(), 1);
        assert_eq!(cal.events[0].start_at, "2026-12-14T09:00:00Z");
        assert_eq!(cal.time_blocks.len(), 1);
        assert_eq!(cal.time_blocks[0].task_title, "Write protocol spec");
        assert_eq!(cal.due_tasks.len(), 1);
        assert_eq!(cal.due_tasks[0].id, task.id);
        assert_eq!(cal.subscription_events.len(), 1);
        assert_eq!(cal.subscription_events[0].title, "Abu Dhabi GP");
    }

    #[test]
    fn desktop_engine_helpers() {
        let now = Utc.with_ymd_and_hms(2026, 12, 12, 10, 0, 0).unwrap();
        let eng = open_test_engine("clientaa", now);

        let (tmpl, first) = eng
            .create_recurring_task(
                Task {
                    title: "Daily standup".into(),
                    rrule: Some("FREQ=DAILY;INTERVAL=1".into()),
                    rrule_mode: Some("SCHEDULE".into()),
                    ..Default::default()
                },
                "2026-12-12",
            )
            .unwrap();
        assert!(tmpl.is_template);
        assert!(!first.is_template);
        assert_eq!(first.series_id.as_deref(), Some(tmpl.id.as_str()));

        let t2 = eng
            .create_task(Task {
                title: "Review PR #42".into(),
                notes: "Focus on sync state machine".into(),
                sort_key: "a1".into(),
                ..Default::default()
            })
            .unwrap();
        let new_key = eng.reorder_task_sort_key(&t2.id, "", &first.sort_key).unwrap();
        assert!(new_key < first.sort_key);

        let active = eng.get_all_active_tasks().unwrap();
        assert_eq!(active.len(), 2);
        assert_eq!(active[0].id, t2.id);

        let found = eng.search_tasks("state machine").unwrap();
        assert_eq!(found.len(), 1);
        assert_eq!(found[0].id, t2.id);

        let tag = eng.create_tag(Tag { name: "backend".into(), ..Default::default() }).unwrap();
        eng.add_task_tag(&t2.id, &tag.id).unwrap();
        assert_eq!(eng.list_tags().unwrap().len(), 1);
        assert_eq!(eng.get_tasks_by_tag(&tag.id).unwrap().len(), 1);

        eng.complete_task(&t2.id, now).unwrap();
        let done = eng.get_completed_tasks(50).unwrap();
        assert_eq!(done.len(), 1);
        assert_eq!(done[0].id, t2.id);

        let mut f = Map::new();
        f.insert("name".into(), json!("core-backend"));
        eng.update_entity_fields(ENTITY_TAG, &tag.id, &f).unwrap();

        eng.create_time_block(TimeBlock {
            task_id: first.id.clone(),
            start_at: "2026-12-12T14:00:00Z".into(),
            end_at: "2026-12-12T15:00:00Z".into(),
            ..Default::default()
        })
        .unwrap();
        assert_eq!(eng.get_time_blocks_for_task(&first.id).unwrap().len(), 1);

        eng.create_calendar_subscription(CalendarSubscription {
            title: "Holidays".into(),
            url: "https://example.com/hol.ics".into(),
            enabled: true,
            ..Default::default()
        })
        .unwrap();
        assert_eq!(eng.list_calendar_subscriptions().unwrap().len(), 1);
        assert!(eng.get_all_unresolved_conflicts().unwrap().is_empty());
    }

    #[test]
    fn recurring_event_exclude_and_restore_occurrence() {
        let now = Utc.with_ymd_and_hms(2026, 12, 14, 9, 0, 0).unwrap();
        let eng = open_test_engine("clientex", now);

        let ev = eng
            .create_event(Event {
                title: "Weekly Sync".into(),
                start_at: "2026-12-14T10:00:00Z".into(),
                end_at: "2026-12-14T11:00:00Z".into(),
                rrule: Some("FREQ=WEEKLY;INTERVAL=1".into()),
                ..Default::default()
            })
            .unwrap();

        eng.exclude_event_occurrence(&ev.id, "2026-12-21T10:00:00Z")
            .unwrap();

        let cal = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2026, 12, 14, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2026, 12, 29, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert_eq!(cal.events.len(), 2);
        assert!(cal.events.iter().all(|o| o.start_at != "2026-12-21T10:00:00Z"));

        eng.restore_event_occurrence(&ev.id, "2026-12-21T10:00:00Z")
            .unwrap();
        let cal_after = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2026, 12, 14, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2026, 12, 29, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert_eq!(cal_after.events.len(), 3);
    }

    #[test]
    fn recurring_event_exception_moved_across_days() {
        let now = Utc.with_ymd_and_hms(2026, 12, 14, 9, 0, 0).unwrap();
        let eng = open_test_engine("clientmv", now);

        let tmpl = eng
            .create_event(Event {
                title: "Design Review".into(),
                start_at: "2026-12-14T10:00:00Z".into(),
                end_at: "2026-12-14T11:00:00Z".into(),
                rrule: Some("FREQ=WEEKLY;INTERVAL=1".into()),
                ..Default::default()
            })
            .unwrap();

        let orig_start = "2026-12-14T10:00:00Z";
        let ex1 = eng
            .create_or_update_event_exception(
                &tmpl.id,
                orig_start,
                Event {
                    title: "Design Review (Moved to Wed)".into(),
                    start_at: "2026-12-16T15:00:00Z".into(),
                    end_at: "2026-12-16T16:30:00Z".into(),
                    ..Default::default()
                },
            )
            .unwrap();

        let mon = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2026, 12, 14, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2026, 12, 15, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert!(mon.events.is_empty());

        let wed = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2026, 12, 16, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2026, 12, 17, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert_eq!(wed.events.len(), 1);
        assert_eq!(wed.events[0].event_id, ex1.id);
        assert_eq!(wed.events[0].series_id.as_deref(), Some(tmpl.id.as_str()));
        assert_eq!(wed.events[0].original_start_at, orig_start);

        let ex2 = eng
            .create_or_update_event_exception(
                &tmpl.id,
                orig_start,
                Event {
                    title: "Design Review (Wed Extended)".into(),
                    start_at: "2026-12-16T15:00:00Z".into(),
                    end_at: "2026-12-16T17:00:00Z".into(),
                    ..Default::default()
                },
            )
            .unwrap();
        assert_eq!(ex2.id, ex1.id);
    }

    #[test]
    fn my_day_and_today_suggestions_partition() {
        let today = "2026-12-14";
        let now = Utc.with_ymd_and_hms(2026, 12, 14, 9, 0, 0).unwrap();
        let eng = open_test_engine("clientday", now);

        let t_today = eng.create_task(Task { title: "Due Today".into(), due_date: Some(today.into()), ..Default::default() }).unwrap();
        let t_overdue = eng.create_task(Task { title: "Past Deadline".into(), due_date: Some("2026-12-10".into()), ..Default::default() }).unwrap();
        let t_no_date = eng.create_task(Task { title: "Someday Idea".into(), ..Default::default() }).unwrap();
        let t_future = eng.create_task(Task { title: "Next Week Demo".into(), due_date: Some("2026-12-20".into()), ..Default::default() }).unwrap();

        let my_day = eng.get_my_day_tasks(today).unwrap();
        assert_eq!(my_day.len(), 1);
        assert_eq!(my_day[0].id, t_today.id);

        let sugg = eng.get_today_suggestions(today).unwrap();
        assert_eq!(sugg.overdue.len(), 1);
        assert_eq!(sugg.overdue[0].id, t_overdue.id);
        assert_eq!(sugg.no_date.len(), 1);
        assert_eq!(sugg.no_date[0].id, t_no_date.id);
        assert_eq!(sugg.upcoming.len(), 1);
        assert_eq!(sugg.upcoming[0].id, t_future.id);

        for id in [&t_overdue.id, &t_no_date.id, &t_future.id] {
            eng.add_task_to_today(id, today).unwrap();
        }
        assert_eq!(eng.get_my_day_tasks(today).unwrap().len(), 4);
        let sugg_empty = eng.get_today_suggestions(today).unwrap();
        assert!(sugg_empty.overdue.is_empty() && sugg_empty.no_date.is_empty() && sugg_empty.upcoming.is_empty());

        eng.remove_task_from_today(&t_future.id).unwrap();
        let got_future = eng.get_task(&t_future.id).unwrap();
        assert_eq!(got_future.start_date, None);
        assert_eq!(got_future.due_date.as_deref(), Some("2026-12-20"));
    }

    #[test]
    fn ics_keeps_past_and_all_day_holidays() {
        let now = Utc.with_ymd_and_hms(2026, 12, 12, 6, 0, 0).unwrap();
        let eng = open_test_engine("clientics", now);
        let sub = eng
            .create_calendar_subscription(CalendarSubscription {
                title: "中国节假日".into(),
                url: "https://holidays.example.test/zh-cn.ics".into(),
                enabled: true,
                ..Default::default()
            })
            .unwrap();

        let holiday_ics = [
            "BEGIN:VCALENDAR",
            "VERSION:2.0",
            "BEGIN:VEVENT",
            "UID:hol-newyear-rrule",
            "DTSTART;VALUE=DATE:20240101",
            "RRULE:FREQ=YEARLY",
            "EXDATE;VALUE=DATE:20250101",
            "SUMMARY:元旦",
            "END:VEVENT",
            "BEGIN:VEVENT",
            "UID:hol-qingming",
            "DTSTART:20260405",
            "DTEND:20260405",
            "SUMMARY:清明节\\, 踏青",
            "END:VEVENT",
            "BEGIN:VEVENT",
            "UID:hol-labor",
            "DTSTART;VALUE=DATE:20260501",
            "SUMMARY:劳动节",
            "END:VEVENT",
            "BEGIN:VEVENT",
            "UID:hol-national",
            "DTSTART;VALUE=DATE:20261001",
            "DTEND;VALUE=DATE:20261008",
            "SUMMARY:国庆节放假",
            "END:VEVENT",
            "BEGIN:VEVENT",
            "UID:hol-tomorrow",
            "DTSTART;VALUE=DATE:20261213",
            "DTEND;VALUE=DATE:20261214",
            "SUMMARY:国家公祭日",
            "END:VEVENT",
            "BEGIN:VEVENT",
            "UID:hol-spring",
            "DTSTART;VALUE=DATE:20270206",
            "DTEND;VALUE=DATE:20270213",
            "SUMMARY:春节",
            "END:VEVENT",
            "END:VCALENDAR",
            "",
        ]
        .join("\r\n");

        let parsed = ics::parse_ics(&holiday_ics, &sub.id, None, None, now).unwrap();
        eng.replace_subscription_cache(&sub.id, &parsed).unwrap();

        let apr = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2026, 4, 1, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2026, 5, 1, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert_eq!(apr.subscription_events.len(), 1);
        let qm = &apr.subscription_events[0];
        assert!(qm.is_all_day);
        assert_eq!(qm.start_at, "2026-04-05");
        assert_eq!(qm.end_at, "2026-04-06");
        assert_eq!(qm.title, "清明节, 踏青");

        let may = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2026, 5, 1, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2026, 6, 1, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert_eq!(may.subscription_events.len(), 1);
        assert_eq!(may.subscription_events[0].end_at, "2026-05-02");

        let jan2024 = eng.get_calendar_range(Utc.with_ymd_and_hms(2024, 1, 1, 0, 0, 0).unwrap(), Utc.with_ymd_and_hms(2024, 1, 2, 0, 0, 0).unwrap()).unwrap();
        let jan2025 = eng.get_calendar_range(Utc.with_ymd_and_hms(2025, 1, 1, 0, 0, 0).unwrap(), Utc.with_ymd_and_hms(2025, 1, 2, 0, 0, 0).unwrap()).unwrap();
        let jan2026 = eng.get_calendar_range(Utc.with_ymd_and_hms(2026, 1, 1, 0, 0, 0).unwrap(), Utc.with_ymd_and_hms(2026, 1, 2, 0, 0, 0).unwrap()).unwrap();
        let jan2027 = eng.get_calendar_range(Utc.with_ymd_and_hms(2027, 1, 1, 0, 0, 0).unwrap(), Utc.with_ymd_and_hms(2027, 1, 2, 0, 0, 0).unwrap()).unwrap();
        assert_eq!(jan2024.subscription_events.len(), 1);
        assert_eq!(jan2025.subscription_events.len(), 0);
        assert_eq!(jan2026.subscription_events.len(), 1);
        assert_eq!(jan2027.subscription_events.len(), 1);

        let today_cal = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2026, 12, 12, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2026, 12, 13, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert!(today_cal.subscription_events.is_empty());

        let feb2027 = eng
            .get_calendar_range(
                Utc.with_ymd_and_hms(2027, 2, 1, 0, 0, 0).unwrap(),
                Utc.with_ymd_and_hms(2027, 3, 1, 0, 0, 0).unwrap(),
            )
            .unwrap();
        assert_eq!(feb2027.subscription_events.len(), 1);
        assert_eq!(feb2027.subscription_events[0].title, "春节");
    }

    #[test]
    fn task_dependencies_blocking_and_cycle_breaking() {
        let now = Utc.with_ymd_and_hms(2026, 12, 14, 9, 0, 0).unwrap();
        let eng = open_test_engine("depnode1", now);

        let open_mouth = eng.create_task(Task { title: "张嘴".into(), ..Default::default() }).unwrap();
        let eat_food = eng.create_task(Task { title: "吃饭".into(), ..Default::default() }).unwrap();

        assert!(eng.add_task_dependency(&eat_food.id, &eat_food.id).is_err());
        eng.add_task_dependency(&eat_food.id, &open_mouth.id).unwrap();
        assert!(eng.add_task_dependency(&open_mouth.id, &eat_food.id).is_err());

        let blocked = eng.complete_task(&eat_food.id, now).unwrap_err();
        let be = blocked.as_blocked().expect("BlockedError");
        assert_eq!(be.blockers.len(), 1);
        assert_eq!(be.blockers[0].id, open_mouth.id);

        eng.complete_task(&open_mouth.id, now).unwrap();
        eng.complete_task(&eat_food.id, now).unwrap();

        let task_a = eng.create_task(Task { title: "Remote A".into(), ..Default::default() }).unwrap();
        let task_b = eng.create_task(Task { title: "Remote B".into(), ..Default::default() }).unwrap();
        let edge_ab = task_dependency_id(&task_a.id, &task_b.id);
        let edge_ba = task_dependency_id(&task_b.id, &task_a.id);

        eng.apply_remote_changes(&[
            Change { entity_type: ENTITY_TASK_DEPENDENCY.into(), entity_id: edge_ab.clone(), field: "task_id".into(), value: json!(task_a.id), hlc: "2026-12-14T09:01:00.000Z-0000-nodeaaaa".into() },
            Change { entity_type: ENTITY_TASK_DEPENDENCY.into(), entity_id: edge_ab.clone(), field: "depends_on_id".into(), value: json!(task_b.id), hlc: "2026-12-14T09:01:00.000Z-0000-nodeaaaa".into() },
            Change { entity_type: ENTITY_TASK_DEPENDENCY.into(), entity_id: edge_ab.clone(), field: FIELD_DELETED.into(), value: json!(false), hlc: "2026-12-14T09:01:00.000Z-0000-nodeaaaa".into() },
            Change { entity_type: ENTITY_TASK_DEPENDENCY.into(), entity_id: edge_ba.clone(), field: "task_id".into(), value: json!(task_b.id), hlc: "2026-12-14T09:02:00.000Z-0000-nodebbbb".into() },
            Change { entity_type: ENTITY_TASK_DEPENDENCY.into(), entity_id: edge_ba.clone(), field: "depends_on_id".into(), value: json!(task_a.id), hlc: "2026-12-14T09:02:00.000Z-0000-nodebbbb".into() },
            Change { entity_type: ENTITY_TASK_DEPENDENCY.into(), entity_id: edge_ba.clone(), field: FIELD_DELETED.into(), value: json!(false), hlc: "2026-12-14T09:02:00.000Z-0000-nodebbbb".into() },
        ])
        .unwrap();

        let deps = eng.get_all_task_dependencies().unwrap();
        assert!(!deps.iter().any(|d| d.id == edge_ab));
        assert!(deps.iter().any(|d| d.id == edge_ba));
    }

    #[test]
    fn sequential_subtasks_and_parent_cascade_completion() {
        let now = Utc.with_ymd_and_hms(2026, 12, 14, 9, 0, 0).unwrap();
        let eng = open_test_engine("seqnode1", now);

        let work_list = eng.create_list(List { title: "工作".into(), ..Default::default() }).unwrap();
        let life_list = eng.create_list(List { title: "生活".into(), ..Default::default() }).unwrap();

        let parent = eng.create_task(Task { title: "吃晚饭".into(), list_id: Some(work_list.id.clone()), ..Default::default() }).unwrap();
        let c1 = eng.create_task(Task { title: "洗手".into(), parent_id: Some(parent.id.clone()), ..Default::default() }).unwrap();
        let c2 = eng.create_task(Task { title: "张嘴".into(), parent_id: Some(parent.id.clone()), ..Default::default() }).unwrap();
        let c3 = eng.create_task(Task { title: "吃饭".into(), parent_id: Some(parent.id.clone()), ..Default::default() }).unwrap();
        let grandchild = eng.create_task(Task { title: "咀嚼".into(), parent_id: Some(c3.id.clone()), ..Default::default() }).unwrap();

        assert_eq!(c1.list_id.as_deref(), Some(work_list.id.as_str()));
        assert_eq!(grandchild.list_id.as_deref(), Some(work_list.id.as_str()));
        assert!(c1.sort_key < c2.sort_key && c2.sort_key < c3.sort_key);

        let mut move_fields = Map::new();
        move_fields.insert("list_id".into(), json!(life_list.id));
        eng.update_task_fields(&parent.id, &move_fields).unwrap();
        for id in [&c1.id, &c2.id, &c3.id, &grandchild.id] {
            assert_eq!(eng.get_task(id).unwrap().list_id.as_deref(), Some(life_list.id.as_str()));
        }

        assert!(eng.add_task_dependency(&parent.id, &c1.id).is_err());
        assert!(eng.add_task_dependency(&c1.id, &parent.id).is_err());

        eng.set_task_sequential(&parent.id, true).unwrap();
        let seq_err = eng.complete_task(&c2.id, now).unwrap_err();
        assert_eq!(seq_err.as_blocked().unwrap().blockers[0].id, c1.id);

        let ext_blocker = eng.create_task(Task { title: "做完饭".into(), ..Default::default() }).unwrap();
        eng.add_task_dependency(&c2.id, &ext_blocker.id).unwrap();
        let p_err = eng.complete_task(&parent.id, now).unwrap_err();
        assert_eq!(p_err.as_blocked().unwrap().blockers[0].id, ext_blocker.id);

        eng.complete_task(&ext_blocker.id, now).unwrap();
        eng.complete_task(&parent.id, now).unwrap();
        for id in [&parent.id, &c1.id, &c2.id, &c3.id, &grandchild.id] {
            let got = eng.get_task(id).unwrap();
            assert_eq!(got.status, "done");
            assert!(got.completed_at.is_some());
        }

        let mut reopen = Map::new();
        reopen.insert("status".into(), json!("todo"));
        reopen.insert("completed_at".into(), Value::Null);
        eng.update_task_fields(&parent.id, &reopen).unwrap();
        assert_eq!(eng.get_task(&parent.id).unwrap().status, "todo");
        assert_eq!(eng.get_task(&c1.id).unwrap().status, "done");
    }

    #[test]
    fn workday_calendar_profiles_and_precedence() {
        let sun_thu = workday::WorkdayCalendar::build(
            WorkdayProfile {
                name: "Sun-Thu".into(),
                mode: "weekly".into(),
                weekly_workdays: vec![0, 1, 2, 3, 4],
                ..Default::default()
            },
            &[],
        );
        assert!(sun_thu.is_workday(NaiveDate::from_ymd_opt(2026, 5, 3).unwrap()));
        assert!(!sun_thu.is_workday(NaiveDate::from_ymd_opt(2026, 5, 1).unwrap()));

        let shift42 = workday::WorkdayCalendar::build(
            WorkdayProfile {
                name: "4-on-2-off".into(),
                mode: "shift_cycle".into(),
                shift_anchor_date: "2026-05-01".into(),
                shift_pattern: "WWWWOO".into(),
                ..Default::default()
            },
            &[],
        );
        let want_shift = [true, true, true, true, false, false, true, true];
        for (i, want) in want_shift.into_iter().enumerate() {
            let d = NaiveDate::from_ymd_opt(2026, 5, 1 + i as u32).unwrap();
            assert_eq!(shift42.is_workday(d), want);
        }

        let sub_id = "sub-cn-holidays";
        let cached = vec![
            CachedSubEvent {
                subscription_id: sub_id.into(),
                uid: "labor-hol".into(),
                title: "劳动节（休）".into(),
                is_all_day: true,
                start_at: "2026-05-01".into(),
                end_at: "2026-05-04".into(),
                ..Default::default()
            },
            CachedSubEvent {
                subscription_id: sub_id.into(),
                uid: "labor-makeup".into(),
                title: "劳动节（调休上班）".into(),
                is_all_day: true,
                start_at: "2026-05-09".into(),
                end_at: "2026-05-10".into(),
                ..Default::default()
            },
        ];
        let cn_cal = workday::WorkdayCalendar::build(
            WorkdayProfile {
                name: "CN-Custom".into(),
                mode: "weekly".into(),
                weekly_workdays: vec![1, 2, 3, 4, 5],
                ics_rules: vec![WorkdayIcsRule {
                    subscription_id: sub_id.into(),
                    role: "keyword".into(),
                    workday_keywords: vec!["班".into(), "补班".into(), "调休上班".into()],
                    holiday_keywords: vec!["休".into(), "假".into()],
                }],
                extra_holidays: vec!["2026-05-05".into(), "2026-05-09".into()],
                extra_workdays: vec!["2026-05-02".into()],
                ..Default::default()
            },
            &cached,
        );
        assert!(!cn_cal.classify(NaiveDate::from_ymd_opt(2026, 5, 1).unwrap()).0);
        assert_eq!(cn_cal.classify(NaiveDate::from_ymd_opt(2026, 5, 2).unwrap()), (true, "个人工作日".into()));
        assert_eq!(cn_cal.classify(NaiveDate::from_ymd_opt(2026, 5, 5).unwrap()), (false, "个人休假".into()));
        assert!(!cn_cal.classify(NaiveDate::from_ymd_opt(2026, 5, 9).unwrap()).0);

        let cn_no_pto = workday::WorkdayCalendar::build(
            WorkdayProfile {
                name: "CN-ICS".into(),
                mode: "weekly".into(),
                weekly_workdays: vec![1, 2, 3, 4, 5],
                ics_rules: vec![WorkdayIcsRule {
                    subscription_id: sub_id.into(),
                    role: "keyword".into(),
                    workday_keywords: vec!["班".into(), "补班".into(), "调休上班".into()],
                    holiday_keywords: vec!["休".into(), "假".into()],
                }],
                ..Default::default()
            },
            &cached,
        );
        assert!(cn_no_pto.classify(NaiveDate::from_ymd_opt(2026, 5, 9).unwrap()).0);
    }

    #[test]
    fn extensible_recurrence_policies_and_end_conditions() {
        let now = Utc.with_ymd_and_hms(2026, 5, 1, 9, 0, 0).unwrap();
        let e = open_test_engine("devrec01", now);

        let sub = e
            .create_calendar_subscription(CalendarSubscription {
                title: "Holiday ICS".into(),
                url: "https://example.invalid/hol.ics".into(),
                enabled: true,
                ..Default::default()
            })
            .unwrap();
        e.replace_subscription_cache(
            &sub.id,
            &[
                CachedSubEvent {
                    subscription_id: sub.id.clone(),
                    uid: "may-day".into(),
                    title: "劳动节（休）".into(),
                    is_all_day: true,
                    start_at: "2026-05-01".into(),
                    end_at: "2026-05-04".into(),
                    ..Default::default()
                },
                CachedSubEvent {
                    subscription_id: sub.id.clone(),
                    uid: "may-makeup".into(),
                    title: "调休上班".into(),
                    is_all_day: true,
                    start_at: "2026-05-09".into(),
                    end_at: "2026-05-10".into(),
                    ..Default::default()
                },
            ],
        )
        .unwrap();

        let prof = e
            .create_workday_profile(WorkdayProfile {
                name: "Default Workdays".into(),
                mode: "weekly".into(),
                weekly_workdays: vec![1, 2, 3, 4, 5],
                ics_rules: vec![WorkdayIcsRule {
                    subscription_id: sub.id.clone(),
                    role: "keyword".into(),
                    workday_keywords: vec!["班".into(), "调休上班".into()],
                    holiday_keywords: vec!["休".into()],
                }],
                is_default: true,
                ..Default::default()
            })
            .unwrap();

        let monthly_pol = RecurrencePolicy {
            profile_id: prof.id.clone(),
            holiday_policy: "next_workday".into(),
            end_type: "count".into(),
            end_count: 3,
            ..Default::default()
        };
        let previews = e
            .preview_task_recurrence("FREQ=MONTHLY;INTERVAL=1", "SCHEDULE", Some(&monthly_pol), "2026-05-01", 5)
            .unwrap();
        let got_dates: Vec<&str> = previews.iter().map(|p| p.date.as_str()).collect();
        assert_eq!(got_dates, vec!["2026-05-04", "2026-06-01", "2026-07-01"]);

        let workday_pol = RecurrencePolicy {
            profile_id: prof.id.clone(),
            holiday_policy: "skip_offday".into(),
            end_type: "until".into(),
            end_until: "2026-05-09".into(),
            ..Default::default()
        };
        let wd_prev = e
            .preview_task_recurrence("FREQ=DAILY;INTERVAL=1", "SCHEDULE", Some(&workday_pol), "2026-05-01", 10)
            .unwrap();
        let got_wd: Vec<&str> = wd_prev.iter().map(|p| p.date.as_str()).collect();
        assert_eq!(
            got_wd,
            vec!["2026-05-04", "2026-05-05", "2026-05-06", "2026-05-07", "2026-05-08", "2026-05-09"]
        );

        let first_wd = e
            .preview_task_recurrence(
                "FREQ=MONTHLY;INTERVAL=1",
                "SCHEDULE",
                Some(&RecurrencePolicy {
                    profile_id: prof.id.clone(),
                    monthly_special: "first_workday".into(),
                    ..Default::default()
                }),
                "2026-05-01",
                2,
            )
            .unwrap();
        assert_eq!(first_wd[0].date, "2026-05-04");
        assert_eq!(first_wd[1].date, "2026-06-01");

        let last_wd = e
            .preview_task_recurrence(
                "FREQ=MONTHLY;INTERVAL=1",
                "SCHEDULE",
                Some(&RecurrencePolicy {
                    profile_id: prof.id.clone(),
                    monthly_special: "last_workday".into(),
                    ..Default::default()
                }),
                "2026-05-01",
                2,
            )
            .unwrap();
        assert_eq!(last_wd[0].date, "2026-05-29");
        assert_eq!(last_wd[1].date, "2026-06-30");

        let prev_wd = e
            .preview_task_recurrence(
                "FREQ=MONTHLY;INTERVAL=1",
                "SCHEDULE",
                Some(&RecurrencePolicy {
                    profile_id: prof.id.clone(),
                    holiday_policy: "prev_workday".into(),
                    ..Default::default()
                }),
                "2026-08-01",
                2,
            )
            .unwrap();
        assert_eq!(prev_wd[0].date, "2026-07-31");
        assert_eq!(prev_wd[1].date, "2026-09-01");

        let off_prev = e
            .preview_task_recurrence(
                "FREQ=DAILY;INTERVAL=1",
                "SCHEDULE",
                Some(&RecurrencePolicy {
                    profile_id: prof.id,
                    holiday_policy: "only_offday".into(),
                    ..Default::default()
                }),
                "2026-05-01",
                3,
            )
            .unwrap();
        let got_off: Vec<&str> = off_prev.iter().map(|p| p.date.as_str()).collect();
        assert_eq!(got_off, vec!["2026-05-01", "2026-05-02", "2026-05-03"]);
    }

    #[test]
    fn workday_profile_sync_convergence() {
        let t0 = Utc.with_ymd_and_hms(2026, 5, 1, 9, 0, 0).unwrap();
        let eng_a = open_test_engine("devsynca", t0);
        let eng_b = open_test_engine("devsyncb", t0);

        let created = eng_a
            .create_workday_profile(WorkdayProfile {
                name: "Shift Team".into(),
                mode: "shift_cycle".into(),
                shift_anchor_date: "2026-05-01".into(),
                shift_pattern: "WWWWOO".into(),
                extra_holidays: vec!["2026-05-03".into()],
                extra_workdays: vec!["2026-05-06".into()],
                is_default: true,
                ..Default::default()
            })
            .unwrap();

        let (_, changes) = eng_a.prepare_pending_batch(200).unwrap().unwrap();
        assert!(!changes.is_empty());
        eng_b.apply_remote_changes(&changes).unwrap();

        let got_b = eng_b.get_workday_profile(&created.id).unwrap();
        assert_eq!(got_b.name, "Shift Team");
        assert_eq!(got_b.mode, "shift_cycle");
        assert_eq!(got_b.shift_pattern, "WWWWOO");
        assert!(got_b.is_default);
        assert_eq!(got_b.extra_holidays.len(), 1);
        assert_eq!(got_b.extra_workdays.len(), 1);
    }

    #[test]
    fn recurring_subtask_preserves_parent_and_relations() {
        let now = Utc.with_ymd_and_hms(2026, 5, 1, 9, 0, 0).unwrap();
        let e = open_test_engine("devsub01", now);

        let list = e.create_list(List { title: "健康习惯".into(), ..Default::default() }).unwrap();
        let parent = e.create_task(Task { title: "每日晨间流程".into(), list_id: Some(list.id.clone()), ..Default::default() }).unwrap();
        let sub = e.create_task(Task { title: "喝温水".into(), parent_id: Some(parent.id.clone()), ..Default::default() }).unwrap();
        let grandchild = e.create_task(Task { title: "准备杯子".into(), parent_id: Some(sub.id.clone()), ..Default::default() }).unwrap();
        let tag = e.create_tag(Tag { name: "晨间".into(), ..Default::default() }).unwrap();
        e.add_task_tag(&sub.id, &tag.id).unwrap();
        let tb = e
            .create_time_block(TimeBlock {
                task_id: sub.id.clone(),
                start_at: "2026-05-01T07:00:00Z".into(),
                end_at: "2026-05-01T07:15:00Z".into(),
                ..Default::default()
            })
            .unwrap();

        let pol = RecurrencePolicy {
            end_type: "count".into(),
            end_count: 2,
            ..Default::default()
        };
        let (tmpl, inst) = e
            .convert_task_to_recurring(&sub.id, "FREQ=DAILY;INTERVAL=1", "SCHEDULE", Some(&pol), "2026-05-01")
            .unwrap();
        assert_eq!(tmpl.parent_id.as_deref(), Some(parent.id.as_str()));
        assert_eq!(inst.parent_id.as_deref(), Some(parent.id.as_str()));
        assert_eq!(inst.list_id.as_deref(), Some(list.id.as_str()));
        assert!(e.get_task(&sub.id).unwrap().deleted);
        assert_eq!(e.get_task(&grandchild.id).unwrap().parent_id.as_deref(), Some(inst.id.as_str()));
        assert_eq!(e.get_tags_for_task(&inst.id).unwrap()[0].id, tag.id);
        assert_eq!(e.get_time_blocks_for_task(&inst.id).unwrap()[0].id, tb.id);

        let next_inst = e.complete_task(&inst.id, now).unwrap().expect("instance #2");
        assert_eq!(next_inst.parent_id.as_deref(), Some(parent.id.as_str()));
        assert_eq!(next_inst.due_date.as_deref(), Some("2026-05-02"));

        let third_inst = e.complete_task(&next_inst.id, now + Duration::days(1)).unwrap();
        assert!(third_inst.is_none());

        let sub2 = e.create_task(Task { title: "拉伸".into(), parent_id: Some(parent.id.clone()), ..Default::default() }).unwrap();
        let (_, inst2) = e.convert_task_to_recurring(&sub2.id, "FREQ=DAILY;INTERVAL=1", "SCHEDULE", None, "2026-05-01").unwrap();
        e.update_recurring_series_rule(
            &inst2.id,
            "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,FR",
            "SCHEDULE",
            Some(&RecurrencePolicy {
                holiday_policy: "next_workday".into(),
                ..Default::default()
            }),
        )
        .unwrap();
        let tmpl2 = e.get_task(inst2.series_id.as_deref().unwrap()).unwrap();
        assert_eq!(tmpl2.rrule.as_deref(), Some("FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,FR"));

        e.clear_recurring_series(&inst2.id).unwrap();
        let cleared = e.get_task(&inst2.id).unwrap();
        assert_eq!(cleared.series_id, None);
        assert_eq!(cleared.parent_id.as_deref(), Some(parent.id.as_str()));
    }
}
