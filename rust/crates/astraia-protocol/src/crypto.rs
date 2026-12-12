use std::io::{Read, Write};

use argon2::{Algorithm, Argon2, Params, Version};
use base64::engine::general_purpose::STANDARD as BASE64;
use base64::Engine as _;
use chacha20poly1305::aead::{Aead, KeyInit, Payload};
use chacha20poly1305::{XChaCha20Poly1305, XNonce};
use chrono::{DateTime, SecondsFormat, Utc};
use data_encoding::BASE32_NOPAD;
use flate2::read::GzDecoder;
use flate2::write::GzEncoder;
use flate2::Compression;
use hkdf::Hkdf;
use rand::RngCore;
use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use subtle::ConstantTimeEq;

use crate::delta::{validate_envelope, EncryptedEnvelope, PROTOCOL_VERSION};
use crate::error::{ProtocolError, Result};
use crate::hlc::validate_node_id;

pub const CIPHER_XCHACHA20_POLY1305: &str = "xchacha20-poly1305";
pub const DEK_SIZE: usize = 32;
pub const XCHACHA_NONCE_SIZE: usize = 24;
pub const MAX_DECOMPRESSED_BYTES: usize = 64 * 1024 * 1024;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Argon2Params {
    pub time: u32,
    pub memory_kib: u32,
    pub threads: u8,
}

impl Default for Argon2Params {
    fn default() -> Self {
        Self {
            time: 3,
            memory_kib: 64 * 1024,
            threads: 4,
        }
    }
}

/// Dual-layer wrapped DEK for zero-knowledge multi-device unlock.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct KeyBundle {
    pub version: i32,
    pub key_id: String,
    pub cipher: String,
    pub argon2: Argon2Params,
    pub password_salt: String,
    pub password_nonce: String,
    pub wrapped_dek_password: String,
    pub recovery_salt: String,
    pub recovery_nonce: String,
    pub wrapped_dek_recovery: String,
    pub created_at: String,
}

/// Builds the canonical AEAD additional authenticated data string.
pub fn envelope_aad(
    protocol_version: i32,
    batch_id: &str,
    client_id: &str,
    key_id: &str,
) -> Result<Vec<u8>> {
    if batch_id.is_empty() || client_id.is_empty() || key_id.is_empty() {
        return Err(ProtocolError::InvalidEnvelope(
            "empty AAD component".to_owned(),
        ));
    }
    if batch_id.contains('|') || client_id.contains('|') || key_id.contains('|') {
        return Err(ProtocolError::InvalidEnvelope(
            "AAD component must not contain '|'".to_owned(),
        ));
    }
    Ok(format!(
        "astraia-envelope-v1|{protocol_version}|{batch_id}|{client_id}|{key_id}"
    )
    .into_bytes())
}

/// Compresses `plaintext_json` with Gzip and encrypts it into an `EncryptedEnvelope`.
pub fn seal_payload(
    dek: &[u8],
    batch_id: &str,
    client_id: &str,
    key_id: &str,
    sent_at: DateTime<Utc>,
    plaintext_json: &[u8],
) -> Result<EncryptedEnvelope> {
    let mut nonce = [0u8; XCHACHA_NONCE_SIZE];
    rand::thread_rng().fill_bytes(&mut nonce);
    seal_payload_with_nonce(
        dek,
        batch_id,
        client_id,
        key_id,
        sent_at,
        &nonce,
        plaintext_json,
    )
}

