package engine

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"astraia-todo/pkg/protocol"
)

const (
	ExtKeySequentialSubtasks = "astraia.sequential"
	ExtKeyRecurrence         = "astraia.recurrence"
	ExtKeyListNotes          = "astraia.notes"
	ExtKeyListDueDate        = "astraia.due_date"
	ExtCustomPropPrefix      = "prop."
)

// CustomProperty represents a user-defined property stored under ext.prop.<name>.
type CustomProperty struct {
	Key   string // full ext map key, e.g. "prop.预计耗时"
	Name  string // display name without "prop." prefix
	Value string
}

// CustomPropertyExtKey validates and normalizes a user-provided custom property name
// into an ext key ("prop.<name>") compatible with protocol.ValidateExtField.
func CustomPropertyExtKey(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", errors.New("属性名不能为空")
	}
	sanitized := strings.ReplaceAll(trimmed, ".", "·")
	key := ExtCustomPropPrefix + sanitized
	if err := protocol.ValidateExtField(protocol.ExtPrefix + key); err != nil {
		return "", err
	}
	return key, nil
}

func isNullOrEmptyRaw(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s == "" || s == "null"
}

func extractCustomProperties(ext map[string]json.RawMessage) []CustomProperty {
	if len(ext) == 0 {
		return nil
	}
	var out []CustomProperty
	for k, raw := range ext {
		if !strings.HasPrefix(k, ExtCustomPropPrefix) || isNullOrEmptyRaw(raw) {
			continue
		}
		var val string
		if err := json.Unmarshal(raw, &val); err != nil {
			val = string(raw)
		}
		out = append(out, CustomProperty{
			Key:   k,
			Name:  strings.TrimPrefix(k, ExtCustomPropPrefix),
			Value: val,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func extractExtraThirdPartyExtKeys(ext map[string]json.RawMessage, internalKeys ...string) []string {
	if len(ext) == 0 {
		return nil
	}
	skip := make(map[string]bool, len(internalKeys))
	for _, k := range internalKeys {
		skip[k] = true
	}
	var out []string
	for k, raw := range ext {
		if strings.HasPrefix(k, ExtCustomPropPrefix) || skip[k] || isNullOrEmptyRaw(raw) {
			continue
		}
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type List struct {
	ID       string                     `json:"id"`
	Title    string                     `json:"title"`
	Icon     *string                    `json:"icon,omitempty"`
	Color    *string                    `json:"color,omitempty"`
	SortKey  string                     `json:"sort_key"`
	Archived bool                       `json:"archived"`
	Kind     string                     `json:"kind"` // task_list | calendar | hybrid
	Ext      map[string]json.RawMessage `json:"ext,omitempty"`
	Deleted  bool                       `json:"deleted"`
}

// Notes returns the project/list description stored in ext.astraia.notes.
func (l List) Notes() string {
	if len(l.Ext) == 0 {
		return ""
	}
	raw, ok := l.Ext[ExtKeyListNotes]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// DueDate returns the project/list target due date (YYYY-MM-DD) stored in ext.astraia.due_date.
func (l List) DueDate() string {
	if len(l.Ext) == 0 {
		return ""
	}
	raw, ok := l.Ext[ExtKeyListDueDate]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// CustomProperties returns sorted user-defined properties stored in ext.prop.* for the list/project.
func (l List) CustomProperties() []CustomProperty {
	return extractCustomProperties(l.Ext)
}

// ThirdPartyExtKeys returns sorted non-null, non-internal third-party extension keys for the list/project.
func (l List) ThirdPartyExtKeys() []string {
	return extractExtraThirdPartyExtKeys(l.Ext, ExtKeyListNotes, ExtKeyListDueDate)
}

type Task struct {
	ID            string                     `json:"id"`
	ListID        *string                    `json:"list_id,omitempty"`
	ParentID      *string                    `json:"parent_id,omitempty"`
	Title         string                     `json:"title"`
	Notes         string                     `json:"notes"`
	Status        string                     `json:"status"`   // todo | doing | done | canceled
	Priority      int                        `json:"priority"` // 0..3
	SortKey       string                     `json:"sort_key"`
	StartDate     *string                    `json:"start_date,omitempty"`
	DueDate       *string                    `json:"due_date,omitempty"`
	DueTime       *string                    `json:"due_time,omitempty"`
	Timezone      *string                    `json:"timezone,omitempty"`
	CompletedAt   *string                    `json:"completed_at,omitempty"`
	IsTemplate    bool                       `json:"is_template"`
	SeriesID      *string                    `json:"series_id,omitempty"`
	OccurrenceKey *string                    `json:"occurrence_key,omitempty"`
	RRule         *string                    `json:"rrule,omitempty"`
	RRuleMode     *string                    `json:"rrule_mode,omitempty"` // SCHEDULE | COMPLETION
	Ext           map[string]json.RawMessage `json:"ext,omitempty"`
	Deleted       bool                       `json:"deleted"`
}

// SequentialSubtasks reports whether this parent task enforces sequential sibling execution (1->2->3).
func (t Task) SequentialSubtasks() bool {
	if len(t.Ext) == 0 {
		return false
	}
	raw, ok := t.Ext[ExtKeySequentialSubtasks]
	if !ok {
		return false
	}
	var on bool
	if err := json.Unmarshal(raw, &on); err != nil {
		return false
	}
	return on
}

// RecurrencePolicy returns the extended recurrence configuration stored in ext.astraia.recurrence, if any.
func (t Task) RecurrencePolicy() *RecurrencePolicy {
	if len(t.Ext) == 0 {
		return nil
	}
	raw, ok := t.Ext[ExtKeyRecurrence]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var p RecurrencePolicy
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil
	}
	return &p
}

// CustomProperties returns sorted user-defined properties stored in ext.prop.* for the task.
func (t Task) CustomProperties() []CustomProperty {
	return extractCustomProperties(t.Ext)
}

// ThirdPartyExtKeys returns sorted non-null, non-internal third-party extension keys for the task.
func (t Task) ThirdPartyExtKeys() []string {
	return extractExtraThirdPartyExtKeys(t.Ext, ExtKeySequentialSubtasks, ExtKeyRecurrence)
}

// WorkdayICSRule binds a local CalendarSubscription into a WorkdayProfile so
// holiday feeds (including mixed rest/makeup-workday feeds) classify dates without hardcoding.
type WorkdayICSRule struct {
	SubscriptionID  string   `json:"subscription_id"`
	Role            string   `json:"role"` // "holiday" | "workday" | "keyword"
	WorkdayKeywords []string `json:"workday_keywords,omitempty"`
	HolidayKeywords []string `json:"holiday_keywords,omitempty"`
}

// WorkdayProfile is a user-defined, synced calendar rule describing which dates are workdays vs offdays.
type WorkdayProfile struct {
	ID              string                     `json:"id"`
	Name            string                     `json:"name"`
	Mode            string                     `json:"mode"` // "weekly" | "shift_cycle"
	WeeklyWorkdays  []int                      `json:"weekly_workdays"` // time.Weekday ints 0=Sun..6=Sat
	ShiftAnchorDate string                     `json:"shift_anchor_date"` // YYYY-MM-DD
	ShiftPattern    string                     `json:"shift_pattern"`     // e.g. "WWWWOO" (W=work, O=off)
	ICSRules        []WorkdayICSRule           `json:"ics_rules"`
	ExtraHolidays   []string                   `json:"extra_holidays"` // YYYY-MM-DD
	ExtraWorkdays   []string                   `json:"extra_workdays"` // YYYY-MM-DD
	IsDefault       bool                       `json:"is_default"`
	Ext             map[string]json.RawMessage `json:"ext,omitempty"`
	Deleted         bool                       `json:"deleted"`
}

// RecurrencePolicy holds personalized, extensible recurrence rules stored in ext.astraia.recurrence.
type RecurrencePolicy struct {
	ProfileID       string `json:"profile_id,omitempty"`       // "" uses default profile (or Mon-Fri fallback)
	HolidayPolicy   string `json:"holiday_policy,omitempty"`   // "none" | "skip_offday" | "next_workday" | "prev_workday" | "only_offday"
	MonthlySpecial  string `json:"monthly_special,omitempty"`  // "" | "first_workday" | "last_workday"
	EndType         string `json:"end_type,omitempty"`         // "" | "never" | "count" | "until"
	EndCount        int    `json:"end_count,omitempty"`        // total occurrences including first
	EndUntil        string `json:"end_until,omitempty"`        // inclusive YYYY-MM-DD
	OccurrenceIndex int    `json:"occurrence_index,omitempty"` // 1-based instance counter
	NominalDate     string `json:"nominal_date,omitempty"`     // pre-adjustment date to prevent schedule drift
}

// OccurrencePreview describes a predicted trigger date and any holiday/workday adjustment note.
type OccurrencePreview struct {
	Date         string `json:"date"`
	OriginalDate string `json:"original_date"`
	Note         string `json:"note,omitempty"`
}

type Tag struct {
	ID      string                     `json:"id"`
	Name    string                     `json:"name"`
	Color   *string                    `json:"color,omitempty"`
	Ext     map[string]json.RawMessage `json:"ext,omitempty"`
	Deleted bool                       `json:"deleted"`
}

type TaskTag struct {
	ID      string `json:"id"`
	TaskID  string `json:"task_id"`
	TagID   string `json:"tag_id"`
	Deleted bool   `json:"deleted"`
}

type TaskDependency struct {
	ID          string `json:"id"`
	TaskID      string `json:"task_id"`
	DependsOnID string `json:"depends_on_id"`
	Deleted     bool   `json:"deleted"`
}

func taskOptString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ValidateTaskDependencyScope enforces strict prerequisite scope rules:
//  1. A subtask (parent_id != "") may only depend on another direct subtask under the exact same parent_id.
//  2. A top-level task (parent_id == "") may only depend on another top-level task in the exact same list/project
//     (including Inbox when both have an empty list_id).
func ValidateTaskDependencyScope(task, dependsOn Task) error {
	tParent := taskOptString(task.ParentID)
	dParent := taskOptString(dependsOn.ParentID)
	if tParent != "" {
		if dParent != tParent {
			return errors.New("子任务的前置任务只能是同一个父任务下的其他子任务")
		}
		return nil
	}
	if dParent != "" || taskOptString(task.ListID) != taskOptString(dependsOn.ListID) {
		return errors.New("父任务的前置任务只能是同一个清单/项目内的其他父任务")
	}
	return nil
}

// TasksShareDependencyScope reports whether dependsOn can validly serve as a prerequisite of task.
func TasksShareDependencyScope(task, dependsOn Task) bool {
	return ValidateTaskDependencyScope(task, dependsOn) == nil
}

// BlockedError is returned by CompleteTask when one or more prerequisite tasks are not yet completed.
type BlockedError struct {
	TaskID   string
	Blockers []Task
}

func (e *BlockedError) Error() string {
	names := make([]string, 0, len(e.Blockers))
	for _, b := range e.Blockers {
		if b.Title != "" {
			names = append(names, "「"+b.Title+"」")
		} else {
			names = append(names, b.ID)
		}
	}
	if len(names) == 0 {
		return "任务存在未完成的前置依赖"
	}
	return "需先完成前置任务: " + strings.Join(names, "、")
}

// AsBlockedError extracts a *BlockedError from err if present.
func AsBlockedError(err error) (*BlockedError, bool) {
	var be *BlockedError
	if errors.As(err, &be) {
		return be, true
	}
	return nil, false
}

type Attachment struct {
	ID           string `json:"id"`
	TaskID       string `json:"task_id"`
	BlobSHA256   string `json:"blob_sha256"`
	CipherSHA256 string `json:"cipher_sha256"`
	FileName     string `json:"file_name"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
	SortKey      string `json:"sort_key"`
	Deleted      bool   `json:"deleted"`
}

type Event struct {
	ID              string                     `json:"id"`
	CalendarID      *string                    `json:"calendar_id,omitempty"`
	Title           string                     `json:"title"`
	Notes           string                     `json:"notes"`
	Location        *string                    `json:"location,omitempty"`
	URL             *string                    `json:"url,omitempty"`
	IsAllDay        bool                       `json:"is_all_day"`
	StartAt         string                     `json:"start_at"`
	EndAt           string                     `json:"end_at"`
	Timezone        *string                    `json:"timezone,omitempty"`
	Status          string                     `json:"status"` // confirmed | tentative | canceled
	Color           *string                    `json:"color,omitempty"`
	RRule           *string                    `json:"rrule,omitempty"`
	Exdates         []string                   `json:"exdates,omitempty"`
	SeriesID        *string                    `json:"series_id,omitempty"`
	OriginalStartAt *string                    `json:"original_start_at,omitempty"`
	Ext             map[string]json.RawMessage `json:"ext,omitempty"`
	Deleted         bool                       `json:"deleted"`
}

// EventOccurrence represents a concrete expanded instance of an Event within a calendar viewport.
type EventOccurrence struct {
	EventID         string  `json:"event_id"`
	SeriesID        *string `json:"series_id,omitempty"`
	OriginalStartAt string  `json:"original_start_at,omitempty"`
	CalendarID      *string `json:"calendar_id,omitempty"`
	Title           string  `json:"title"`
	Notes           string  `json:"notes"`
	Location        *string `json:"location,omitempty"`
	URL             *string `json:"url,omitempty"`
	IsAllDay        bool    `json:"is_all_day"`
	StartAt         string  `json:"start_at"`
	EndAt           string  `json:"end_at"`
	Status          string  `json:"status"`
	Color           *string `json:"color,omitempty"`
}

type TimeBlock struct {
	ID       string                     `json:"id"`
	TaskID   string                     `json:"task_id"`
	StartAt  string                     `json:"start_at"`
	EndAt    string                     `json:"end_at"`
	Timezone *string                    `json:"timezone,omitempty"`
	Notes    *string                    `json:"notes,omitempty"`
	Ext      map[string]json.RawMessage `json:"ext,omitempty"`
	Deleted  bool                       `json:"deleted"`
}

type TimeBlockWithTask struct {
	TimeBlock TimeBlock `json:"time_block"`
	TaskTitle string    `json:"task_title"`
	TaskDone  bool      `json:"task_done"`
}

type CalendarSubscription struct {
	ID                  string                     `json:"id"`
	Title               string                     `json:"title"`
	URL                 string                     `json:"url"`
	Color               *string                    `json:"color,omitempty"`
	SyncIntervalMinutes int                        `json:"sync_interval_minutes"`
	Enabled             bool                       `json:"enabled"`
	SortKey             string                     `json:"sort_key"`
	Ext                 map[string]json.RawMessage `json:"ext,omitempty"`
	Deleted             bool                       `json:"deleted"`
}

type CachedSubEvent struct {
	SubscriptionID string  `json:"subscription_id"`
	UID            string  `json:"uid"`
	RecurrenceID   string  `json:"recurrence_id"`
	Title          string  `json:"title"`
	Notes          string  `json:"notes"`
	Location       *string `json:"location,omitempty"`
	URL            *string `json:"url,omitempty"`
	IsAllDay       bool    `json:"is_all_day"`
	StartAt        string  `json:"start_at"`
	EndAt          string  `json:"end_at"`
	FetchedAt      string  `json:"fetched_at"`
}

type ConflictCopy struct {
	ID          string `json:"id"`
	EntityType  string `json:"entity_type"`
	EntityID    string `json:"entity_id"`
	Field       string `json:"field"`
	LosingValue string `json:"losing_value"`
	LosingHLC   string `json:"losing_hlc"`
	WinningHLC  string `json:"winning_hlc"`
	CreatedAt   string `json:"created_at"`
	Resolved    bool   `json:"resolved"`
}

type CalendarRangeResult struct {
	Events             []EventOccurrence   `json:"events"`
	TimeBlocks         []TimeBlockWithTask `json:"time_blocks"`
	DueTasks           []Task              `json:"due_tasks"`
	SubscriptionEvents []CachedSubEvent    `json:"subscription_events"`
}

// TodaySuggestions groups active tasks outside My Day into mutually exclusive suggestion buckets.
type TodaySuggestions struct {
	Overdue  []Task `json:"overdue"`
	NoDate   []Task `json:"no_date"`
	Upcoming []Task `json:"upcoming"`
}

type ApplyResult struct {
	Applied         int
	Skipped         int
	CyclesBroken    int
	ConflictsStored int
}
