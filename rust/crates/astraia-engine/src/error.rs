use crate::models::Task;
use std::fmt;
use thiserror::Error;

/// Error returned when completing a task that has unresolved prerequisites.
#[derive(Debug, Clone)]
pub struct BlockedError {
    pub task_id: String,
    pub blockers: Vec<Task>,
}

impl fmt::Display for BlockedError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let names: Vec<String> = self
            .blockers
            .iter()
            .map(|b| {
                if !b.title.is_empty() {
                    format!("「{}」", b.title)
                } else {
                    b.id.clone()
                }
            })
            .collect();
        if names.is_empty() {
            write!(f, "任务存在未完成的前置依赖")
        } else {
            write!(f, "需先完成前置任务: {}", names.join("、"))
        }
    }
}

/// Errors emitted by `astraia-engine`.
#[derive(Debug, Error)]
pub enum EngineError {
    #[error("{0}")]
    Blocked(BlockedError),

    #[error("protocol error: {0}")]
    Protocol(#[from] astraia_protocol::ProtocolError),

    #[error("sqlite error: {0}")]
    Sqlite(#[from] rusqlite::Error),

    #[error("json error: {0}")]
    Json(#[from] serde_json::Error),

    #[error("invalid argument: {0}")]
    InvalidInput(String),

    #[error("not found: {0}")]
    NotFound(String),

    #[error("invalid rrule or date: {0}")]
    InvalidSchedule(String),
}

impl EngineError {
    pub fn as_blocked(&self) -> Option<&BlockedError> {
        match self {
            EngineError::Blocked(b) => Some(b),
            _ => None,
        }
    }
}

pub type Result<T> = std::result::Result<T, EngineError>;
