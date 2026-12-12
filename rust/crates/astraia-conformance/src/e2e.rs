use std::sync::Arc;

use astraia_engine::{
    Attachment, CalendarSubscription, Engine, EngineOptions, Event, Tag, Task, TimeBlock,
};
use astraia_protocol::{
    create_vault, recurring_task_instance_id, unlock_with_password, unlock_with_recovery_key,
    Argon2Params, DEK_SIZE, ENTITY_TASK,
};
use astraia_sync::{fetch_key_bundle, Syncer};
use chrono::{Duration, TimeZone, Utc};
use serde_json::{json, Map};

use crate::fault_server::FaultServer;
use crate::vectors::canonical_changes_json;

#[derive(Debug, Clone)]
pub struct E2EResult {
    pub name: &'static str,
    pub passed: bool,
    pub err: Option<String>,
}

pub fn run_all_e2e() -> Result<Vec<E2EResult>, String> {
    type Scenario = (&'static str, fn() -> Result<(), String>);
    let scenarios: &[Scenario] = &[
        (
            "weak_network_drop_after_commit_idempotent_retry",
            run_scenario_weak_net_retry,
        ),
        (
            "410_gone_snapshot_recovery_preserves_pending",
            run_scenario_410_recovery,
        ),
        (
            "422_clock_drift_stops_retry_and_recovers",
            run_scenario_422_clock_drift,
        ),
        (
            "two_client_full_convergence_e2ee_and_blobs",
            run_scenario_full_two_client_convergence,
        ),
    ];

    let mut results = Vec::with_capacity(scenarios.len());
    let mut first_err: Option<String> = None;
    for &(name, fn_ptr) in scenarios {
        match fn_ptr() {
            Ok(()) => results.push(E2EResult {
                name,
                passed: true,
                err: None,
            }),
            Err(e) => {
                if first_err.is_none() {
                    first_err = Some(format!("{name}: {e}"));
                }
                results.push(E2EResult {
                    name,
                    passed: false,
                    err: Some(e),
                });
            }
        }
    }

    if let Some(e) = first_err {
        Err(e)
    } else {
        Ok(results)
    }
}

fn run_scenario_weak_net_retry() -> Result<(), String> {
    let now = Utc.with_ymd_and_hms(2026, 12, 12, 12, 0, 0).unwrap();
    let fs = FaultServer::start("tok-e2e", now)?;
    let dek = [0x22u8; DEK_SIZE];

    let eng = Arc::new(
        Engine::open(
            ":memory:",
            EngineOptions {
                client_id: Some("clientaa".into()),
                now: Some(Arc::new(move || now)),
                ..Default::default()
            },
        )
        .map_err(|e| e.to_string())?,
    );
    let syncer = Syncer::new(Arc::clone(&eng), fs.url(), "tok-e2e", dek, Some("k_1"));

    let task = eng
        .create_task(Task {
            title: "Weak net task".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;

    // Arm drop-after-commit: server commits seq=1 then severs TCP connection.
    fs.drop_next_push_after_commit();
    if syncer.sync_once().is_ok() {
        return Err("expected transport error on dropped push, got Ok".to_owned());
    }
    let pending = eng.pending_delta_count().map_err(|e| e.to_string())?;
    if pending == 0 {
        return Err("pending_deltas should remain queued after dropped response".to_owned());
    }

    // Retry: client MUST reuse identical batch_id; server returns duplicate=true with seq=1.
    let stats = syncer.sync_once().map_err(|e| format!("retry sync_once failed: {e}"))?;
    if stats.pushed_seq != 1 {
        return Err(format!(
            "expected idempotent retry to land on server_seq=1, got {}",
            stats.pushed_seq
        ));
    }
    let (latest, _) = fs.store().get_info()?;
    if latest != 1 {
        return Err(format!("expected server latest_seq=1, got {latest}"));
    }
    let pending_after = eng.pending_delta_count().map_err(|e| e.to_string())?;
    if pending_after != 0 {
        return Err(format!("expected 0 pending deltas after retry, got {pending_after}"));
    }
    let got = eng.get_task(&task.id).map_err(|e| e.to_string())?;
    if got.title != "Weak net task" {
        return Err(format!("task mismatch after retry: {got:?}"));
    }
    Ok(())
}

fn run_scenario_410_recovery() -> Result<(), String> {
    let now = Utc.with_ymd_and_hms(2026, 12, 12, 12, 0, 0).unwrap();
    let fs = FaultServer::start("tok-e2e", now)?;
    let dek = [0x33u8; DEK_SIZE];

    let eng_a = Arc::new(
        Engine::open(
            ":memory:",
            EngineOptions {
                client_id: Some("clientaa".into()),
                now: Some(Arc::new(move || now)),
                ..Default::default()
            },
        )
        .map_err(|e| e.to_string())?,
    );
    let sync_a = Syncer::new(Arc::clone(&eng_a), fs.url(), "tok-e2e", dek, Some("k_1"));

    let t1 = eng_a
        .create_task(Task {
            title: "Server task 1".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    sync_a.sync_once().map_err(|e| e.to_string())?;
    eng_a
        .create_task(Task {
            title: "Server task 2".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    sync_a.sync_once().map_err(|e| e.to_string())?;
    sync_a.upload_snapshot().map_err(|e| e.to_string())?;
    fs.store().compact(2)?;

    let eng_b = Arc::new(
        Engine::open(
            ":memory:",
            EngineOptions {
                client_id: Some("clientbb".into()),
                now: Some(Arc::new(move || now + Duration::seconds(1))),
                ..Default::default()
            },
        )
        .map_err(|e| e.to_string())?,
    );
    let sync_b = Syncer::new(Arc::clone(&eng_b), fs.url(), "tok-e2e", dek, Some("k_1"));

    let offline_task = eng_b
        .create_task(Task {
            title: "Offline B task".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    let stats = sync_b
        .sync_once()
        .map_err(|e| format!("client B sync_once failed: {e}"))?;
    if !stats.snapshot_applied || stats.snapshot_base_seq != 2 {
        return Err(format!(
            "expected 410 Gone snapshot recovery at base_seq=2, got {stats:?}"
        ));
    }

    let got1 = eng_b.get_task(&t1.id).map_err(|e| e.to_string())?;
    if got1.title != "Server task 1" {
        return Err(format!("client B missing snapshot task 1: {got1:?}"));
    }
    sync_a.sync_once().map_err(|e| e.to_string())?;
    let got_off = eng_a
        .get_task(&offline_task.id)
        .map_err(|e| e.to_string())?;
    if got_off.title != "Offline B task" {
        return Err(format!(
            "client A missing client B offline task after 410 recovery: {got_off:?}"
        ));
    }
    Ok(())
}

fn run_scenario_422_clock_drift() -> Result<(), String> {
    let now = Utc.with_ymd_and_hms(2026, 12, 12, 12, 0, 0).unwrap();
    let fs = FaultServer::start("tok-e2e", now)?;
    fs.set_clock_offset_secs(-10 * 60);

    let dek = [0x44u8; DEK_SIZE];
    let eng = Arc::new(
        Engine::open(
            ":memory:",
            EngineOptions {
                client_id: Some("clientaa".into()),
                now: Some(Arc::new(move || now)),
                ..Default::default()
            },
        )
        .map_err(|e| e.to_string())?,
    );
    let syncer = Syncer::new(Arc::clone(&eng), fs.url(), "tok-e2e", dek, Some("k_1"));

    eng.create_task(Task {
        title: "Skewed task".into(),
        ..Default::default()
    })
    .map_err(|e| e.to_string())?;
    let err = syncer.sync_once().unwrap_err();
    if !err.is_clock_drift() {
        return Err(format!("expected ClockDrift error, got {err:?}"));
    }
    let pending = eng.pending_delta_count().map_err(|e| e.to_string())?;
    if pending == 0 {
        return Err("expected pending deltas to remain queued after 422 CLOCK_DRIFT".into());
    }

    fs.set_clock_offset_secs(0);
    syncer
        .sync_once()
        .map_err(|e| format!("sync after clock fix failed: {e}"))?;
    let pending_after = eng.pending_delta_count().map_err(|e| e.to_string())?;
    if pending_after != 0 {
        return Err(format!(
            "expected 0 pending deltas after recovery, got {pending_after}"
        ));
    }
    Ok(())
}

fn run_scenario_full_two_client_convergence() -> Result<(), String> {
    let now = Utc.with_ymd_and_hms(2026, 12, 14, 9, 0, 0).unwrap();
    let fs = FaultServer::start("tok-e2e", now)?;

    let fast = Argon2Params {
        time: 1,
        memory_kib: 8 * 1024,
        threads: 1,
    };
    let (dek_a, recovery_key, bundle) =
        create_vault("my-strong-passphrase", "k_2026_01", Some(&fast))
            .map_err(|e| e.to_string())?;

    let eng_a = Arc::new(
        Engine::open(
            ":memory:",
            EngineOptions {
                client_id: Some("deviceaa".into()),
                active_key_id: Some("k_2026_01".into()),
                now: Some(Arc::new(move || now)),
                ..Default::default()
            },
        )
        .map_err(|e| e.to_string())?,
    );
    let sync_a = Syncer::new(Arc::clone(&eng_a), fs.url(), "tok-e2e", dek_a, Some("k_2026_01"));
    sync_a
        .upload_key_bundle(&bundle)
        .map_err(|e| e.to_string())?;

    let fetched_bundle =
        fetch_key_bundle(fs.url(), "tok-e2e").map_err(|e| e.to_string())?;
    let dek_b = unlock_with_password(&fetched_bundle, "my-strong-passphrase")
        .map_err(|e| e.to_string())?;
    let dek_b_rec = unlock_with_recovery_key(&fetched_bundle, &recovery_key)
        .map_err(|e| e.to_string())?;
    if dek_b != dek_b_rec {
        return Err("recovery key unlock mismatch".to_owned());
    }

    let eng_b = Arc::new(
        Engine::open(
            ":memory:",
            EngineOptions {
                client_id: Some("devicebb".into()),
                active_key_id: Some("k_2026_01".into()),
                now: Some(Arc::new(move || now + Duration::seconds(1))),
                ..Default::default()
            },
        )
        .map_err(|e| e.to_string())?,
    );
    let sync_b = Syncer::new(Arc::clone(&eng_b), fs.url(), "tok-e2e", dek_b, Some("k_2026_01"));

    let series_id = "019b0e50-1000-7000-8000-000000000010";
    let occ_key = "2026-12-14";
    let inst_id = recurring_task_instance_id(series_id, occ_key).map_err(|e| e.to_string())?;

    eng_a
        .create_task(Task {
            id: series_id.into(),
            title: "Weekly Review".into(),
            is_template: true,
            rrule: Some("FREQ=WEEKLY;INTERVAL=1;BYDAY=MO".into()),
            rrule_mode: Some("SCHEDULE".into()),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    eng_a
        .create_task(Task {
            id: inst_id.clone(),
            title: "Weekly Review".into(),
            due_date: Some("2026-12-14".into()),
            series_id: Some(series_id.into()),
            occurrence_key: Some(occ_key.into()),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;

    let dag1 = eng_a
        .create_task(Task {
            title: "Task 1".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    let dag2 = eng_a
        .create_task(Task {
            title: "Task 2".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    let shared_task = eng_a
        .create_task(Task {
            title: "Shared Task".into(),
            notes: "Initial short note".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    let tag_urgent = eng_a
        .create_tag(Tag {
            name: "urgent".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;

    let att_bytes = b"confidential pdf payload";
    let (plain_sha, cipher_sha) = sync_a
        .upload_blob(att_bytes)
        .map_err(|e| e.to_string())?;
    eng_a
        .create_attachment(Attachment {
            task_id: shared_task.id.clone(),
            blob_sha256: plain_sha,
            cipher_sha256: cipher_sha,
            file_name: "brief.pdf".into(),
            mime_type: "application/pdf".into(),
            size_bytes: att_bytes.len() as i64,
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;

    sync_a.sync_once().map_err(|e| e.to_string())?;
    sync_b.sync_once().map_err(|e| e.to_string())?;

    // Offline concurrent edits
    let next_a = eng_a
        .complete_task(&inst_id, now + Duration::seconds(10))
        .map_err(|e| e.to_string())?
        .ok_or_else(|| "A complete_task returned None".to_owned())?;
    let next_b = eng_b
        .complete_task(&inst_id, now + Duration::seconds(20))
        .map_err(|e| e.to_string())?
        .ok_or_else(|| "B complete_task returned None".to_owned())?;
    if next_a.id != next_b.id {
        return Err(format!(
            "recurring task dual completion diverged: {} != {}",
            next_a.id, next_b.id
        ));
    }

    let mut f_dag1 = Map::new();
    f_dag1.insert("parent_id".into(), json!(dag2.id));
    eng_a
        .update_task_fields(&dag1.id, &f_dag1)
        .map_err(|e| e.to_string())?;
    eng_b.set_now_fn(Arc::new(move || now + Duration::seconds(30)));
    let mut f_dag2 = Map::new();
    f_dag2.insert("parent_id".into(), json!(dag1.id));
    eng_b
        .update_task_fields(&dag2.id, &f_dag2)
        .map_err(|e| e.to_string())?;

    let mut f_shared_a = Map::new();
    f_shared_a.insert("title".into(), json!("Shared Task Renamed by A"));
    f_shared_a.insert(
        "notes".into(),
        json!("Device A wrote a very long offline note exceeding twenty runes easily."),
    );
    eng_a
        .update_task_fields(&shared_task.id, &f_shared_a)
        .map_err(|e| e.to_string())?;
    eng_a
        .set_extension(ENTITY_TASK, &shared_task.id, "app_kanban", "column", json!("doing"))
        .map_err(|e| e.to_string())?;

    eng_b.set_now_fn(Arc::new(move || now + Duration::seconds(40)));
    let mut f_shared_b = Map::new();
    f_shared_b.insert("priority".into(), json!(3));
    f_shared_b.insert(
        "notes".into(),
        json!("Device B wrote a competing long offline note exceeding twenty runes easily."),
    );
    eng_b
        .update_task_fields(&shared_task.id, &f_shared_b)
        .map_err(|e| e.to_string())?;
    eng_b
        .add_task_tag(&shared_task.id, &tag_urgent.id)
        .map_err(|e| e.to_string())?;
    eng_b
        .create_event(Event {
            title: "F1 Abu Dhabi GP".into(),
            start_at: "2026-12-14T18:00:00Z".into(),
            end_at: "2026-12-14T20:00:00Z".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    eng_b
        .create_time_block(TimeBlock {
            task_id: shared_task.id.clone(),
            start_at: "2026-12-14T14:00:00Z".into(),
            end_at: "2026-12-14T15:30:00Z".into(),
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;
    eng_b
        .create_calendar_subscription(CalendarSubscription {
            title: "F1 Official".into(),
            url: "https://example.com/f1.ics".into(),
            enabled: true,
            ..Default::default()
        })
        .map_err(|e| e.to_string())?;

    // Sync A -> B -> A
    sync_a.sync_once().map_err(|e| e.to_string())?;
    sync_b.sync_once().map_err(|e| e.to_string())?;
    sync_a.sync_once().map_err(|e| e.to_string())?;

    let snap_a = eng_a.export_snapshot(0).map_err(|e| e.to_string())?;
    let snap_b = eng_b.export_snapshot(0).map_err(|e| e.to_string())?;
    let can_a = canonical_changes_json(&snap_a.state)?;
    let can_b = canonical_changes_json(&snap_b.state)?;
    if can_a != can_b {
        return Err(format!("A and B states did not converge!\nA: {can_a}\nB: {can_b}"));
    }

    let t_shared_a = eng_a.get_task(&shared_task.id).map_err(|e| e.to_string())?;
    if t_shared_a.title != "Shared Task Renamed by A" || t_shared_a.priority != 3 {
        return Err(format!("field-level merge failed on shared_task: {t_shared_a:?}"));
    }
    let ext_col = t_shared_a
        .ext
        .as_ref()
        .and_then(|m| m.get("app_kanban.column"))
        .and_then(|v| v.as_str());
    if ext_col != Some("doing") {
        return Err(format!("missing ext.app_kanban.column: {:?}", t_shared_a.ext));
    }

    let conflicts = eng_a
        .get_unresolved_conflicts(&shared_task.id)
        .map_err(|e| e.to_string())?;
    if conflicts.len() != 1 || !conflicts[0].losing_value.contains("Device A") {
        return Err(format!("expected conflict copy of Device A notes: {conflicts:?}"));
    }

    let d1_a = eng_a.get_task(&dag1.id).map_err(|e| e.to_string())?;
    let d2_a = eng_a.get_task(&dag2.id).map_err(|e| e.to_string())?;
    if d1_a.parent_id.is_some() || d2_a.parent_id.as_deref() != Some(&dag1.id) {
        return Err(format!(
            "DAG cycle break mismatch: d1={:?} d2={:?}",
            d1_a.parent_id, d2_a.parent_id
        ));
    }

    let atts_b = eng_b
        .get_attachments_for_task(&shared_task.id)
        .map_err(|e| e.to_string())?;
    if atts_b.len() != 1 {
        return Err(format!("expected 1 attachment on B, got {}", atts_b.len()));
    }
    let dl_bytes = sync_b
        .download_blob(&atts_b[0].cipher_sha256, &atts_b[0].blob_sha256)
        .map_err(|e| e.to_string())?;
    if dl_bytes != att_bytes {
        return Err("blob download/decrypt on B mismatch".to_owned());
    }
    Ok(())
}
