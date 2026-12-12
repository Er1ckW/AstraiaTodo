export type CalendarViewMode = "month" | "week" | "day";
export type ThemePreference = "system" | "light" | "dark";
export type TaskStatus = "todo" | "doing" | "done" | "canceled";
export type RRuleMode = "SCHEDULE" | "COMPLETION";

export const EXT_KEY_SEQUENTIAL_SUBTASKS = "astraia.sequential";
export const EXT_KEY_RECURRENCE = "astraia.recurrence";

export interface List {
  id: string;
  title: string;
  icon?: string | null;
  color?: string | null;
  sort_key: string;
  archived: boolean;
  kind: string; // "hybrid" | "task_list" | "calendar"
  ext?: Record<string, unknown> | null;
  deleted: boolean;
}

export interface RecurrencePolicy {
  profile_id?: string;
  holiday_policy?: string;
  monthly_special?: string;
  end_type?: string; // "never" | "count" | "until"
  end_count?: number;
  end_until?: string;
  occurrence_index?: number;
  nominal_date?: string;
}

export interface Task {
  id: string;
  list_id?: string | null;
  parent_id?: string | null;
  title: string;
  notes: string;
  status: string;
  priority: number;
  sort_key: string;
  start_date?: string | null;
  due_date?: string | null;
  due_time?: string | null;
  timezone?: string | null;
  completed_at?: string | null;
  is_template: boolean;
  series_id?: string | null;
  occurrence_key?: string | null;
  rrule?: string | null;
  rrule_mode?: string | null;
  ext?: Record<string, unknown> | null;
  deleted: boolean;
}

export interface Tag {
  id: string;
  name: string;
  color?: string | null;
  ext?: Record<string, unknown> | null;
  deleted: boolean;
}

export interface TaskDependency {
  id: string;
  task_id: string;
  depends_on_id: string;
  deleted: boolean;
}

export interface Attachment {
  id: string;
  task_id: string;
  blob_sha256: string;
  cipher_sha256: string;
  file_name: string;
  mime_type: string;
  size_bytes: number;
  sort_key: string;
  deleted: boolean;
}

export interface Event {
  id: string;
  calendar_id?: string | null;
  title: string;
  notes: string;
  location?: string | null;
  url?: string | null;
  is_all_day: boolean;
  start_at: string;
  end_at: string;
  timezone?: string | null;
  status: string;
  color?: string | null;
  rrule?: string | null;
  exdates?: string[];
  series_id?: string | null;
  original_start_at?: string | null;
  ext?: Record<string, unknown> | null;
  deleted: boolean;
}

export interface EventOccurrence {
  event_id: string;
  series_id?: string | null;
  original_start_at?: string;
  calendar_id?: string | null;
  title: string;
  notes: string;
  location?: string | null;
  url?: string | null;
  is_all_day: boolean;
  start_at: string;
  end_at: string;
  status: string;
  color?: string | null;
}

export interface TimeBlock {
  id: string;
  task_id: string;
  start_at: string;
  end_at: string;
  timezone?: string | null;
  notes?: string | null;
  ext?: Record<string, unknown> | null;
  deleted: boolean;
}

export interface TimeBlockWithTask {
  time_block: TimeBlock;
  task_title: string;
  task_done: boolean;
}

export interface CalendarSubscription {
  id: string;
  title: string;
  url: string;
  color?: string | null;
  sync_interval_minutes: number;
  enabled: boolean;
  sort_key: string;
  ext?: Record<string, unknown> | null;
  deleted: boolean;
}

export interface CachedSubEvent {
  subscription_id: string;
  uid: string;
  recurrence_id: string;
  title: string;
  notes: string;
  location?: string | null;
  url?: string | null;
  is_all_day: boolean;
  start_at: string;
  end_at: string;
  fetched_at: string;
}

export interface CalendarRangeResult {
  events: EventOccurrence[];
  time_blocks: TimeBlockWithTask[];
  due_tasks: Task[];
  subscription_events: CachedSubEvent[];
}

