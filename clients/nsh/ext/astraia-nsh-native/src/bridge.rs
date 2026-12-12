use std::sync::Arc;

use astraia_engine::ics::parse_ics;
use astraia_engine::workday::WorkdayCalendar;
use astraia_engine::{
    Attachment, CalendarRangeResult, CalendarSubscription, Event, List, RecurrencePolicy, Tag, Task,
    TaskDependency, TimeBlock, TodaySuggestions, WorkdayProfile,
};
use astraia_protocol::{
    compare_hlc, create_vault, keys_between, unlock_with_password, unlock_with_recovery_key,
    Change, ENTITY_TASK,
};
use astraia_sync::{fetch_key_bundle, refresh_subscription, Syncer};
use chrono::{DateTime, Duration, NaiveDate, TimeZone, Utc};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};

use crate::config::{ClientConfig, ClientState};

#[derive(Debug, Deserialize)]
pub struct SnapshotRequest {
    pub today_date: String,
    pub cal_start_iso: String,
    pub cal_end_iso: String,
    pub today_start_iso: String,
    pub today_end_iso: String,
    pub nav_id: String,
    pub search_query: String,
}

#[derive(Debug, Serialize)]
pub struct EnrichedConflict {
    pub id: String,
    pub entity_type: String,
    pub entity_id: String,
    pub field: String,
    pub task_title: String,
    pub current_notes: String,
    pub losing_value: String,
    pub losing_hlc: String,
    pub winning_hlc: String,
    pub created_at: String,
    pub resolved: bool,
}

#[derive(Debug, Serialize)]
pub struct WorkspaceSnapshot {
    pub lists: Vec<List>,
    pub tags: Vec<Tag>,
    pub all_tasks: Vec<Task>,
    pub all_deps: Vec<TaskDependency>,
    pub view_tasks: Vec<Task>,
    pub today_tasks: Vec<Task>,
    pub inbox_tasks: Vec<Task>,
    pub active_pool_tasks: Vec<Task>,
    pub today_suggestions: TodaySuggestions,
    pub today_calendar: CalendarRangeResult,
    pub calendar_range: CalendarRangeResult,
    pub subscriptions: Vec<CalendarSubscription>,
    pub workday_profiles: Vec<WorkdayProfile>,
    pub conflicts: Vec<EnrichedConflict>,
    pub pending_count: usize,
    pub last_pulled_seq: i64,
    pub client_id: String,
    pub vault_unlocked: bool,
    pub has_key_bundle: bool,
    pub db_path: String,
    pub config: ClientConfig,
}

#[derive(Debug, Serialize)]
pub struct TaskDetail {
    pub task: Task,
    pub tags: Vec<Tag>,
    pub time_blocks: Vec<TimeBlock>,
    pub attachments: Vec<Attachment>,
    pub template_task: Option<Task>,
}

#[derive(Debug, Deserialize)]
pub struct PreferencePatch {
    pub theme: Option<String>,
    pub show_inspector: Option<bool>,
    pub default_cal_view: Option<String>,
}

#[derive(Debug, Deserialize)]
pub struct CreateTaskPayload {
    pub title: String,
    #[serde(default)]
    pub list_id: Option<String>,
    #[serde(default)]
    pub parent_id: Option<String>,
    #[serde(default)]
    pub notes: String,
    #[serde(default)]
    pub priority: i32,
    #[serde(default)]
    pub sort_key: String,
    #[serde(default)]
    pub start_date: Option<String>,
    #[serde(default)]
    pub due_date: Option<String>,
    #[serde(default)]
    pub due_time: Option<String>,
    #[serde(default)]
    pub rrule: Option<String>,
    #[serde(default)]
    pub rrule_mode: Option<String>,
    #[serde(default)]
    pub tag_ids: Vec<String>,
    #[serde(default)]
    pub tag_names: Vec<String>,
}

#[derive(Debug, Serialize)]
pub struct CompleteTaskResult {
    pub ok: bool,
    pub blocked: bool,
    pub message: String,
    pub blockers: Vec<Task>,
    pub next_task: Option<Task>,
}

#[derive(Debug, Serialize)]
pub struct WorkdayPreviewDay {
    pub date: String,
    pub is_workday: bool,
    pub reason: String,
}

