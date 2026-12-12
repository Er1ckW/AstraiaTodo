use std::fs;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};

use astraia_engine::{Engine, EngineOptions};
use astraia_protocol::{Argon2Params, KeyBundle, DEK_SIZE};
use astraia_sync::Syncer;
use chrono::{DateTime, Utc};
use serde::{Deserialize, Serialize};

/// Local-only client configuration (never synced over HLC).
/// Mirrors Go `clients/desktop/config.go` JSON layout.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ClientConfig {
    #[serde(default)]
    pub db_path: String,
    #[serde(default)]
    pub server_url: String,
    #[serde(default)]
    pub auth_token: String,
    #[serde(default = "default_key_id")]
    pub key_id: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub key_bundle: Option<KeyBundle>,
    #[serde(default = "default_theme")]
    pub theme: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub show_inspector: Option<bool>,
    #[serde(default = "default_cal_view")]
    pub default_cal_view: String,
}

fn default_key_id() -> String {
    "k_2026_01".to_owned()
}

fn default_theme() -> String {
    "system".to_owned()
}

fn default_cal_view() -> String {
    "week".to_owned()
}

impl Default for ClientConfig {
    fn default() -> Self {
        Self {
            db_path: String::new(),
            server_url: String::new(),
            auth_token: String::new(),
            key_id: default_key_id(),
            key_bundle: None,
            theme: default_theme(),
            show_inspector: None,
            default_cal_view: default_cal_view(),
        }
    }
}

pub fn load_config(path: &Path, fallback_db_path: &str) -> Result<ClientConfig, String> {
    let mut cfg = ClientConfig {
        db_path: fallback_db_path.to_owned(),
        ..Default::default()
    };
    if !path.exists() {
        return Ok(cfg);
    }
    let bytes = fs::read(path).map_err(|e| format!("read config {}: {e}", path.display()))?;
    cfg = serde_json::from_slice(&bytes)
        .map_err(|e| format!("parse config {}: {e}", path.display()))?;
    if cfg.db_path.is_empty() {
        cfg.db_path = fallback_db_path.to_owned();
    }
    if cfg.key_id.is_empty() {
        cfg.key_id = default_key_id();
    }
    if cfg.theme.is_empty() {
        cfg.theme = default_theme();
    }
    if cfg.default_cal_view.is_empty() {
        cfg.default_cal_view = default_cal_view();
    }
    Ok(cfg)
}

pub fn save_config(path: &Path, cfg: &ClientConfig) -> Result<(), String> {
    if let Some(parent) = path.parent() {
        if !parent.as_os_str().is_empty() {
            fs::create_dir_all(parent)
                .map_err(|e| format!("create config dir {}: {e}", parent.display()))?;
            #[cfg(unix)]
            {
                use std::os::unix::fs::PermissionsExt;
                let _ = fs::set_permissions(parent, fs::Permissions::from_mode(0o700));
            }
        }
    }
    let json = serde_json::to_vec_pretty(cfg).map_err(|e| format!("serialize config: {e}"))?;
    fs::write(path, json).map_err(|e| format!("write config {}: {e}", path.display()))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let _ = fs::set_permissions(path, fs::Permissions::from_mode(0o600));
    }
    Ok(())
}

/// Shared thread-safe state backing `AstraiaClient` across synchronous JS calls and async OS threads.
pub struct ClientState {
    pub engine: Arc<Engine>,
    pub config_path: Option<PathBuf>,
    pub config: Mutex<ClientConfig>,
    pub dek: Mutex<Option<[u8; DEK_SIZE]>>,
    pub now_override: Arc<Mutex<Option<DateTime<Utc>>>>,
    pub fast_argon2: AtomicBool,
}