/// Encrypts `plaintext_json` using a caller-supplied 24-byte nonce (for deterministic vectors).
pub fn seal_payload_with_nonce(
    dek: &[u8],
    batch_id: &str,
    client_id: &str,
    key_id: &str,
    sent_at: DateTime<Utc>,
    nonce: &[u8],
    plaintext_json: &[u8],
) -> Result<EncryptedEnvelope> {
    if dek.len() != DEK_SIZE {
        return Err(ProtocolError::CryptoFailed(format!(
            "invalid DEK length {}",
            dek.len()
        )));
    }
    if nonce.len() != XCHACHA_NONCE_SIZE {
        return Err(ProtocolError::CryptoFailed(format!(
            "invalid nonce length {}",
            nonce.len()
        )));
    }
    validate_node_id(client_id)
        .map_err(|e| ProtocolError::InvalidEnvelope(e.to_string()))?;

    let aad = envelope_aad(PROTOCOL_VERSION, batch_id, client_id, key_id)?;

    let mut encoder = GzEncoder::new(Vec::new(), Compression::default());
    encoder
        .write_all(plaintext_json)
        .map_err(|e| ProtocolError::CryptoFailed(format!("gzip write: {e}")))?;
    let compressed = encoder
        .finish()
        .map_err(|e| ProtocolError::CryptoFailed(format!("gzip finish: {e}")))?;

    let cipher = XChaCha20Poly1305::new_from_slice(dek)
        .map_err(|e| ProtocolError::CryptoFailed(format!("cipher init: {e}")))?;
    let xnonce = XNonce::from_slice(nonce);
    let ciphertext = cipher
        .encrypt(
            xnonce,
            Payload {
                msg: &compressed,
                aad: &aad,
            },
        )
        .map_err(|e| ProtocolError::CryptoFailed(format!("encrypt failed: {e}")))?;

    Ok(EncryptedEnvelope {
        batch_id: batch_id.to_owned(),
        client_id: client_id.to_owned(),
        protocol_version: PROTOCOL_VERSION,
        key_id: key_id.to_owned(),
        client_sent_at: sent_at.to_rfc3339_opts(SecondsFormat::AutoSi, true),
        cipher: CIPHER_XCHACHA20_POLY1305.to_owned(),
        nonce: BASE64.encode(nonce),
        payload: BASE64.encode(&ciphertext),
    })
}

/// Validates AAD, decrypts, and gunzips an `EncryptedEnvelope` back to plaintext JSON.
pub fn open_payload(dek: &[u8], env: &EncryptedEnvelope) -> Result<Vec<u8>> {
    if dek.len() != DEK_SIZE {
        return Err(ProtocolError::CryptoFailed(format!(
            "invalid DEK length {}",
            dek.len()
        )));
    }
    validate_envelope(env)?;
    let aad = envelope_aad(
        env.protocol_version,
        &env.batch_id,
        &env.client_id,
        &env.key_id,
    )?;

    let nonce = BASE64
        .decode(&env.nonce)
        .map_err(|_| ProtocolError::CryptoFailed("invalid nonce".to_owned()))?;
    if nonce.len() != XCHACHA_NONCE_SIZE {
        return Err(ProtocolError::CryptoFailed("invalid nonce".to_owned()));
    }
    let ciphertext = BASE64
        .decode(&env.payload)
        .map_err(|_| ProtocolError::CryptoFailed("invalid payload encoding".to_owned()))?;

    let cipher = XChaCha20Poly1305::new_from_slice(dek)
        .map_err(|e| ProtocolError::CryptoFailed(format!("cipher init: {e}")))?;
    let compressed = cipher
        .decrypt(
            XNonce::from_slice(&nonce),
            Payload {
                msg: &ciphertext,
                aad: &aad,
            },
        )
        .map_err(|e| ProtocolError::CryptoFailed(format!("authentication failed: {e}")))?;

    let decoder = GzDecoder::new(compressed.as_slice());
    let mut limited = decoder.take(MAX_DECOMPRESSED_BYTES as u64 + 1);
    let mut plain = Vec::new();
    limited
        .read_to_end(&mut plain)
        .map_err(|e| ProtocolError::CryptoFailed(format!("gzip read: {e}")))?;
    if plain.len() > MAX_DECOMPRESSED_BYTES {
        return Err(ProtocolError::DecompressTooBig);
    }
    Ok(plain)
}

fn format_recovery_key(raw: &[u8]) -> String {
    let enc = BASE32_NOPAD.encode(raw);
    enc.as_bytes()
        .chunks(4)
        .map(|c| std::str::from_utf8(c).unwrap())
        .collect::<Vec<_>>()
        .join("-")
}

fn parse_recovery_key(key: &str) -> Result<[u8; DEK_SIZE]> {
    let cleaned: String = key
        .trim()
        .chars()
        .filter(|&c| c != '-' && c != ' ')
        .flat_map(|c| c.to_uppercase())
        .collect();
    let raw = BASE32_NOPAD
        .decode(cleaned.as_bytes())
        .map_err(|_| ProtocolError::KeyMismatch("invalid recovery key".to_owned()))?;
    if raw.len() != DEK_SIZE {
        return Err(ProtocolError::KeyMismatch(
            "invalid recovery key".to_owned(),
        ));
    }
    let mut out = [0u8; DEK_SIZE];
    out.copy_from_slice(&raw);
    Ok(out)
}

