use std::fs;
use std::net::TcpListener;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::Arc;
use std::thread;
use std::time::{Duration, Instant};

use astraia_conformance::vectors::canonical_changes_json;
use astraia_engine::{
    Attachment, CalendarSubscription, Engine, EngineOptions, Event, List, Task, TimeBlock,
    WorkdayProfile,
};
use astraia_protocol::{
    create_vault, unlock_with_password, unlock_with_recovery_key, Argon2Params, ENTITY_TASK,
};
use astraia_sync::{fetch_key_bundle, Syncer};
use chrono::Utc;
use serde_json::{json, Map};

struct TempDirGuard(PathBuf);

impl TempDirGuard {
    fn new(prefix: &str) -> Self {
        let dir = std::env::temp_dir().join(format!(
            "{prefix}-{}-{}",
            std::process::id(),
            Utc::now().timestamp_nanos_opt().unwrap_or(0)
        ));
        fs::create_dir_all(&dir).expect("create temp dir");
        Self(dir)
    }
}

impl Drop for TempDirGuard {
    fn drop(&mut self) {
        let _ = fs::remove_dir_all(&self.0);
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

fn free_local_port() -> u16 {
    let l = TcpListener::bind("127.0.0.1:0").expect("bind ephemeral port");
    l.local_addr().unwrap().port()
}

fn repo_root() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .join("../../../")
        .canonicalize()
        .expect("canonicalize repo root")
}

#[test]
fn live_rust_clients_converge_against_real_go_sync_server_with_wal_persistence() {
    let root = repo_root();
    let tmp = TempDirGuard::new("astraia-go-rust-interop");
    let server_bin = tmp.0.join("sync-server");
    let server_db = tmp.0.join("server.db");
    let client_a_db = tmp.0.join("client_a.db");
    let client_b_db = tmp.0.join("client_b.db");

    // 1. Build the untouched Go cmd/sync-server into temp dir
    let build_out = Command::new("go")
        .current_dir(&root)
        .env("CGO_ENABLED", "0")
        .args([
            "build",
            "-o",
            server_bin.to_str().unwrap(),
            "./cmd/sync-server",
        ])
        .output()
        .expect("run go build ./cmd/sync-server");
    assert!(
        build_out.status.success(),
        "go build failed: stdout={} stderr={}",
        String::from_utf8_lossy(&build_out.stdout),
        String::from_utf8_lossy(&build_out.stderr)
    );

    let port = free_local_port();
    let addr = format!("127.0.0.1:{port}");
    let base_url = format!("http://{addr}");
    let token = "phase1-go-rust-interop-secret";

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
        .stderr(Stdio::piped())
        .spawn()
        .expect("spawn Go sync-server");
    let _guard = ChildGuard(Some(child));

    // Wait for /healthz
    let agent = ureq::AgentBuilder::new()
        .timeout(Duration::from_secs(2))
        .build();
    let deadline = Instant::now() + Duration::from_secs(10);
    loop {
        if let Ok(resp) = agent.get(&format!("{base_url}/healthz")).call() {
            if resp.status() == 200 {
                break;
            }
        }
        assert!(Instant::now() < deadline, "Go sync-server failed to start");
        thread::sleep(Duration::from_millis(25));
    }

    // 2. Rust Client A creates dual-layer Vault and disk WAL DB, writes rich domain state, syncs to Go server.
    let fast = Argon2Params {
        time: 1,
        memory_kib: 8 * 1024,
        threads: 1,
    };
    let (dek_a, recovery_key, bundle) =
        create_vault("interop-strong-passphrase", "k_2026_01", Some(&fast)).unwrap();

    let eng_a = Arc::new(
        Engine::open(
            client_a_db.to_str().unwrap(),
            EngineOptions {
                client_id: Some("rustdevA".to_lowercase()),
                active_key_id: Some("k_2026_01".into()),
                ..Default::default()
            },
        )
        .unwrap(),
    );
    let sync_a = Syncer::new(Arc::clone(&eng_a), &base_url, token, dek_a, Some("k_2026_01"));
    sync_a.upload_key_bundle(&bundle).unwrap();

    let list = eng_a
        .create_list(List {
            title: "Rust Core List".into(),
            ..Default::default()
        })
        .unwrap();
    let task_a = eng_a
        .create_task(Task {
            list_id: Some(list.id.clone()),
            title: "跨端 Rust+Go 实机联调".into(),
            notes: "这是来自设备 A 的超长离线备注，用于验证端到端加密和冲突备份副本功能。".into(),
            due_date: Some("2026-12-20".into()),
            ..Default::default()
        })
        .unwrap();
    eng_a
        .create_workday_profile(WorkdayProfile {
            name: "CN Standard".into(),
            mode: "weekly".into(),
            weekly_workdays: vec![1, 2, 3, 4, 5],
            is_default: true,
            ..Default::default()
        })
        .unwrap();

    let blob_plain = b"hello-from-rust-to-go-sync-server-blob-store";
    let (plain_sha, cipher_sha) = sync_a.upload_blob(blob_plain).unwrap();
    eng_a
        .create_attachment(Attachment {
            task_id: task_a.id.clone(),
            blob_sha256: plain_sha,
            cipher_sha256: cipher_sha,
            file_name: "spec.txt".into(),
            mime_type: "text/plain".into(),
            size_bytes: blob_plain.len() as i64,
            ..Default::default()
        })
        .unwrap();

    let stats_a1 = sync_a.sync_once().unwrap();
    assert!(stats_a1.pushed_changes > 0);
    assert_eq!(eng_a.pending_delta_count().unwrap(), 0);
    let snap_seq = sync_a.upload_snapshot().unwrap();
    assert_eq!(snap_seq, stats_a1.pushed_seq);

    // Reopen client A from disk DB to verify WAL persistence of client_id, last_hlc, last_pulled_seq
    drop(sync_a);
    drop(eng_a);
    let eng_a_reopened = Arc::new(
        Engine::open(client_a_db.to_str().unwrap(), EngineOptions::default()).unwrap(),
    );
    assert_eq!(eng_a_reopened.client_id(), "rustdeva");
    assert_eq!(eng_a_reopened.last_pulled_seq().unwrap(), snap_seq);
    let sync_a = Syncer::new(
        Arc::clone(&eng_a_reopened),
        &base_url,
        token,
        dek_a,
        Some("k_2026_01"),
    );

    // 3. Rust Client B fetches KeyBundle from real Go server, unlocks via password AND recovery key.
    let fetched_bundle = fetch_key_bundle(&base_url, token).unwrap();
    let dek_b = unlock_with_password(&fetched_bundle, "interop-strong-passphrase").unwrap();
    let dek_b_rec = unlock_with_recovery_key(&fetched_bundle, &recovery_key).unwrap();
    assert_eq!(dek_b, dek_a);
    assert_eq!(dek_b_rec, dek_a);

    let eng_b = Arc::new(
        Engine::open(
            client_b_db.to_str().unwrap(),
            EngineOptions {
                client_id: Some("rustdevb".into()),
                active_key_id: Some("k_2026_01".into()),
                ..Default::default()
            },
        )
        .unwrap(),
    );
    let sync_b = Syncer::new(Arc::clone(&eng_b), &base_url, token, dek_b, Some("k_2026_01"));
    sync_b.sync_once().unwrap();

    let got_task_b = eng_b.get_task(&task_a.id).unwrap();
    assert_eq!(got_task_b.title, "跨端 Rust+Go 实机联调");

    let atts_b = eng_b.get_attachments_for_task(&task_a.id).unwrap();
    assert_eq!(atts_b.len(), 1);
    let dl_blob = sync_b
        .download_blob(&atts_b[0].cipher_sha256, &atts_b[0].blob_sha256)
        .unwrap();
    assert_eq!(dl_blob, blob_plain);

    // 4. Concurrent offline mutations on both Rust clients, sync through real Go server -> converge
    let mut upd_a = Map::new();
    upd_a.insert("priority".into(), json!(3));
    eng_a_reopened.update_task_fields(&task_a.id, &upd_a).unwrap();

    thread::sleep(Duration::from_millis(20));
    let mut upd_b = Map::new();
    upd_b.insert(
        "notes".into(),
        json!("这是设备 B 离线修改的较长笔记内容，与设备 A 发生冲突时应当自动保留双方文本。"),
    );
    eng_b.update_task_fields(&task_a.id, &upd_b).unwrap();
    eng_b
        .set_extension(ENTITY_TASK, &task_a.id, "ui_client", "badge", json!("rust"))
        .unwrap();
    eng_b
        .create_event(Event {
            title: "Phase 1 Milestone".into(),
            start_at: "2026-12-20T10:00:00Z".into(),
            end_at: "2026-12-20T11:00:00Z".into(),
            ..Default::default()
        })
        .unwrap();
    eng_b
        .create_time_block(TimeBlock {
            task_id: task_a.id.clone(),
            start_at: "2026-12-20T14:00:00Z".into(),
            end_at: "2026-12-20T16:00:00Z".into(),
            ..Default::default()
        })
        .unwrap();
    eng_b
        .create_calendar_subscription(CalendarSubscription {
            title: "Rust Releases".into(),
            url: "https://example.com/rust.ics".into(),
            enabled: true,
            ..Default::default()
        })
        .unwrap();

    sync_a.sync_once().unwrap();
    sync_b.sync_once().unwrap();
    sync_a.sync_once().unwrap();

    let snap_a = eng_a_reopened.export_snapshot(0).unwrap();
    let snap_b = eng_b.export_snapshot(0).unwrap();
    let can_a = canonical_changes_json(&snap_a.state).unwrap();
    let can_b = canonical_changes_json(&snap_b.state).unwrap();
    assert_eq!(can_a, can_b, "A and B states diverged through Go sync-server");

    let info = sync_a.get_info().unwrap();
    assert!(info.latest_seq >= 2);
    assert_eq!(
        eng_a_reopened.get_unresolved_conflicts(&task_a.id).unwrap().len(),
        1
    );
}
