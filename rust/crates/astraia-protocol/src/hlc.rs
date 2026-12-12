use std::cmp::Ordering;
use std::fmt;
use std::sync::Mutex;

use chrono::{DateTime, Duration, NaiveDateTime, TimeZone, Utc};

use crate::error::{ProtocolError, Result};

/// Maximum allowed future clock skew for incoming HLCs and sync envelopes (5 minutes).
pub const DEFAULT_MAX_CLOCK_DRIFT_MS: i64 = 5 * 60 * 1000;

/// Checks that `node_id` is 8..16 lowercase ASCII alphanumeric characters (`[a-z0-9]{8,16}`).
pub fn validate_node_id(node_id: &str) -> Result<()> {
    let bytes = node_id.as_bytes();
    if bytes.len() < 8 || bytes.len() > 16 {
        return Err(ProtocolError::InvalidHlc(
            "node_id length must be 8..16".to_owned(),
        ));
    }
    for &b in bytes {
        let ok = b.is_ascii_lowercase() || b.is_ascii_digit();
        if !ok {
            return Err(ProtocolError::InvalidHlc(
                "node_id must match [a-z0-9]{8,16}".to_owned(),
            ));
        }
    }
    Ok(())
}

/// Formats UTC epoch milliseconds as `YYYY-MM-DDTHH:mm:ss.SSSZ`.
pub fn format_hlc_time_ms(time_ms: i64) -> String {
    let dt = DateTime::<Utc>::from_timestamp_millis(time_ms)
        .unwrap_or_else(|| Utc.timestamp_millis_opt(0).unwrap());
    dt.format("%Y-%m-%dT%H:%M:%S%.3fZ").to_string()
}

/// Hybrid Logical Clock timestamp serialized as `<YYYY-MM-DDTHH:mm:ss.SSSZ>-<4-HEX>-<client_id>`.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct Hlc {
    pub time_ms: i64,
    pub counter: u16,
    pub node_id: String,
}

impl Hlc {
    pub fn from_datetime(time: DateTime<Utc>, counter: u16, node_id: impl Into<String>) -> Self {
        Self {
            time_ms: time.timestamp_millis(),
            counter,
            node_id: node_id.into(),
        }
    }

    pub fn is_zero(&self) -> bool {
        self.time_ms == 0 && self.counter == 0 && self.node_id.is_empty()
    }

    /// Compares two `Hlc` values chronologically.
    pub fn cmp_hlc(&self, other: &Self) -> Ordering {
        self.time_ms
            .cmp(&other.time_ms)
            .then_with(|| self.counter.cmp(&other.counter))
            .then_with(|| self.node_id.as_bytes().cmp(other.node_id.as_bytes()))
    }
}

impl fmt::Display for Hlc {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(
            f,
            "{}-{:04X}-{}",
            format_hlc_time_ms(self.time_ms),
            self.counter,
            self.node_id
        )
    }
}

/// Strictly parses an HLC string formatted as `<YYYY-MM-DDTHH:mm:ss.SSSZ>-<4-HEX>-<client_id>`.
pub fn parse_hlc(s: &str) -> Result<Hlc> {
    let bytes = s.as_bytes();
    if bytes.len() < 38 || bytes.len() > 46 {
        return Err(ProtocolError::InvalidHlc("invalid length".to_owned()));
    }
    if bytes[24] != b'-' || bytes[29] != b'-' {
        return Err(ProtocolError::InvalidHlc(
            "invalid delimiter positions".to_owned(),
        ));
    }
    let time_part = &s[..24];
    let tb = time_part.as_bytes();
    if tb[10] != b'T' || tb[19] != b'.' || tb[23] != b'Z' {
        return Err(ProtocolError::InvalidHlc(
            "invalid UTC timestamp layout".to_owned(),
        ));
    }
    let naive = NaiveDateTime::parse_from_str(time_part, "%Y-%m-%dT%H:%M:%S%.3fZ")
        .map_err(|e| ProtocolError::InvalidHlc(e.to_string()))?;
    let dt = Utc.from_utc_datetime(&naive);
    let time_ms = dt.timestamp_millis();
    if format_hlc_time_ms(time_ms) != time_part {
        return Err(ProtocolError::InvalidHlc(
            "non-canonical timestamp".to_owned(),
        ));
    }

    let hex_part = &bytes[25..29];
    let mut counter: u16 = 0;
    for &c in hex_part {
        let v: u16 = match c {
            b'0'..=b'9' => (c - b'0') as u16,
            b'A'..=b'F' => (c - b'A') as u16 + 10,
            _ => {
                return Err(ProtocolError::InvalidHlc(
                    "counter must be 4 uppercase hex chars".to_owned(),
                ));
            }
        };
        counter = (counter << 4) | v;
    }

    let node_id = &s[30..];
    validate_node_id(node_id)?;

    Ok(Hlc {
        time_ms,
        counter,
        node_id: node_id.to_owned(),
    })
}

