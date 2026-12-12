//! Production native module (`astraia-nsh-native`) bridging Astraia Protocol v1,
//! local-first SQLite Engine, and Zero-Knowledge E2EE Sync into `nsh` TypeScript.

mod bridge;
mod config;

use std::sync::Arc;

use astraia_engine::{Event, List, Tag, TimeBlock};
use nsh_core::prelude::*;
use serde_json::{Map, Value};

use crate::bridge::{
    complete_task, convert_task_to_recurring, create_or_update_event_exception, create_task_payload,
    create_vault_blocking, ensure_tag_by_name, get_task_detail, get_workspace_snapshot,
    preview_task_recurrence, preview_workday_calendar, refresh_all_subscriptions_blocking,
    refresh_subscription_blocking, reorder_tasks, resolve_conflict, save_server_settings,
    save_workday_profile, seed_sample_conflict_for_test, seed_sample_ics, sync_once_blocking,
    unlock_vault_blocking, update_preferences, update_recurring_series_rule,
    upload_snapshot_blocking,
};
use crate::config::ClientState;

#[native_module("astraia-nsh-native")]
fn native(registry: &mut Registry) {
    registry.class::<AstraiaClient>();
}

/// Local-first E2EE AstraiaTodo engine & sync controller exposed to `nsh` UI.
#[class]
pub struct AstraiaClient {
    state: Arc<ClientState>,
}

async fn run_blocking_thread<F>(job: F) -> Result<String, String>
where
    F: FnOnce() -> Result<String, String> + Send + 'static,
{
    let (tx, rx) = tokio::sync::oneshot::channel();
    std::thread::spawn(move || {
        let _ = tx.send(job());
    });
    rx.await
        .map_err(|_| "native worker thread dropped".to_owned())?
}

#[class]
impl AstraiaClient {
    /// Opens SQLite engine + optional ClientConfig JSON, with optional fixed `now_iso` & fast Argon2 mode for tests.
    pub fn new(
        db_path: String,
        config_path: String,
        now_iso: String,
        fast_argon2: bool,
    ) -> Result<Self, String> {
        let state = ClientState::new(&db_path, &config_path, &now_iso, fast_argon2)?;
        Ok(Self { state })
    }

    /// Sets deterministic UTC clock timestamp override (`""` resets to system UTC).
    pub fn set_now_iso(&self, now_iso: String) -> Result<(), String> {
        self.state.set_now_iso(&now_iso)
    }

    /// Returns persisted local `ClientConfig` as JSON.
    pub fn get_config_json(&self) -> Result<String, String> {
        let cfg = self.state.config.lock().expect("config mutex poisoned").clone();
        serde_json::to_string(&cfg).map_err(|e| format!("serialize config: {e}"))
    }

    /// Updates and persists UI preferences (`theme`, `show_inspector`, `default_cal_view`).
    pub fn update_preferences_json(&self, patch_json: String) -> Result<String, String> {
        update_preferences(&self.state, &patch_json)
    }

    /// Saves server URL and bearer token into `ClientConfig`.
    pub fn save_server_settings(
        &self,
        server_url: String,
        auth_token: String,
    ) -> Result<String, String> {
        save_server_settings(&self.state, &server_url, &auth_token)
    }

    /// Loads full workspace projection (lists, tags, tasks, deps, calendar, conflicts, sync status) in one call.
    pub fn get_workspace_snapshot_json(&self, req_json: String) -> Result<String, String> {
        get_workspace_snapshot(&self.state, &req_json)
    }

    /// Loads detail records (tags, time blocks, attachments, recurring template) for `task_id`.
    pub fn get_task_detail_json(&self, task_id: String) -> Result<String, String> {
        get_task_detail(&self.state, &task_id)
    }

    /// Loads an `Event` by id.
    pub fn get_event_json(&self, event_id: String) -> Result<String, String> {
        let ev = self
            .state
            .engine
            .get_event(&event_id)
            .map_err(|e| e.to_string())?;
        serde_json::to_string(&ev).map_err(|e| format!("serialize event: {e}"))
    }

    /// Creates a new list or calendar container.
    pub fn create_list_json(&self, title: String, kind: String) -> Result<String, String> {
        let trimmed = title.trim().to_owned();
        if trimmed.is_empty() {
            return Err("清单名称不能为空".to_owned());
        }
        let created = self
            .state
            .engine
            .create_list(List {
                title: trimmed,
                kind,
                ..Default::default()
            })
            .map_err(|e| e.to_string())?;
        serde_json::to_string(&created).map_err(|e| format!("serialize list: {e}"))
    }

