use std::collections::HashMap;
use std::io::{BufRead, BufReader, Read, Write};
use std::net::{TcpListener, TcpStream};
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering};
use std::sync::{Arc, Mutex};
use std::thread::JoinHandle;
use std::time::Duration as StdDuration;

use astraia_protocol::{
    validate_envelope, EncryptedEnvelope, KeyBundle, PullDeltasResponse, PushDeltaResponse,
    ServerDeltaRecord, SnapshotEnvelope, SyncErrorResponse, SyncInfo,
    DEFAULT_MAX_CLOCK_DRIFT_MS,
};
use chrono::{DateTime, Duration, SecondsFormat, Utc};
use rusqlite::{params, Connection, OptionalExtension};
use sha2::{Digest, Sha256};
use subtle::ConstantTimeEq;

const SERVER_SCHEMA_SQL: &str = r#"
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS server_meta (
    singleton_id      INTEGER PRIMARY KEY CHECK (singleton_id = 1),
    min_available_seq INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS server_deltas (
    server_seq      INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id        TEXT NOT NULL UNIQUE,
    client_id       TEXT NOT NULL,
    envelope_json   TEXT NOT NULL,
    created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS server_snapshots (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    base_seq        INTEGER NOT NULL,
    envelope_json   TEXT NOT NULL,
    created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS server_blobs (
    sha256          TEXT PRIMARY KEY NOT NULL,
    data            BLOB NOT NULL,
    created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS server_keybundle (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    bundle_json     TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);
"#;

pub struct SQLiteServerStore {
    conn: Mutex<Connection>,
}

#[derive(Debug)]
pub enum StoreErr {
    Compacted,
    NotFound,
    StaleSnapshot(String),
    Other(String),
}

impl SQLiteServerStore {
    pub fn open_memory() -> Result<Self, String> {
        let conn = Connection::open_in_memory().map_err(|e| e.to_string())?;
        conn.execute_batch(SERVER_SCHEMA_SQL)
            .map_err(|e| e.to_string())?;
        conn.execute(
            "INSERT OR IGNORE INTO server_meta (singleton_id, min_available_seq) VALUES (1, 1)",
            [],
        )
        .map_err(|e| e.to_string())?;
        Ok(Self {
            conn: Mutex::new(conn),
        })
    }

    fn get_info_conn(conn: &Connection) -> Result<(i64, i64), String> {
        let min_avail: i64 = conn
            .query_row(
                "SELECT min_available_seq FROM server_meta WHERE singleton_id = 1",
                [],
                |r| r.get(0),
            )
            .map_err(|e| e.to_string())?;
        let max_seq: Option<i64> = conn
            .query_row("SELECT MAX(server_seq) FROM server_deltas", [], |r| r.get(0))
            .map_err(|e| e.to_string())?;
        let mut latest_seq = max_seq.unwrap_or(0);
        if latest_seq < min_avail - 1 {
            latest_seq = min_avail - 1;
        }
        Ok((latest_seq, min_avail))
    }

    pub fn get_info(&self) -> Result<(i64, i64), String> {
        let conn = self.conn.lock().unwrap();
        Self::get_info_conn(&conn)
    }

    pub fn append_delta(&self, env: &EncryptedEnvelope) -> Result<(i64, bool), String> {
        let raw = serde_json::to_string(env).map_err(|e| e.to_string())?;
        let mut conn = self.conn.lock().unwrap();
        let tx = conn.transaction().map_err(|e| e.to_string())?;

        let existing: Option<i64> = tx
            .query_row(
                "SELECT server_seq FROM server_deltas WHERE batch_id = ?1",
                params![env.batch_id],
                |r| r.get(0),
            )
            .optional()
            .map_err(|e| e.to_string())?;
        if let Some(seq) = existing {
            tx.commit().map_err(|e| e.to_string())?;
            return Ok((seq, true));
        }

        let created = Utc::now().to_rfc3339_opts(SecondsFormat::Secs, true);
        tx.execute(
            "INSERT INTO server_deltas (batch_id, client_id, envelope_json, created_at) VALUES (?1, ?2, ?3, ?4)",
            params![env.batch_id, env.client_id, raw, created],
        )
        .map_err(|e| e.to_string())?;
        let seq = tx.last_insert_rowid();
        tx.commit().map_err(|e| e.to_string())?;
        Ok((seq, false))
    }

    pub fn list_deltas(
        &self,
        since: i64,
        limit: usize,
    ) -> Result<(Vec<ServerDeltaRecord>, bool), StoreErr> {
        let limit = limit.clamp(1, 200);
        let conn = self.conn.lock().unwrap();
        let (_, min_avail) = Self::get_info_conn(&conn).map_err(StoreErr::Other)?;
        if since < min_avail - 1 {
            return Err(StoreErr::Compacted);
        }

        let mut stmt = conn
            .prepare(
                "SELECT server_seq, envelope_json FROM server_deltas
                 WHERE server_seq > ?1 ORDER BY server_seq ASC LIMIT ?2",
            )
            .map_err(|e| StoreErr::Other(e.to_string()))?;
        let rows = stmt
            .query_map(params![since, (limit + 1) as i64], |r| {
                Ok((r.get::<_, i64>(0)?, r.get::<_, String>(1)?))
            })
            .map_err(|e| StoreErr::Other(e.to_string()))?;

        let mut records = Vec::new();
        for row in rows {
            let (seq, env_json) = row.map_err(|e| StoreErr::Other(e.to_string()))?;
            let env: EncryptedEnvelope =
                serde_json::from_str(&env_json).map_err(|e| StoreErr::Other(e.to_string()))?;
            records.push(ServerDeltaRecord {
                server_seq: seq,
                envelope: env,
            });
        }
        let has_more = records.len() > limit;
        if has_more {
            records.truncate(limit);
        }
        Ok((records, has_more))
    }

    pub fn save_snapshot(&self, snap: &SnapshotEnvelope) -> Result<(), StoreErr> {
        let raw = serde_json::to_string(&snap.envelope).map_err(|e| StoreErr::Other(e.to_string()))?;
        let mut conn = self.conn.lock().unwrap();
        let tx = conn
            .transaction()
            .map_err(|e| StoreErr::Other(e.to_string()))?;
        let (latest_seq, _) = Self::get_info_conn(&tx).map_err(StoreErr::Other)?;
        if snap.base_seq < 0 || snap.base_seq > latest_seq {
            return Err(StoreErr::StaleSnapshot(format!(
                "base_seq={}, latest_seq={latest_seq}",
                snap.base_seq
            )));
        }
        let cur_base: Option<i64> = tx
            .query_row("SELECT base_seq FROM server_snapshots WHERE id = 1", [], |r| {
                r.get(0)
            })
            .optional()
            .map_err(|e| StoreErr::Other(e.to_string()))?;
        if let Some(cb) = cur_base {
            if snap.base_seq < cb {
                return Err(StoreErr::StaleSnapshot(format!(
                    "base_seq={} < current={cb}",
                    snap.base_seq
                )));
            }
        }
        let created = Utc::now().to_rfc3339_opts(SecondsFormat::Secs, true);
        tx.execute(
            "INSERT INTO server_snapshots (id, base_seq, envelope_json, created_at)
             VALUES (1, ?1, ?2, ?3)
             ON CONFLICT(id) DO UPDATE SET base_seq = excluded.base_seq, envelope_json = excluded.envelope_json, created_at = excluded.created_at",
            params![snap.base_seq, raw, created],
        )
        .map_err(|e| StoreErr::Other(e.to_string()))?;
        tx.commit().map_err(|e| StoreErr::Other(e.to_string()))?;
        Ok(())
    }

    pub fn get_latest_snapshot(&self) -> Result<SnapshotEnvelope, StoreErr> {
        let conn = self.conn.lock().unwrap();
        let row: Option<(i64, String)> = conn
            .query_row(
                "SELECT base_seq, envelope_json FROM server_snapshots WHERE id = 1",
                [],
                |r| Ok((r.get(0)?, r.get(1)?)),
            )
            .optional()
            .map_err(|e| StoreErr::Other(e.to_string()))?;
        let Some((base_seq, env_json)) = row else {
            return Err(StoreErr::NotFound);
        };
        let env: EncryptedEnvelope =
            serde_json::from_str(&env_json).map_err(|e| StoreErr::Other(e.to_string()))?;
        Ok(SnapshotEnvelope {
            base_seq,
            envelope: env,
        })
    }

    pub fn compact(&self, up_to_seq: i64) -> Result<(), String> {
        if up_to_seq <= 0 {
            return Ok(());
        }
        let mut conn = self.conn.lock().unwrap();
        let tx = conn.transaction().map_err(|e| e.to_string())?;
        tx.execute(
            "DELETE FROM server_deltas WHERE server_seq <= ?1",
            params![up_to_seq],
        )
        .map_err(|e| e.to_string())?;
        tx.execute(
            "UPDATE server_meta SET min_available_seq = MAX(min_available_seq, ?1) WHERE singleton_id = 1",
            params![up_to_seq + 1],
        )
        .map_err(|e| e.to_string())?;
        tx.commit().map_err(|e| e.to_string())
    }

    pub fn put_blob(&self, sha: &str, data: &[u8]) -> Result<(), String> {
        let conn = self.conn.lock().unwrap();
        let created = Utc::now().to_rfc3339_opts(SecondsFormat::Secs, true);
        conn.execute(
            "INSERT OR IGNORE INTO server_blobs (sha256, data, created_at) VALUES (?1, ?2, ?3)",
            params![sha, data, created],
        )
        .map_err(|e| e.to_string())?;
        Ok(())
    }

    pub fn get_blob(&self, sha: &str) -> Result<Vec<u8>, StoreErr> {
        let conn = self.conn.lock().unwrap();
        let row: Option<Vec<u8>> = conn
            .query_row(
                "SELECT data FROM server_blobs WHERE sha256 = ?1",
                params![sha],
                |r| r.get(0),
            )
            .optional()
            .map_err(|e| StoreErr::Other(e.to_string()))?;
        row.ok_or(StoreErr::NotFound)
    }

    pub fn save_key_bundle(&self, bundle: &KeyBundle) -> Result<(), String> {
        let raw = serde_json::to_string(bundle).map_err(|e| e.to_string())?;
        let conn = self.conn.lock().unwrap();
        let updated = Utc::now().to_rfc3339_opts(SecondsFormat::Secs, true);
        conn.execute(
            "INSERT INTO server_keybundle (id, bundle_json, updated_at) VALUES (1, ?1, ?2)
             ON CONFLICT(id) DO UPDATE SET bundle_json = excluded.bundle_json, updated_at = excluded.updated_at",
            params![raw, updated],
        )
        .map_err(|e| e.to_string())?;
        Ok(())
    }

    pub fn get_key_bundle(&self) -> Result<KeyBundle, StoreErr> {
        let conn = self.conn.lock().unwrap();
        let raw: Option<String> = conn
            .query_row(
                "SELECT bundle_json FROM server_keybundle WHERE id = 1",
                [],
                |r| r.get(0),
            )
            .optional()
            .map_err(|e| StoreErr::Other(e.to_string()))?;
        let Some(raw) = raw else {
            return Err(StoreErr::NotFound);
        };
        serde_json::from_str(&raw).map_err(|e| StoreErr::Other(e.to_string()))
    }
}

struct SharedState {
    store: Arc<SQLiteServerStore>,
    auth_token: String,
    base_now: DateTime<Utc>,
    now_offset_secs: AtomicI64,
    drop_next_push_after_commit: AtomicBool,
}

/// Programmable in-process HTTP/1.1 FaultServer matching `pkg/conformance/fault_server.go`.
pub struct FaultServer {
    state: Arc<SharedState>,
    addr: String,
    stop: Arc<AtomicBool>,
    handle: Option<JoinHandle<()>>,
}

impl FaultServer {
    pub fn start(auth_token: &str, base_now: DateTime<Utc>) -> Result<Self, String> {
        let listener = TcpListener::bind("127.0.0.1:0").map_err(|e| e.to_string())?;
        listener
            .set_nonblocking(true)
            .map_err(|e| e.to_string())?;
        let local_addr = listener.local_addr().map_err(|e| e.to_string())?;
        let addr = format!("http://127.0.0.1:{}", local_addr.port());

        let state = Arc::new(SharedState {
            store: Arc::new(SQLiteServerStore::open_memory()?),
            auth_token: auth_token.to_owned(),
            base_now,
            now_offset_secs: AtomicI64::new(0),
            drop_next_push_after_commit: AtomicBool::new(false),
        });
        let stop = Arc::new(AtomicBool::new(false));

        let st = Arc::clone(&state);
        let sp = Arc::clone(&stop);
        let handle = std::thread::spawn(move || {
            while !sp.load(Ordering::Relaxed) {
                match listener.accept() {
                    Ok((stream, _)) => {
                        let _ = stream.set_nonblocking(false);
                        let _ = stream.set_read_timeout(Some(StdDuration::from_secs(5)));
                        let _ = stream.set_write_timeout(Some(StdDuration::from_secs(5)));
                        let s = Arc::clone(&st);
                        std::thread::spawn(move || handle_conn(stream, &s));
                    }
                    Err(ref e) if e.kind() == std::io::ErrorKind::WouldBlock => {
                        std::thread::sleep(StdDuration::from_millis(5));
                    }
                    Err(_) => break,
                }
            }
        });

        Ok(Self {
            state,
            addr,
            stop,
            handle: Some(handle),
        })
    }

    pub fn url(&self) -> &str {
        &self.addr
    }

    pub fn store(&self) -> &SQLiteServerStore {
        &self.state.store
    }

    pub fn drop_next_push_after_commit(&self) {
        self.state
            .drop_next_push_after_commit
            .store(true, Ordering::SeqCst);
    }

    pub fn set_clock_offset_secs(&self, secs: i64) {
        self.state.now_offset_secs.store(secs, Ordering::SeqCst);
    }
}

impl Drop for FaultServer {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::SeqCst);
        if let Some(h) = self.handle.take() {
            let _ = h.join();
        }
    }
}

fn handle_conn(mut stream: TcpStream, state: &SharedState) {
    let mut reader = BufReader::new(stream.try_clone().expect("clone tcp stream"));
    let mut request_line = String::new();
    if reader.read_line(&mut request_line).unwrap_or(0) == 0 {
        return;
    }
    let mut parts = request_line.split_whitespace();
    let method = parts.next().unwrap_or("").to_owned();
    let target = parts.next().unwrap_or("").to_owned();

    let mut headers: HashMap<String, String> = HashMap::new();
    loop {
        let mut line = String::new();
        let n = reader.read_line(&mut line).unwrap_or(0);
        if n == 0 || line == "\r\n" || line == "\n" {
            break;
        }
        if let Some((k, v)) = line.split_once(':') {
            headers.insert(k.trim().to_ascii_lowercase(), v.trim().to_owned());
        }
    }

    let content_length: usize = headers
        .get("content-length")
        .and_then(|v| v.parse().ok())
        .unwrap_or(0);
    let mut body = vec![0u8; content_length];
    if content_length > 0 && reader.read_exact(&mut body).is_err() {
        return;
    }

    let (path, query) = target.split_once('?').unwrap_or((&target, ""));

    if path == "/healthz" {
        write_json_resp(&mut stream, 200, &serde_json::json!({ "status": "ok" }));
        return;
    }

    // Auth check
    let auth = headers.get("authorization").map(String::as_str).unwrap_or("");
    let Some(tok) = auth.strip_prefix("Bearer ") else {
        write_json_error(&mut stream, 401, "UNAUTHORIZED", "missing bearer token");
        return;
    };
    if tok.as_bytes().ct_eq(state.auth_token.as_bytes()).unwrap_u8() != 1 {
        write_json_error(&mut stream, 401, "UNAUTHORIZED", "invalid bearer token");
        return;
    }

    let server_now =
        state.base_now + Duration::seconds(state.now_offset_secs.load(Ordering::SeqCst));

    match (method.as_str(), path) {
        ("GET", "/v1/sync/info") => match state.store.get_info() {
            Ok((latest_seq, min_available_seq)) => write_json_resp(
                &mut stream,
                200,
                &SyncInfo {
                    server_time_utc: server_now.to_rfc3339_opts(SecondsFormat::Secs, true),
                    latest_seq,
                    min_available_seq,
                    max_clock_drift_seconds: DEFAULT_MAX_CLOCK_DRIFT_MS / 1000,
                },
            ),
            Err(e) => write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e),
        },

        ("GET", "/v1/sync/deltas") => {
            let params = parse_query(query);
            let since: i64 = params
                .get("since")
                .and_then(|s| s.parse().ok())
                .unwrap_or(0);
            let limit: usize = params
                .get("limit")
                .and_then(|s| s.parse().ok())
                .unwrap_or(200);
            match state.store.list_deltas(since, limit) {
                Ok((deltas, has_more)) => {
                    write_json_resp(&mut stream, 200, &PullDeltasResponse { deltas, has_more });
                }
                Err(StoreErr::Compacted) => write_json_error(
                    &mut stream,
                    410,
                    "COMPACTED",
                    "delta log compacted; fetch latest snapshot",
                ),
                Err(StoreErr::Other(e)) => write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e),
                Err(_) => unreachable!(),
            }
        }

        ("POST", "/v1/sync/deltas") => {
            let Ok(env) = serde_json::from_slice::<EncryptedEnvelope>(&body) else {
                write_json_error(&mut stream, 400, "BAD_REQUEST", "invalid JSON envelope");
                return;
            };
            if let Err(e) = validate_envelope(&env) {
                write_json_error(&mut stream, 400, "INVALID_ENVELOPE", &e.to_string());
                return;
            }
            let sent_at = DateTime::parse_from_rfc3339(&env.client_sent_at)
                .unwrap()
                .with_timezone(&Utc);
            let diff_ms = (server_now.timestamp_millis() - sent_at.timestamp_millis()).abs();
            if diff_ms > DEFAULT_MAX_CLOCK_DRIFT_MS {
                write_json_error(
                    &mut stream,
                    422,
                    "CLOCK_DRIFT",
                    "client_sent_at differs from server UTC time by more than max allowed drift",
                );
                return;
            }

            let drop_after = state
                .drop_next_push_after_commit
                .swap(false, Ordering::SeqCst);

            match state.store.append_delta(&env) {
                Ok((server_seq, duplicate)) => {
                    if drop_after {
                        // Immediately sever TCP connection without sending HTTP response!
                        let _ = stream.shutdown(std::net::Shutdown::Both);
                        drop(stream);
                        return;
                    }
                    write_json_resp(
                        &mut stream,
                        200,
                        &PushDeltaResponse {
                            server_seq,
                            duplicate,
                        },
                    );
                }
                Err(e) => write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e),
            }
        }

        ("GET", "/v1/sync/snapshots/latest") => match state.store.get_latest_snapshot() {
            Ok(snap) => write_json_resp(&mut stream, 200, &snap),
            Err(StoreErr::NotFound) => {
                write_json_error(&mut stream, 404, "NOT_FOUND", "no snapshot uploaded yet")
            }
            Err(StoreErr::Other(e)) => write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e),
            Err(_) => unreachable!(),
        },

        ("POST", "/v1/sync/snapshots") => {
            let Ok(snap) = serde_json::from_slice::<SnapshotEnvelope>(&body) else {
                write_json_error(&mut stream, 400, "BAD_REQUEST", "invalid JSON snapshot");
                return;
            };
            if let Err(e) = validate_envelope(&snap.envelope) {
                write_json_error(&mut stream, 400, "INVALID_ENVELOPE", &e.to_string());
                return;
            }
            match state.store.save_snapshot(&snap) {
                Ok(()) => write_json_resp(
                    &mut stream,
                    200,
                    &serde_json::json!({ "ok": true, "base_seq": snap.base_seq }),
                ),
                Err(StoreErr::StaleSnapshot(msg)) => {
                    write_json_error(&mut stream, 409, "STALE_SNAPSHOT", &msg)
                }
                Err(StoreErr::Other(e)) => write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e),
                Err(_) => unreachable!(),
            }
        }

        ("GET", "/v1/sync/keybundle") => match state.store.get_key_bundle() {
            Ok(b) => write_json_resp(&mut stream, 200, &b),
            Err(StoreErr::NotFound) => {
                write_json_error(&mut stream, 404, "NOT_FOUND", "keybundle not found")
            }
            Err(StoreErr::Other(e)) => write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e),
            Err(_) => unreachable!(),
        },

        ("PUT", "/v1/sync/keybundle") => {
            let Ok(b) = serde_json::from_slice::<KeyBundle>(&body) else {
                write_json_error(&mut stream, 400, "BAD_REQUEST", "invalid keybundle JSON");
                return;
            };
            if b.key_id.is_empty()
                || b.wrapped_dek_password.is_empty()
                || b.wrapped_dek_recovery.is_empty()
            {
                write_json_error(
                    &mut stream,
                    400,
                    "INVALID_KEYBUNDLE",
                    "missing required keybundle fields",
                );
                return;
            }
            match state.store.save_key_bundle(&b) {
                Ok(()) => write_json_resp(&mut stream, 200, &serde_json::json!({ "ok": true })),
                Err(e) => write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e),
            }
        }

        _ if path.starts_with("/v1/blobs/") => {
            let sha = path.trim_start_matches("/v1/blobs/").to_ascii_lowercase();
            if sha.len() != 64 || !sha.bytes().all(|b| matches!(b, b'0'..=b'9' | b'a'..=b'f')) {
                write_json_error(
                    &mut stream,
                    400,
                    "BAD_REQUEST",
                    "blob path must be 64-char sha256 hex",
                );
                return;
            }
            match method.as_str() {
                "PUT" => {
                    let got = hex::encode(Sha256::digest(&body));
                    if got != sha {
                        write_json_error(
                            &mut stream,
                            400,
                            "HASH_MISMATCH",
                            "sha256 of body does not match URL",
                        );
                        return;
                    }
                    match state.store.put_blob(&sha, &body) {
                        Ok(()) => write_json_resp(
                            &mut stream,
                            200,
                            &serde_json::json!({ "sha256": sha }),
                        ),
                        Err(e) => write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e),
                    }
                }
                "GET" => match state.store.get_blob(&sha) {
                    Ok(data) => write_raw_resp(&mut stream, 200, "application/octet-stream", &data),
                    Err(StoreErr::NotFound) => {
                        write_json_error(&mut stream, 404, "NOT_FOUND", "blob not found")
                    }
                    Err(StoreErr::Other(e)) => {
                        write_json_error(&mut stream, 500, "INTERNAL_ERROR", &e)
                    }
                    Err(_) => unreachable!(),
                },
                _ => write_raw_resp(&mut stream, 405, "text/plain", b"method not allowed"),
            }
        }

        _ => write_json_error(&mut stream, 404, "NOT_FOUND", "unknown endpoint"),
    }
}

