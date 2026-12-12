# AstraiaTodo Pure Rust Core

Standalone, UI-agnostic Rust workspace implementing **Astraia Sync Protocol v1** (`rust/`). No crate in this workspace depends on `nsh` or any GUI framework, allowing direct embedding into desktop, mobile, CLI, or FFI hosts.

## Workspace Crates

- [`crates/astraia-protocol`](crates/astraia-protocol/) — Hybrid Logical Clocks (`HLC`), base-62 Fractional Indexing, `UUIDv7` / deterministic `UUIDv5` IDs, `DeltaPayload` / `SnapshotPayload` models, `KeyBundle` (`Argon2id` + Base32 Recovery Key), and `XChaCha20-Poly1305` AEAD envelope & blob crypto.
- [`crates/astraia-engine`](crates/astraia-engine/) — SQLite WAL engine (`rusqlite` bundled), schema v1 migrations, field-level LWW merge & unknown field/entity preservation, DAG cycle breaking (`task.parent_id` and `task_dependency`), RRULE expansion (`SCHEDULE` / `COMPLETION`), workday calendar profiles, My Day queries, conflict copy preservation, and local-only ICS subscription caching.
- [`crates/astraia-sync`](crates/astraia-sync/) — HTTP sync client (`ureq`) implementing authenticated Pull-Apply-Push (`max_clock_drift`, `410 Gone` snapshot bootstrap recovery, attachment blob upload/download, and `KeyBundle` sync).
- [`crates/astraia-conformance`](crates/astraia-conformance/) — Cross-language verification against [`../conformance/vectors/`](../conformance/vectors/), black-box fault-injection scenarios (`fault_server.rs`), and live Go [`cmd/sync-server`](../cmd/sync-server/) WAL interoperability tests (`tests/go_interop.rs`).

## Testing

```bash
cargo test --workspace --manifest-path rust/Cargo.toml
```

Covers protocol unit tests (`astraia-protocol`), storage/DAG/workday/ICS engine tests (`astraia-engine`), and golden-vector + fault-injection + Go server interoperability integration tests (`astraia-conformance`).
