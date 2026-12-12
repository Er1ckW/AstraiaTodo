use std::collections::{BTreeMap, HashMap};

use astraia_protocol::{
    parse_task_dependency_id, parse_task_tag_id, validate_ext_field, ENTITY_ATTACHMENT,
    ENTITY_CALENDAR_SUBSCRIPTION, ENTITY_EVENT, ENTITY_LIST, ENTITY_TAG, ENTITY_TASK,
    ENTITY_TASK_DEPENDENCY, ENTITY_TASK_TAG, ENTITY_TIME_BLOCK, ENTITY_WORKDAY_PROFILE,
    EXT_PREFIX, FIELD_DELETED,
};
use rusqlite::{params, types::ToSqlOutput, OptionalExtension, ToSql, Transaction};
use serde_json::{Map, Value};

use crate::error::{EngineError, Result};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ColKind {
    String,
    NullableString,
    Bool,
    Int,
}

pub struct EntitySpec {
    pub table: &'static str,
    pub has_ext_json: bool,
    pub columns: &'static [(&'static str, ColKind)],
}

impl EntitySpec {
    pub fn col_kind(&self, field: &str) -> Option<ColKind> {
        self.columns
            .iter()
            .find(|(name, _)| *name == field)
            .map(|(_, kind)| *kind)
    }
}

pub fn entity_spec(entity_type: &str) -> Option<&'static EntitySpec> {
    match entity_type {
        ENTITY_LIST => Some(&SPEC_LIST),
        ENTITY_TASK => Some(&SPEC_TASK),
        ENTITY_TAG => Some(&SPEC_TAG),
        ENTITY_TASK_TAG => Some(&SPEC_TASK_TAG),
        ENTITY_TASK_DEPENDENCY => Some(&SPEC_TASK_DEPENDENCY),
        ENTITY_ATTACHMENT => Some(&SPEC_ATTACHMENT),
        ENTITY_EVENT => Some(&SPEC_EVENT),
        ENTITY_TIME_BLOCK => Some(&SPEC_TIME_BLOCK),
        ENTITY_CALENDAR_SUBSCRIPTION => Some(&SPEC_CALENDAR_SUBSCRIPTION),
        ENTITY_WORKDAY_PROFILE => Some(&SPEC_WORKDAY_PROFILE),
        _ => None,
    }
}

