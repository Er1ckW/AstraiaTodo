pub mod crypto;
pub mod delta;
pub mod error;
pub mod fracindex;
pub mod hlc;
pub mod ids;

pub use crypto::*;
pub use delta::*;
pub use error::{ProtocolError, Result};
pub use fracindex::*;
pub use hlc::*;
pub use ids::*;

#[cfg(test)]
mod tests {
    use super::*;
    use chrono::{Duration, TimeZone, Utc};

    #[test]
    fn parse_and_format_hlc() {
        let raw = "2026-12-11T16:20:00.123Z-000F-a9f3c210";
        let h = parse_hlc(raw).expect("parse valid HLC");
        assert_eq!(h.counter, 0x000F);
        assert_eq!(h.node_id, "a9f3c210");
        assert_eq!(h.to_string(), raw);

        let invalid = [
            "",
            "2026-12-11T16:20:00Z-0000-a9f3c210",
            "2026-12-11T16:20:00.123Z-000f-a9f3c210",
            "2026-12-11T16:20:00.123Z-0000-short",
            "2026-12-11T16:20:00.123Z-0000-toolongnodeid1234",
            "2026-12-11T16:20:00.123Z-0000-A9F3C210",
            "2026-12-11T16:20:00.123Z-0000-a9f3_210",
        ];
        for s in invalid {
            assert!(
                matches!(parse_hlc(s), Err(ProtocolError::InvalidHlc(_))),
                "expected InvalidHlc for {s:?}"
            );
        }
    }

    #[test]
    fn clock_tick_and_receive() {
        let base = Utc.with_ymd_and_hms(2026, 12, 11, 16, 20, 0).unwrap()
            + Duration::milliseconds(123);
        let c = Clock::new("a9f3c210", None, DEFAULT_MAX_CLOCK_DRIFT_MS).unwrap();

        let h1 = c.tick(base).unwrap();
        let h2 = c.tick(base).unwrap();
        assert!(compare_hlc(&h1.to_string(), &h2.to_string()) < 0);
        assert_eq!(h2.counter, 1);

        let h3 = c.tick(base - Duration::seconds(30)).unwrap();
        assert_eq!(h3.time_ms, base.timestamp_millis());
        assert_eq!(h3.counter, 2);

        let remote_ahead = Hlc::from_datetime(base + Duration::minutes(2), 5, "b1234567");
        let h4 = c.receive(&remote_ahead, base).unwrap();
        assert_eq!(h4.time_ms, remote_ahead.time_ms);
        assert_eq!(h4.counter, 6);
        assert_eq!(h4.node_id, "a9f3c210");

        let too_far = Hlc::from_datetime(
            base + Duration::minutes(5) + Duration::seconds(1),
            0,
            "b1234567",
        );
        assert!(matches!(
            c.receive(&too_far, base),
            Err(ProtocolError::ClockDrift(_))
        ));
    }

    #[test]
    fn hlc_tie_break_lexicographical() {
        let a = "2026-12-11T16:20:00.123Z-0001-a0000001";
        let b = "2026-12-11T16:20:00.123Z-0001-b0000001";
        assert!(compare_hlc(a, b) < 0);
        let pa = parse_hlc(a).unwrap();
        let pb = parse_hlc(b).unwrap();
        assert!(pa.cmp_hlc(&pb).is_lt());
    }

    #[test]
    fn fractional_index_append_prepend_midpoint() {
        assert_eq!(initial_key(), "a0");

        let mut cur = String::new();
        let mut appended = Vec::with_capacity(1000);
        for _ in 0..1000 {
            let next = key_between(&cur, "").unwrap();
            if !cur.is_empty() {
                assert!(cur < next);
            }
            appended.push(next.clone());
            cur = next;
        }

        cur = appended[0].clone();
        for _ in 0..1000 {
            let prev = key_between("", &cur).unwrap();
            assert!(prev < cur);
            cur = prev;
        }

        let left = "a0".to_owned();
        let mut right = "a1".to_owned();
        for _ in 0..500 {
            let mid = key_between(&left, &right).unwrap();
            assert!(left < mid && mid < right);
            right = mid;
        }

        let mut left = "a0".to_owned();
        let right = "a1".to_owned();
        for _ in 0..500 {
            let mid = key_between(&left, &right).unwrap();
            assert!(left < mid && mid < right);
            left = mid;
        }
    }

