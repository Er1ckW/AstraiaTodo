# Astraia Sync Protocol v1 Specification

- **Status**: Draft v1
- **Protocol Version**: `1`
- **Schema Version**: `1`
- **Cipher**: `xchacha20-poly1305`

## 1. Overview & Design Principles

Astraia Sync Protocol v1 is a language-agnostic, local-first, end-to-end encrypted (E2EE) synchronization protocol for Todo, Calendar Events, Time-Blocking, and External Calendar Subscriptions.

Key principles:
1. **Determinism**: Every algorithm (HLC ordering, Fractional Indexing, UUIDv5 derivation, DAG cycle breaking, AEAD AAD construction) produces byte-for-byte identical outputs across languages.
2. **Field-Level LWW-Element-Map**: Concurrent edits to different fields of the same entity merge cleanly without overwrites.
3. **Zero-Knowledge Dumb Server**: The server authenticates requests, checks coarse clock drift, stores opaque encrypted delta batches/snapshots/blobs, and assigns monotonically increasing `server_seq` cursors.
4. **Task / Event / Time-Block Separation**: Subjective state-driven `task` entities are strictly separated from objective time-stream `event` entities and bridged via `time_block`. Public ICS feeds are synced as `calendar_subscription` configs while parsed events remain local-only.
5. **Lossless Forward Compatibility**: Clients MUST preserve unknown `ext.<namespace>.<key>` fields and unknown `entity_type` records verbatim across local mutations and snapshot exports.

---

## 2. Hybrid Logical Clock (HLC)

### 2.1 Wire & Storage Format

Every HLC MUST be serialized as a fixed-format ASCII string so standard lexicographical UTF-8 / ASCII byte comparison equals chronological order:

```text
<YYYY-MM-DDTHH:mm:ss.SSSZ>-<4-HEX>-<client_id>
```

Example: `2026-12-11T16:20:00.123Z-0001-a9f3c210`

Constraints:
- **Physical Time**: Exactly 24 bytes, UTC, millisecond precision (`YYYY-MM-DDTHH:mm:ss.SSSZ`).
- **Logical Counter**: Exactly 4 uppercase hexadecimal characters (`0000`..`FFFF`).
- **Node ID (`client_id`)**: 8 to 16 lowercase ASCII alphanumeric characters (`[a-z0-9]{8,16}`).

### 2.2 Clock Rules (`MaxClockDrift = 5m`)

Let `nowMs` be the local physical wall-clock UTC time truncated to milliseconds, and `(lastMs, lastCounter)` be the last known HLC timestamp and counter.

- **Local `Tick(now)`**:
  - If `nowMs > lastMs`: `newMs = nowMs`, `newCounter = 0`.
  - Else (`nowMs <= lastMs`): `newMs = lastMs`, `newCounter = lastCounter + 1` (error `COUNTER_OVERFLOW` if `lastCounter == 0xFFFF`).
- **Remote `Receive(remote, now)`**:
  - Validate `remote.Time - now <= MaxClockDrift` (5 minutes). If exceeded, reject with `CLOCK_DRIFT` before mutating state.
  - `maxMs = max(nowMs, lastMs, remoteMs)`:
    - If `maxMs == lastMs && maxMs == remoteMs`: `newCounter = max(lastCounter, remoteCounter) + 1`
    - Else if `maxMs == lastMs`: `newCounter = lastCounter + 1`
    - Else if `maxMs == remoteMs`: `newCounter = remoteCounter + 1`
    - Else (`maxMs == nowMs`): `newCounter = 0`
  - Persist `last = (maxMs, newCounter, localNodeID)`.

---

## 3. Fractional Indexing (`sort_key`)

Ordering within lists, subtasks, attachments, and subscriptions uses arbitrary-precision base-62 ASCII strings rather than integers.