/// Compares two valid HLC strings using ASCII byte order (`-1`, `0`, `+1`).
pub fn compare_hlc(a: &str, b: &str) -> i32 {
    match a.as_bytes().cmp(b.as_bytes()) {
        Ordering::Less => -1,
        Ordering::Equal => 0,
        Ordering::Greater => 1,
    }
}

/// Monotonic Hybrid Logical Clock generator for a single client node.
#[derive(Debug)]
pub struct Clock {
    node_id: String,
    max_drift_ms: i64,
    last: Mutex<Hlc>,
}

impl Clock {
    /// Constructs a new `Clock`. If `max_drift_ms <= 0`, `DEFAULT_MAX_CLOCK_DRIFT_MS` is used.
    pub fn new(
        node_id: impl Into<String>,
        initial_last: Option<Hlc>,
        max_drift_ms: i64,
    ) -> Result<Self> {
        let node_id = node_id.into();
        validate_node_id(&node_id)?;
        let drift = if max_drift_ms <= 0 {
            DEFAULT_MAX_CLOCK_DRIFT_MS
        } else {
            max_drift_ms
        };
        Ok(Self {
            node_id,
            max_drift_ms: drift,
            last: Mutex::new(initial_last.unwrap_or_default()),
        })
    }

    pub fn node_id(&self) -> &str {
        &self.node_id
    }

    pub fn max_drift_ms(&self) -> i64 {
        self.max_drift_ms
    }

    pub fn last(&self) -> Hlc {
        self.last.lock().expect("clock mutex poisoned").clone()
    }

    /// Checks whether `remote` physical time is within `max_drift` ahead of `now`.
    pub fn validate_drift(&self, remote: &Hlc, now: DateTime<Utc>) -> Result<()> {
        let now_ms = now.timestamp_millis();
        let diff_ms = remote.time_ms - now_ms;
        if diff_ms > self.max_drift_ms {
            let max_dur = Duration::milliseconds(self.max_drift_ms);
            return Err(ProtocolError::ClockDrift(format!(
                "remote {} is {}ms ahead of local {} (max {:?})",
                format_hlc_time_ms(remote.time_ms),
                diff_ms,
                format_hlc_time_ms(now_ms),
                max_dur
            )));
        }
        Ok(())
    }

    /// Generates a strictly monotonic HLC for a local mutation at wall time `now`.
    pub fn tick(&self, now: DateTime<Utc>) -> Result<Hlc> {
        let mut last = self.last.lock().expect("clock mutex poisoned");
        let now_ms = now.timestamp_millis();
        let last_ms = last.time_ms;

        let next = if !last.is_zero() && now_ms <= last_ms {
            if last.counter == u16::MAX {
                return Err(ProtocolError::CounterOverflow);
            }
            Hlc {
                time_ms: last_ms,
                counter: last.counter + 1,
                node_id: self.node_id.clone(),
            }
        } else {
            Hlc {
                time_ms: now_ms,
                counter: 0,
                node_id: self.node_id.clone(),
            }
        };

        *last = next.clone();
        Ok(next)
    }

    /// Merges a remote HLC into the local clock and returns the updated clock state.
    pub fn receive(&self, remote: &Hlc, now: DateTime<Utc>) -> Result<Hlc> {
        validate_node_id(&remote.node_id)?;
        self.validate_drift(remote, now)?;

        let mut last = self.last.lock().expect("clock mutex poisoned");
        let now_ms = now.timestamp_millis();
        let last_ms = last.time_ms;
        let remote_ms = remote.time_ms;

        let mut max_ms = now_ms;
        if !last.is_zero() && last_ms > max_ms {
            max_ms = last_ms;
        }
        if remote_ms > max_ms {
            max_ms = remote_ms;
        }

        let counter = if !last.is_zero() && max_ms == last_ms && max_ms == remote_ms {
            let max_c = last.counter.max(remote.counter);
            if max_c == u16::MAX {
                return Err(ProtocolError::CounterOverflow);
            }
            max_c + 1
        } else if !last.is_zero() && max_ms == last_ms {
            if last.counter == u16::MAX {
                return Err(ProtocolError::CounterOverflow);
            }
            last.counter + 1
        } else if max_ms == remote_ms {
            if remote.counter == u16::MAX {
                return Err(ProtocolError::CounterOverflow);
            }
            remote.counter + 1
        } else {
            0
        };

        let next = Hlc {
            time_ms: max_ms,
            counter,
            node_id: self.node_id.clone(),
        };
        *last = next.clone();
        Ok(next)
    }
}
