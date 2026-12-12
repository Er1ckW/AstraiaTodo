use thiserror::Error;

/// Canonical errors emitted by `astraia-protocol`.
#[derive(Debug, Error)]
pub enum ProtocolError {
    #[error("invalid entity identifier: {0}")]
    InvalidId(String),

    #[error("invalid HLC format: {0}")]
    InvalidHlc(String),

    #[error("HLC physical time exceeds max clock drift: {0}")]
    ClockDrift(String),

    #[error("HLC logical counter overflow")]
    CounterOverflow,

    #[error("invalid fractional index key: {0}")]
    InvalidOrderKey(String),

    #[error("prev key must be strictly less than next key: {0}")]
    InvalidKeyOrder(String),

    #[error("key count must be non-negative")]
    NegativeKeyCount,

    #[error("invalid extension field name: {0}")]
    InvalidExtField(String),

    #[error("invalid encrypted envelope: {0}")]
    InvalidEnvelope(String),

    #[error("cryptographic operation failed: {0}")]
    CryptoFailed(String),

    #[error("invalid password or recovery key: {0}")]
    KeyMismatch(String),

    #[error("decompressed payload exceeds safety limit")]
    DecompressTooBig,

    #[error("blob content hash mismatch: {0}")]
    BlobHashMismatch(String),
}

pub type Result<T> = std::result::Result<T, ProtocolError>;