    #[test]
    fn keys_between_batch_and_errors() {
        let keys = keys_between("a0", "a1", 25).unwrap();
        assert_eq!(keys.len(), 25);
        let mut prev = "a0".to_owned();
        for k in keys {
            assert!(prev < k);
            prev = k;
        }
        assert!(prev < "a1".to_owned());

        assert!(matches!(
            key_between("a2", "a1"),
            Err(ProtocolError::InvalidKeyOrder(_))
        ));
        assert!(matches!(
            key_between("a00", "a1"),
            Err(ProtocolError::InvalidOrderKey(_))
        ));
    }

    #[test]
    fn ids_and_uuidv5_determinism() {
        let id1 = new_entity_id();
        let id2 = new_entity_id();
        assert_ne!(id1, id2);
        assert_eq!(id1.len(), 36);

        let series_id = "019b0e50-1000-7000-8000-000000000010";
        let occ1 = recurring_task_instance_id(series_id, "2026-12-14").unwrap();
        let occ2 = recurring_task_instance_id(series_id, "2026-12-14").unwrap();
        assert_eq!(occ1, occ2);
        assert_eq!(occ1, "cf9bdef8-f3fa-595d-99ed-4ad01daa3f85");

        let occ_diff = recurring_task_instance_id(series_id, "2026-12-21").unwrap();
        assert_ne!(occ_diff, occ1);

        let tt = task_tag_id("t1", "tag1");
        let (pt, pg) = parse_task_tag_id(&tt).unwrap();
        assert_eq!(pt, "t1");
        assert_eq!(pg, "tag1");
    }

    #[test]
    fn envelope_seal_open_and_aad_tamper() {
        let dek = [0x42u8; DEK_SIZE];
        let plain = br#"{"schema_version":1,"changes":[]}"#;
        let sent_at = Utc.with_ymd_and_hms(2026, 12, 11, 16, 21, 12).unwrap();

        let env = seal_payload(
            &dek,
            "019b0e4d-1122-7000-9abc-def012345678",
            "a9f3c210",
            "k_2026_01",
            sent_at,
            plain,
        )
        .unwrap();
        let got = open_payload(&dek, &env).unwrap();
        assert_eq!(got, plain);

        let mut tampered = env.clone();
        tampered.batch_id = "019b0e4d-1122-7000-9abc-def012345679".to_owned();
        assert!(matches!(
            open_payload(&dek, &tampered),
            Err(ProtocolError::CryptoFailed(_))
        ));

        let mut tampered = env.clone();
        tampered.client_id = "b9f3c210".to_owned();
        assert!(matches!(
            open_payload(&dek, &tampered),
            Err(ProtocolError::CryptoFailed(_))
        ));

        let mut tampered = env;
        tampered.key_id = "k_2026_02".to_owned();
        assert!(matches!(
            open_payload(&dek, &tampered),
            Err(ProtocolError::CryptoFailed(_))
        ));
    }

    #[test]
    fn key_bundle_and_blob_crypto() {
        let fast = Argon2Params {
            time: 1,
            memory_kib: 8 * 1024,
            threads: 1,
        };
        let (dek, recovery_key, bundle) =
            create_vault("correct-horse-battery", "k_2026_01", Some(&fast)).unwrap();

        let unlocked_pw = unlock_with_password(&bundle, "correct-horse-battery").unwrap();
        assert_eq!(dek, unlocked_pw);

        assert!(matches!(
            unlock_with_password(&bundle, "wrong-password"),
            Err(ProtocolError::KeyMismatch(_))
        ));

        let unlocked_rec = unlock_with_recovery_key(&bundle, &recovery_key).unwrap();
        assert_eq!(dek, unlocked_rec);

        let bundle2 = rewrap_password(&bundle, &dek, "new-master-password", Some(&fast)).unwrap();
        let unlocked_new = unlock_with_password(&bundle2, "new-master-password").unwrap();
        assert_eq!(dek, unlocked_new);

        let unlocked_rec2 = unlock_with_recovery_key(&bundle2, &recovery_key).unwrap();
        assert_eq!(dek, unlocked_rec2);

        let blob_plain = b"hello attachment bytes";
        let (mut cipher_bytes, plain_sha, cipher_sha) = encrypt_blob(&dek, blob_plain).unwrap();
        assert_eq!(plain_sha.len(), 64);
        assert_eq!(cipher_sha.len(), 64);
        assert_ne!(plain_sha, cipher_sha);

        let got_blob = decrypt_blob(&dek, &cipher_bytes, &plain_sha).unwrap();
        assert_eq!(got_blob, blob_plain);

        let last_idx = cipher_bytes.len() - 1;
        cipher_bytes[last_idx] ^= 0xFF;
        assert!(matches!(
            decrypt_blob(&dek, &cipher_bytes, &plain_sha),
            Err(ProtocolError::CryptoFailed(_))
        ));
    }
}
