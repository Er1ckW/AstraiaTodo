use std::io::Read;
use std::sync::Arc;
use std::time::Duration;

use astraia_engine::Engine;
use astraia_protocol::{
    decrypt_blob, encrypt_blob, new_batch_id, open_payload, seal_payload, DeltaPayload,
    KeyBundle, PullDeltasResponse, PushDeltaResponse, SnapshotEnvelope, SnapshotPayload,
    SyncErrorResponse, SyncInfo, DEK_SIZE, SCHEMA_VERSION,
};
use serde::Serialize;

use crate::error::{Result, SyncError};

/// Summary of one Pull-Apply-Push synchronization cycle.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct SyncStats {
    pub pulled_batches: usize,
    pub pulled_changes: usize,
    pub snapshot_applied: bool,
    pub snapshot_base_seq: i64,
    pub pushed_changes: usize,
    pub pushed_seq: i64,
}

/// Runs Pull-then-Push synchronization between an `Engine` and a zero-knowledge dumb server.
pub struct Syncer {
    engine: Arc<Engine>,
    base_url: String,
    auth_token: String,
    dek: [u8; DEK_SIZE],
    key_id: String,
    agent: ureq::Agent,
}

impl Syncer {
    pub fn new(
        engine: Arc<Engine>,
        server_url: impl Into<String>,
        auth_token: impl Into<String>,
        dek: [u8; DEK_SIZE],
        key_id: Option<&str>,
    ) -> Self {
        let resolved_key_id = key_id
            .filter(|s| !s.is_empty())
            .map(ToOwned::to_owned)
            .unwrap_or_else(|| engine.active_key_id());
        let agent = ureq::AgentBuilder::new()
            .timeout(Duration::from_secs(30))
            .build();
        Self {
            engine,
            base_url: server_url.into().trim_end_matches('/').to_owned(),
            auth_token: auth_token.into(),
            dek,
            key_id: resolved_key_id,
            agent,
        }
    }

    fn apply_auth(&self, req: ureq::Request) -> ureq::Request {
        if self.auth_token.is_empty() {
            req
        } else {
            req.set("Authorization", &format!("Bearer {}", self.auth_token))
        }
    }

    fn do_get(&self, path: &str) -> std::result::Result<ureq::Response, ureq::Error> {
        let req = self.apply_auth(self.agent.get(&format!("{}{}", self.base_url, path)));
        req.call()
    }

    fn do_json<T: Serialize>(
        &self,
        method: &str,
        path: &str,
        body: &T,
    ) -> std::result::Result<ureq::Response, ureq::Error> {
        let bytes = serde_json::to_vec(body).expect("serialize request body");
        let req = self
            .apply_auth(self.agent.request(method, &format!("{}{}", self.base_url, path)))
            .set("Content-Type", "application/json");
        req.send_bytes(&bytes)
    }

    /// Queries `GET /v1/sync/info`.
    pub fn get_info(&self) -> Result<SyncInfo> {
        match self.do_get("/v1/sync/info") {
            Ok(resp) => Ok(serde_json::from_reader(resp.into_reader())?),
            Err(err) => Err(decode_ureq_error(err)),
        }
    }

    /// Executes a full Pull-Apply-Push cycle.
    pub fn sync_once(&self) -> Result<SyncStats> {
        let mut stats = SyncStats::default();

        // 1. Pull (with automatic 410 Gone snapshot recovery)
        self.pull_loop(&mut stats)?;

        // 2. Push pending local deltas (resuming interrupted batch_id first if present)
        loop {
            let (pushed, seq) = self.push_next_batch()?;
            if pushed == 0 {
                break;
            }
            stats.pushed_changes += pushed;
            stats.pushed_seq = seq;
        }

        // 3. If we pushed new batches, pull once more so last_pulled_seq stays caught up.
        if stats.pushed_changes > 0 {
            self.pull_loop(&mut stats)?;
        }

        Ok(stats)
    }

    fn pull_loop(&self, stats: &mut SyncStats) -> Result<()> {
        let mut recovered_snapshot = false;
        loop {
            let since = self.engine.last_pulled_seq()?;
            let path = format!("/v1/sync/deltas?since={since}&limit=200");
            match self.do_get(&path) {
                Ok(resp) => {
                    let pulled: PullDeltasResponse = serde_json::from_reader(resp.into_reader())?;
                    if pulled.deltas.is_empty() {
                        break;
                    }
                    for rec in &pulled.deltas {
                        let plain = open_payload(&self.dek, &rec.envelope)?;
                        let payload: DeltaPayload = serde_json::from_slice(&plain)?;
                        self.engine
                            .apply_remote_batch(&payload.changes, Some(rec.server_seq))?;
                        stats.pulled_batches += 1;
                        stats.pulled_changes += payload.changes.len();
                    }
                    if !pulled.has_more {
                        break;
                    }
                }
                Err(ureq::Error::Status(410, _resp)) => {
                    if recovered_snapshot {
                        return Err(SyncError::Http {
                            status: 410,
                            code: "COMPACTED".to_owned(),
                            message: "server returned 410 Gone repeatedly after snapshot recovery"
                                .to_owned(),
                        });
                    }
                    let base_seq = self.recover_from_snapshot()?;
                    recovered_snapshot = true;
                    stats.snapshot_applied = true;
                    stats.snapshot_base_seq = base_seq;
                }
                Err(err) => return Err(decode_ureq_error(err)),
            }
        }
        Ok(())
    }