#[derive(Debug, Serialize)]
pub struct VaultOutcome {
    pub unlocked: bool,
    pub key_id: String,
    pub recovery_key: Option<String>,
    pub sync_status: String,
}

#[derive(Debug, Serialize)]
pub struct SyncOutcome {
    pub ok: bool,
    pub clock_drift: bool,
    pub message: String,
    pub pulled_batches: usize,
    pub pulled_changes: usize,
    pub snapshot_applied: bool,
    pub snapshot_base_seq: i64,
    pub pushed_changes: usize,
    pub pushed_seq: i64,
}

fn parse_utc(iso: &str) -> Result<DateTime<Utc>, String> {
    DateTime::parse_from_rfc3339(iso.trim())
        .map(|d| d.with_timezone(&Utc))
        .map_err(|e| format!("invalid RFC3339 timestamp {iso:?}: {e}"))
}

fn parse_opt_policy(policy_json: &str) -> Result<Option<RecurrencePolicy>, String> {
    let trimmed = policy_json.trim();
    if trimmed.is_empty() || trimmed == "null" {
        return Ok(None);
    }
    let pol: RecurrencePolicy =
        serde_json::from_str(trimmed).map_err(|e| format!("invalid RecurrencePolicy JSON: {e}"))?;
    Ok(Some(pol))
}

pub fn get_workspace_snapshot(state: &ClientState, req_json: &str) -> Result<String, String> {
    let req: SnapshotRequest =
        serde_json::from_str(req_json).map_err(|e| format!("invalid snapshot request: {e}"))?;
    let eng = &state.engine;

    let lists = eng.list_lists().map_err(|e| e.to_string())?;
    let tags = eng.list_tags().map_err(|e| e.to_string())?;
    let all_tasks = eng.get_all_non_deleted_tasks().map_err(|e| e.to_string())?;
    let all_deps = eng.get_all_task_dependencies().map_err(|e| e.to_string())?;
    let today_tasks = eng.get_my_day_tasks(&req.today_date).map_err(|e| e.to_string())?;
    let inbox_tasks = eng.get_inbox_tasks().map_err(|e| e.to_string())?;
    let active_pool_tasks = eng.get_all_active_tasks().map_err(|e| e.to_string())?;

    let q = req.search_query.trim();
    let view_tasks = if !q.is_empty() {
        eng.search_tasks(q).map_err(|e| e.to_string())?
    } else if req.nav_id == "today" {
        today_tasks.clone()
    } else if req.nav_id == "inbox" {
        inbox_tasks.clone()
    } else if req.nav_id == "all" {
        active_pool_tasks.clone()
    } else if req.nav_id == "completed" {
        eng.get_completed_tasks(200).map_err(|e| e.to_string())?
    } else if let Some(lid) = req.nav_id.strip_prefix("list:") {
        eng.get_tasks_by_list(lid).map_err(|e| e.to_string())?
    } else if let Some(tid) = req.nav_id.strip_prefix("tag:") {
        eng.get_tasks_by_tag(tid).map_err(|e| e.to_string())?
    } else {
        active_pool_tasks.clone()
    };

    let today_suggestions = eng
        .get_today_suggestions(&req.today_date)
        .map_err(|e| e.to_string())?;

    let today_start = parse_utc(&req.today_start_iso)?;
    let today_end = parse_utc(&req.today_end_iso)?;
    let today_calendar = eng
        .get_calendar_range(today_start, today_end)
        .map_err(|e| e.to_string())?;

    let cal_start = parse_utc(&req.cal_start_iso)?;
    let cal_end = parse_utc(&req.cal_end_iso)?;
    let calendar_range = eng
        .get_calendar_range(cal_start, cal_end)
        .map_err(|e| e.to_string())?;

    let subscriptions = eng
        .list_calendar_subscriptions()
        .map_err(|e| e.to_string())?;
    let workday_profiles = eng.list_workday_profiles().map_err(|e| e.to_string())?;

    let raw_conflicts = eng.get_all_unresolved_conflicts().map_err(|e| e.to_string())?;
    let mut conflicts = Vec::with_capacity(raw_conflicts.len());
    for cc in raw_conflicts {
        let (task_title, current_notes) = match eng.get_task(&cc.entity_id) {
            Ok(t) => (t.title, t.notes),
            Err(_) => (cc.entity_id.clone(), String::new()),
        };
        conflicts.push(EnrichedConflict {
            id: cc.id,
            entity_type: cc.entity_type,
            entity_id: cc.entity_id,
            field: cc.field,
            task_title,
            current_notes,
            losing_value: cc.losing_value,
            losing_hlc: cc.losing_hlc,
            winning_hlc: cc.winning_hlc,
            created_at: cc.created_at,
            resolved: cc.resolved,
        });
    }

    let pending_count = eng.pending_delta_count().map_err(|e| e.to_string())?;
    let last_pulled_seq = eng.last_pulled_seq().map_err(|e| e.to_string())?;
    let cfg = state.config.lock().expect("config mutex poisoned").clone();
    let vault_unlocked = state.dek.lock().expect("dek mutex poisoned").is_some();

    let snap = WorkspaceSnapshot {
        lists,
        tags,
        all_tasks,
        all_deps,
        view_tasks,
        today_tasks,
        inbox_tasks,
        active_pool_tasks,
        today_suggestions,
        today_calendar,
        calendar_range,
        subscriptions,
        workday_profiles,
        conflicts,
        pending_count,
        last_pulled_seq,
        client_id: eng.client_id(),
        vault_unlocked,
        has_key_bundle: cfg.key_bundle.is_some(),
        db_path: cfg.db_path.clone(),
        config: cfg,
    };
    serde_json::to_string(&snap).map_err(|e| format!("serialize snapshot: {e}"))
}