    /// Creates a new tag.
    pub fn create_tag_json(&self, name: String) -> Result<String, String> {
        let trimmed = name.trim().to_owned();
        if trimmed.is_empty() {
            return Err("标签名称不能为空".to_owned());
        }
        let created = self
            .state
            .engine
            .create_tag(Tag {
                name: trimmed,
                ..Default::default()
            })
            .map_err(|e| e.to_string())?;
        serde_json::to_string(&created).map_err(|e| format!("serialize tag: {e}"))
    }

    /// Finds an existing tag case-insensitively or creates a new one.
    pub fn ensure_tag_by_name_json(&self, name: String) -> Result<String, String> {
        let tg = ensure_tag_by_name(&self.state, &name)?;
        serde_json::to_string(&tg).map_err(|e| format!("serialize tag: {e}"))
    }

    /// Creates a task or recurring task series + attaches tags from JSON payload.
    pub fn create_task_json(&self, payload_json: String) -> Result<String, String> {
        create_task_payload(&self.state, &payload_json)
    }

    /// Applies partial field-level LWW updates to a task.
    pub fn update_task_fields_json(&self, task_id: String, fields_json: String) -> Result<(), String> {
        let fields: Map<String, Value> =
            serde_json::from_str(&fields_json).map_err(|e| format!("invalid fields JSON: {e}"))?;
        self.state
            .engine
            .update_task_fields(&task_id, &fields)
            .map_err(|e| e.to_string())
    }

    /// Applies partial field-level LWW updates to any entity type.
    pub fn update_entity_fields_json(
        &self,
        entity_type: String,
        entity_id: String,
        fields_json: String,
    ) -> Result<(), String> {
        let fields: Map<String, Value> =
            serde_json::from_str(&fields_json).map_err(|e| format!("invalid fields JSON: {e}"))?;
        self.state
            .engine
            .update_entity_fields(&entity_type, &entity_id, &fields)
            .map_err(|e| e.to_string())
    }

    /// Completes or reopens a task; enforces dependency hard locks and spawns next recurring occurrence.
    pub fn complete_task_json(&self, task_id: String, done: bool) -> Result<String, String> {
        complete_task(&self.state, &task_id, done)
    }

    /// Enables or disables sequential subtask ordering on a parent task.
    pub fn set_task_sequential(&self, task_id: String, sequential: bool) -> Result<(), String> {
        self.state
            .engine
            .set_task_sequential(&task_id, sequential)
            .map_err(|e| e.to_string())
    }

    /// Adds an explicit prerequisite dependency (`task_id` waits on `depends_on_id`).
    pub fn add_task_dependency(&self, task_id: String, depends_on_id: String) -> Result<(), String> {
        self.state
            .engine
            .add_task_dependency(&task_id, &depends_on_id)
            .map(|_| ())
            .map_err(|e| e.to_string())
    }

    /// Removes an explicit prerequisite dependency.
    pub fn remove_task_dependency(
        &self,
        task_id: String,
        depends_on_id: String,
    ) -> Result<(), String> {
        self.state
            .engine
            .remove_task_dependency(&task_id, &depends_on_id)
            .map_err(|e| e.to_string())
    }

    /// Schedules a task into My Day (`start_date = local_date`) while preserving `due_date`.
    pub fn add_task_to_today(&self, task_id: String, local_date: String) -> Result<(), String> {
        self.state
            .engine
            .add_task_to_today(&task_id, &local_date)
            .map_err(|e| e.to_string())
    }

    /// Clears `start_date` while preserving `due_date`.
    pub fn remove_task_from_today(&self, task_id: String) -> Result<(), String> {
        self.state
            .engine
            .remove_task_from_today(&task_id)
            .map_err(|e| e.to_string())
    }

    /// Attaches a tag to a task.
    pub fn add_task_tag(&self, task_id: String, tag_id: String) -> Result<(), String> {
        self.state
            .engine
            .add_task_tag(&task_id, &tag_id)
            .map(|_| ())
            .map_err(|e| e.to_string())
    }