fn derive_recovery_wrap_key(recovery_bytes: &[u8], salt: &[u8], key_id: &str) -> Result<[u8; DEK_SIZE]> {
    let hk = Hkdf::<Sha256>::new(Some(salt), recovery_bytes);
    let info = format!("astraia-recovery-wrap-v1|{key_id}");
    let mut out = [0u8; DEK_SIZE];
    hk.expand(info.as_bytes(), &mut out)
        .map_err(|e| ProtocolError::CryptoFailed(format!("hkdf recovery: {e}")))?;
    Ok(out)
}

fn derive_argon2_kek(master_password: &str, salt: &[u8], params: &Argon2Params) -> Result<[u8; DEK_SIZE]> {
    let p = Params::new(
        params.memory_kib,
        params.time,
        params.threads as u32,
        Some(DEK_SIZE),
    )
    .map_err(|e| ProtocolError::CryptoFailed(format!("argon2 params: {e}")))?;
    let a2 = Argon2::new(Algorithm::Argon2id, Version::V0x13, p);
    let mut kek = [0u8; DEK_SIZE];
    a2.hash_password_into(master_password.as_bytes(), salt, &mut kek)
        .map_err(|e| ProtocolError::CryptoFailed(format!("argon2 hash: {e}")))?;
    Ok(kek)
}

fn wrap_dek_with_password(
    dek: &[u8],
    master_password: &str,
    key_id: &str,
    params: &Argon2Params,
) -> Result<(String, String, String)> {
    let mut salt = [0u8; 16];
    let mut nonce = [0u8; XCHACHA_NONCE_SIZE];
    rand::thread_rng().fill_bytes(&mut salt);
    rand::thread_rng().fill_bytes(&mut nonce);

    let kek = derive_argon2_kek(master_password, &salt, params)?;
    let cipher = XChaCha20Poly1305::new_from_slice(&kek)
        .map_err(|e| ProtocolError::CryptoFailed(format!("cipher init: {e}")))?;
    let aad = format!("astraia-kek-wrap-v1|{key_id}");
    let wrapped = cipher
        .encrypt(
            XNonce::from_slice(&nonce),
            Payload {
                msg: dek,
                aad: aad.as_bytes(),
            },
        )
        .map_err(|e| ProtocolError::CryptoFailed(format!("wrap dek: {e}")))?;

    Ok((
        BASE64.encode(salt),
        BASE64.encode(nonce),
        BASE64.encode(&wrapped),
    ))
}

/// Generates a random 256-bit DEK and a dual-layer `KeyBundle` protected by
/// both `master_password` (Argon2id) and a freshly generated Base32 recovery key.
pub fn create_vault(
    master_password: &str,
    key_id: &str,
    params: Option<&Argon2Params>,
) -> Result<([u8; DEK_SIZE], String, KeyBundle)> {
    if master_password.is_empty() {
        return Err(ProtocolError::CryptoFailed(
            "master password cannot be empty".to_owned(),
        ));
    }
    let key_id = if key_id.is_empty() { "k_1" } else { key_id };
    let p = params.cloned().unwrap_or_default();

    let mut dek = [0u8; DEK_SIZE];
    let mut recovery_bytes = [0u8; DEK_SIZE];
    rand::thread_rng().fill_bytes(&mut dek);
    rand::thread_rng().fill_bytes(&mut recovery_bytes);
    let recovery_key = format_recovery_key(&recovery_bytes);

    let (pw_salt, pw_nonce, pw_wrapped) = wrap_dek_with_password(&dek, master_password, key_id, &p)?;

    let mut rec_salt = [0u8; 16];
    let mut rec_nonce = [0u8; XCHACHA_NONCE_SIZE];
    rand::thread_rng().fill_bytes(&mut rec_salt);
    rand::thread_rng().fill_bytes(&mut rec_nonce);

    let rec_wrap_key = derive_recovery_wrap_key(&recovery_bytes, &rec_salt, key_id)?;
    let rec_cipher = XChaCha20Poly1305::new_from_slice(&rec_wrap_key)
        .map_err(|e| ProtocolError::CryptoFailed(format!("cipher init: {e}")))?;
    let rec_aad = format!("astraia-recovery-aad-v1|{key_id}");
    let rec_wrapped = rec_cipher
        .encrypt(
            XNonce::from_slice(&rec_nonce),
            Payload {
                msg: &dek,
                aad: rec_aad.as_bytes(),
            },
        )
        .map_err(|e| ProtocolError::CryptoFailed(format!("wrap recovery: {e}")))?;

    let bundle = KeyBundle {
        version: 1,
        key_id: key_id.to_owned(),
        cipher: CIPHER_XCHACHA20_POLY1305.to_owned(),
        argon2: p,
        password_salt: pw_salt,
        password_nonce: pw_nonce,
        wrapped_dek_password: pw_wrapped,
        recovery_salt: BASE64.encode(rec_salt),
        recovery_nonce: BASE64.encode(rec_nonce),
        wrapped_dek_recovery: BASE64.encode(&rec_wrapped),
        created_at: Utc::now().to_rfc3339_opts(SecondsFormat::Secs, true),
    };

    Ok((dek, recovery_key, bundle))
}