- **Alphabet**: `0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz` (ASCII byte values strictly increase: `'0' < '9' < 'A' < 'Z' < 'a' < 'z'`).
- **Initial Key**: `"a0"`.
- **Integer Part Encoding**:
  - Zero and positive integers (`>= 0`): Prefix `'a'`..`'z'` denotes integer digit count `1..26`, followed by base-62 digits (`"a0"` = 0, `"a1"` = 1, `"b10"` = 62).
  - Negative integers (`< 0`): Prefix `'Z'`..`'A'` denotes integer digit count `1..26` (where `'Z'` = 1 digit, `'Y'` = 2 digits), followed by base-62 complement digits.
- **Fractional Part**: Base-62 digits appended after the integer part with NO trailing `'0'`.
- **Invariant**: Whenever `prev < next` (ASCII lexicographical order), `KeyBetween(prev, next)` MUST return a valid key `k` such that `prev < k < next`.

---

## 4. Entity Identifiers

- **Standard Entities** (`list`, `task` non-recurring or template, `tag`, `attachment`, `event`, `time_block`, `calendar_subscription`, `workday_profile`): **UUIDv7** (RFC 9562).
- **Task-Tag Join (`task_tag`)**: Composite string `"{task_id}:{tag_id}"`.
- **Task Dependency Edge (`task_dependency`)**: Composite string `"{task_id}:{depends_on_id}"`.
- **Recurring Task Instances (`is_template == false` and `series_id != null`)**: Deterministic **UUIDv5** (RFC 4122 SHA-1 namespace UUID):
  ```text
  instance_id = UUIDv5(UUID(series_id), occurrence_key)
  ```
  - `rrule_mode = "SCHEDULE"`: `occurrence_key` is `"YYYY-MM-DD"` (e.g., `"2026-12-14"`).
  - `rrule_mode = "COMPLETION"`: `occurrence_key` is `"seq_<N>"` starting from `"seq_1"`, incrementing to `"seq_2"`, `"seq_3"`, ...

---

## 5. Sync Entities & SQLite Schema v1

All 10 synchronized entity types implicitly support the boolean `_deleted` tombstone field (default `false`):

1. `list`: `id`, `title`, `icon`, `color`, `sort_key`, `archived`, `kind` (`"task_list" | "calendar" | "hybrid"`, default `"hybrid"`), `ext.*`, `_deleted`.
2. `task`: `id`, `list_id`, `parent_id`, `title`, `notes`, `status` (`"todo" | "doing" | "done" | "canceled"`), `priority` (`0..3`), `sort_key`, `start_date`, `due_date`, `due_time`, `timezone`, `completed_at`, `is_template`, `series_id`, `occurrence_key`, `rrule`, `rrule_mode` (`"SCHEDULE" | "COMPLETION"`), `ext.*`, `_deleted`.
3. `tag`: `id`, `name`, `color`, `ext.*`, `_deleted`.
4. `task_tag`: `id` (`"{task_id}:{tag_id}"`), `task_id`, `tag_id`, `_deleted`.
5. `task_dependency`: `id` (`"{task_id}:{depends_on_id}"`), `task_id`, `depends_on_id`, `_deleted`.
6. `attachment`: `id`, `task_id`, `blob_sha256` (plaintext SHA-256), `cipher_sha256` (encrypted blob SHA-256 for `/v1/blobs/{sha256}`), `file_name`, `mime_type`, `size_bytes`, `sort_key`, `_deleted`.
7. `event`: `id`, `calendar_id`, `title`, `notes`, `location`, `url`, `is_all_day`, `start_at`, `end_at`, `timezone`, `status` (`"confirmed" | "tentative" | "canceled"`), `color`, `rrule`, `exdates_json`, `series_id`, `original_start_at`, `ext.*`, `_deleted`.
8. `time_block`: `id`, `task_id`, `start_at`, `end_at`, `timezone`, `notes`, `ext.*`, `_deleted`.
9. `calendar_subscription`: `id`, `title`, `url`, `color`, `sync_interval_minutes`, `enabled`, `sort_key`, `ext.*`, `_deleted`.
10. `workday_profile`: `id`, `name`, `mode` (`"weekly" | "shift_cycle"`), `weekly_workdays_json`, `shift_anchor_date`, `shift_pattern`, `ics_rules_json`, `extra_holidays_json`, `extra_workdays_json`, `is_default`, `ext.*`, `_deleted`.