impl ClientState {
    pub fn new(
        db_path: &str,
        config_path: &str,
        now_iso: &str,
        fast_argon2: bool,
    ) -> Result<Arc<Self>, String> {
        let cfg_path_opt = if config_path.trim().is_empty() {
            None
        } else {
            Some(PathBuf::from(config_path.trim()))
        };

        let fallback_db = if db_path.trim().is_empty() {
            cfg_path_opt
                .as_ref()
                .and_then(|p| p.parent())
                .map(|dir| dir.join("astraia-client.db").to_string_lossy().into_owned())
                .unwrap_or_else(|| ":memory:".to_owned())
        } else {
            db_path.trim().to_owned()
        };

        let mut cfg = match &cfg_path_opt {
            Some(p) => load_config(p, &fallback_db)?,
            None => ClientConfig {
                db_path: fallback_db.clone(),
                ..Default::default()
            },
        };
        if !db_path.trim().is_empty() {
            cfg.db_path = db_path.trim().to_owned();
        }
        if cfg.db_path != ":memory:" {
            if let Some(parent) = Path::new(&cfg.db_path).parent() {
                if !parent.as_os_str().is_empty() {
                    fs::create_dir_all(parent)
                        .map_err(|e| format!("create db dir {}: {e}", parent.display()))?;
                }
            }
        }
        if let Some(ref p) = cfg_path_opt {
            save_config(p, &cfg)?;
        }

        let now_override = Arc::new(Mutex::new(if now_iso.trim().is_empty() {
            None
        } else {
            let parsed = DateTime::parse_from_rfc3339(now_iso.trim())
                .map_err(|e| format!("invalid now_iso: {e}"))?;
            Some(parsed.with_timezone(&Utc))
        }));

        let now_holder = now_override.clone();
        let now_fn = Arc::new(move || {
            now_holder
                .lock()
                .ok()
                .and_then(|guard| *guard)
                .unwrap_or_else(Utc::now)
        });

        let engine = Engine::open(
            &cfg.db_path,
            EngineOptions {
                active_key_id: Some(cfg.key_id.clone()),
                now: Some(now_fn),
                ..Default::default()
            },
        )
        .map_err(|e| format!("open engine: {e}"))?;

        Ok(Arc::new(Self {
            engine: Arc::new(engine),
            config_path: cfg_path_opt,
            config: Mutex::new(cfg),
            dek: Mutex::new(None),
            now_override,
            fast_argon2: AtomicBool::new(fast_argon2),
        }))
    }

    pub fn set_now_iso(&self, now_iso: &str) -> Result<(), String> {
        let mut guard = self.now_override.lock().expect("now mutex poisoned");
        if now_iso.trim().is_empty() {
            *guard = None;
        } else {
            let parsed = DateTime::parse_from_rfc3339(now_iso.trim())
                .map_err(|e| format!("invalid now_iso: {e}"))?;
            *guard = Some(parsed.with_timezone(&Utc));
        }
        Ok(())
    }

    pub fn persist_config(&self, cfg: &ClientConfig) -> Result<(), String> {
        if let Some(ref p) = self.config_path {
            save_config(p, cfg)?;
        }
        Ok(())
    }

    pub fn argon2_params(&self) -> Option<Argon2Params> {
        if self.fast_argon2.load(Ordering::Relaxed) {
            Some(Argon2Params {
                time: 1,
                memory_kib: 8 * 1024,
                threads: 1,
            })
        } else {
            None
        }
    }

    pub fn sync_status_string(&self) -> String {
        let cfg = self.config.lock().expect("config mutex poisoned");
        let unlocked = self.dek.lock().expect("dek mutex poisoned").is_some();
        if unlocked {
            if cfg.server_url.is_empty() {
                "加密库已解锁（离线）".to_owned()
            } else {
                "已解锁待同步".to_owned()
            }
        } else if cfg.server_url.is_empty() {
            "本地离线".to_owned()
        } else {
            "待解锁/同步".to_owned()
        }
    }

    pub fn build_syncer(&self) -> Result<Syncer, String> {
        let dek = self
            .dek
            .lock()
            .expect("dek mutex poisoned")
            .ok_or_else(|| "请先创建或解锁端到端加密库".to_owned())?;
        let cfg = self.config.lock().expect("config mutex poisoned").clone();
        if cfg.server_url.trim().is_empty() {
            return Err("请先配置同步服务端地址".to_owned());
        }
        Ok(Syncer::new(
            self.engine.clone(),
            cfg.server_url,
            cfg.auth_token,
            dek,
            Some(&cfg.key_id),
        ))
    }
}
