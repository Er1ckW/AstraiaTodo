PRAGMA journal_mode = WAL;
PRAGMA synchronous = NORMAL;
PRAGMA busy_timeout = 5000;

-- ==========================================
-- 1. Synchronized Materialized Business Tables
--    (Intentionally NO SQL FOREIGN KEY constraints for out-of-order sync)
-- ==========================================

CREATE TABLE IF NOT EXISTS lists (
    id          TEXT PRIMARY KEY NOT NULL,
    title       TEXT NOT NULL DEFAULT '',
    icon        TEXT,
    color       TEXT,
    sort_key    TEXT NOT NULL DEFAULT 'a0',
    archived    INTEGER NOT NULL DEFAULT 0,
    kind        TEXT NOT NULL DEFAULT 'hybrid', -- task_list | calendar | hybrid
    ext_json    TEXT NOT NULL DEFAULT '{}',
    deleted     INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS tasks (
    id              TEXT PRIMARY KEY NOT NULL,
    list_id         TEXT,
    parent_id       TEXT,
    title           TEXT NOT NULL DEFAULT '',
    notes           TEXT NOT NULL DEFAULT '',
    status          TEXT NOT NULL DEFAULT 'todo', -- todo | doing | done | canceled
    priority        INTEGER NOT NULL DEFAULT 0,   -- 0..3
    sort_key        TEXT NOT NULL DEFAULT 'a0',
    start_date      TEXT,                         -- YYYY-MM-DD
    due_date        TEXT,                         -- YYYY-MM-DD
    due_time        TEXT,                         -- HH:mm
    timezone        TEXT,                         -- IANA Timezone
    completed_at    TEXT,                         -- ISO-8601 UTC
    is_template     INTEGER NOT NULL DEFAULT 0,
    series_id       TEXT,
    occurrence_key  TEXT,
    rrule           TEXT,
    rrule_mode      TEXT,                         -- SCHEDULE | COMPLETION
    ext_json        TEXT NOT NULL DEFAULT '{}',
    deleted         INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_tasks_list_status
    ON tasks(list_id, status, sort_key) WHERE deleted = 0 AND is_template = 0;
CREATE INDEX IF NOT EXISTS idx_tasks_due_date
    ON tasks(due_date, status) WHERE deleted = 0 AND is_template = 0;
CREATE INDEX IF NOT EXISTS idx_tasks_parent
    ON tasks(parent_id, sort_key) WHERE deleted = 0;
CREATE INDEX IF NOT EXISTS idx_tasks_series
    ON tasks(series_id, occurrence_key) WHERE series_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS tags (
    id          TEXT PRIMARY KEY NOT NULL,
    name        TEXT NOT NULL DEFAULT '',
    color       TEXT,
    ext_json    TEXT NOT NULL DEFAULT '{}',
    deleted     INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS task_tags (
    id          TEXT PRIMARY KEY NOT NULL, -- "{task_id}:{tag_id}"
    task_id     TEXT NOT NULL DEFAULT '',
    tag_id      TEXT NOT NULL DEFAULT '',
    deleted     INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_task_tags_task ON task_tags(task_id) WHERE deleted = 0;
CREATE INDEX IF NOT EXISTS idx_task_tags_tag  ON task_tags(tag_id)  WHERE deleted = 0;

CREATE TABLE IF NOT EXISTS task_dependencies (
    id            TEXT PRIMARY KEY NOT NULL, -- "{task_id}:{depends_on_id}"
    task_id       TEXT NOT NULL DEFAULT '',
    depends_on_id TEXT NOT NULL DEFAULT '',
    deleted       INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_task_deps_task ON task_dependencies(task_id) WHERE deleted = 0;
CREATE INDEX IF NOT EXISTS idx_task_deps_dep  ON task_dependencies(depends_on_id) WHERE deleted = 0;

CREATE TABLE IF NOT EXISTS attachments (
    id            TEXT PRIMARY KEY NOT NULL,
    task_id       TEXT NOT NULL DEFAULT '',
    blob_sha256   TEXT NOT NULL DEFAULT '',
    cipher_sha256 TEXT NOT NULL DEFAULT '',
    file_name     TEXT NOT NULL DEFAULT '',
    mime_type     TEXT NOT NULL DEFAULT 'application/octet-stream',
    size_bytes    INTEGER NOT NULL DEFAULT 0,
    sort_key      TEXT NOT NULL DEFAULT 'a0',
    deleted       INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_attachments_task ON attachments(task_id, sort_key) WHERE deleted = 0;

CREATE TABLE IF NOT EXISTS events (
    id                  TEXT PRIMARY KEY NOT NULL,
    calendar_id         TEXT,
    title               TEXT NOT NULL DEFAULT '',
    notes               TEXT NOT NULL DEFAULT '',
    location            TEXT,
    url                 TEXT,
    is_all_day          INTEGER NOT NULL DEFAULT 0,
    start_at            TEXT NOT NULL DEFAULT '',
    end_at              TEXT NOT NULL DEFAULT '',
    timezone            TEXT,
    status              TEXT NOT NULL DEFAULT 'confirmed', -- confirmed | tentative | canceled
    color               TEXT,
    rrule               TEXT,
    exdates_json        TEXT NOT NULL DEFAULT '[]',
    series_id           TEXT,
    original_start_at   TEXT,
    ext_json            TEXT NOT NULL DEFAULT '{}',
    deleted             INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_events_time_range
    ON events(start_at, end_at) WHERE deleted = 0 AND rrule IS NULL;
CREATE INDEX IF NOT EXISTS idx_events_recurring
    ON events(calendar_id, start_at) WHERE deleted = 0 AND rrule IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_events_series
    ON events(series_id, original_start_at) WHERE deleted = 0 AND series_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS time_blocks (
    id          TEXT PRIMARY KEY NOT NULL,
    task_id     TEXT NOT NULL DEFAULT '',
    start_at    TEXT NOT NULL DEFAULT '',
    end_at      TEXT NOT NULL DEFAULT '',
    timezone    TEXT,
    notes       TEXT,
    ext_json    TEXT NOT NULL DEFAULT '{}',
    deleted     INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_time_blocks_range
    ON time_blocks(start_at, end_at) WHERE deleted = 0;
CREATE INDEX IF NOT EXISTS idx_time_blocks_task
    ON time_blocks(task_id, start_at) WHERE deleted = 0;

CREATE TABLE IF NOT EXISTS calendar_subscriptions (
    id                      TEXT PRIMARY KEY NOT NULL,
    title                   TEXT NOT NULL DEFAULT '',
    url                     TEXT NOT NULL DEFAULT '',
    color                   TEXT,
    sync_interval_minutes   INTEGER NOT NULL DEFAULT 720,
    enabled                 INTEGER NOT NULL DEFAULT 1,
    sort_key                TEXT NOT NULL DEFAULT 'a0',
    ext_json                TEXT NOT NULL DEFAULT '{}',
    deleted                 INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS workday_profiles (
    id                      TEXT PRIMARY KEY NOT NULL,
    name                    TEXT NOT NULL DEFAULT '',
    mode                    TEXT NOT NULL DEFAULT 'weekly',
    weekly_workdays_json    TEXT NOT NULL DEFAULT '[1,2,3,4,5]',
    shift_anchor_date       TEXT NOT NULL DEFAULT '',
    shift_pattern           TEXT NOT NULL DEFAULT '',
    ics_rules_json          TEXT NOT NULL DEFAULT '[]',
    extra_holidays_json     TEXT NOT NULL DEFAULT '[]',
    extra_workdays_json     TEXT NOT NULL DEFAULT '[]',
    is_default              INTEGER NOT NULL DEFAULT 0,
    ext_json                TEXT NOT NULL DEFAULT '{}',
    deleted                 INTEGER NOT NULL DEFAULT 0
);

-- ==========================================
-- 2. Sync Engine Metadata Tables
-- ==========================================

CREATE TABLE IF NOT EXISTS sync_clocks (
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    field       TEXT NOT NULL,
    hlc         TEXT NOT NULL,
    PRIMARY KEY (entity_type, entity_id, field)
);

CREATE TABLE IF NOT EXISTS pending_deltas (
    local_seq   INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id    TEXT,
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    field       TEXT NOT NULL,
    value_json  TEXT NOT NULL,
    hlc         TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_pending_deltas_entity
    ON pending_deltas(entity_type, entity_id, field);

CREATE TABLE IF NOT EXISTS sync_state (
    singleton_id    INTEGER PRIMARY KEY CHECK (singleton_id = 1),
    client_id       TEXT NOT NULL,
    last_hlc        TEXT NOT NULL,
    last_pulled_seq INTEGER NOT NULL DEFAULT 0,
    active_key_id   TEXT NOT NULL
);

-- Preserves unknown entity_type or unknown non-ext fields losslessly across sync and snapshots
CREATE TABLE IF NOT EXISTS sync_unknown_fields (
    entity_type TEXT NOT NULL,
    entity_id   TEXT NOT NULL,
    field       TEXT NOT NULL,
    value_json  TEXT NOT NULL,
    PRIMARY KEY (entity_type, entity_id, field)
);

-- ==========================================
-- 3. Pure Local Tables (Never Synced)
-- ==========================================

CREATE TABLE IF NOT EXISTS subscription_events_cache (
    subscription_id TEXT NOT NULL,
    uid             TEXT NOT NULL,
    recurrence_id   TEXT NOT NULL DEFAULT '',
    title           TEXT NOT NULL DEFAULT '',
    notes           TEXT NOT NULL DEFAULT '',
    location        TEXT,
    url             TEXT,
    is_all_day      INTEGER NOT NULL DEFAULT 0,
    start_at        TEXT NOT NULL,
    end_at          TEXT NOT NULL,
    fetched_at      TEXT NOT NULL,
    PRIMARY KEY (subscription_id, uid, recurrence_id)
);

CREATE INDEX IF NOT EXISTS idx_sub_events_range
    ON subscription_events_cache(start_at, end_at);

CREATE TABLE IF NOT EXISTS conflict_copies (
    id              TEXT PRIMARY KEY NOT NULL,
    entity_type     TEXT NOT NULL,
    entity_id       TEXT NOT NULL,
    field           TEXT NOT NULL,
    losing_value    TEXT NOT NULL,
    losing_hlc      TEXT NOT NULL,
    winning_hlc     TEXT NOT NULL,
    created_at      TEXT NOT NULL,
    resolved        INTEGER NOT NULL DEFAULT 0,
    UNIQUE (entity_type, entity_id, field, losing_hlc)
);