    /// Detaches a tag from a task.
    pub fn remove_task_tag(&self, task_id: String, tag_id: String) -> Result<(), String> {
        self.state
            .engine
            .remove_task_tag(&task_id, &tag_id)
            .map_err(|e| e.to_string())
    }

    /// Converts an ordinary task into a recurring task series.
    pub fn convert_task_to_recurring_json(
        &self,
        task_id: String,
        rrule: String,
        mode: String,
        policy_json: String,
        first_due_date: String,
    ) -> Result<String, String> {
        convert_task_to_recurring(
            &self.state,
            &task_id,
            &rrule,
            &mode,
            &policy_json,
            &first_due_date,
        )
    }

    /// Updates RRULE, mode, and workday recurrence policy for an existing recurring series.
    pub fn update_recurring_series_rule_json(
        &self,
        task_id: String,
        rrule: String,
        mode: String,
        policy_json: String,
    ) -> Result<(), String> {
        update_recurring_series_rule(&self.state, &task_id, &rrule, &mode, &policy_json)
    }

    /// Stops recurrence on a task and tombstones its series template.
    pub fn clear_recurring_series(&self, task_id: String) -> Result<(), String> {
        self.state
            .engine
            .clear_recurring_series(&task_id)
            .map_err(|e| e.to_string())
    }

    /// Previews the next N occurrences under the given RRULE and workday policy.
    pub fn preview_task_recurrence_json(
        &self,
        rrule: String,
        mode: String,
        policy_json: String,
        start_date: String,
        count: u32,
    ) -> Result<String, String> {
        preview_task_recurrence(&self.state, &rrule, &mode, &policy_json, &start_date, count)
    }

    /// Persists Fractional Indexing `sort_key` order for the provided task ID array JSON.
    pub fn reorder_tasks_json(&self, ordered_ids_json: String) -> Result<(), String> {
        reorder_tasks(&self.state, &ordered_ids_json)
    }

    /// Soft-deletes an entity via `_deleted = true` tombstone.
    pub fn delete_entity(&self, entity_type: String, entity_id: String) -> Result<(), String> {
        self.state
            .engine
            .delete_entity(&entity_type, &entity_id)
            .map_err(|e| e.to_string())
    }

    /// Restores a soft-deleted entity (`_deleted = false`).
    pub fn restore_entity(&self, entity_type: String, entity_id: String) -> Result<(), String> {
        self.state
            .engine
            .restore_entity(&entity_type, &entity_id)
            .map_err(|e| e.to_string())
    }

    /// Creates a calendar `Event`.
    pub fn create_event_json(&self, event_json: String) -> Result<String, String> {
        let ev: Event =
            serde_json::from_str(&event_json).map_err(|e| format!("invalid Event JSON: {e}"))?;
        let created = self
            .state
            .engine
            .create_event(ev)
            .map_err(|e| e.to_string())?;
        serde_json::to_string(&created).map_err(|e| format!("serialize event: {e}"))
    }

    /// Excludes a single occurrence from a recurring event via EXDATE.
    pub fn exclude_event_occurrence(
        &self,
        series_id: String,
        original_start_at: String,
    ) -> Result<(), String> {
        self.state
            .engine
            .exclude_event_occurrence(&series_id, &original_start_at)
            .map_err(|e| e.to_string())
    }

    /// Restores a previously excluded event occurrence.
    pub fn restore_event_occurrence(
        &self,
        series_id: String,
        original_start_at: String,
    ) -> Result<(), String> {
        self.state
            .engine
            .restore_event_occurrence(&series_id, &original_start_at)
            .map_err(|e| e.to_string())
    }

    /// Creates or updates a single-occurrence exception override for a recurring event.
    pub fn create_or_update_event_exception_json(
        &self,
        series_id: String,
        original_start_at: String,
        event_json: String,
    ) -> Result<String, String> {
        create_or_update_event_exception(&self.state, &series_id, &original_start_at, &event_json)
    }

    /// Creates a `TimeBlock` scheduling `task_id` across `[start_at, end_at)`.
    pub fn create_time_block_json(
        &self,
        task_id: String,
        start_at: String,
        end_at: String,
    ) -> Result<String, String> {
        let tb = self
            .state
            .engine
            .create_time_block(TimeBlock {
                task_id,
                start_at,
                end_at,
                ..Default::default()
            })
            .map_err(|e| e.to_string())?;
        serde_json::to_string(&tb).map_err(|e| format!("serialize time block: {e}"))
    }