Official client `ext.*` conventions on `task`:
- `ext.astraia.sequential`: Boolean enabling sequential sibling subtask completion order (`1 -> 2 -> 3`).
- `ext.astraia.recurrence`: Object storing workday-aware recurrence policies (`profile_id`, `holiday_policy`, `monthly_special`, `end_type`, `end_count`, `end_until`, `occurrence_index`, `nominal_date`).

### Local-Only Tables (Never Synced)
- `subscription_events_cache`: Parsed VEVENTs from `calendar_subscription` feeds. Never written to `sync_clocks` or `pending_deltas`.
- `conflict_copies`: Preserves losing `tasks.notes` content when offline concurrent edits from different nodes occur with substantial text (`>= 20` runes on both sides).
- `sync_clocks`, `pending_deltas`, `sync_state`, `sync_unknown_fields`: Local sync engine state.

### Foreign Keys
Business tables MUST NOT declare SQL `FOREIGN KEY` constraints so out-of-order distributed delta batches apply cleanly.

---

## 6. Deterministic Merge Rules

### 6.1 Field-Level LWW & Unknown Field Preservation
- Compare incoming `hlc` against stored `sync_clocks.hlc` via ASCII byte order (`CompareHLC`).
- Apply if and only if `incoming_hlc > existing_hlc` (or no clock exists yet).
- Unknown `ext.<namespace>.<key>` fields (exactly two segments after `ext.`, non-empty, no extra dots) are stored in `ext_json` and tracked individually in `sync_clocks`.
- Unknown `entity_type` or unknown non-`ext` fields MUST be persisted in `sync_unknown_fields` + `sync_clocks` and emitted verbatim in `SnapshotPayload`.

### 6.2 Explicit Tombstone Resurrection Rule
- Once an entity has `_deleted == true`, incoming updates to regular fields with a newer HLC update those fields and `sync_clocks`, **but MUST NOT clear `deleted`**.
- Only an explicit `_deleted: false` change with an HLC strictly greater than the `_deleted` clock revives the entity (`deleted = 0`).

### 6.3 DAG Cycle Breaking (`task.parent_id` & `task_dependency`)
- Whenever any `task.parent_id` changes during `Apply`, traverse `parent_id` links from affected tasks to detect any cycle (length >= 1).
- For each detected `parent_id` cycle, inspect `sync_clocks` for `field = "parent_id"` across all tasks in the cycle, select the unique minimum HLC (tie-broken deterministically by `entity_id`), and clear `tasks.parent_id = NULL` in the materialized `tasks` table for that task.
- Likewise, whenever active `task_dependency` edges change during `Apply`, detect directed cycles across active (`deleted = 0`) dependency edges reachable from touched tasks, select the edge in the cycle with the smallest `sync_clocks.hlc` (using `_deleted` clock fallback to `depends_on_id`/`task_id` clocks, tie-broken by edge ID), and mark `task_dependencies.deleted = 1` locally.
- **Crucial**: Do NOT alter `sync_clocks` when clearing `tasks.parent_id` or marking `task_dependencies.deleted = 1` during cycle breaking; this guarantees strict commutativity and idempotency regardless of delta arrival order.

### 6.4 `notes` Conflict Copy Rule
When `entity_type == "task"` and `field == "notes"` is modified by a different `client_id` than the current clock holder, and both old and new values are distinct non-empty strings with `runeCount >= 20`, the losing text MUST be recorded in local `conflict_copies` (deduplicated by `(entity_id, losing_hlc)`).

---

## 7. Wire Format & E2EE

### 7.1 Plaintext Delta & Snapshot Payloads

```json
{
  "schema_version": 1,
  "changes": [
    {
      "entity_type": "task",
      "entity_id": "019b0e4c-7d2a-7000-8000-000000000001",
      "field": "title",
      "value": "Finish sync protocol v1",
      "hlc": "2026-12-11T16:20:00.123Z-0000-a9f3c210"
    }
  ]
}
```

