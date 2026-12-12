# AstraiaTodo

Local-first, end-to-end encrypted (E2EE) Todo, Calendar Event, Time-Blocking, Workday Profile, and ICS Subscription sync protocol — with a deterministic **Astraia Sync Protocol v1**, pure Rust core, reference Go engine, zero-knowledge sync server, conformance test suite, and adaptive cross-platform native clients.

## Features

- **Zero-Knowledge End-to-End Encryption (E2EE)**
  - Dual-layer `KeyBundle`: random 256-bit `DEK` wrapped by `Argon2id` password KEK and an offline Base32 Recovery Key (`HKDF-SHA256`), using `XChaCha20-Poly1305` with canonical domain-separated AAD.
  - Encrypted attachment blobs keyed by ciphertext SHA-256 (`/v1/blobs/{cipher_sha256}`).
  - In the Rust + `nsh` client, the unlocked `DEK` remains isolated in Rust memory and is never exposed to TypeScript.
- **Deterministic Field-Level LWW Sync**
  - Fixed-format ASCII Hybrid Logical Clocks (`HLC`), arbitrary-precision base-62 Fractional Indexing (`sort_key`), deterministic `UUIDv7` / `UUIDv5` identifiers, atomic per-field writes, `pending_deltas` coalescing, and `410 Gone` snapshot recovery.
  - Automatic DAG cycle breaking across both subtask trees (`task.parent_id`) and task dependency graphs (`task_dependency`) without altering `sync_clocks`.
  - Lossless preservation of unknown `ext.<namespace>.<key>` fields and unknown entity types.
  - Preserves losing concurrent long-text `notes` edits locally as `conflict_copies` for side-by-side `DiffView` resolution.
- **Strict Task / Event / Time-Block / ICS Separation**
  - Tasks track actionable states, subtasks, hard-lock prerequisites, sequential workflows, and My Day suggestions.
  - Calendar Events model objective time without false overdue states, including RRULE recurrences, `exdates`, and single-occurrence exceptions.
  - Time-Blocks bridge tasks onto the calendar timeline with drag-to-schedule, move, and resize.
  - Public ICS subscription feeds sync configuration only; parsed `VEVENT`s stay in a local cache with zero sync delta traffic.
- **Custom Workday Calendar Profiles & Recurrence**
  - Configurable weekly workdays, anchor/pattern shift cycles, ICS holiday/makeup-workday keyword rules, manual date overrides, `skip_offday` / `next_workday` / `prev_workday` / `only_offday` policies, and live multi-occurrence previews.
- **Adaptive Cross-Platform UI (`clients/nsh/`)**
  - Shared Rust core + TypeScript TSX UI adapting automatically between desktop 3-pane workspace (macOS, Linux, Windows) and compact mobile bottom-tab + bottom/drawer `Sheet` layout (iOS, Android).

## Architecture

- [`docs/spec/protocol-v1.md`](docs/spec/protocol-v1.md) — Normative **Astraia Sync Protocol v1** specification.
- [`rust/`](rust/README.md) — Pure Rust workspace (`astraia-protocol`, `astraia-engine`, `astraia-sync`, `astraia-conformance`), UI-agnostic and verified against protocol golden vectors and live Go sync-server WAL interoperability.
- [`clients/nsh/`](clients/nsh/README.md) — Adaptive cross-platform native client powered by the Rust core (`ext/astraia-nsh-native`) and [`nsh`](https://nsh.dev/) TSX UI.
- [`pkg/protocol/`](pkg/protocol/) — Reference pure Go protocol kernel.
- [`pkg/engine/`](pkg/engine/) — Reference pure Go (`modernc.org/sqlite`, `CGO_ENABLED=0`) local-first SQLite engine.
- [`pkg/server/`](pkg/server/) & [`cmd/sync-server/`](cmd/sync-server/) — Zero-knowledge dumb HTTP sync server with embedded SQLite WAL backend.
- [`clients/desktop/`](clients/desktop/) — Reference pure Go desktop client built with [MyGo](https://mygo.run/) (`CGO_ENABLED=0` GPU UI).
- [`conformance/vectors/`](conformance/vectors/), [`pkg/conformance/`](pkg/conformance/), & [`cmd/conformance/`](cmd/conformance/) — Language-agnostic JSON golden vectors and black-box fault-injection conformance suite.

## Quick Start

### 1. Cross-Platform Rust + `nsh` Client (Recommended)

Requires [`nsh`](https://nsh.dev/) 0.9+ and a Rust toolchain (standard `cargo` or [`huacnlee/cargo`](https://huacnlee.github.io/cargo/)).

```bash
# Run desktop app on current OS
nsh run ./clients/nsh

# Preview / run on mobile, Catalyst, or Web targets
nsh run ./clients/nsh --target ios
nsh run ./clients/nsh --target android
nsh run ./clients/nsh --target web

# Type-check & verify native Rust bridge + TS declarations
nsh check ./clients/nsh

# Run full client test suite (Rust native tests + pure TS unit tests + headless E2E UI tests)
nsh test ./clients/nsh

# Build release JS/bytecode bundle into clients/nsh/.nsh/out/
cd clients/nsh && nsh build
```

### 2. Pure Rust Core & Cross-Language Conformance

```bash
cargo test --workspace --manifest-path rust/Cargo.toml
```

### 3. Reference Go Tests & Conformance

```bash
CGO_ENABLED=0 go test ./...
go test -race ./...
CGO_ENABLED=0 go run ./cmd/conformance vectors
CGO_ENABLED=0 go run ./cmd/conformance e2e
```

### 4. Reference Go Desktop Client

```bash
CGO_ENABLED=0 go run ./clients/desktop
```

### 5. Zero-Knowledge Sync Server

Always provide a strong bearer secret via `ASTRAIA_TOKEN` or `-token`. Local SQLite database files (`*.db*`) and client configs (`config.json`) are excluded by `.gitignore` and must never be committed.

```bash
ASTRAIA_TOKEN="replace-with-strong-secret" CGO_ENABLED=0 go run ./cmd/sync-server \
  -addr :8080 \
  -db ./astraia-server.db
```

Cross-compile single-binary Go server & desktop executables (`dist/`):

```bash
make cross-build
```

## Security & Privacy

- All sync payloads and file attachments are encrypted client-side before upload; the server only sees opaque ciphertexts, key identifiers, timestamps, and sequence numbers.
- Never commit `.db` / `.sqlite` files, `config.json`, recovery keys, `.env` secrets, or `.nsh/` runner build directories to version control (`.gitignore` excludes them by default).

## License

MIT — see [`LICENSE`](LICENSE).