    /// Creates a synced `CalendarSubscription` configuration.
    pub fn create_subscription_json(&self, title: String, url: String) -> Result<String, String> {
        let sub = self
            .state
            .engine
            .create_calendar_subscription(astraia_engine::CalendarSubscription {
                title: title.trim().to_owned(),
                url: url.trim().to_owned(),
                enabled: true,
                ..Default::default()
            })
            .map_err(|e| e.to_string())?;
        serde_json::to_string(&sub).map_err(|e| format!("serialize subscription: {e}"))
    }

    /// Populates sample F1 & NBA events strictly inside local `subscription_events_cache`.
    pub fn seed_sample_ics_json(&self, week_start_date: String) -> Result<String, String> {
        seed_sample_ics(&self.state, &week_start_date)
    }

    /// Resolves an unresolved conflict copy using `keep_current`, `use_losing`, or `append_merge`.
    pub fn resolve_conflict_json(
        &self,
        conflict_id: String,
        strategy: String,
    ) -> Result<(), String> {
        resolve_conflict(&self.state, &conflict_id, &strategy)
    }

    /// Seeds a deterministic protocol-v1 long-notes conflict copy for UI verification.
    pub fn seed_sample_conflict_for_test_json(&self, task_id: String) -> Result<String, String> {
        seed_sample_conflict_for_test(&self.state, &task_id)
    }

    /// Creates or updates a `WorkdayProfile`.
    pub fn save_workday_profile_json(&self, profile_json: String) -> Result<String, String> {
        save_workday_profile(&self.state, &profile_json)
    }

    /// Soft-deletes a `WorkdayProfile`.
    pub fn delete_workday_profile(&self, id: String) -> Result<(), String> {
        self.state
            .engine
            .delete_workday_profile(&id)
            .map_err(|e| e.to_string())
    }

    /// Evaluates a draft `WorkdayProfile` over `days` days from `start_date`.
    pub fn preview_workday_calendar_json(
        &self,
        draft_profile_json: String,
        start_date: String,
        days: u32,
    ) -> Result<String, String> {
        preview_workday_calendar(&self.state, &draft_profile_json, &start_date, days)
    }

    /// Creates a new dual-layer Argon2id + recovery key E2EE vault on a background OS thread.
    pub async fn create_vault_async(
        this: Instance<Self>,
        master_password: String,
    ) -> Result<String, String> {
        let state = this.with(|c| c.state.clone());
        run_blocking_thread(move || create_vault_blocking(&state, &master_password)).await
    }

    /// Unlocks the E2EE KeyBundle via master password or Base32 recovery key on a background OS thread.
    pub async fn unlock_vault_async(
        this: Instance<Self>,
        secret: String,
        by_recovery: bool,
    ) -> Result<String, String> {
        let state = this.with(|c| c.state.clone());
        run_blocking_thread(move || unlock_vault_blocking(&state, &secret, by_recovery)).await
    }

    /// Runs Pull-Apply-Push synchronization against the configured server off the UI thread.
    pub async fn sync_once_async(this: Instance<Self>) -> Result<String, String> {
        let state = this.with(|c| c.state.clone());
        run_blocking_thread(move || sync_once_blocking(&state)).await
    }

    /// Uploads an encrypted full snapshot off the UI thread.
    pub async fn upload_snapshot_async(this: Instance<Self>) -> Result<String, String> {
        let state = this.with(|c| c.state.clone());
        run_blocking_thread(move || upload_snapshot_blocking(&state)).await
    }

    /// Fetches and caches a single external ICS subscription feed off the UI thread.
    pub async fn refresh_subscription_async(
        this: Instance<Self>,
        sub_id: String,
    ) -> Result<String, String> {
        let state = this.with(|c| c.state.clone());
        run_blocking_thread(move || refresh_subscription_blocking(&state, &sub_id)).await
    }

