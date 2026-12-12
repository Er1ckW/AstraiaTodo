use crate::error::{ProtocolError, Result};
use rand::RngCore;
use uuid::Uuid;

/// Generates a time-ordered UUIDv7 string for standard entities.
pub fn new_entity_id() -> String {
    Uuid::now_v7().to_string()
}

/// Generates a time-ordered UUIDv7 string for a delta batch.
pub fn new_batch_id() -> String {
    new_entity_id()
}

/// Generates a random 8-character lowercase hex node identifier.
pub fn new_client_id() -> String {
    let mut buf = [0u8; 4];
    rand::thread_rng().fill_bytes(&mut buf);
    hex::encode(buf)
}

/// Constructs the deterministic composite ID `{task_id}:{tag_id}` for a `task_tag` association.
pub fn task_tag_id(task_id: &str, tag_id: &str) -> String {
    format!("{task_id}:{tag_id}")
}

/// Splits a `{task_id}:{tag_id}` composite identifier.
pub fn parse_task_tag_id(id: &str) -> Result<(String, String)> {
    let parts: Vec<&str> = id.split(':').collect();
    if parts.len() != 2 || parts[0].is_empty() || parts[1].is_empty() {
        return Err(ProtocolError::InvalidId(format!(
            "invalid task_tag id {id:?}"
        )));
    }
    Ok((parts[0].to_owned(), parts[1].to_owned()))
}

/// Constructs the deterministic composite ID `{task_id}:{depends_on_id}`.
pub fn task_dependency_id(task_id: &str, depends_on_id: &str) -> String {
    format!("{task_id}:{depends_on_id}")
}

/// Splits a `{task_id}:{depends_on_id}` composite identifier.
pub fn parse_task_dependency_id(id: &str) -> Result<(String, String)> {
    let parts: Vec<&str> = id.split(':').collect();
    if parts.len() != 2 || parts[0].is_empty() || parts[1].is_empty() {
        return Err(ProtocolError::InvalidId(format!(
            "invalid task_dependency id {id:?}"
        )));
    }
    Ok((parts[0].to_owned(), parts[1].to_owned()))
}

/// Deterministically derives an RFC 4122 UUIDv5 from `series_id` and `occurrence_key`.
/// For `SCHEDULE` mode, `occurrence_key` is `"YYYY-MM-DD"`; for `COMPLETION` mode, `"seq_1"`, etc.
pub fn recurring_task_instance_id(series_id: &str, occurrence_key: &str) -> Result<String> {
    let ns = Uuid::parse_str(series_id)
        .map_err(|e| ProtocolError::InvalidId(format!("invalid series_id {series_id:?}: {e}")))?;
    if occurrence_key.is_empty() {
        return Err(ProtocolError::InvalidId(
            "empty occurrence_key".to_owned(),
        ));
    }
    Ok(Uuid::new_v5(&ns, occurrence_key.as_bytes()).to_string())
}