/// Unwraps the 256-bit DEK from `bundle` using the master password.
pub fn unlock_with_password(bundle: &KeyBundle, master_password: &str) -> Result<[u8; DEK_SIZE]> {
    let salt = BASE64
        .decode(&bundle.password_salt)
        .map_err(|_| ProtocolError::CryptoFailed("invalid password salt".to_owned()))?;
    let nonce = BASE64
        .decode(&bundle.password_nonce)
        .map_err(|_| ProtocolError::CryptoFailed("invalid password nonce".to_owned()))?;
    if nonce.len() != XCHACHA_NONCE_SIZE {
        return Err(ProtocolError::CryptoFailed(
            "invalid password nonce".to_owned(),
        ));
    }
    let wrapped = BASE64
        .decode(&bundle.wrapped_dek_password)
        .map_err(|_| ProtocolError::CryptoFailed("invalid wrapped key".to_owned()))?;

    let kek = derive_argon2_kek(master_password, &salt, &bundle.argon2)?;
    let cipher = XChaCha20Poly1305::new_from_slice(&kek)
        .map_err(|e| ProtocolError::CryptoFailed(format!("cipher init: {e}")))?;
    let aad = format!("astraia-kek-wrap-v1|{}", bundle.key_id);
    let dek_vec = cipher
        .decrypt(
            XNonce::from_slice(&nonce),
            Payload {
                msg: &wrapped,
                aad: aad.as_bytes(),
            },
        )
        .map_err(|_| ProtocolError::KeyMismatch("invalid password".to_owned()))?;

    if dek_vec.len() != DEK_SIZE {
        return Err(ProtocolError::CryptoFailed("unwrapped DEK wrong size".to_owned()));
    }
    let mut dek = [0u8; DEK_SIZE];
    dek.copy_from_slice(&dek_vec);
    Ok(dek)
}

/// Unwraps the 256-bit DEK from `bundle` using the Base32 recovery key.
pub fn unlock_with_recovery_key(bundle: &KeyBundle, recovery_key: &str) -> Result<[u8; DEK_SIZE]> {
    let recovery_bytes = parse_recovery_key(recovery_key)?;
    let salt = BASE64
        .decode(&bundle.recovery_salt)
        .map_err(|_| ProtocolError::CryptoFailed("invalid recovery salt".to_owned()))?;
    let nonce = BASE64
        .decode(&bundle.recovery_nonce)
        .map_err(|_| ProtocolError::CryptoFailed("invalid recovery nonce".to_owned()))?;
    if nonce.len() != XCHACHA_NONCE_SIZE {
        return Err(ProtocolError::CryptoFailed(
            "invalid recovery nonce".to_owned(),
        ));
    }
    let wrapped = BASE64
        .decode(&bundle.wrapped_dek_recovery)
        .map_err(|_| ProtocolError::CryptoFailed("invalid wrapped recovery key".to_owned()))?;

    let wrap_key = derive_recovery_wrap_key(&recovery_bytes, &salt, &bundle.key_id)?;
    let cipher = XChaCha20Poly1305::new_from_slice(&wrap_key)
        .map_err(|e| ProtocolError::CryptoFailed(format!("cipher init: {e}")))?;
    let aad = format!("astraia-recovery-aad-v1|{}", bundle.key_id);
    let dek_vec = cipher
        .decrypt(
            XNonce::from_slice(&nonce),
            Payload {
                msg: &wrapped,
                aad: aad.as_bytes(),
            },
        )
        .map_err(|_| ProtocolError::KeyMismatch("invalid recovery key".to_owned()))?;

    if dek_vec.len() != DEK_SIZE {
        return Err(ProtocolError::CryptoFailed("unwrapped DEK wrong size".to_owned()));
    }
    let mut dek = [0u8; DEK_SIZE];
    dek.copy_from_slice(&dek_vec);
    Ok(dek)
}