    fn recover_from_snapshot(&self) -> Result<i64> {
        let snap_env: SnapshotEnvelope = match self.do_get("/v1/sync/snapshots/latest") {
            Ok(resp) => serde_json::from_reader(resp.into_reader())?,
            Err(err) => return Err(decode_ureq_error(err)),
        };
        let plain = open_payload(&self.dek, &snap_env.envelope)?;
        let mut snap: SnapshotPayload = serde_json::from_slice(&plain)?;
        snap.base_seq = snap_env.base_seq;
        self.engine.apply_snapshot(&snap)?;
        Ok(snap.base_seq)
    }

    fn push_next_batch(&self) -> Result<(usize, i64)> {
        let Some((batch_id, changes)) = self.engine.prepare_pending_batch(200)? else {
            return Ok((0, 0));
        };
        let payload = DeltaPayload {
            schema_version: SCHEMA_VERSION,
            changes,
        };
        let change_count = payload.changes.len();
        let plain = serde_json::to_vec(&payload)?;
        let env = seal_payload(
            &self.dek,
            &batch_id,
            &self.engine.client_id(),
            &self.key_id,
            self.engine.now(),
            &plain,
        )?;

        let push_resp: PushDeltaResponse = match self.do_json("POST", "/v1/sync/deltas", &env) {
            Ok(resp) => serde_json::from_reader(resp.into_reader())?,
            Err(err) => return Err(decode_ureq_error(err)),
        };

        self.engine.ack_pending_batch(&batch_id)?;
        Ok((change_count, push_resp.server_seq))
    }

    /// Exports the current full engine state at `last_pulled_seq` and uploads it to the server.
    pub fn upload_snapshot(&self) -> Result<i64> {
        let base_seq = self.engine.last_pulled_seq()?;
        let snap = self.engine.export_snapshot(base_seq)?;
        let plain = serde_json::to_vec(&snap)?;
        let env = seal_payload(
            &self.dek,
            &new_batch_id(),
            &self.engine.client_id(),
            &self.key_id,
            self.engine.now(),
            &plain,
        )?;
        let req_body = SnapshotEnvelope {
            base_seq,
            envelope: env,
        };
        match self.do_json("POST", "/v1/sync/snapshots", &req_body) {
            Ok(_) => Ok(base_seq),
            Err(err) => Err(decode_ureq_error(err)),
        }
    }

    /// Encrypts plaintext under the derived blob key and uploads it to `/v1/blobs/{cipher_sha256}`.
    pub fn upload_blob(&self, plaintext: &[u8]) -> Result<(String, String)> {
        let (cipher_bytes, plain_sha256, cipher_sha256) = encrypt_blob(&self.dek, plaintext)?;
        let url = format!("{}/v1/blobs/{cipher_sha256}", self.base_url);
        let req = self
            .apply_auth(self.agent.put(&url))
            .set("Content-Type", "application/octet-stream");
        match req.send_bytes(&cipher_bytes) {
            Ok(_) => Ok((plain_sha256, cipher_sha256)),
            Err(err) => Err(decode_ureq_error(err)),
        }
    }

    /// Fetches `/v1/blobs/{cipher_sha256}`, decrypts it, and verifies `expected_plain_sha256`.
    pub fn download_blob(
        &self,
        cipher_sha256: &str,
        expected_plain_sha256: &str,
    ) -> Result<Vec<u8>> {
        let resp = match self.do_get(&format!("/v1/blobs/{cipher_sha256}")) {
            Ok(r) => r,
            Err(err) => return Err(decode_ureq_error(err)),
        };
        let mut cipher_bytes = Vec::new();
        resp.into_reader().read_to_end(&mut cipher_bytes)?;
        Ok(decrypt_blob(&self.dek, &cipher_bytes, expected_plain_sha256)?)
    }

    /// Stores the dual-layer `KeyBundle` on the sync server.
    pub fn upload_key_bundle(&self, bundle: &KeyBundle) -> Result<()> {
        match self.do_json("PUT", "/v1/sync/keybundle", bundle) {
            Ok(_) => Ok(()),
            Err(err) => Err(decode_ureq_error(err)),
        }
    }
}

/// Downloads the dual-layer `KeyBundle` from the sync server.
pub fn fetch_key_bundle(server_url: &str, auth_token: &str) -> Result<KeyBundle> {
    let agent = ureq::AgentBuilder::new()
        .timeout(Duration::from_secs(15))
        .build();
    let url = format!("{}/v1/sync/keybundle", server_url.trim_end_matches('/'));
    let mut req = agent.get(&url);
    if !auth_token.is_empty() {
        req = req.set("Authorization", &format!("Bearer {auth_token}"));
    }
    match req.call() {
        Ok(resp) => Ok(serde_json::from_reader(resp.into_reader())?),
        Err(err) => Err(decode_ureq_error(err)),
    }
}

pub(crate) fn decode_ureq_error(err: ureq::Error) -> SyncError {
    match err {
        ureq::Error::Transport(t) => SyncError::Transport(t.to_string()),
        ureq::Error::Status(status, resp) => {
            let body = resp.into_string().unwrap_or_default();
            let parsed: SyncErrorResponse = serde_json::from_str(&body).unwrap_or(SyncErrorResponse {
                error: String::new(),
                message: body.trim().to_owned(),
            });
            if status == 401 {
                return SyncError::Auth(parsed.message);
            }
            if status == 422 && parsed.error == "CLOCK_DRIFT" {
                return SyncError::ClockDrift(parsed.message);
            }
            SyncError::Http {
                status,
                code: parsed.error,
                message: parsed.message,
            }
        }
    }
}
