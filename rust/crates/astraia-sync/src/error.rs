use astraia_engine::EngineError;
use astraia_protocol::ProtocolError;
use thiserror::Error;

/// Errors emitted by `astraia-sync`.
#[derive(Debug, Error)]
pub enum SyncError {
    #[error("clock drift rejected by server: {0}")]
    ClockDrift(String),

    #[error("unauthorized: {0}")]
    Auth(String),

    #[error("http {status} ({code}): {message}")]
    Http {
        status: u16,
        code: String,
        message: String,
    },

    #[error("transport error: {0}")]
    Transport(String),

    #[error("protocol error: {0}")]
    Protocol(#[from] ProtocolError),

    #[error("engine error: {0}")]
    Engine(#[from] EngineError),

    #[error("json error: {0}")]
    Json(#[from] serde_json::Error),

    #[error("io error: {0}")]
    Io(#[from] std::io::Error),
}

impl SyncError {
    pub fn is_clock_drift(&self) -> bool {
        matches!(self, SyncError::ClockDrift(_))
    }

    pub fn is_auth(&self) -> bool {
        matches!(self, SyncError::Auth(_))
    }
}

pub type Result<T> = std::result::Result<T, SyncError>;