static SPEC_LIST: EntitySpec = EntitySpec {
    table: "lists",
    has_ext_json: true,
    columns: &[
        ("title", ColKind::String),
        ("icon", ColKind::NullableString),
        ("color", ColKind::NullableString),
        ("sort_key", ColKind::String),
        ("archived", ColKind::Bool),
        ("kind", ColKind::String),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_TASK: EntitySpec = EntitySpec {
    table: "tasks",
    has_ext_json: true,
    columns: &[
        ("list_id", ColKind::NullableString),
        ("parent_id", ColKind::NullableString),
        ("title", ColKind::String),
        ("notes", ColKind::String),
        ("status", ColKind::String),
        ("priority", ColKind::Int),
        ("sort_key", ColKind::String),
        ("start_date", ColKind::NullableString),
        ("due_date", ColKind::NullableString),
        ("due_time", ColKind::NullableString),
        ("timezone", ColKind::NullableString),
        ("completed_at", ColKind::NullableString),
        ("is_template", ColKind::Bool),
        ("series_id", ColKind::NullableString),
        ("occurrence_key", ColKind::NullableString),
        ("rrule", ColKind::NullableString),
        ("rrule_mode", ColKind::NullableString),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_TAG: EntitySpec = EntitySpec {
    table: "tags",
    has_ext_json: true,
    columns: &[
        ("name", ColKind::String),
        ("color", ColKind::NullableString),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_TASK_TAG: EntitySpec = EntitySpec {
    table: "task_tags",
    has_ext_json: false,
    columns: &[
        ("task_id", ColKind::String),
        ("tag_id", ColKind::String),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_TASK_DEPENDENCY: EntitySpec = EntitySpec {
    table: "task_dependencies",
    has_ext_json: false,
    columns: &[
        ("task_id", ColKind::String),
        ("depends_on_id", ColKind::String),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_ATTACHMENT: EntitySpec = EntitySpec {
    table: "attachments",
    has_ext_json: false,
    columns: &[
        ("task_id", ColKind::String),
        ("blob_sha256", ColKind::String),
        ("cipher_sha256", ColKind::String),
        ("file_name", ColKind::String),
        ("mime_type", ColKind::String),
        ("size_bytes", ColKind::Int),
        ("sort_key", ColKind::String),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_EVENT: EntitySpec = EntitySpec {
    table: "events",
    has_ext_json: true,
    columns: &[
        ("calendar_id", ColKind::NullableString),
        ("title", ColKind::String),
        ("notes", ColKind::String),
        ("location", ColKind::NullableString),
        ("url", ColKind::NullableString),
        ("is_all_day", ColKind::Bool),
        ("start_at", ColKind::String),
        ("end_at", ColKind::String),
        ("timezone", ColKind::NullableString),
        ("status", ColKind::String),
        ("color", ColKind::NullableString),
        ("rrule", ColKind::NullableString),
        ("exdates_json", ColKind::String),
        ("series_id", ColKind::NullableString),
        ("original_start_at", ColKind::NullableString),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_TIME_BLOCK: EntitySpec = EntitySpec {
    table: "time_blocks",
    has_ext_json: true,
    columns: &[
        ("task_id", ColKind::String),
        ("start_at", ColKind::String),
        ("end_at", ColKind::String),
        ("timezone", ColKind::NullableString),
        ("notes", ColKind::NullableString),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_CALENDAR_SUBSCRIPTION: EntitySpec = EntitySpec {
    table: "calendar_subscriptions",
    has_ext_json: true,
    columns: &[
        ("title", ColKind::String),
        ("url", ColKind::String),
        ("color", ColKind::NullableString),
        ("sync_interval_minutes", ColKind::Int),
        ("enabled", ColKind::Bool),
        ("sort_key", ColKind::String),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

static SPEC_WORKDAY_PROFILE: EntitySpec = EntitySpec {
    table: "workday_profiles",
    has_ext_json: true,
    columns: &[
        ("name", ColKind::String),
        ("mode", ColKind::String),
        ("weekly_workdays_json", ColKind::String),
        ("shift_anchor_date", ColKind::String),
        ("shift_pattern", ColKind::String),
        ("ics_rules_json", ColKind::String),
        ("extra_holidays_json", ColKind::String),
        ("extra_workdays_json", ColKind::String),
        ("is_default", ColKind::Bool),
        (FIELD_DELETED, ColKind::Bool),
    ],
};

pub fn sql_column_name(field: &str) -> &str {
    if field == FIELD_DELETED {
        "deleted"
    } else {
        field
    }
}

pub fn ensure_entity_row(tx: &Transaction<'_>, entity_type: &str, entity_id: &str) -> Result<()> {
    let Some(spec) = entity_spec(entity_type) else {
        return Ok(());
    };
    if entity_type == ENTITY_TASK_TAG {
        match parse_task_tag_id(entity_id) {
            Ok((task_id, tag_id)) => {
                tx.execute(
                    "INSERT OR IGNORE INTO task_tags (id, task_id, tag_id) VALUES (?1, ?2, ?3)",
                    params![entity_id, task_id, tag_id],
                )?;
            }
            Err(_) => {
                tx.execute(
                    "INSERT OR IGNORE INTO task_tags (id, task_id, tag_id) VALUES (?1, '', '')",
                    params![entity_id],
                )?;
            }
        }
        return Ok(());
    }
    if entity_type == ENTITY_TASK_DEPENDENCY {
        match parse_task_dependency_id(entity_id) {
            Ok((task_id, dep_id)) => {
                tx.execute(
                    "INSERT OR IGNORE INTO task_dependencies (id, task_id, depends_on_id) VALUES (?1, ?2, ?3)",
                    params![entity_id, task_id, dep_id],
                )?;
            }
            Err(_) => {
                tx.execute(
                    "INSERT OR IGNORE INTO task_dependencies (id, task_id, depends_on_id) VALUES (?1, '', '')",
                    params![entity_id],
                )?;
            }
        }
        return Ok(());
    }
    let sql = format!("INSERT OR IGNORE INTO {} (id) VALUES (?1)", spec.table);
    tx.execute(&sql, params![entity_id])?;
    Ok(())
}

enum SqlCell {
    Text(String),
    Null,
    Int(i64),
}

impl ToSql for SqlCell {
    fn to_sql(&self) -> rusqlite::Result<ToSqlOutput<'_>> {
        match self {
            SqlCell::Text(s) => s.to_sql(),
            SqlCell::Null => Ok(ToSqlOutput::Owned(rusqlite::types::Value::Null)),
            SqlCell::Int(i) => i.to_sql(),
        }
    }
}

fn decode_column_value(kind: ColKind, value: &Value) -> Result<SqlCell> {
    match kind {
        ColKind::String => match value {
            Value::Null => Ok(SqlCell::Text(String::new())),
            Value::String(s) => Ok(SqlCell::Text(s.clone())),
            _ => Err(EngineError::InvalidInput(format!(
                "expected string, got {value}"
            ))),
        },
        ColKind::NullableString => match value {
            Value::Null => Ok(SqlCell::Null),
            Value::String(s) => Ok(SqlCell::Text(s.clone())),
            _ => Err(EngineError::InvalidInput(format!(
                "expected string or null, got {value}"
            ))),
        },
        ColKind::Bool => match value {
            Value::Bool(b) => Ok(SqlCell::Int(if *b { 1 } else { 0 })),
            Value::Number(n) => {
                if let Some(i) = n.as_i64() {
                    Ok(SqlCell::Int(if i != 0 { 1 } else { 0 }))
                } else {
                    Err(EngineError::InvalidInput(format!(
                        "expected bool for column, got {value}"
                    )))
                }
            }
            _ => Err(EngineError::InvalidInput(format!(
                "expected bool for column, got {value}"
            ))),
        },
        ColKind::Int => match value {
            Value::Number(n) => {
                if let Some(i) = n.as_i64() {
                    Ok(SqlCell::Int(i))
                } else {
                    Err(EngineError::InvalidInput(format!(
                        "expected integer for column, got {value}"
                    )))
                }
            }
            _ => Err(EngineError::InvalidInput(format!(
                "expected integer for column, got {value}"
            ))),
        },
    }
}

fn upsert_unknown_field(
    tx: &Transaction<'_>,
    entity_type: &str,
    entity_id: &str,
    field: &str,
    value: &Value,
) -> Result<()> {
    let val_str = serde_json::to_string(value)?;
    tx.execute(
        "INSERT INTO sync_unknown_fields (entity_type, entity_id, field, value_json)
         VALUES (?1, ?2, ?3, ?4)
         ON CONFLICT(entity_type, entity_id, field) DO UPDATE SET value_json = excluded.value_json",
        params![entity_type, entity_id, field, val_str],
    )?;
    Ok(())
}

/// Persists a field value into its materialized table (or `sync_unknown_fields`).
/// Explicit tombstone rule: non-`_deleted` updates never clear `deleted=1`.
pub fn write_field_to_storage(
    tx: &Transaction<'_>,
    entity_type: &str,
    entity_id: &str,
    field: &str,
    value: &Value,
    _is_remote_apply: bool,
) -> Result<()> {
    let Some(spec) = entity_spec(entity_type) else {
        return upsert_unknown_field(tx, entity_type, entity_id, field, value);
    };

    ensure_entity_row(tx, entity_type, entity_id)?;

    if let Some(ext_key) = field.strip_prefix(EXT_PREFIX) {
        validate_ext_field(field)?;
        if !spec.has_ext_json {
            return upsert_unknown_field(tx, entity_type, entity_id, field, value);
        }
        let select_sql = format!("SELECT ext_json FROM {} WHERE id = ?1", spec.table);
        let ext_str: String = tx.query_row(&select_sql, params![entity_id], |r| r.get(0))?;
        let mut ext_map: BTreeMap<String, Value> = if !ext_str.is_empty() && ext_str != "{}" {
            serde_json::from_str(&ext_str).unwrap_or_default()
        } else {
            BTreeMap::new()
        };
        ext_map.insert(ext_key.to_owned(), value.clone());
        let updated_ext = serde_json::to_string(&ext_map)?;
        let update_sql = format!("UPDATE {} SET ext_json = ?1 WHERE id = ?2", spec.table);
        tx.execute(&update_sql, params![updated_ext, entity_id])?;
        return Ok(());
    }

    let Some(kind) = spec.col_kind(field) else {
        return upsert_unknown_field(tx, entity_type, entity_id, field, value);
    };

    let cell = decode_column_value(kind, value).map_err(|e| {
        EngineError::InvalidInput(format!("{entity_type}.{field}: {e}"))
    })?;
    let col = sql_column_name(field);
    let update_sql = format!("UPDATE {} SET {col} = ?1 WHERE id = ?2", spec.table);
    tx.execute(&update_sql, params![cell, entity_id])?;
    Ok(())
}

pub fn read_field_as_json(
    tx: &Transaction<'_>,
    entity_type: &str,
    entity_id: &str,
    field: &str,
) -> Result<Option<Value>> {
    let Some(spec) = entity_spec(entity_type) else {
        let raw: Option<String> = tx
            .query_row(
                "SELECT value_json FROM sync_unknown_fields WHERE entity_type = ?1 AND entity_id = ?2 AND field = ?3",
                params![entity_type, entity_id, field],
                |r| r.get(0),
            )
            .optional()?;
        return raw.map(|s| serde_json::from_str(&s)).transpose().map_err(Into::into);
    };

    if let Some(ext_key) = field.strip_prefix(EXT_PREFIX) {
        if spec.has_ext_json {
            let select_sql = format!("SELECT ext_json FROM {} WHERE id = ?1", spec.table);
            let ext_str: Option<String> = tx
                .query_row(&select_sql, params![entity_id], |r| r.get(0))
                .optional()?;
            let Some(ext_str) = ext_str else {
                return Ok(None);
            };
            if let Ok(ext_map) = serde_json::from_str::<Map<String, Value>>(&ext_str) {
                if let Some(v) = ext_map.get(ext_key) {
                    return Ok(Some(v.clone()));
                }
            }
        }
        let raw: Option<String> = tx
            .query_row(
                "SELECT value_json FROM sync_unknown_fields WHERE entity_type = ?1 AND entity_id = ?2 AND field = ?3",
                params![entity_type, entity_id, field],
                |r| r.get(0),
            )
            .optional()?;
        return raw.map(|s| serde_json::from_str(&s)).transpose().map_err(Into::into);
    }

    let Some(kind) = spec.col_kind(field) else {
        let raw: Option<String> = tx
            .query_row(
                "SELECT value_json FROM sync_unknown_fields WHERE entity_type = ?1 AND entity_id = ?2 AND field = ?3",
                params![entity_type, entity_id, field],
                |r| r.get(0),
            )
            .optional()?;
        return raw.map(|s| serde_json::from_str(&s)).transpose().map_err(Into::into);
    };

    let col = sql_column_name(field);
    let query = format!("SELECT {col} FROM {} WHERE id = ?1", spec.table);
    match kind {
        ColKind::String => {
            let s: Option<String> = tx.query_row(&query, params![entity_id], |r| r.get(0)).optional()?;
            Ok(s.map(Value::String))
        }
        ColKind::NullableString => {
            let ns: Option<Option<String>> =
                tx.query_row(&query, params![entity_id], |r| r.get(0)).optional()?;
            Ok(ns.map(|opt| match opt {
                Some(s) => Value::String(s),
                None => Value::Null,
            }))
        }
        ColKind::Bool => {
            let n: Option<i64> = tx.query_row(&query, params![entity_id], |r| r.get(0)).optional()?;
            Ok(n.map(|v| Value::Bool(v != 0)))
        }
        ColKind::Int => {
            let n: Option<i64> = tx.query_row(&query, params![entity_id], |r| r.get(0)).optional()?;
            Ok(n.map(|v| Value::Number(v.into())))
        }
    }
}

pub fn parse_ext_json(ext_str: &str) -> Option<BTreeMap<String, Value>> {
    if ext_str.is_empty() || ext_str == "{}" {
        return None;
    }
    let map: BTreeMap<String, Value> = serde_json::from_str(ext_str).ok()?;
    if map.is_empty() {
        None
    } else {
        Some(map)
    }
}

#[allow(dead_code)]
fn _unused(_: HashMap<String, Value>) {}