/// Re-encrypts the existing DEK with a new master password without changing DEK or recovery wrap.
pub fn rewrap_password(
    bundle: &KeyBundle,
    dek: &[u8],
    new_password: &str,
    params: Option<&Argon2Params>,
) -> Result<KeyBundle> {
    if dek.len() != DEK_SIZE {
        return Err(ProtocolError::CryptoFailed("invalid DEK length".to_owned()));
    }
    if new_password.is_empty() {
        return Err(ProtocolError::CryptoFailed(
            "password cannot be empty".to_owned(),
        ));
    }
    let mut p = params.cloned().unwrap_or_else(|| bundle.argon2.clone());
    if p.time == 0 {
        p = Argon2Params::default();
    }
    let (pw_salt, pw_nonce, pw_wrapped) =
        wrap_dek_with_password(dek, new_password, &bundle.key_id, &p)?;

    let mut updated = bundle.clone();
    updated.argon2 = p;
    updated.password_salt = pw_salt;
    updated.password_nonce = pw_nonce;
    updated.wrapped_dek_password = pw_wrapped;
    Ok(updated)
}

fn derive_blob_key(dek: &[u8]) -> Result<[u8; DEK_SIZE]> {
    if dek.len() != DEK_SIZE {
        return Err(ProtocolError::CryptoFailed("invalid DEK length".to_owned()));
    }
    let hk = Hkdf::<Sha256>::new(None, dek);
    let mut out = [0u8; DEK_SIZE];
    hk.expand(b"astraia-blob-key-v1", &mut out)
        .map_err(|e| ProtocolError::CryptoFailed(format!("hkdf blob: {e}")))?;
    Ok(out)
}

/// Encrypts an attachment binary under an HKDF-derived blob key.
/// Wire format: `nonce(24 bytes) || XChaCha20-Poly1305(plaintext, AAD="astraia-blob-v1")`.
/// Returns `(cipher_bytes, plain_sha256, cipher_sha256)`.
pub fn encrypt_blob(dek: &[u8], plaintext: &[u8]) -> Result<(Vec<u8>, String, String)> {
    let blob_key = derive_blob_key(dek)?;
    let mut nonce = [0u8; XCHACHA_NONCE_SIZE];
    rand::thread_rng().fill_bytes(&mut nonce);

    let cipher = XChaCha20Poly1305::new_from_slice(&blob_key)
        .map_err(|e| ProtocolError::CryptoFailed(format!("cipher init: {e}")))?;
    let plain_sha256 = hex::encode(Sha256::digest(plaintext));

    let sealed = cipher
        .encrypt(
            XNonce::from_slice(&nonce),
            Payload {
                msg: plaintext,
                aad: b"astraia-blob-v1",
            },
        )
        .map_err(|e| ProtocolError::CryptoFailed(format!("blob encrypt: {e}")))?;

    let mut out = Vec::with_capacity(XCHACHA_NONCE_SIZE + sealed.len());
    out.extend_from_slice(&nonce);
    out.extend_from_slice(&sealed);

    let cipher_sha256 = hex::encode(Sha256::digest(&out));
    Ok((out, plain_sha256, cipher_sha256))
}

/// Decrypts an attachment blob and optionally verifies `expected_plain_sha256`.
pub fn decrypt_blob(
    dek: &[u8],
    cipher_bytes: &[u8],
    expected_plain_sha256: &str,
) -> Result<Vec<u8>> {
    if cipher_bytes.len() < XCHACHA_NONCE_SIZE {
        return Err(ProtocolError::CryptoFailed(
            "ciphertext too short".to_owned(),
        ));
    }
    let blob_key = derive_blob_key(dek)?;
    let cipher = XChaCha20Poly1305::new_from_slice(&blob_key)
        .map_err(|e| ProtocolError::CryptoFailed(format!("cipher init: {e}")))?;
    let (nonce, body) = cipher_bytes.split_at(XCHACHA_NONCE_SIZE);
    let plain = cipher
        .decrypt(
            XNonce::from_slice(nonce),
            Payload {
                msg: body,
                aad: b"astraia-blob-v1",
            },
        )
        .map_err(|e| ProtocolError::CryptoFailed(format!("blob decryption failed: {e}")))?;

    if !expected_plain_sha256.is_empty() {
        let got = hex::encode(Sha256::digest(&plain));
        let want = expected_plain_sha256.to_lowercase();
        if got.as_bytes().ct_eq(want.as_bytes()).unwrap_u8() != 1 {
            return Err(ProtocolError::BlobHashMismatch(format!(
                "expected {expected_plain_sha256}, got {got}"
            )));
        }
    }
    Ok(plain)
}
