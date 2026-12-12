use astraia_protocol::{Change, SnapshotPayload, SCHEMA_VERSION};
use chrono::SecondsFormat;
use rusqlite::params;

use crate::error::Result;
use crate::fields::read_field_as_json;
use crate::models::ApplyResult;
use crate::Engine;

impl Engine {
    /// Builds a deterministic `SnapshotPayload` containing every winning field tracked
    /// in `sync_clocks` (including tombstones, `ext.*`, and unknown entities/fields).
    pub fn export_snapshot(&self, base_seq: i64) -> Result<SnapshotPayload> {
        self.with_tx(|ctx, tx| {
            let generated_at = (ctx.now_fn)().to_rfc3339_opts(SecondsFormat::Secs, true);

            struct ClockRow {
                entity_type: String,
                entity_id: String,
                field: String,
                hlc: String,
            }

            let mut clocks = Vec::new();
            {
                let mut stmt = tx.prepare(
                    "SELECT entity_type, entity_id, field, hlc
                     FROM sync_clocks
                     ORDER BY entity_type ASC, entity_id ASC, field ASC",
                )?;
                let rows = stmt.query_map([], |r| {
                    Ok(ClockRow {
                        entity_type: r.get(0)?,
                        entity_id: r.get(1)?,
                        field: r.get(2)?,
                        hlc: r.get(3)?,
                    })
                })?;
                for row in rows {
                    clocks.push(row?);
                }
            }

            let mut state = Vec::with_capacity(clocks.len());
            for r in clocks {
                let Some(val) = read_field_as_json(tx, &r.entity_type, &r.entity_id, &r.field)?
                else {
                    continue;
                };
                state.push(Change {
                    entity_type: r.entity_type,
                    entity_id: r.entity_id,
                    field: r.field,
                    value: val,
                    hlc: r.hlc,
                });
            }

            state.sort_by(|a, b| {
                a.entity_type
                    .cmp(&b.entity_type)
                    .then_with(|| a.entity_id.cmp(&b.entity_id))
                    .then_with(|| a.field.cmp(&b.field))
            });

            Ok(SnapshotPayload {
                schema_version: SCHEMA_VERSION,
                base_seq,
                generated_at,
                state,
            })
        })
    }

    /// Merges a full snapshot via LWW without discarding unpushed `pending_deltas`.
    pub fn apply_snapshot(&self, snap: &SnapshotPayload) -> Result<ApplyResult> {
        self.apply_remote_batch(&snap.state, Some(snap.base_seq))
    }

    /// Applies remote field-level changes atomically without updating `last_pulled_seq`.
    pub fn apply_remote_changes(&self, changes: &[Change]) -> Result<ApplyResult> {
        self.apply_remote_batch(changes, None)
    }

    /// Applies remote changes and, if `new_pulled_seq` is `Some(seq)`, advances `last_pulled_seq`
    /// in the exact same SQLite transaction.
    pub fn apply_remote_batch(
        &self,
        changes: &[Change],
        new_pulled_seq: Option<i64>,
    ) -> Result<ApplyResult> {
        self.with_tx(|ctx, tx| {
            let res = ctx.apply_changes_tx(tx, changes)?;
            if let Some(seq) = new_pulled_seq {
                if seq >= 0 {
                    tx.execute(
                        "UPDATE sync_state SET last_pulled_seq = MAX(last_pulled_seq, ?1) WHERE singleton_id = 1",
                        params![seq],
                    )?;
                }
            }
            Ok(res)
        })
    }
}
