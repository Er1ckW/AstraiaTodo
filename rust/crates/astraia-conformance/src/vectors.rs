use std::collections::HashMap;
use std::fs;
use std::path::Path;
use std::sync::Arc;

use astraia_engine::ics::parse_ics;
use astraia_engine::{Engine, EngineOptions, Task};
use astraia_protocol::{
    compare_hlc, envelope_aad, key_between, keys_between, open_payload, parse_hlc,
    recurring_task_instance_id, seal_payload_with_nonce, Change, Clock, ProtocolError,
    DEFAULT_MAX_CLOCK_DRIFT_MS,
};
use base64::engine::general_purpose::STANDARD as BASE64;
use base64::Engine as _;
use chrono::{DateTime, Duration, Utc};
use serde::Deserialize;
use serde_json::{json, Map, Value};

#[derive(Debug, Clone)]
pub struct VectorResult {
    pub name: &'static str,
    pub passed: bool,
    pub err: Option<String>,
}

pub fn run_all_vectors(vectors_dir: &Path) -> Result<Vec<VectorResult>, String> {
    type Runner = (&'static str, fn(&Path) -> Result<(), String>);
    let runners: &[Runner] = &[
        ("hlc.json", run_hlc_vector),
        ("fractional_index.json", run_frac_index_vector),
        ("crypto_envelope.json", run_crypto_envelope_vector),
        ("merge_convergence.json", run_merge_convergence_vector),
        ("merge_fields_and_ext.json", run_merge_fields_and_ext_vector),
        ("merge_todo_edges.json", run_merge_todo_edges_vector),
        ("merge_event_timeblock_sub.json", run_merge_event_timeblock_sub_vector),
    ];

    let mut results = Vec::with_capacity(runners.len());
    let mut first_err: Option<String> = None;
    for &(file, fn_ptr) in runners {
        let path = vectors_dir.join(file);
        let outcome = fn_ptr(&path);
        match outcome {
            Ok(()) => results.push(VectorResult {
                name: file,
                passed: true,
                err: None,
            }),
            Err(e) => {
                if first_err.is_none() {
                    first_err = Some(format!("{file}: {e}"));
                }
                results.push(VectorResult {
                    name: file,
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

fn read_json_file<T: for<'de> Deserialize<'de>>(path: &Path) -> Result<T, String> {
    let bytes = fs::read(path).map_err(|e| format!("read {}: {e}", path.display()))?;
    serde_json::from_slice(&bytes).map_err(|e| format!("parse {}: {e}", path.display()))
}

fn open_vector_engine(now: DateTime<Utc>, client_id: &str) -> Result<Engine, String> {
    Engine::open(
        ":memory:",
        EngineOptions {
            client_id: Some(client_id.to_owned()),
            now: Some(Arc::new(move || now)),
            ..Default::default()
        },
    )
    .map_err(|e| format!("open vector engine: {e}"))
}

pub fn canonical_changes_json(changes: &[Change]) -> Result<String, String> {
    let mut normalized = Vec::with_capacity(changes.len());
    for c in changes {
        // Re-serialize through Value so nested object keys are sorted cleanly via BTreeMap.
        let val_str = serde_json::to_string(&c.value).map_err(|e| e.to_string())?;
        let val_clean: Value = serde_json::from_str(&val_str).map_err(|e| e.to_string())?;
        normalized.push(Change {
            entity_type: c.entity_type.clone(),
            entity_id: c.entity_id.clone(),
            field: c.field.clone(),
            value: val_clean,
            hlc: c.hlc.clone(),
        });
    }
    serde_json::to_string(&normalized).map_err(|e| e.to_string())
}

fn run_hlc_vector(path: &Path) -> Result<(), String> {
    #[derive(Deserialize)]
    struct ParseCase {
        input: String,
        valid: bool,
    }
    #[derive(Deserialize)]
    struct CompareCase {
        a: String,
        b: String,
        expected: i32,
    }
    #[derive(Deserialize)]
    struct ClockStep {
        name: String,
        op: String,
        now: String,
        #[serde(default)]
        remote: String,
        #[serde(default)]
        expected: String,
        #[serde(default)]
        expect_error: String,
    }
    #[derive(Deserialize)]
    struct HlcVector {
        max_clock_drift_seconds: i64,
        parse_cases: Vec<ParseCase>,
        compare_cases: Vec<CompareCase>,
        clock_steps: Vec<ClockStep>,
    }

    let v: HlcVector = read_json_file(path)?;
    for tc in v.parse_cases {
        let res = parse_hlc(&tc.input);
        if tc.valid && res.is_err() {
            return Err(format!("parse {:?} expected valid, got {:?}", tc.input, res));
        }
        if !tc.valid && res.is_ok() {
            return Err(format!("parse {:?} expected invalid, succeeded", tc.input));
        }
    }

    for tc in v.compare_cases {
        let got = compare_hlc(&tc.a, &tc.b);
        if got != tc.expected {
            return Err(format!(
                "compare({:?}, {:?}) = {}, want {}",
                tc.a, tc.b, got, tc.expected
            ));
        }
    }

    let max_drift_ms = if v.max_clock_drift_seconds > 0 {
        v.max_clock_drift_seconds * 1000
    } else {
        DEFAULT_MAX_CLOCK_DRIFT_MS
    };
    let clk = Clock::new("a9f3c210", None, max_drift_ms).map_err(|e| e.to_string())?;

    for step in v.clock_steps {
        let now = DateTime::parse_from_rfc3339(&step.now)
            .map_err(|e| e.to_string())?
            .with_timezone(&Utc);
        let out = match step.op.as_str() {
            "tick" => clk.tick(now),
            "receive" => {
                let rem = parse_hlc(&step.remote).map_err(|e| e.to_string())?;
                clk.receive(&rem, now)
            }
            other => return Err(format!("unknown clock op {other:?}")),
        };
        if !step.expect_error.is_empty() {
            if !matches!(out, Err(ProtocolError::ClockDrift(_))) {
                return Err(format!(
                    "step {} expected {} error, got {:?}",
                    step.name, step.expect_error, out
                ));
            }
            continue;
        }
        let hlc = out.map_err(|e| format!("step {} failed: {e}", step.name))?;
        if hlc.to_string() != step.expected {
            return Err(format!(
                "step {} got {}, want {}",
                step.name, hlc, step.expected
            ));
        }
    }
    Ok(())
}

fn run_frac_index_vector(path: &Path) -> Result<(), String> {
    #[derive(Deserialize)]
    struct KeyBetweenCase {
        #[serde(default)]
        prev: String,
        #[serde(default)]
        next: String,
        #[serde(default)]
        expected: String,
        #[serde(default)]
        min_exclusive: String,
        #[serde(default)]
        max_exclusive: String,
        #[serde(default)]
        expect_error: bool,
    }
    #[derive(Deserialize)]
    struct BatchCase {
        #[serde(default)]
        prev: String,
        #[serde(default)]
        next: String,
        count: isize,
    }
    #[derive(Deserialize)]
    struct FracVector {
        key_between_cases: Vec<KeyBetweenCase>,
        batch_cases: Vec<BatchCase>,
    }

    let v: FracVector = read_json_file(path)?;
    for tc in v.key_between_cases {
        let got = key_between(&tc.prev, &tc.next);
        if tc.expect_error {
            if got.is_ok() {
                return Err(format!(
                    "key_between({:?}, {:?}) expected error, got {:?}",
                    tc.prev, tc.next, got
                ));
            }
            continue;
        }
        let got = got.map_err(|e| format!("key_between({:?}, {:?}): {e}", tc.prev, tc.next))?;
        if !tc.expected.is_empty() && got != tc.expected {
            return Err(format!(
                "key_between({:?}, {:?}) = {:?}, want {:?}",
                tc.prev, tc.next, got, tc.expected
            ));
        }
        if !tc.min_exclusive.is_empty() && !(tc.min_exclusive < got) {
            return Err(format!("expected {:?} < {:?}", tc.min_exclusive, got));
        }
        if !tc.max_exclusive.is_empty() && !(got < tc.max_exclusive) {
            return Err(format!("expected {:?} < {:?}", got, tc.max_exclusive));
        }
    }

    for bc in v.batch_cases {
        let keys = keys_between(&bc.prev, &bc.next, bc.count).map_err(|e| e.to_string())?;
        if keys.len() != bc.count as usize {
            return Err(format!("keys_between count {} != {}", keys.len(), bc.count));
        }
        let mut prev = bc.prev.clone();
        for k in &keys {
            if !prev.is_empty() && !(prev < *k) {
                return Err(format!("batch order broken: {prev:?} >= {k:?}"));
            }
            prev = k.clone();
        }
        if !bc.next.is_empty() && !(prev < bc.next) {
            return Err(format!("batch order broken at end: {prev:?} >= {:?}", bc.next));
        }
    }
    Ok(())
}

fn run_crypto_envelope_vector(path: &Path) -> Result<(), String> {
    #[derive(Deserialize)]
    struct CryptoVector {
        dek_hex: String,
        protocol_version: i32,
        batch_id: String,
        client_id: String,
        key_id: String,
        client_sent_at: String,
        nonce_base64: String,
        expected_aad: String,
        plaintext_json: String,
    }

    let v: CryptoVector = read_json_file(path)?;
    let dek = hex::decode(&v.dek_hex).map_err(|e| e.to_string())?;
    let nonce = BASE64.decode(&v.nonce_base64).map_err(|e| e.to_string())?;
    let sent_at = DateTime::parse_from_rfc3339(&v.client_sent_at)
        .map_err(|e| e.to_string())?
        .with_timezone(&Utc);

    let aad = envelope_aad(v.protocol_version, &v.batch_id, &v.client_id, &v.key_id)
        .map_err(|e| e.to_string())?;
    if aad != v.expected_aad.as_bytes() {
        return Err(format!(
            "AAD mismatch: got {:?}, want {:?}",
            String::from_utf8_lossy(&aad),
            v.expected_aad
        ));
    }

    let env = seal_payload_with_nonce(
        &dek,
        &v.batch_id,
        &v.client_id,
        &v.key_id,
        sent_at,
        &nonce,
        v.plaintext_json.as_bytes(),
    )
    .map_err(|e| e.to_string())?;
    let got = open_payload(&dek, &env).map_err(|e| e.to_string())?;
    if got != v.plaintext_json.as_bytes() {
        return Err("decrypted plaintext mismatch".to_owned());
    }

    let mut tampered = env;
    tampered.key_id = "wrong_key".to_owned();
    if !matches!(open_payload(&dek, &tampered), Err(ProtocolError::CryptoFailed(_))) {
        return Err("expected CryptoFailed on tampered key_id".to_owned());
    }
    Ok(())
}

fn run_merge_convergence_vector(path: &Path) -> Result<(), String> {
    #[derive(Deserialize)]
    struct MergeVector {
        now: String,
        changes: Vec<Change>,
        expected_snapshot_state: Vec<Change>,
    }

    let v: MergeVector = read_json_file(path)?;
    let now = DateTime::parse_from_rfc3339(&v.now)
        .map_err(|e| e.to_string())?
        .with_timezone(&Utc);
    let expected_json = canonical_changes_json(&v.expected_snapshot_state)?;

    // Order 1: forward, applied 3 times (idempotency)
    let eng1 = open_vector_engine(now, "vecnode1")?;
    for _ in 0..3 {
        eng1.apply_remote_changes(&v.changes)
            .map_err(|e| e.to_string())?;
    }
    let snap1 = eng1.export_snapshot(1).map_err(|e| e.to_string())?;
    let got1 = canonical_changes_json(&snap1.state)?;
    if got1 != expected_json {
        return Err(format!(
            "forward/idempotent state mismatch:\ngot:  {got1}\nwant: {expected_json}"
        ));
    }

    // Order 2: reversed (commutativity)
    let mut rev = v.changes.clone();
    rev.reverse();
    let eng2 = open_vector_engine(now, "vecnode2")?;
    eng2.apply_remote_changes(&rev).map_err(|e| e.to_string())?;
    let snap2 = eng2.export_snapshot(1).map_err(|e| e.to_string())?;
    let got2 = canonical_changes_json(&snap2.state)?;
    if got2 != expected_json {
        return Err(format!(
            "reversed state mismatch:\ngot:  {got2}\nwant: {expected_json}"
        ));
    }
    Ok(())
}

fn run_merge_fields_and_ext_vector(path: &Path) -> Result<(), String> {
    #[derive(Deserialize)]
    struct FieldsVector {
        now: String,
        incoming_changes: Vec<Change>,
        local_task_title_update: String,
        expected_preserved_fields: Vec<Change>,
    }

    let v: FieldsVector = read_json_file(path)?;
    let now = DateTime::parse_from_rfc3339(&v.now)
        .map_err(|e| e.to_string())?
        .with_timezone(&Utc);
    let eng = open_vector_engine(now, "vecnode1")?;

    eng.apply_remote_changes(&v.incoming_changes)
        .map_err(|e| e.to_string())?;
    let mut fields = Map::new();
    fields.insert("title".to_owned(), json!(v.local_task_title_update));
    eng.update_task_fields("t1", &fields)
        .map_err(|e| e.to_string())?;

    let snap = eng.export_snapshot(1).map_err(|e| e.to_string())?;
    let mut state_map: HashMap<String, Change> = HashMap::new();
    for ch in snap.state {
        let key = format!("{}|{}|{}", ch.entity_type, ch.entity_id, ch.field);
        state_map.insert(key, ch);
    }

    for exp in v.expected_preserved_fields {
        let key = format!("{}|{}|{}", exp.entity_type, exp.entity_id, exp.field);
        let got = state_map
            .get(&key)
            .ok_or_else(|| format!("missing preserved field {key}"))?;
        if got.hlc != exp.hlc {
            return Err(format!(
                "field {key} HLC mismatch: got {}, want {}",
                got.hlc, exp.hlc
            ));
        }
        if got.value != exp.value {
            return Err(format!(
                "field {key} value mismatch: got {}, want {}",
                got.value, exp.value
            ));
        }
    }
    Ok(())
}

fn run_merge_todo_edges_vector(path: &Path) -> Result<(), String> {
    #[derive(Deserialize)]
    struct RecurringTaskCase {
        series_id: String,
        rrule: String,
        rrule_mode: String,
        current_occurrence_key: String,
        expected_current_id: String,
        expected_next_due_date: String,
        expected_next_id: String,
    }
    #[derive(Deserialize)]
    struct SurvivingParent {
        task_id: String,
        parent_id: String,
    }
    #[derive(Deserialize)]
    struct DagTwoCase {
        changes: Vec<Change>,
        expected_broken_task_id: String,
        expected_surviving_parent: SurvivingParent,
    }
    #[derive(Deserialize)]
    struct DagThreeCase {
        changes: Vec<Change>,
        expected_broken_task_id: String,
    }
    #[derive(Deserialize)]
    struct TombstoneCase {
        changes: Vec<Change>,
        expected_deleted_before_restore: bool,
        restore_change: Change,
        expected_deleted_after_restore: bool,
    }
    #[derive(Deserialize)]
    struct NotesConflictCase {
        changes: Vec<Change>,
        expected_winning_notes: String,
        expected_losing_notes: String,
    }
    #[derive(Deserialize)]
    struct TodoEdgesVector {
        now: String,
        recurring_task: RecurringTaskCase,
        dag_two_node_cycle: DagTwoCase,
        dag_three_node_cycle: DagThreeCase,
        tombstone_resurrection: TombstoneCase,
        notes_conflict: NotesConflictCase,
    }

    let v: TodoEdgesVector = read_json_file(path)?;
    let now = DateTime::parse_from_rfc3339(&v.now)
        .map_err(|e| e.to_string())?
        .with_timezone(&Utc);
    let eng = open_vector_engine(now, "vecnode1")?;

    // 1. Recurring task UUIDv5
    let cur_id = recurring_task_instance_id(
        &v.recurring_task.series_id,
        &v.recurring_task.current_occurrence_key,
    )
    .map_err(|e| e.to_string())?;
    if cur_id != v.recurring_task.expected_current_id {
        return Err(format!(
            "recurring current ID got {cur_id}, want {}",
            v.recurring_task.expected_current_id
        ));
    }
    eng.create_task(Task {
        id: v.recurring_task.series_id.clone(),
        title: "Weekly Task".into(),
        is_template: true,
        rrule: Some(v.recurring_task.rrule.clone()),
        rrule_mode: Some(v.recurring_task.rrule_mode.clone()),
        ..Default::default()
    })
    .map_err(|e| e.to_string())?;
    eng.create_task(Task {
        id: cur_id.clone(),
        title: "Weekly Task".into(),
        due_date: Some(v.recurring_task.current_occurrence_key.clone()),
        series_id: Some(v.recurring_task.series_id.clone()),
        occurrence_key: Some(v.recurring_task.current_occurrence_key.clone()),
        ..Default::default()
    })
    .map_err(|e| e.to_string())?;

    let next_task = eng
        .complete_task(&cur_id, now)
        .map_err(|e| e.to_string())?
        .ok_or_else(|| "complete_task returned None".to_owned())?;
    if next_task.id != v.recurring_task.expected_next_id {
        return Err(format!(
            "next instance ID got {}, want {}",
            next_task.id, v.recurring_task.expected_next_id
        ));
    }
    if next_task.due_date.as_deref() != Some(&v.recurring_task.expected_next_due_date) {
        return Err(format!("next due date mismatch: {:?}", next_task.due_date));
    }

    // 2. 2-node DAG cycle
    eng.apply_remote_changes(&v.dag_two_node_cycle.changes)
        .map_err(|e| e.to_string())?;
    let broken2 = eng
        .get_task(&v.dag_two_node_cycle.expected_broken_task_id)
        .map_err(|e| e.to_string())?;
    if broken2.parent_id.is_some() {
        return Err(format!(
            "2-node cycle expected {}.parent_id=None, got {:?}",
            v.dag_two_node_cycle.expected_broken_task_id, broken2.parent_id
        ));
    }
    let surv2 = eng
        .get_task(&v.dag_two_node_cycle.expected_surviving_parent.task_id)
        .map_err(|e| e.to_string())?;
    if surv2.parent_id.as_deref() != Some(&v.dag_two_node_cycle.expected_surviving_parent.parent_id)
    {
        return Err(format!(
            "2-node cycle surviving parent mismatch: {:?}",
            surv2.parent_id
        ));
    }

    // 3. 3-node DAG cycle
    eng.apply_remote_changes(&v.dag_three_node_cycle.changes)
        .map_err(|e| e.to_string())?;
    let broken3 = eng
        .get_task(&v.dag_three_node_cycle.expected_broken_task_id)
        .map_err(|e| e.to_string())?;
    if broken3.parent_id.is_some() {
        return Err(format!(
            "3-node cycle expected {}.parent_id=None, got {:?}",
            v.dag_three_node_cycle.expected_broken_task_id, broken3.parent_id
        ));
    }

    // 4. Tombstone explicit resurrection
    eng.apply_remote_changes(&v.tombstone_resurrection.changes)
        .map_err(|e| e.to_string())?;
    let tdel = eng.get_task("t_del").map_err(|e| e.to_string())?;
    if tdel.deleted != v.tombstone_resurrection.expected_deleted_before_restore {
        return Err(format!("tombstone before restore mismatch: {}", tdel.deleted));
    }
    eng.apply_remote_changes(&[v.tombstone_resurrection.restore_change])
        .map_err(|e| e.to_string())?;
    let tdel_after = eng.get_task("t_del").map_err(|e| e.to_string())?;
    if tdel_after.deleted != v.tombstone_resurrection.expected_deleted_after_restore {
        return Err(format!(
            "tombstone after restore mismatch: {}",
            tdel_after.deleted
        ));
    }

    // 5. Notes conflict copy
    eng.apply_remote_changes(&v.notes_conflict.changes)
        .map_err(|e| e.to_string())?;
    let tn = eng.get_task("t_notes").map_err(|e| e.to_string())?;
    if tn.notes != v.notes_conflict.expected_winning_notes {
        return Err(format!(
            "notes winner mismatch: got {:?}, want {:?}",
            tn.notes, v.notes_conflict.expected_winning_notes
        ));
    }
    let conflicts = eng
        .get_unresolved_conflicts("t_notes")
        .map_err(|e| e.to_string())?;
    if conflicts.len() != 1 || conflicts[0].losing_value != v.notes_conflict.expected_losing_notes
    {
        return Err(format!("notes conflict copy mismatch: {conflicts:?}"));
    }
    Ok(())
}

fn run_merge_event_timeblock_sub_vector(path: &Path) -> Result<(), String> {
    #[derive(Deserialize)]
    struct EventTimeBlockSubVector {
        now: String,
        changes: Vec<Change>,
        range_start: String,
        range_end: String,
        ics_sample: String,
    }

    let v: EventTimeBlockSubVector = read_json_file(path)?;
    let now = DateTime::parse_from_rfc3339(&v.now)
        .map_err(|e| e.to_string())?
        .with_timezone(&Utc);
    let range_start = DateTime::parse_from_rfc3339(&v.range_start)
        .map_err(|e| e.to_string())?
        .with_timezone(&Utc);
    let range_end = DateTime::parse_from_rfc3339(&v.range_end)
        .map_err(|e| e.to_string())?
        .with_timezone(&Utc);

    let eng = open_vector_engine(now, "vecnode1")?;
    eng.apply_remote_changes(&v.changes)
        .map_err(|e| e.to_string())?;

    let parsed = parse_ics(&v.ics_sample, "sub1", Some(range_start), Some(range_end), now)
        .map_err(|e| e.to_string())?;
    if parsed.len() != 1 {
        return Err(format!("parse_ics len={}, want 1", parsed.len()));
    }
    eng.replace_subscription_cache("sub1", &parsed)
        .map_err(|e| e.to_string())?;

    let cal = eng
        .get_calendar_range(range_start, range_end)
        .map_err(|e| e.to_string())?;
    if cal.events.len() != 1 || cal.events[0].title != "F1 Season Finale" {
        return Err(format!("unexpected events: {:?}", cal.events));
    }
    if cal.time_blocks.len() != 1
        || cal.time_blocks[0].task_title != "Prepare quarterly review"
    {
        return Err(format!("unexpected time_blocks: {:?}", cal.time_blocks));
    }
    if cal.due_tasks.len() != 1 || cal.due_tasks[0].id != "task1" {
        return Err(format!("unexpected due_tasks: {:?}", cal.due_tasks));
    }
    if cal.subscription_events.len() != 1
        || cal.subscription_events[0].title != "Lakers vs Warriors"
    {
        return Err(format!(
            "unexpected sub events: {:?}",
            cal.subscription_events
        ));
    }
    let pending = eng.pending_delta_count().map_err(|e| e.to_string())?;
    if pending != 0 {
        return Err(format!(
            "expected 0 pending deltas after ICS cache replace, got {pending}"
        ));
    }
    Ok(())
}

// Keep Duration unused warning away if needed
#[allow(dead_code)]
fn _dummy_dur(_: Duration) {}