`SnapshotPayload`:
```json
{
  "schema_version": 1,
  "base_seq": 42,
  "generated_at": "2026-12-11T16:30:00.000Z",
  "state": [ /* winning Change records sorted by (entity_type, entity_id, field) */ ]
}
```

### 7.2 Encrypted Envelope & AAD

```json
{
  "batch_id": "019b0e4d-1122-7000-9abc-def012345678",
  "client_id": "a9f3c210",
  "protocol_version": 1,
  "key_id": "k_2026_01",
  "client_sent_at": "2026-12-11T16:21:12.000Z",
  "cipher": "xchacha20-poly1305",
  "nonce": "<base64 24 bytes>",
  "payload": "<base64 ciphertext>"
}
```

- **Compression + Encryption**: Plaintext JSON is Gzip-compressed, then encrypted with 256-bit `DEK` using `XChaCha20-Poly1305`.
- **Canonical AAD**:
  ```text
  astraia-envelope-v1|<protocol_version>|<batch_id>|<client_id>|<key_id>
  ```
  None of `batch_id`, `client_id`, `key_id` may contain `|`.

### 7.3 Dual-Layer KeyBundle & Blob Encryption
- **DEK**: Random 256-bit key.
- **Password KEK**: Derived via `Argon2id(password, salt, time=3, memory=65536 KiB, threads=4, keyLen=32)` wrapping `DEK` with `XChaCha20-Poly1305` (AAD `"astraia-kek-wrap-v1|<key_id>"`).
- **Recovery Key**: 32-byte random secret formatted as grouped Base32 (`XXXX-XXXX-...`); wraps `DEK` via `HKDF-SHA256(recoveryBytes, salt, "astraia-recovery-wrap-v1|<key_id>")` + `XChaCha20-Poly1305` (AAD `"astraia-recovery-aad-v1|<key_id>"`).
- **Attachments (Blobs)**: Key derived via `HKDF-SHA256(DEK, nil, "astraia-blob-key-v1")`. File encrypted as `nonce(24) || XChaCha20-Poly1305(plaintext, AAD="astraia-blob-v1")`. Stored on server under **ciphertext** SHA-256 (`/v1/blobs/{cipher_sha256}`).

---

## 8. HTTP API Specification

All `/v1/*` endpoints require `Authorization: Bearer <token>`. `GET /healthz` is unauthenticated.

| Method | Path | Purpose & Semantics |
| --- | --- | --- |
| `GET` | `/healthz` | Health check (`{"status":"ok"}`) |
| `GET` | `/v1/sync/info` | Returns `server_time_utc`, `latest_seq`, `min_available_seq`, `max_clock_drift_seconds` |
| `GET` | `/v1/sync/deltas?since={seq}&limit={1..200}` | Returns deltas with `server_seq > since` and `has_more`. If `since < min_available_seq - 1`, returns `410 Gone` (`COMPACTED`). |
| `POST` | `/v1/sync/deltas` | Validates envelope & `|server_now - client_sent_at| <= MaxClockDrift` (else `422 CLOCK_DRIFT`). Idempotent by `batch_id`. Returns `server_seq` & `duplicate`. |
| `GET` | `/v1/sync/snapshots/latest` | Returns latest encrypted snapshot envelope + `base_seq` (or `404` if none). |
| `POST` | `/v1/sync/snapshots` | Stores encrypted snapshot envelope with `base_seq` (must be `<= latest_seq`) and optionally triggers compaction. |
| `GET` | `/v1/sync/keybundle` | Returns stored `KeyBundle` JSON (or `404`). |
| `PUT` | `/v1/sync/keybundle` | Stores/updates `KeyBundle` JSON. |
| `PUT` | `/v1/blobs/{sha256}` | Stores encrypted blob; verifies `sha256` (64 lower hex) matches SHA-256 of request body. |
| `GET` | `/v1/blobs/{sha256}` | Downloads encrypted blob bytes (`application/octet-stream`). |
