use std::collections::HashSet;

use astraia_protocol::{
    compare_hlc, new_entity_id, parse_hlc, parse_task_dependency_id, Change, Hlc,
    ENTITY_TASK, ENTITY_TASK_DEPENDENCY,
};
use chrono::{DateTime, SecondsFormat, Utc};
use rusqlite::{params, OptionalExtension, Transaction};
use serde_json::Value;

use crate::dag::{break_cycles, break_dependency_cycles};
use crate::error::{EngineError, Result};
use crate::fields::write_field_to_storage;
use crate::models::ApplyResult;
use crate::EngineContext;

impl EngineContext {
    pub(crate) fn apply_changes_tx(
        &self,
        tx: &Transaction<'_>,
        changes: &[Change],
    ) -> Result<ApplyResult> {
        let mut res = ApplyResult::default();
        let now = (self.now_fn)();

        // Phase 1: Validate every incoming HLC & drift BEFORE mutating any state.
        let mut parsed: Vec<Hlc> = Vec::with_capacity(changes.len());
        for (i, ch) in changes.iter().enumerate() {
            if ch.entity_type.is_empty() || ch.entity_id.is_empty() || ch.field.is_empty() {
                return Err(EngineError::InvalidInput(format!(
                    "change {i} missing entity_type, entity_id, or field"
                )));
            }
            let h = parse_hlc(&ch.hlc)?;
            self.clock.validate_drift(&h, now)?;
            parsed.push(h);
        }

        let mut parent_touched_set: HashSet<String> = HashSet::new();
        let mut parent_touched: Vec<String> = Vec::new();
        let mut dep_touched_set: HashSet<String> = HashSet::new();
        let mut dep_touched: Vec<String> = Vec::new();
        let mut last_hlc = String::new();

        // Phase 2: Apply field-level LWW merges.
        for (i, ch) in changes.iter().enumerate() {
            let next_clock = self.clock.receive(&parsed[i], now)?;
            last_hlc = next_clock.to_string();

            let existing_hlc: Option<String> = tx
                .query_row(
                    "SELECT hlc FROM sync_clocks WHERE entity_type = ?1 AND entity_id = ?2 AND field = ?3",
                    params![ch.entity_type, ch.entity_id, ch.field],
                    |r| r.get(0),
                )
                .optional()?;

            // Handle notes conflict copy check BEFORE overwriting (or when incoming loses).
            if ch.entity_type == ENTITY_TASK && ch.field == "notes" {
                if let Some(ref existing) = existing_hlc {
                    if ch.hlc != *existing {
                        if let Ok(existing_parsed) = parse_hlc(existing) {
                            if existing_parsed.node_id != parsed[i].node_id
                                && self.maybe_store_notes_conflict(
                                    tx,
                                    &ch.entity_id,
                                    existing,
                                    &ch.hlc,
                                    &ch.value,
                                    now,
                                )?
                            {
                                res.conflicts_stored += 1;
                            }
                        }
                    }
                }
            }

            if let Some(ref existing) = existing_hlc {
                if compare_hlc(&ch.hlc, existing) <= 0 {
                    res.skipped += 1;
                    continue;
                }
            }

            write_field_to_storage(
                tx,
                &ch.entity_type,
                &ch.entity_id,
                &ch.field,
                &ch.value,
                true,
            )?;

            tx.execute(
                "INSERT INTO sync_clocks (entity_type, entity_id, field, hlc)
                 VALUES (?1, ?2, ?3, ?4)
                 ON CONFLICT(entity_type, entity_id, field) DO UPDATE SET hlc = excluded.hlc",
                params![ch.entity_type, ch.entity_id, ch.field, ch.hlc],
            )?;

            if ch.entity_type == ENTITY_TASK
                && ch.field == "parent_id"
                && parent_touched_set.insert(ch.entity_id.clone())
            {
                parent_touched.push(ch.entity_id.clone());
            }
            if ch.entity_type == ENTITY_TASK_DEPENDENCY {
                if let Ok((tid, _)) = parse_task_dependency_id(&ch.entity_id) {
                    if dep_touched_set.insert(tid.clone()) {
                        dep_touched.push(tid);
                    }
                }
            }
            res.applied += 1;
        }

        // Phase 3: Break any DAG cycles deterministically without touching sync_clocks.
        if !parent_touched.is_empty() {
            res.cycles_broken += break_cycles(tx, &parent_touched)?;
        }
        if !dep_touched.is_empty() {
            res.cycles_broken += break_dependency_cycles(tx, &dep_touched)?;
        }

        if !last_hlc.is_empty() {
            tx.execute(
                "UPDATE sync_state SET last_hlc = ?1 WHERE singleton_id = 1",
                params![last_hlc],
            )?;
        }

        Ok(res)
    }

    fn maybe_store_notes_conflict(
        &self,
        tx: &Transaction<'_>,
        task_id: &str,
        existing_hlc: &str,
        incoming_hlc: &str,
        incoming_raw: &Value,
        now: DateTime<Utc>,
    ) -> Result<bool> {
        let existing_notes: Option<String> = tx
            .query_row(
                "SELECT notes FROM tasks WHERE id = ?1",
                params![task_id],
                |r| r.get(0),
            )
            .optional()?;
        let Some(existing_notes) = existing_notes else {
            return Ok(false);
        };
        let Some(incoming_notes) = incoming_raw.as_str() else {
            return Ok(false);
        };
        if existing_notes.is_empty()
            || incoming_notes.is_empty()
            || existing_notes == incoming_notes
        {
            return Ok(false);
        }
        if existing_notes.chars().count() < self.conflict_min_runes
            || incoming_notes.chars().count() < self.conflict_min_runes
        {
            return Ok(false);
        }

        let (losing_text, losing_hlc, winning_hlc) =
            if compare_hlc(incoming_hlc, existing_hlc) > 0 {
                (existing_notes.as_str(), existing_hlc, incoming_hlc)
            } else {
                (incoming_notes, incoming_hlc, existing_hlc)
            };

        let id = new_entity_id();
        let created_at = now.to_rfc3339_opts(SecondsFormat::Secs, true);
        let affected = tx.execute(
            "INSERT OR IGNORE INTO conflict_copies
             (id, entity_type, entity_id, field, losing_value, losing_hlc, winning_hlc, created_at, resolved)
             VALUES (?1, ?2, ?3, 'notes', ?4, ?5, ?6, ?7, 0)",
            params![
                id,
                ENTITY_TASK,
                task_id,
                losing_text,
                losing_hlc,
                winning_hlc,
                created_at
            ],
        )?;
        Ok(affected > 0)
    }
}
