use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_json::Value;

pub const EXT_KEY_SEQUENTIAL_SUBTASKS: &str = "astraia.sequential";
pub const EXT_KEY_RECURRENCE: &str = "astraia.recurrence";

pub type ExtMap = BTreeMap<String, Value>;

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct List {
    pub id: String,
    pub title: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub icon: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub color: Option<String>,
    pub sort_key: String,
    pub archived: bool,
    pub kind: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ext: Option<ExtMap>,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct Task {
    pub id: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub list_id: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub parent_id: Option<String>,
    pub title: String,
    pub notes: String,
    pub status: String,
    pub priority: i32,
    pub sort_key: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub start_date: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub due_date: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub due_time: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub timezone: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub completed_at: Option<String>,
    pub is_template: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub series_id: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub occurrence_key: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub rrule: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub rrule_mode: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ext: Option<ExtMap>,
    pub deleted: bool,
}

impl Task {
    pub fn sequential_subtasks(&self) -> bool {
        let Some(ext) = &self.ext else {
            return false;
        };
        let Some(raw) = ext.get(EXT_KEY_SEQUENTIAL_SUBTASKS) else {
            return false;
        };
        raw.as_bool().unwrap_or(false)
    }

    pub fn recurrence_policy(&self) -> Option<RecurrencePolicy> {
        let ext = self.ext.as_ref()?;
        let raw = ext.get(EXT_KEY_RECURRENCE)?;
        if raw.is_null() {
            return None;
        }
        serde_json::from_value(raw.clone()).ok()
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct WorkdayIcsRule {
    pub subscription_id: String,
    pub role: String,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub workday_keywords: Vec<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub holiday_keywords: Vec<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct WorkdayProfile {
    pub id: String,
    pub name: String,
    pub mode: String,
    pub weekly_workdays: Vec<i32>,
    pub shift_anchor_date: String,
    pub shift_pattern: String,
    pub ics_rules: Vec<WorkdayIcsRule>,
    pub extra_holidays: Vec<String>,
    pub extra_workdays: Vec<String>,
    pub is_default: bool,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ext: Option<ExtMap>,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct RecurrencePolicy {
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub profile_id: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub holiday_policy: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub monthly_special: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub end_type: String,
    #[serde(default, skip_serializing_if = "is_zero_i32")]
    pub end_count: i32,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub end_until: String,
    #[serde(default, skip_serializing_if = "is_zero_i32")]
    pub occurrence_index: i32,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub nominal_date: String,
}

fn is_zero_i32(v: &i32) -> bool {
    *v == 0
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct OccurrencePreview {
    pub date: String,
    pub original_date: String,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub note: String,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct Tag {
    pub id: String,
    pub name: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub color: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ext: Option<ExtMap>,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct TaskTag {
    pub id: String,
    pub task_id: String,
    pub tag_id: String,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct TaskDependency {
    pub id: String,
    pub task_id: String,
    pub depends_on_id: String,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct Attachment {
    pub id: String,
    pub task_id: String,
    pub blob_sha256: String,
    pub cipher_sha256: String,
    pub file_name: String,
    pub mime_type: String,
    pub size_bytes: i64,
    pub sort_key: String,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct Event {
    pub id: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub calendar_id: Option<String>,
    pub title: String,
    pub notes: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub location: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub url: Option<String>,
    pub is_all_day: bool,
    pub start_at: String,
    pub end_at: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub timezone: Option<String>,
    pub status: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub color: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub rrule: Option<String>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub exdates: Vec<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub series_id: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub original_start_at: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ext: Option<ExtMap>,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct EventOccurrence {
    pub event_id: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub series_id: Option<String>,
    #[serde(default, skip_serializing_if = "String::is_empty")]
    pub original_start_at: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub calendar_id: Option<String>,
    pub title: String,
    pub notes: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub location: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub url: Option<String>,
    pub is_all_day: bool,
    pub start_at: String,
    pub end_at: String,
    pub status: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub color: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct TimeBlock {
    pub id: String,
    pub task_id: String,
    pub start_at: String,
    pub end_at: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub timezone: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub notes: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ext: Option<ExtMap>,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct TimeBlockWithTask {
    pub time_block: TimeBlock,
    pub task_title: String,
    pub task_done: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct CalendarSubscription {
    pub id: String,
    pub title: String,
    pub url: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub color: Option<String>,
    pub sync_interval_minutes: i64,
    pub enabled: bool,
    pub sort_key: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub ext: Option<ExtMap>,
    pub deleted: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct CachedSubEvent {
    pub subscription_id: String,
    pub uid: String,
    pub recurrence_id: String,
    pub title: String,
    pub notes: String,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub location: Option<String>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub url: Option<String>,
    pub is_all_day: bool,
    pub start_at: String,
    pub end_at: String,
    pub fetched_at: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize, Default)]
pub struct ConflictCopy {
    pub id: String,
    pub entity_type: String,
    pub entity_id: String,
    pub field: String,
    pub losing_value: String,
    pub losing_hlc: String,
    pub winning_hlc: String,
    pub created_at: String,
    pub resolved: bool,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct CalendarRangeResult {
    pub events: Vec<EventOccurrence>,
    pub time_blocks: Vec<TimeBlockWithTask>,
    pub due_tasks: Vec<Task>,
    pub subscription_events: Vec<CachedSubEvent>,
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize, Default)]
pub struct TodaySuggestions {
    pub overdue: Vec<Task>,
    pub no_date: Vec<Task>,
    pub upcoming: Vec<Task>,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct ApplyResult {
    pub applied: usize,
    pub skipped: usize,
    pub cycles_broken: usize,
    pub conflicts_stored: usize,
}