pub fn get_task_detail(state: &ClientState, task_id: &str) -> Result<String, String> {
    let eng = &state.engine;
    let task = eng.get_task(task_id).map_err(|e| e.to_string())?;
    let tags = eng.get_tags_for_task(task_id).map_err(|e| e.to_string())?;
    let time_blocks = eng
        .get_time_blocks_for_task(task_id)
        .map_err(|e| e.to_string())?;
    let attachments = eng
        .get_attachments_for_task(task_id)
        .map_err(|e| e.to_string())?;
    let template_task = task
        .series_id
        .as_deref()
        .filter(|sid| !sid.is_empty())
        .and_then(|sid| eng.get_task(sid).ok())
        .filter(|t| !t.deleted);

    serde_json::to_string(&TaskDetail {
        task,
        tags,
        time_blocks,
        attachments,
        template_task,
    })
    .map_err(|e| format!("serialize task detail: {e}"))
}

pub fn update_preferences(state: &ClientState, patch_json: &str) -> Result<String, String> {
    let patch: PreferencePatch =
        serde_json::from_str(patch_json).map_err(|e| format!("invalid preferences patch: {e}"))?;
    let cfg_clone = {
        let mut cfg = state.config.lock().expect("config mutex poisoned");
        if let Some(theme) = patch.theme {
            cfg.theme = theme;
        }
        if let Some(show) = patch.show_inspector {
            cfg.show_inspector = Some(show);
        }
        if let Some(cal) = patch.default_cal_view {
            cfg.default_cal_view = cal;
        }
        state.persist_config(&cfg)?;
        cfg.clone()
    };
    serde_json::to_string(&cfg_clone).map_err(|e| format!("serialize config: {e}"))
}

pub fn save_server_settings(
    state: &ClientState,
    server_url: &str,
    auth_token: &str,
) -> Result<String, String> {
    let cfg_clone = {
        let mut cfg = state.config.lock().expect("config mutex poisoned");
        cfg.server_url = server_url.trim().to_owned();
        cfg.auth_token = auth_token.trim().to_owned();
        state.persist_config(&cfg)?;
        cfg.clone()
    };
    serde_json::to_string(&serde_json::json!({
        "config": cfg_clone,
        "sync_status": state.sync_status_string(),
    }))
    .map_err(|e| format!("serialize settings: {e}"))
}

