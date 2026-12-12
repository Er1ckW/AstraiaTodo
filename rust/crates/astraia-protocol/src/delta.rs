use chrono::DateTime;
use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::crypto::CIPHER_XCHACHA20_POLY1305;
use crate::error::{ProtocolError, Result};
use crate::hlc::validate_node_id;

pub const PROTOCOL_VERSION: i32 = 1;
pub const SCHEMA_VERSION: i32 = 1;

pub const FIELD_DELETED: &str = "_deleted";
pub const EXT_PREFIX: &str = "ext.";

pub const ENTITY_LIST: &str = "list";
pub const ENTITY_TASK: &str = "task";
pub const ENTITY_TAG: &str = "tag";
pub const ENTITY_TASK_TAG: &str = "task_tag";
pub const ENTITY_TASK_DEPENDENCY: &str = "task_dependency";
pub const ENTITY_ATTACHMENT: &str = "attachment";
pub const ENTITY_EVENT: &str = "event";
pub const ENTITY_TIME_BLOCK: &str = "time_block";
pub const ENTITY_CALENDAR_SUBSCRIPTION: &str = "calendar_subscription";
pub const ENTITY_WORKDAY_PROFILE: &str = "workday_profile";

pub const KNOWN_ENTITIES: &[&str] = &[
    ENTITY_LIST,
    ENTITY_TASK,
    ENTITY_TAG,
    ENTITY_TASK_TAG,
    ENTITY_TASK_DEPENDENCY,
    ENTITY_ATTACHMENT,
    ENTITY_EVENT,
    ENTITY_TIME_BLOCK,
    ENTITY_CALENDAR_SUBSCRIPTION,
    ENTITY_WORKDAY_PROFILE,
];

/// Reports whether `entity_type` is one of the known protocol v1 entity types.
pub fn is_known_entity_type(entity_type: &str) -> bool {
    KNOWN_ENTITIES.contains(&entity_type)
}

/// Checks that `field` matches `ext.<namespace>.<field_name>` with non-empty segments and no extra dots.
pub fn validate_ext_field(field: &str) -> Result<()> {
    let rest = field.strip_prefix(EXT_PREFIX).ok_or_else(|| {
        ProtocolError::InvalidExtField(format!("missing {EXT_PREFIX:?} prefix"))
    })?;
    let parts: Vec<&str> = rest.split('.').collect();
    if parts.len() != 2 || parts[0].is_empty() || parts[1].is_empty() {
        return Err(ProtocolError::InvalidExtField(format!(
            "expected ext.<namespace>.<field_name>, got {field:?}"
        )));
    }
    Ok(())
}

/// Single field-level LWW mutation.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct Change {
    pub entity_type: String,
    pub entity_id: String,
    pub field: String,
    pub value: Value,
    pub hlc: String,
}

/// Plaintext JSON body encrypted inside an `EncryptedEnvelope` for delta batches.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct DeltaPayload {
    pub schema_version: i32,
    pub changes: Vec<Change>,
}

/// Plaintext JSON body encrypted inside an `EncryptedEnvelope` for full snapshots.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
pub struct SnapshotPayload {
    pub schema_version: i32,
    pub base_seq: i64,
    pub generated_at: String,
    pub state: Vec<Change>,
}

/// Wire container exchanged between clients and the zero-knowledge dumb server.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct EncryptedEnvelope {
    pub batch_id: String,
    pub client_id: String,
    pub protocol_version: i32,
    pub key_id: String,
    pub client_sent_at: String,
    pub cipher: String,
    pub nonce: String,
    pub payload: String,
}

/// Envelope assigned a global `server_seq` cursor by the server.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ServerDeltaRecord {
    pub server_seq: i64,
    pub envelope: EncryptedEnvelope,
}

/// Response returned by `GET /v1/sync/deltas`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PullDeltasResponse {
    pub deltas: Vec<ServerDeltaRecord>,
    pub has_more: bool,
}

/// Response returned by `POST /v1/sync/deltas`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct PushDeltaResponse {
    pub server_seq: i64,
    pub duplicate: bool,
}

/// Wraps an `EncryptedEnvelope` with the server `base_seq` it covers.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SnapshotEnvelope {
    pub base_seq: i64,
    pub envelope: EncryptedEnvelope,
}

/// Metadata returned by `GET /v1/sync/info`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SyncInfo {
    pub server_time_utc: String,
    pub latest_seq: i64,
    pub min_available_seq: i64,
    pub max_clock_drift_seconds: i64,
}

/// Structured error body returned by the server.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct SyncErrorResponse {
    pub error: String,
    pub message: String,
}

/// Validates structural invariants of an `EncryptedEnvelope`'s outer metadata.
pub fn validate_envelope(env: &EncryptedEnvelope) -> Result<()> {
    if env.batch_id.is_empty() || env.batch_id.contains('|') {
        return Err(ProtocolError::InvalidEnvelope(
            "invalid batch_id".to_owned(),
        ));
    }
    validate_node_id(&env.client_id)
        .map_err(|e| ProtocolError::InvalidEnvelope(e.to_string()))?;
    if env.protocol_version != PROTOCOL_VERSION {
        return Err(ProtocolError::InvalidEnvelope(format!(
            "unsupported protocol_version {}",
            env.protocol_version
        )));
    }
    if env.key_id.is_empty() || env.key_id.contains('|') {
        return Err(ProtocolError::InvalidEnvelope("invalid key_id".to_owned()));
    }
    DateTime::parse_from_rfc3339(&env.client_sent_at)
        .map_err(|e| ProtocolError::InvalidEnvelope(format!("invalid client_sent_at: {e}")))?;
    if env.cipher != CIPHER_XCHACHA20_POLY1305 {
        return Err(ProtocolError::InvalidEnvelope(format!(
            "unsupported cipher {:?}",
            env.cipher
        )));
    }
    if env.nonce.is_empty() || env.payload.is_empty() {
        return Err(ProtocolError::InvalidEnvelope(
            "missing nonce or payload".to_owned(),
        ));
    }
    Ok(())
}
