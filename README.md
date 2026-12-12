# AstraiaTodo

Local-first, end-to-end encrypted (E2EE) Todo, Calendar Event, Time-Blocking, Workday Profile, and ICS Subscription sync protocol — built on a single-language **pure Go + [MyGo](https://mygo.run/)** stack (`CGO_ENABLED=0` on desktop) targeting **macOS, Windows, Linux, iOS, and Android**, paired with a zero-knowledge sync server and language-agnostic conformance suite.

## Features

- **Zero-Knowledge End-to-End Encryption (E2EE)**
  - Dual-layer `KeyBundle`: random 256-bit `DEK` wrapped by `Argon2id` password KEK and an offline Base32 Recovery Key (`HKDF-SHA256`), using `XChaCha20-Poly1305` with canonical domain-separated AAD.
  - Encrypted attachment blobs keyed by ciphertext SHA-256 (`/v1/blobs/{cipher_sha256}`).
- **Deterministic Field-Level LWW Sync**
  - Fixed-format ASCII Hybrid Logical Clocks (`HLC`), arbitrary-precision base-62 Fractional Indexing (`sort_key`), deterministic `UUIDv7` / `UUIDv5` identifiers, atomic per-field writes, `pending_deltas` coalescing, and `410 Gone` snapshot recovery.
  - Automatic DAG cycle breaking across both subtask trees (`task.parent_id`) and task dependency graphs (`task_dependency`) without altering `sync_clocks`.
  - Lossless preservation of unknown `ext.<namespace>.<key>` fields and unknown entity types across all 10 synchronized entity types.
  - Preserves losing concurrent long-text `notes` edits locally as `conflict_copies` for interactive side-by-side resolution.
- **Strict Task / Event / Time-Block / ICS Separation**
  - Tasks track actionable states, nested subtasks, hard-lock prerequisites, sequential workflows (`ext.astraia.sequential`), and My Day suggestions.
  - Calendar Events model objective time without false overdue states, including RRULE recurrences, `exdates`, and single-occurrence exceptions.
  - Time-Blocks bridge tasks onto the calendar timeline with drag-to-schedule, drag-to-move, blank-slot drag-to-create, and bottom-grip resize.
  - Public ICS subscription feeds sync configuration only; parsed `VEVENT`s stay in a local SQLite cache with zero sync delta traffic.
- **Custom Workday Calendar Profiles & Recurrence**
  - Configurable weekly workdays, anchor/pattern shift cycles, ICS holiday/makeup-workday keyword rules, manual date overrides, `skip_offday` / `next_workday` / `prev_workday` / `only_offday` policies, and live next-5 occurrence previews.
- **Cross-Platform Go + MyGo Client (`clients/desktop/`)**
  - GPU-accelerated MyGo native UI (`Metal` / `D3D11` / `OpenGL ES` / `Vulkan`), Things 3-inspired calm jewel-tone styling, Chinese/English NLP quick-add, live Markdown editing, command palette (`⌘K`), and responsive layout.

## Architecture

- [`docs/spec/protocol-v1.md`](docs/spec/protocol-v1.md) — Normative **Astraia Sync Protocol v1** specification (10 synchronized entity types & deterministic CRDT/LWW rules).
- [`pkg/protocol/`](pkg/protocol/) — Pure Go protocol kernel (HLC, base-62 Fractional Indexing, UUIDv7/UUIDv5, Delta/Snapshot schemas, `XChaCha20-Poly1305` + AAD envelopes, Argon2id + Recovery Key `KeyBundle`, HKDF blob encryption).
- [`pkg/engine/`](pkg/engine/) — Pure Go (`modernc.org/sqlite`, `CGO_ENABLED=0`) local-first SQLite WAL engine with atomic field-level LWW writes, `pending_deltas` coalescing, DAG cycle breaking, RRULE expansion, workday calendars, ICS local-only cache, and `Syncer`.
- [`pkg/server/`](pkg/server/) & [`cmd/sync-server/`](cmd/sync-server/) — Zero-knowledge dumb HTTP sync server with abstract `Store` interface and embedded SQLite backend.
- [`clients/desktop/`](clients/desktop/) — Cross-platform native client built with pure Go [MyGo](https://mygo.run/).
- [`conformance/vectors/`](conformance/vectors/), [`pkg/conformance/`](pkg/conformance/), & [`cmd/conformance/`](cmd/conformance/) — Language-agnostic JSON golden vectors and black-box fault-injection conformance suite.

> **Note**: Historical Phase 1 pure-Rust core & Phase 2 `nsh` client exploration is preserved in git tag `archive/rust-nsh` (`git show archive/rust-nsh`).

## Quick Start

### 1. Run the Desktop Client (Pure Go + MyGo)

```bash
CGO_ENABLED=0 go run ./clients/desktop
```

### 2. Run on Mobile (iOS / Android via MyGo)

Requires the [`mygo`](https://mygo.run/zh/docs/mobile) CLI, Xcode (for iOS), or Android SDK + NDK (for Android):

```bash
# Live development on iOS Simulator / Device or Android Emulator / Device
mygo dev -platform ios ./clients/desktop
mygo dev -platform android ./clients/desktop

# Build release packages (.ipa / .apk / .aab)
mygo build -platform ios ./clients/desktop
mygo build -platform android ./clients/desktop
```

### 3. Run Tests & Conformance

```bash
CGO_ENABLED=0 go test ./...
go test -race ./...
CGO_ENABLED=0 go run ./cmd/conformance vectors
CGO_ENABLED=0 go run ./cmd/conformance e2e
```

### 4. Run the Zero-Knowledge Sync Server

Always provide a strong bearer secret via `ASTRAIA_TOKEN` or `-token`. Local SQLite databases (`*.db*`) and client configs (`config.json`) are excluded by `.gitignore` and must never be committed.

```bash
ASTRAIA_TOKEN="replace-with-strong-secret" CGO_ENABLED=0 go run ./cmd/sync-server \
  -addr :8080 \
  -db ./astraia-server.db
```

### 5. Cross-Compile Single-Binary Executables (`CGO_ENABLED=0`)

```bash
make cross-build
```

## Security & Privacy

- All sync payloads and file attachments are encrypted client-side before upload; the server only sees opaque ciphertexts, key identifiers, timestamps, and sequence numbers.
- Never commit `.db` / `.sqlite` files, `config.json`, recovery keys, `.env` secrets, signing certificates (`.p12` / `.keystore` / `.mobileprovision`), or mobile build directories to version control (`.gitignore` excludes them by default).

## License

MIT — see [`LICENSE`](LICENSE).