export interface TodaySuggestions {
  overdue: Task[];
  no_date: Task[];
  upcoming: Task[];
}

export interface WorkdayICSRule {
  subscription_id: string;
  role: string; // "" | "keyword" | "holiday" | "workday"
  workday_keywords?: string[];
  holiday_keywords?: string[];
}

export interface WorkdayProfile {
  id: string;
  name: string;
  mode: string; // "weekly" | "shift_cycle"
  weekly_workdays: number[];
  shift_anchor_date: string;
  shift_pattern: string;
  ics_rules: WorkdayICSRule[];
  extra_holidays: string[];
  extra_workdays: string[];
  is_default: boolean;
  ext?: Record<string, unknown> | null;
  deleted: boolean;
}

export interface WorkdayPreviewDay {
  date: string;
  is_workday: boolean;
  reason: string;
}

export interface OccurrencePreview {
  date: string;
  original_date: string;
  note?: string;
}

export interface EnrichedConflict {
  id: string;
  entity_type: string;
  entity_id: string;
  field: string;
  task_title: string;
  current_notes: string;
  losing_value: string;
  losing_hlc: string;
  winning_hlc: string;
  created_at: string;
  resolved: boolean;
}

export interface ClientConfig {
  db_path: string;
  server_url: string;
  auth_token: string;
  key_id: string;
  key_bundle?: Record<string, unknown> | null;
  theme: ThemePreference;
  show_inspector?: boolean | null;
  default_cal_view: CalendarViewMode;
}

export interface WorkspaceSnapshot {
  lists: List[];
  tags: Tag[];
  all_tasks: Task[];
  all_deps: TaskDependency[];
  view_tasks: Task[];
  today_tasks: Task[];
  inbox_tasks: Task[];
  active_pool_tasks: Task[];
  today_suggestions: TodaySuggestions;
  today_calendar: CalendarRangeResult;
  calendar_range: CalendarRangeResult;
  subscriptions: CalendarSubscription[];
  workday_profiles: WorkdayProfile[];
  conflicts: EnrichedConflict[];
  pending_count: number;
  last_pulled_seq: number;
  client_id: string;
  vault_unlocked: boolean;
  has_key_bundle: boolean;
  db_path: string;
  config: ClientConfig;
}

export interface TaskDetail {
  task: Task;
  tags: Tag[];
  time_blocks: TimeBlock[];
  attachments: Attachment[];
  template_task?: Task | null;
}

export interface CompleteTaskResult {
  ok: boolean;
  blocked: boolean;
  message: string;
  blockers: Task[];
  next_task?: Task | null;
}

export interface VaultOutcome {
  unlocked: boolean;
  key_id: string;
  recovery_key?: string | null;
  sync_status: string;
}

export interface SyncOutcome {
  ok: boolean;
  clock_drift: boolean;
  message: string;
  pulled_batches: number;
  pulled_changes: number;
  snapshot_applied: boolean;
  snapshot_base_seq: number;
  pushed_changes: number;
  pushed_seq: number;
}

export function isSequentialSubtasks(task: Task): boolean {
  return task.ext?.[EXT_KEY_SEQUENTIAL_SUBTASKS] === true;
}

export function getRecurrencePolicy(task: Task): RecurrencePolicy | null {
  const raw = task.ext?.[EXT_KEY_RECURRENCE];
  if (!raw || typeof raw !== "object") return null;
  return raw as RecurrencePolicy;
}

export function listKindLabel(kind: string): string {
  switch (kind) {
    case "task_list":
      return "清单";
    case "calendar":
      return "日历";
    default:
      return "通用";
  }
}

export function priorityLabel(priority: number): string {
  switch (priority) {
    case 3:
      return "高";
    case 2:
      return "中";
    case 1:
      return "低";
    default:
      return "无";
  }
}

export function statusLabel(status: string): string {
  switch (status) {
    case "doing":
      return "进行中";
    case "done":
      return "已完成";
    case "canceled":
      return "已取消";
    default:
      return "待办";
  }
}