pub fn ensure_tag_by_name(state: &ClientState, name: &str) -> Result<Tag, String> {
    let trimmed = name.trim();
    if trimmed.is_empty() {
        return Err("tag name cannot be empty".to_owned());
    }
    let existing = state.engine.list_tags().map_err(|e| e.to_string())?;
    for tg in existing {
        if tg.name.eq_ignore_ascii_case(trimmed) || tg.name.to_lowercase() == trimmed.to_lowercase() {
            return Ok(tg);
        }
    }
    state
        .engine
        .create_tag(Tag {
            name: trimmed.to_owned(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())
}

pub fn create_task_payload(state: &ClientState, payload_json: &str) -> Result<String, String> {
    let p: CreateTaskPayload =
        serde_json::from_str(payload_json).map_err(|e| format!("invalid task payload: {e}"))?;
    let title = p.title.trim().to_owned();
    if title.is_empty() {
        return Err("标题不能为空".to_owned());
    }

    let rrule = p.rrule.clone().filter(|s| !s.trim().is_empty());
    let created = if let Some(rr) = rrule {
        let mode = p
            .rrule_mode
            .clone()
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| "SCHEDULE".to_owned());
        let first_due = p
            .due_date
            .clone()
            .filter(|s| !s.trim().is_empty())
            .unwrap_or_else(|| state.engine.now().format("%Y-%m-%d").to_string());
        let (_, inst) = state
            .engine
            .create_recurring_task(
                Task {
                    list_id: p.list_id,
                    parent_id: p.parent_id,
                    title,
                    notes: p.notes,
                    priority: p.priority,
                    sort_key: p.sort_key,
                    start_date: p.start_date,
                    due_time: p.due_time,
                    rrule: Some(rr),
                    rrule_mode: Some(mode),
                    ..Default::default()
                },
                &first_due,
            )
            .map_err(|e| e.to_string())?;
        inst
    } else {
        state
            .engine
            .create_task(Task {
                list_id: p.list_id,
                parent_id: p.parent_id,
                title,
                notes: p.notes,
                priority: p.priority,
                sort_key: p.sort_key,
                start_date: p.start_date,
                due_date: p.due_date,
                due_time: p.due_time,
                ..Default::default()
            })
            .map_err(|e| e.to_string())?
    };

    for tid in &p.tag_ids {
        if !tid.trim().is_empty() {
            let _ = state.engine.add_task_tag(&created.id, tid.trim());
        }
    }
    for tname in &p.tag_names {
        if let Ok(tg) = ensure_tag_by_name(state, tname) {
            let _ = state.engine.add_task_tag(&created.id, &tg.id);
        }
    }

    serde_json::to_string(&created).map_err(|e| format!("serialize created task: {e}"))
}

pub fn complete_task(state: &ClientState, task_id: &str, done: bool) -> Result<String, String> {
    if done {
        let now = state.engine.now();
        match state.engine.complete_task(task_id, now) {
            Ok(next_task) => serde_json::to_string(&CompleteTaskResult {
                ok: true,
                blocked: false,
                message: String::new(),
                blockers: Vec::new(),
                next_task,
            })
            .map_err(|e| format!("serialize result: {e}")),
            Err(err) => {
                if let Some(blocked) = err.as_blocked() {
                    serde_json::to_string(&CompleteTaskResult {
                        ok: false,
                        blocked: true,
                        message: blocked.to_string(),
                        blockers: blocked.blockers.clone(),
                        next_task: None,
                    })
                    .map_err(|e| format!("serialize blocked result: {e}"))
                } else {
                    Err(err.to_string())
                }
            }
        }
    } else {
        let mut fields = Map::new();
        fields.insert("status".to_owned(), Value::String("todo".to_owned()));
        fields.insert("completed_at".to_owned(), Value::Null);
        state
            .engine
            .update_task_fields(task_id, &fields)
            .map_err(|e| e.to_string())?;
        serde_json::to_string(&CompleteTaskResult {
            ok: true,
            blocked: false,
            message: String::new(),
            blockers: Vec::new(),
            next_task: None,
        })
        .map_err(|e| format!("serialize result: {e}"))
    }
}

pub fn convert_task_to_recurring(
    state: &ClientState,
    task_id: &str,
    rrule: &str,
    mode: &str,
    policy_json: &str,
    first_due_date: &str,
) -> Result<String, String> {
    let pol = parse_opt_policy(policy_json)?;
    let (_, inst) = state
        .engine
        .convert_task_to_recurring(task_id, rrule, mode, pol.as_ref(), first_due_date)
        .map_err(|e| e.to_string())?;
    serde_json::to_string(&inst).map_err(|e| format!("serialize converted task: {e}"))
}

pub fn update_recurring_series_rule(
    state: &ClientState,
    task_id: &str,
    rrule: &str,
    mode: &str,
    policy_json: &str,
) -> Result<(), String> {
    let pol = parse_opt_policy(policy_json)?;
    state
        .engine
        .update_recurring_series_rule(task_id, rrule, mode, pol.as_ref())
        .map_err(|e| e.to_string())
}

pub fn preview_task_recurrence(
    state: &ClientState,
    rrule: &str,
    mode: &str,
    policy_json: &str,
    start_date: &str,
    count: u32,
) -> Result<String, String> {
    let pol = parse_opt_policy(policy_json)?;
    let items = state
        .engine
        .preview_task_recurrence(rrule, mode, pol.as_ref(), start_date, count as usize)
        .map_err(|e| e.to_string())?;
    serde_json::to_string(&items).map_err(|e| format!("serialize preview: {e}"))
}

pub fn reorder_tasks(state: &ClientState, ordered_ids_json: &str) -> Result<(), String> {
    let ordered_ids: Vec<String> = serde_json::from_str(ordered_ids_json)
        .map_err(|e| format!("invalid ordered_ids JSON: {e}"))?;
    if ordered_ids.is_empty() {
        return Ok(());
    }
    let keys = keys_between("", "", ordered_ids.len() as isize).map_err(|e| e.to_string())?;
    for (id, key) in ordered_ids.iter().zip(keys.iter()) {
        if let Ok(cur) = state.engine.get_task(id) {
            if cur.sort_key == *key {
                continue;
            }
        }
        let mut fields = Map::new();
        fields.insert("sort_key".to_owned(), Value::String(key.clone()));
        state
            .engine
            .update_task_fields(id, &fields)
            .map_err(|e| e.to_string())?;
    }
    Ok(())
}

pub fn create_or_update_event_exception(
    state: &ClientState,
    series_id: &str,
    original_start_at: &str,
    event_json: &str,
) -> Result<String, String> {
    let ev: Event =
        serde_json::from_str(event_json).map_err(|e| format!("invalid event JSON: {e}"))?;
    let created = state
        .engine
        .create_or_update_event_exception(series_id, original_start_at, ev)
        .map_err(|e| e.to_string())?;
    serde_json::to_string(&created).map_err(|e| format!("serialize event: {e}"))
}

pub fn seed_sample_ics(state: &ClientState, week_start_date: &str) -> Result<String, String> {
    let ws = NaiveDate::parse_from_str(week_start_date.trim(), "%Y-%m-%d")
        .unwrap_or_else(|_| state.engine.now().date_naive());
    let d1 = ws + Duration::days(2);
    let d2 = ws + Duration::days(5);
    let sub = state
        .engine
        .create_calendar_subscription(CalendarSubscription {
            title: "F1 & NBA 公共赛程示例".to_owned(),
            url: "https://example.com/public-sports.ics".to_owned(),
            enabled: true,
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;

    let sample = format!(
        "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n\
         BEGIN:VEVENT\r\nUID:nba-sample-1\r\nDTSTART:{}T113000Z\r\nDTEND:{}T140000Z\r\nSUMMARY:NBA 焦点战：湖人 vs 勇士\r\nLOCATION:Crypto.com Arena\r\nEND:VEVENT\r\n\
         BEGIN:VEVENT\r\nUID:f1-sample-1\r\nDTSTART:{}T190000Z\r\nDTEND:{}T210000Z\r\nSUMMARY:F1 大奖赛正赛\r\nLOCATION:Yas Marina\r\nEND:VEVENT\r\n\
         END:VCALENDAR\r\n",
        d1.format("%Y%m%d"),
        d1.format("%Y%m%d"),
        d2.format("%Y%m%d"),
        d2.format("%Y%m%d"),
    );

    let win_start = Utc.from_utc_datetime(&(ws - Duration::days(1)).and_hms_opt(0, 0, 0).unwrap());
    let win_end = Utc.from_utc_datetime(&(ws + Duration::days(8)).and_hms_opt(0, 0, 0).unwrap());
    let parsed = parse_ics(&sample, &sub.id, Some(win_start), Some(win_end), state.engine.now())
        .map_err(|e| e.to_string())?;
    state
        .engine
        .replace_subscription_cache(&sub.id, &parsed)
        .map_err(|e| e.to_string())?;
    serde_json::to_string(&sub).map_err(|e| format!("serialize subscription: {e}"))
}

pub fn resolve_conflict(
    state: &ClientState,
    conflict_id: &str,
    strategy: &str,
) -> Result<(), String> {
    let all = state
        .engine
        .get_all_unresolved_conflicts()
        .map_err(|e| e.to_string())?;
    let cc = all
        .into_iter()
        .find(|c| c.id == conflict_id)
        .ok_or_else(|| format!("conflict {conflict_id} not found"))?;

    match strategy {
        "keep_current" => {
            state
                .engine
                .resolve_conflict(conflict_id)
                .map_err(|e| e.to_string())?;
        }
        "use_losing" => {
            let mut fields = Map::new();
            fields.insert("notes".to_owned(), Value::String(cc.losing_value));
            state
                .engine
                .update_task_fields(&cc.entity_id, &fields)
                .map_err(|e| e.to_string())?;
            state
                .engine
                .resolve_conflict(conflict_id)
                .map_err(|e| e.to_string())?;
        }
        "append_merge" => {
            let cur_notes = state
                .engine
                .get_task(&cc.entity_id)
                .map(|t| t.notes)
                .unwrap_or_default();
            let merged = format!("{cur_notes}\n\n---\n[冲突副本]\n{}", cc.losing_value);
            let mut fields = Map::new();
            fields.insert("notes".to_owned(), Value::String(merged));
            state
                .engine
                .update_task_fields(&cc.entity_id, &fields)
                .map_err(|e| e.to_string())?;
            state
                .engine
                .resolve_conflict(conflict_id)
                .map_err(|e| e.to_string())?;
        }
        other => return Err(format!("unknown conflict resolution strategy {other:?}")),
    }
    Ok(())
}

/// Applies a remote losing-HLC `notes` mutation on `task_id` via protocol LWW so UI tests
/// exercise real protocol-v1 conflict generation and `DiffView` merge end-to-end.
pub fn seed_sample_conflict_for_test(state: &ClientState, task_id: &str) -> Result<String, String> {
    let tid = if task_id.trim().is_empty() {
        let created = state
            .engine
            .create_task(Task {
                title: "并发长备注冲突示例任务".to_owned(),
                notes: "# 本地主设备备注\n\n- [x] 第一轮评审已完成\n- [ ] 待确认最终同步策略与时间线交互细节\n"
                    .to_owned(),
                ..Default::default()
            })
            .map_err(|e| e.to_string())?;
        created.id
    } else {
        let mut t = state.engine.get_task(task_id).map_err(|e| e.to_string())?;
        if t.notes.chars().count() < 24 {
            let mut fields = Map::new();
            fields.insert(
                "notes".to_owned(),
                Value::String(
                    "# 本地主设备备注\n\n- [x] 第一轮评审已完成\n- [ ] 待确认最终同步策略与时间线交互细节\n"
                        .to_owned(),
                ),
            );
            state
                .engine
                .update_task_fields(&t.id, &fields)
                .map_err(|e| e.to_string())?;
            t = state.engine.get_task(&t.id).map_err(|e| e.to_string())?;
        }
        t.id
    };

    // Determine winning HLC for (task, tid, "notes") and emit an earlier remote HLC
    // from another device node ("b9001122") with >= 20 runes so apply_remote_changes creates a ConflictCopy.
    let snap = state.engine.export_snapshot(0).map_err(|e| e.to_string())?;
    let winning_hlc = snap
        .state
        .into_iter()
        .find(|c| c.entity_type == ENTITY_TASK && c.entity_id == tid && c.field == "notes")
        .map(|c| c.hlc)
        .ok_or_else(|| "missing notes hlc in snapshot".to_owned())?;

    let mut losing_hlc = "2026-12-01T08:00:00.000Z-0000-b9001122".to_owned();
    if compare_hlc(&losing_hlc, &winning_hlc) >= 0 {
        losing_hlc = "2020-01-01T00:00:00.000Z-0000-b9001122".to_owned();
    }

    let remote_notes = "# 离线设备 B 修改版本\n\n- [x] 已补全移动端响应式布局验证\n- [ ] 等待冲突面板手动合并确认\n";
    state
        .engine
        .apply_remote_changes(&[Change {
            entity_type: ENTITY_TASK.to_owned(),
            entity_id: tid.clone(),
            field: "notes".to_owned(),
            value: Value::String(remote_notes.to_owned()),
            hlc: losing_hlc,
        }])
        .map_err(|e| e.to_string())?;

    let conflicts = state
        .engine
        .get_unresolved_conflicts(&tid)
        .map_err(|e| e.to_string())?;
    serde_json::to_string(&conflicts).map_err(|e| format!("serialize seeded conflicts: {e}"))
}

pub fn save_workday_profile(state: &ClientState, profile_json: &str) -> Result<String, String> {
    let profile: WorkdayProfile = serde_json::from_str(profile_json)
        .map_err(|e| format!("invalid WorkdayProfile JSON: {e}"))?;
    if profile.id.trim().is_empty() {
        let created = state
            .engine
            .create_workday_profile(profile)
            .map_err(|e| e.to_string())?;
        serde_json::to_string(&created).map_err(|e| format!("serialize profile: {e}"))
    } else {
        state
            .engine
            .update_workday_profile(profile.clone())
            .map_err(|e| e.to_string())?;
        let updated = state
            .engine
            .get_workday_profile(&profile.id)
            .unwrap_or(profile);
        serde_json::to_string(&updated).map_err(|e| format!("serialize profile: {e}"))
    }
}

pub fn preview_workday_calendar(
    state: &ClientState,
    draft_profile_json: &str,
    start_date: &str,
    days: u32,
) -> Result<String, String> {
    let draft: WorkdayProfile = serde_json::from_str(draft_profile_json)
        .map_err(|e| format!("invalid WorkdayProfile draft JSON: {e}"))?;
    let start_day = NaiveDate::parse_from_str(start_date.trim(), "%Y-%m-%d")
        .unwrap_or_else(|_| state.engine.now().date_naive());
    let span = (days.clamp(1, 90)) as i64;
    let range_start = Utc.from_utc_datetime(&start_day.and_hms_opt(0, 0, 0).unwrap());
    let range_end = Utc.from_utc_datetime(&(start_day + Duration::days(span)).and_hms_opt(0, 0, 0).unwrap());
    let cal_res = state
        .engine
        .get_calendar_range(range_start, range_end)
        .map_err(|e| e.to_string())?;
    let wd_cal = WorkdayCalendar::build(draft, &cal_res.subscription_events);

    let mut out = Vec::with_capacity(span as usize);
    for i in 0..span {
        let d = start_day + Duration::days(i);
        let (is_workday, reason) = wd_cal.classify(d);
        out.push(WorkdayPreviewDay {
            date: d.format("%Y-%m-%d").to_string(),
            is_workday,
            reason,
        });
    }
    serde_json::to_string(&out).map_err(|e| format!("serialize workday preview: {e}"))
}

pub fn create_vault_blocking(state: &Arc<ClientState>, master_password: &str) -> Result<String, String> {
    if master_password.trim().is_empty() {
        return Err("主密码不能为空".to_owned());
    }
    let (key_id, server_url, auth_token) = {
        let cfg = state.config.lock().expect("config mutex poisoned");
        (
            cfg.key_id.clone(),
            cfg.server_url.clone(),
            cfg.auth_token.clone(),
        )
    };
    let params = state.argon2_params();
    let (dek, rec_key, bundle) =
        create_vault(master_password, &key_id, params.as_ref()).map_err(|e| e.to_string())?;

    if !server_url.trim().is_empty() {
        let syncer = Syncer::new(
            state.engine.clone(),
            server_url,
            auth_token,
            dek,
            Some(&bundle.key_id),
        );
        syncer.upload_key_bundle(&bundle).map_err(|e| e.to_string())?;
    }

    {
        let mut dek_guard = state.dek.lock().expect("dek mutex poisoned");
        *dek_guard = Some(dek);
    }
    {
        let mut cfg = state.config.lock().expect("config mutex poisoned");
        cfg.key_id = bundle.key_id.clone();
        cfg.key_bundle = Some(bundle.clone());
        state.persist_config(&cfg)?;
    }

    serde_json::to_string(&VaultOutcome {
        unlocked: true,
        key_id: bundle.key_id,
        recovery_key: Some(rec_key),
        sync_status: state.sync_status_string(),
    })
    .map_err(|e| format!("serialize vault outcome: {e}"))
}

pub fn unlock_vault_blocking(
    state: &Arc<ClientState>,
    secret: &str,
    by_recovery: bool,
) -> Result<String, String> {
    if secret.trim().is_empty() {
        return Err(if by_recovery {
            "恢复密钥不能为空".to_owned()
        } else {
            "主密码不能为空".to_owned()
        });
    }
    let (existing_bundle, server_url, auth_token) = {
        let cfg = state.config.lock().expect("config mutex poisoned");
        (
            cfg.key_bundle.clone(),
            cfg.server_url.clone(),
            cfg.auth_token.clone(),
        )
    };

    let bundle = match existing_bundle {
        Some(b) => b,
        None if !server_url.trim().is_empty() => {
            fetch_key_bundle(&server_url, &auth_token).map_err(|e| e.to_string())?
        }
        None => return Err("本地和服务端均未找到 KeyBundle，请先创建加密库".to_owned()),
    };

    let dek = if by_recovery {
        unlock_with_recovery_key(&bundle, secret).map_err(|e| e.to_string())?
    } else {
        unlock_with_password(&bundle, secret).map_err(|e| e.to_string())?
    };

    {
        let mut dek_guard = state.dek.lock().expect("dek mutex poisoned");
        *dek_guard = Some(dek);
    }
    {
        let mut cfg = state.config.lock().expect("config mutex poisoned");
        cfg.key_id = bundle.key_id.clone();
        cfg.key_bundle = Some(bundle.clone());
        state.persist_config(&cfg)?;
    }

    serde_json::to_string(&VaultOutcome {
        unlocked: true,
        key_id: bundle.key_id,
        recovery_key: None,
        sync_status: state.sync_status_string(),
    })
    .map_err(|e| format!("serialize unlock outcome: {e}"))
}

pub fn sync_once_blocking(state: &Arc<ClientState>) -> Result<String, String> {
    let syncer = state.build_syncer()?;
    let outcome = match syncer.sync_once() {
        Ok(stats) => SyncOutcome {
            ok: true,
            clock_drift: false,
            message: String::new(),
            pulled_batches: stats.pulled_batches,
            pulled_changes: stats.pulled_changes,
            snapshot_applied: stats.snapshot_applied,
            snapshot_base_seq: stats.snapshot_base_seq,
            pushed_changes: stats.pushed_changes,
            pushed_seq: stats.pushed_seq,
        },
        Err(err) => SyncOutcome {
            ok: false,
            clock_drift: err.is_clock_drift(),
            message: err.to_string(),
            pulled_batches: 0,
            pulled_changes: 0,
            snapshot_applied: false,
            snapshot_base_seq: 0,
            pushed_changes: 0,
            pushed_seq: 0,
        },
    };
    serde_json::to_string(&outcome).map_err(|e| format!("serialize sync outcome: {e}"))
}

pub fn upload_snapshot_blocking(state: &Arc<ClientState>) -> Result<String, String> {
    let syncer = state.build_syncer()?;
    let base_seq = syncer.upload_snapshot().map_err(|e| e.to_string())?;
    serde_json::to_string(&serde_json::json!({ "base_seq": base_seq }))
        .map_err(|e| format!("serialize snapshot outcome: {e}"))
}

pub fn refresh_subscription_blocking(state: &Arc<ClientState>, sub_id: &str) -> Result<String, String> {
    refresh_subscription(&state.engine, sub_id).map_err(|e| e.to_string())?;
    serde_json::to_string(&serde_json::json!({ "refreshed": 1 }))
        .map_err(|e| format!("serialize sub outcome: {e}"))
}

pub fn refresh_all_subscriptions_blocking(state: &Arc<ClientState>) -> Result<String, String> {
    let subs = state
        .engine
        .list_calendar_subscriptions()
        .map_err(|e| e.to_string())?;
    let mut refreshed = 0usize;
    let mut errors = Vec::new();
    for sub in subs {
        if !sub.enabled || sub.deleted {
            continue;
        }
        match refresh_subscription(&state.engine, &sub.id) {
            Ok(()) => refreshed += 1,
            Err(e) => errors.push(format!("{}: {e}", sub.title)),
        }
    }
    serde_json::to_string(&serde_json::json!({
        "refreshed": refreshed,
        "error": if errors.is_empty() { Value::Null } else { Value::String(errors.join("; ")) },
    }))
    .map_err(|e| format!("serialize refresh all outcome: {e}"))
}