fn parse_query(query: &str) -> HashMap<String, String> {
    let mut map = HashMap::new();
    for pair in query.split('&') {
        if pair.is_empty() {
            continue;
        }
        if let Some((k, v)) = pair.split_once('=') {
            map.insert(k.to_owned(), v.to_owned());
        }
    }
    map
}

fn write_json_error(stream: &mut TcpStream, status: u16, code: &str, msg: &str) {
    write_json_resp(
        stream,
        status,
        &SyncErrorResponse {
            error: code.to_owned(),
            message: msg.to_owned(),
        },
    );
}

fn write_json_resp<T: serde::Serialize>(stream: &mut TcpStream, status: u16, val: &T) {
    let body = serde_json::to_vec(val).unwrap_or_else(|_| b"{}".to_vec());
    write_raw_resp(stream, status, "application/json", &body);
}

fn write_raw_resp(stream: &mut TcpStream, status: u16, content_type: &str, body: &[u8]) {
    let reason = match status {
        200 => "OK",
        400 => "Bad Request",
        401 => "Unauthorized",
        404 => "Not Found",
        405 => "Method Not Allowed",
        409 => "Conflict",
        410 => "Gone",
        422 => "Unprocessable Entity",
        _ => "Internal Server Error",
    };
    let head = format!(
        "HTTP/1.1 {status} {reason}\r\nContent-Type: {content_type}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
        body.len()
    );
    let _ = stream.write_all(head.as_bytes());
    let _ = stream.write_all(body);
    let _ = stream.flush();
}