    /// Refreshes all enabled external ICS subscriptions off the UI thread.
    pub async fn refresh_all_subscriptions_async(this: Instance<Self>) -> Result<String, String> {
        let state = this.with(|c| c.state.clone());
        run_blocking_thread(move || refresh_all_subscriptions_blocking(&state)).await
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::net::TcpListener;
    use std::path::PathBuf;
    use std::process::{Child, Command, Stdio};
    use std::time::{Duration, Instant};

    struct TempDirGuard(PathBuf);

    impl TempDirGuard {
        fn new(prefix: &str) -> Self {
            let dir = std::env::temp_dir().join(format!(
                "{prefix}-{}-{}",
                std::process::id(),
                chrono::Utc::now().timestamp_nanos_opt().unwrap_or(0)
            ));
            std::fs::create_dir_all(&dir).expect("create temp dir");
            Self(dir)
        }
    }

    impl Drop for TempDirGuard {
        fn drop(&mut self) {
            let _ = std::fs::remove_dir_all(&self.0);
        }
    }

    struct ChildGuard(Option<Child>);

    impl Drop for ChildGuard {
        fn drop(&mut self) {
            if let Some(mut c) = self.0.take() {
                let _ = c.kill();
                let _ = c.wait();
            }
        }
    }

    #[test]
    fn native_client_crud_hard_lock_conflicts_workdays_and_ics_isolation() {
        let state = ClientState::new(":memory:", "", "2026-12-14T10:00:00Z", true)
            .expect("open in-memory ClientState");

        // 1. Create parent & sequential subtasks -> hard lock test
        let parent_raw = create_task_payload(
            &state,
            r#"{"title":"发布准备","priority":2,"due_date":"2026-12-14","tag_names":["工作"]}"#,
        )
        .expect("create parent");
        let parent: serde_json::Value = serde_json::from_str(&parent_raw).unwrap();
        let pid = parent["id"].as_str().unwrap().to_owned();

        state
            .engine
            .set_task_sequential(&pid, true)
            .expect("set sequential");

        let sub1_raw = create_task_payload(
            &state,
            &format!(r#"{{"title":"步骤一","parent_id":"{pid}"}}"#),
        )
        .unwrap();
        let sub1: serde_json::Value = serde_json::from_str(&sub1_raw).unwrap();
        let sub2_raw = create_task_payload(
            &state,
            &format!(r#"{{"title":"步骤二","parent_id":"{pid}"}}"#),
        )
        .unwrap();
        let sub2: serde_json::Value = serde_json::from_str(&sub2_raw).unwrap();

        let blocked_raw = complete_task(&state, sub2["id"].as_str().unwrap(), true).unwrap();
        let blocked: serde_json::Value = serde_json::from_str(&blocked_raw).unwrap();
        assert_eq!(blocked["blocked"], true);
        assert_eq!(blocked["ok"], false);

        let ok1 = complete_task(&state, sub1["id"].as_str().unwrap(), true).unwrap();
        assert_eq!(serde_json::from_str::<Value>(&ok1).unwrap()["ok"], true);
        let ok2 = complete_task(&state, sub2["id"].as_str().unwrap(), true).unwrap();
        assert_eq!(serde_json::from_str::<Value>(&ok2).unwrap()["ok"], true);

        // 2. ICS seed must NOT create sync_clocks entries for events
        let before_pending = state.engine.pending_delta_count().unwrap();
        seed_sample_ics(&state, "2026-12-14").expect("seed sample ics");
        let after_pending = state.engine.pending_delta_count().unwrap();
        // Only the CalendarSubscription metadata enters sync_clocks (+6 fields), cached VEVENTs stay local.
        assert!(after_pending > before_pending);
        let cached_count: i64 = state
            .engine
            .with_connection(|c| {
                c.query_row("SELECT COUNT(*) FROM subscription_events_cache", [], |r| {
                    r.get(0)
                })
                .map_err(Into::into)
            })
            .unwrap();
        assert_eq!(cached_count, 2);

        // 3. Workday profile + 14-day preview
        let wp_raw = save_workday_profile(
            &state,
            r#"{"id":"","name":"标准双休","mode":"weekly","weekly_workdays":[1,2,3,4,5],"shift_anchor_date":"","shift_pattern":"","ics_rules":[],"extra_holidays":["2026-12-15"],"extra_workdays":[],"is_default":true,"deleted":false}"#,
        )
        .unwrap();
        let preview_raw = preview_workday_calendar(&state, &wp_raw, "2026-12-14", 14).unwrap();
        let preview: Vec<serde_json::Value> = serde_json::from_str(&preview_raw).unwrap();
        assert_eq!(preview.len(), 14);
        assert_eq!(preview[0]["date"], "2026-12-14");
        assert_eq!(preview[0]["is_workday"], true);
        assert_eq!(preview[1]["date"], "2026-12-15");
        assert_eq!(preview[1]["is_workday"], false);
        assert_eq!(preview[1]["reason"], "个人休假");

        // 4. Conflict creation & append merge
        let conf_raw = seed_sample_conflict_for_test(&state, "").unwrap();
        let confs: Vec<serde_json::Value> = serde_json::from_str(&conf_raw).unwrap();
        assert_eq!(confs.len(), 1);
        let cid = confs[0]["id"].as_str().unwrap();
        let task_id = confs[0]["entity_id"].as_str().unwrap();
        resolve_conflict(&state, cid, "append_merge").unwrap();
        let merged_task = state.engine.get_task(task_id).unwrap();
        assert!(merged_task.notes.contains("[冲突副本]"));
        assert!(state.engine.get_all_unresolved_conflicts().unwrap().is_empty());
    }

    #[test]
    fn live_nsh_bridge_two_clients_sync_against_real_go_sync_server() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR"))
            .join("../../../../")
            .canonicalize()
            .expect("canonicalize repo root");
        let tmp = TempDirGuard::new("astraia-nsh-bridge-sync");
        let server_bin = tmp.0.join("sync-server");
        let server_db = tmp.0.join("server.db");

        let build_out = Command::new("go")
            .current_dir(&root)
            .env("CGO_ENABLED", "0")
            .args(["build", "-o", server_bin.to_str().unwrap(), "./cmd/sync-server"])
            .output()
            .expect("build Go sync-server");
        assert!(
            build_out.status.success(),
            "go build failed: {}",
            String::from_utf8_lossy(&build_out.stderr)
        );

        let listener = TcpListener::bind("127.0.0.1:0").expect("bind ephemeral port");
        let port = listener.local_addr().unwrap().port();
        drop(listener);
        let addr = format!("127.0.0.1:{port}");
        let base_url = format!("http://{addr}");
        let token = "phase2-bridge-sync-token";

        let child = Command::new(&server_bin)
            .args([
                "-addr",
                &addr,
                "-db",
                server_db.to_str().unwrap(),
                "-token",
                token,
            ])
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .spawn()
            .expect("spawn Go sync-server");
        let _guard = ChildGuard(Some(child));

        // Wait until TCP port accepts connections
        let deadline = Instant::now() + Duration::from_secs(5);
        while Instant::now() < deadline {
            if std::net::TcpStream::connect(&addr).is_ok() {
                break;
            }
            std::thread::sleep(Duration::from_millis(50));
        }

        let state_a = ClientState::new(
            tmp.0.join("a.db").to_str().unwrap(),
            tmp.0.join("a.json").to_str().unwrap(),
            "",
            true,
        )
        .unwrap();
        let state_b = ClientState::new(
            tmp.0.join("b.db").to_str().unwrap(),
            tmp.0.join("b.json").to_str().unwrap(),
            "",
            true,
        )
        .unwrap();

        save_server_settings(&state_a, &base_url, token).unwrap();
        save_server_settings(&state_b, &base_url, token).unwrap();

        let vault_raw = create_vault_blocking(&state_a, "astraia-phase2-pw").unwrap();
        let vault: serde_json::Value = serde_json::from_str(&vault_raw).unwrap();
        assert_eq!(vault["unlocked"], true);

        let task_raw =
            create_task_payload(&state_a, r#"{"title":"跨端同步任务","priority":3}"#).unwrap();
        let task_v: serde_json::Value = serde_json::from_str(&task_raw).unwrap();
        let tid = task_v["id"].as_str().unwrap().to_owned();

        let sync_a_raw = sync_once_blocking(&state_a).unwrap();
        let sync_a: serde_json::Value = serde_json::from_str(&sync_a_raw).unwrap();
        assert_eq!(sync_a["ok"], true);
        assert!(sync_a["pushed_changes"].as_u64().unwrap() > 0);

        // Client B fetches KeyBundle from Go server, unlocks with password, and pulls Client A's task
        unlock_vault_blocking(&state_b, "astraia-phase2-pw", false).unwrap();
        let sync_b_raw = sync_once_blocking(&state_b).unwrap();
        let sync_b: serde_json::Value = serde_json::from_str(&sync_b_raw).unwrap();
        assert_eq!(sync_b["ok"], true);

        let got = state_b.engine.get_task(&tid).expect("Client B received task");
        assert_eq!(got.title, "跨端同步任务");
        assert_eq!(got.priority, 3);
    }
}
