package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"astraia-todo/pkg/protocol"
)

func openTestEngine(t *testing.T, clientID string, now time.Time) *Engine {
	t.Helper()
	eng, err := Open(":memory:", Options{
		ClientID:    clientID,
		ActiveKeyID: "k_1",
		Now:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("Open engine %s: %v", clientID, err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	return eng
}

func TestLocalAtomicWriteAndCoalescePendingDeltas(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	eng := openTestEngine(t, "clientaa", now)

	task, err := eng.CreateTask(Task{Title: "Draft v1"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	// Update title twice before syncing -> pending_deltas should coalesce title into 1 row
	if err := eng.UpdateTaskFields(task.ID, map[string]any{"title": "Draft v2"}); err != nil {
		t.Fatalf("UpdateTaskFields 1: %v", err)
	}
	if err := eng.UpdateTaskFields(task.ID, map[string]any{"title": "Draft v3"}); err != nil {
		t.Fatalf("UpdateTaskFields 2: %v", err)
	}

	got, err := eng.GetTask(task.ID)
	if err != nil || got.Title != "Draft v3" {
		t.Fatalf("GetTask mismatch: %+v err=%v", got, err)
	}

	var titlePending int
	if err := eng.DB().QueryRow(
		`SELECT COUNT(*) FROM pending_deltas WHERE entity_id = ? AND field = 'title'`, task.ID,
	).Scan(&titlePending); err != nil {
		t.Fatalf("query pending_deltas: %v", err)
	}
	if titlePending != 1 {
		t.Fatalf("expected 1 coalesced pending delta for title, got %d", titlePending)
	}
}

func TestRecurringTaskCompletionDeterminism(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	engA := openTestEngine(t, "clientaa", now)
	engB := openTestEngine(t, "clientbb", now)

	seriesID := "019b0e50-1000-7000-8000-000000000010"
	rrule := "FREQ=WEEKLY;INTERVAL=1;BYDAY=MO"
	mode := "SCHEDULE"
	due := "2026-12-14"
	occKey := "2026-12-14"
	instID, err := protocol.RecurringTaskInstanceID(seriesID, occKey)
	if err != nil {
		t.Fatalf("RecurringTaskInstanceID: %v", err)
	}

	// Seed identical template & first instance on both offline engines via remote changes
	seed := []protocol.Change{
		{EntityType: protocol.EntityTask, EntityID: seriesID, Field: "title", Value: json.RawMessage(`"Weekly report"`), HLC: "2026-12-01T08:00:00.000Z-0000-seednode"},
		{EntityType: protocol.EntityTask, EntityID: seriesID, Field: "is_template", Value: json.RawMessage(`true`), HLC: "2026-12-01T08:00:00.001Z-0000-seednode"},
		{EntityType: protocol.EntityTask, EntityID: seriesID, Field: "rrule", Value: json.RawMessage(`"` + rrule + `"`), HLC: "2026-12-01T08:00:00.002Z-0000-seednode"},
		{EntityType: protocol.EntityTask, EntityID: seriesID, Field: "rrule_mode", Value: json.RawMessage(`"` + mode + `"`), HLC: "2026-12-01T08:00:00.003Z-0000-seednode"},
		{EntityType: protocol.EntityTask, EntityID: instID, Field: "title", Value: json.RawMessage(`"Weekly report"`), HLC: "2026-12-01T08:00:00.004Z-0000-seednode"},
		{EntityType: protocol.EntityTask, EntityID: instID, Field: "due_date", Value: json.RawMessage(`"` + due + `"`), HLC: "2026-12-01T08:00:00.005Z-0000-seednode"},
		{EntityType: protocol.EntityTask, EntityID: instID, Field: "series_id", Value: json.RawMessage(`"` + seriesID + `"`), HLC: "2026-12-01T08:00:00.006Z-0000-seednode"},
		{EntityType: protocol.EntityTask, EntityID: instID, Field: "occurrence_key", Value: json.RawMessage(`"` + occKey + `"`), HLC: "2026-12-01T08:00:00.007Z-0000-seednode"},
	}
	if _, err := engA.ApplyRemoteChanges(seed); err != nil {
		t.Fatalf("seed A: %v", err)
	}
	if _, err := engB.ApplyRemoteChanges(seed); err != nil {
		t.Fatalf("seed B: %v", err)
	}

	nextA, err := engA.CompleteTask(instID, now)
	if err != nil || nextA == nil {
		t.Fatalf("CompleteTask A: next=%v err=%v", nextA, err)
	}
	nextB, err := engB.CompleteTask(instID, now.Add(time.Minute))
	if err != nil || nextB == nil {
		t.Fatalf("CompleteTask B: next=%v err=%v", nextB, err)
	}

	if nextA.ID != nextB.ID {
		t.Fatalf("expected identical deterministic next instance ID, got %s vs %s", nextA.ID, nextB.ID)
	}
	if *nextA.DueDate != "2026-12-21" {
		t.Fatalf("expected next due date 2026-12-21, got %s", *nextA.DueDate)
	}
}

func TestDAGCycleBreakingCommutativity(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	c1 := protocol.Change{EntityType: protocol.EntityTask, EntityID: "t1", Field: "parent_id", Value: json.RawMessage(`"t2"`), HLC: "2026-12-12T10:00:00.000Z-0000-clientaa"}
	c2 := protocol.Change{EntityType: protocol.EntityTask, EntityID: "t2", Field: "parent_id", Value: json.RawMessage(`"t3"`), HLC: "2026-12-12T10:00:01.000Z-0000-clientbb"}
	c3 := protocol.Change{EntityType: protocol.EntityTask, EntityID: "t3", Field: "parent_id", Value: json.RawMessage(`"t1"`), HLC: "2026-12-12T10:00:02.000Z-0000-clientcc"}

	eng1 := openTestEngine(t, "node1111", now)
	if _, err := eng1.ApplyRemoteChanges([]protocol.Change{c1, c2, c3}); err != nil {
		t.Fatalf("apply order 1: %v", err)
	}

	eng2 := openTestEngine(t, "node2222", now)
	if _, err := eng2.ApplyRemoteChanges([]protocol.Change{c3, c1, c2}); err != nil {
		t.Fatalf("apply order 2: %v", err)
	}

	// Earliest HLC is c1 (t1 -> t2), so t1.parent_id must be broken to NULL in BOTH engines.
	for i, eng := range []*Engine{eng1, eng2} {
		t1, _ := eng.GetTask("t1")
		t2, _ := eng.GetTask("t2")
		t3, _ := eng.GetTask("t3")
		if t1.ParentID != nil {
			t.Fatalf("eng%d: expected t1.parent_id == nil, got %v", i+1, *t1.ParentID)
		}
		if t2.ParentID == nil || *t2.ParentID != "t3" {
			t.Fatalf("eng%d: expected t2.parent_id == t3, got %v", i+1, t2.ParentID)
		}
		if t3.ParentID == nil || *t3.ParentID != "t1" {
			t.Fatalf("eng%d: expected t3.parent_id == t1, got %v", i+1, t3.ParentID)
		}
	}
}

func TestExplicitTombstoneAndNotesConflictAndDrift(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	eng := openTestEngine(t, "clientaa", now)

	// Drift rejection leaves DB untouched
	_, err := eng.ApplyRemoteChanges([]protocol.Change{{
		EntityType: protocol.EntityTask,
		EntityID:   "t-drift",
		Field:      "title",
		Value:      json.RawMessage(`"future"`),
		HLC:        "2026-12-12T10:10:00.000Z-0000-clientbb",
	}})
	if !errors.Is(err, protocol.ErrClockDrift) {
		t.Fatalf("expected ErrClockDrift, got %v", err)
	}

	// Tombstone + newer non-_deleted edit must NOT resurrect
	_, err = eng.ApplyRemoteChanges([]protocol.Change{
		{EntityType: protocol.EntityTask, EntityID: "t1", Field: "title", Value: json.RawMessage(`"Initial"`), HLC: "2026-12-12T09:00:00.000Z-0000-clientbb"},
		{EntityType: protocol.EntityTask, EntityID: "t1", Field: "_deleted", Value: json.RawMessage(`true`), HLC: "2026-12-12T09:01:00.000Z-0000-clientbb"},
		{EntityType: protocol.EntityTask, EntityID: "t1", Field: "title", Value: json.RawMessage(`"Edited while deleted"`), HLC: "2026-12-12T09:02:00.000Z-0000-clientcc"},
	})
	if err != nil {
		t.Fatalf("apply tombstone: %v", err)
	}
	t1, _ := eng.GetTask("t1")
	if !t1.Deleted || t1.Title != "Edited while deleted" {
		t.Fatalf("expected deleted=true with updated title, got %+v", t1)
	}

	// Explicit _deleted: false resurrects
	_, err = eng.ApplyRemoteChanges([]protocol.Change{
		{EntityType: protocol.EntityTask, EntityID: "t1", Field: "_deleted", Value: json.RawMessage(`false`), HLC: "2026-12-12T09:03:00.000Z-0000-clientcc"},
	})
	if err != nil {
		t.Fatalf("apply explicit restore: %v", err)
	}
	t1, _ = eng.GetTask("t1")
	if t1.Deleted {
		t.Fatalf("expected explicit resurrection to clear deleted flag")
	}

	// Notes conflict copy preservation
	longA := "This is a detailed note from client B with more than twenty characters."
	longB := "This is a competing detailed note from client C with more than twenty characters."
	res, err := eng.ApplyRemoteChanges([]protocol.Change{
		{EntityType: protocol.EntityTask, EntityID: "t1", Field: "notes", Value: json.RawMessage(`"` + longA + `"`), HLC: "2026-12-12T09:04:00.000Z-0000-clientbb"},
		{EntityType: protocol.EntityTask, EntityID: "t1", Field: "notes", Value: json.RawMessage(`"` + longB + `"`), HLC: "2026-12-12T09:05:00.000Z-0000-clientcc"},
	})
	if err != nil {
		t.Fatalf("apply notes conflict: %v", err)
	}
	if res.ConflictsStored != 1 {
		t.Fatalf("expected 1 stored conflict copy, got %d", res.ConflictsStored)
	}
	conflicts, err := eng.GetUnresolvedConflicts("t1")
	if err != nil || len(conflicts) != 1 || conflicts[0].LosingValue != longA {
		t.Fatalf("unexpected conflicts: %+v err=%v", conflicts, err)
	}
}

func TestEventsTimeBlocksAndICSIsolation(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	eng := openTestEngine(t, "clientaa", now)

	task, err := eng.CreateTask(Task{Title: "Write protocol spec", DueDate: strPtr("2026-12-15")})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	_, err = eng.CreateTimeBlock(TimeBlock{
		TaskID:  task.ID,
		StartAt: "2026-12-14T14:00:00Z",
		EndAt:   "2026-12-14T16:00:00Z",
	})
	if err != nil {
		t.Fatalf("CreateTimeBlock: %v", err)
	}

	rrule := "FREQ=WEEKLY;INTERVAL=1;BYDAY=MO"
	_, err = eng.CreateEvent(Event{
		Title:    "Team Sync",
		StartAt:  "2026-12-07T09:00:00Z",
		EndAt:    "2026-12-07T10:00:00Z",
		RRule:    &rrule,
		Exdates:  []string{"2026-12-21T09:00:00Z"},
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}

	sub, err := eng.CreateCalendarSubscription(CalendarSubscription{
		Title:   "F1 Schedule",
		URL:     "https://example.com/f1.ics",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateCalendarSubscription: %v", err)
	}

	pendingBefore, _ := eng.PendingDeltaCount()
	icsData := strings.NewReader("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:f1-2026-abu\r\nDTSTART:20261215T130000Z\r\nDTEND:20261215T150000Z\r\nSUMMARY:Abu Dhabi GP\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	parsedEvents, err := ParseICS(icsData, sub.ID,
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
		now,
	)
	if err != nil || len(parsedEvents) != 1 {
		t.Fatalf("ParseICS: len=%d err=%v", len(parsedEvents), err)
	}
	if err := eng.ReplaceSubscriptionCache(sub.ID, parsedEvents); err != nil {
		t.Fatalf("ReplaceSubscriptionCache: %v", err)
	}
	pendingAfter, _ := eng.PendingDeltaCount()
	if pendingBefore != pendingAfter {
		t.Fatalf("ICS cache write mutated pending_deltas: %d -> %d", pendingBefore, pendingAfter)
	}

	calRange, err := eng.GetCalendarRange(
		time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("GetCalendarRange: %v", err)
	}
	// 2026-12-14 occurs, 2026-12-21 is in Exdates -> 1 event occurrence
	if len(calRange.Events) != 1 || calRange.Events[0].StartAt != "2026-12-14T09:00:00Z" {
		t.Fatalf("unexpected expanded events: %+v", calRange.Events)
	}
	if len(calRange.TimeBlocks) != 1 || calRange.TimeBlocks[0].TaskTitle != "Write protocol spec" {
		t.Fatalf("unexpected time_blocks: %+v", calRange.TimeBlocks)
	}
	if len(calRange.DueTasks) != 1 || calRange.DueTasks[0].ID != task.ID {
		t.Fatalf("unexpected due_tasks: %+v", calRange.DueTasks)
	}
	if len(calRange.SubscriptionEvents) != 1 || calRange.SubscriptionEvents[0].Title != "Abu Dhabi GP" {
		t.Fatalf("unexpected subscription events: %+v", calRange.SubscriptionEvents)
	}
}

func TestDesktopEngineHelpers(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	eng := openTestEngine(t, "clientaa", now)

	// CreateRecurringTask (SCHEDULE)
	rrule := "FREQ=DAILY;INTERVAL=1"
	mode := "SCHEDULE"
	tmpl, first, err := eng.CreateRecurringTask(Task{
		Title:     "Daily standup",
		RRule:     &rrule,
		RRuleMode: &mode,
	}, "2026-12-12")
	if err != nil {
		t.Fatalf("CreateRecurringTask: %v", err)
	}
	if !tmpl.IsTemplate || first.IsTemplate || first.SeriesID == nil || *first.SeriesID != tmpl.ID {
		t.Fatalf("unexpected recurring pair: tmpl=%+v first=%+v", tmpl, first)
	}

	// Regular tasks + SearchTasks + ReorderTaskSortKey
	t2, err := eng.CreateTask(Task{Title: "Review PR #42", Notes: "Focus on sync state machine", SortKey: "a1"})
	if err != nil {
		t.Fatalf("CreateTask t2: %v", err)
	}
	newKey, err := eng.ReorderTaskSortKey(t2.ID, "", first.SortKey)
	if err != nil {
		t.Fatalf("ReorderTaskSortKey: %v", err)
	}
	if !(newKey < first.SortKey) {
		t.Fatalf("expected reordered key %q < %q", newKey, first.SortKey)
	}

	active, err := eng.GetAllActiveTasks()
	if err != nil || len(active) != 2 || active[0].ID != t2.ID {
		t.Fatalf("GetAllActiveTasks mismatch: %+v err=%v", active, err)
	}
	found, err := eng.SearchTasks("state machine")
	if err != nil || len(found) != 1 || found[0].ID != t2.ID {
		t.Fatalf("SearchTasks mismatch: %+v err=%v", found, err)
	}

	// Tags & GetTasksByTag
	tag, err := eng.CreateTag(Tag{Name: "backend"})
	if err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	if _, err := eng.AddTaskTag(t2.ID, tag.ID); err != nil {
		t.Fatalf("AddTaskTag: %v", err)
	}
	tags, err := eng.ListTags()
	if err != nil || len(tags) != 1 || tags[0].ID != tag.ID {
		t.Fatalf("ListTags mismatch: %+v err=%v", tags, err)
	}
	byTag, err := eng.GetTasksByTag(tag.ID)
	if err != nil || len(byTag) != 1 || byTag[0].ID != t2.ID {
		t.Fatalf("GetTasksByTag mismatch: %+v err=%v", byTag, err)
	}

	// Complete task & GetCompletedTasks
	if _, err := eng.CompleteTask(t2.ID, now); err != nil {
		t.Fatalf("CompleteTask: %v", err)
	}
	doneList, err := eng.GetCompletedTasks(50)
	if err != nil || len(doneList) != 1 || doneList[0].ID != t2.ID {
		t.Fatalf("GetCompletedTasks mismatch: %+v err=%v", doneList, err)
	}

	// UpdateEntityFields, TimeBlocks, Subscriptions, and GetAllUnresolvedConflicts
	if err := eng.UpdateEntityFields(protocol.EntityTag, tag.ID, map[string]any{"name": "core-backend"}); err != nil {
		t.Fatalf("UpdateEntityFields: %v", err)
	}
	if _, err := eng.CreateTimeBlock(TimeBlock{TaskID: first.ID, StartAt: "2026-12-12T14:00:00Z", EndAt: "2026-12-12T15:00:00Z"}); err != nil {
		t.Fatalf("CreateTimeBlock: %v", err)
	}
	blocks, err := eng.GetTimeBlocksForTask(first.ID)
	if err != nil || len(blocks) != 1 {
		t.Fatalf("GetTimeBlocksForTask mismatch: %+v err=%v", blocks, err)
	}
	if _, err := eng.CreateCalendarSubscription(CalendarSubscription{Title: "Holidays", URL: "https://example.com/hol.ics", Enabled: true}); err != nil {
		t.Fatalf("CreateCalendarSubscription: %v", err)
	}
	subs, err := eng.ListCalendarSubscriptions()
	if err != nil || len(subs) != 1 {
		t.Fatalf("ListCalendarSubscriptions mismatch: %+v err=%v", subs, err)
	}

	allConflicts, err := eng.GetAllUnresolvedConflicts()
	if err != nil || len(allConflicts) != 0 {
		t.Fatalf("GetAllUnresolvedConflicts mismatch: %+v err=%v", allConflicts, err)
	}
}

func TestRecurringEventExcludeAndRestoreOccurrence(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	eng := openTestEngine(t, "clientex", now)

	rrule := "FREQ=WEEKLY;INTERVAL=1"
	ev, err := eng.CreateEvent(Event{
		Title:   "Weekly Sync",
		StartAt: "2026-12-14T10:00:00Z",
		EndAt:   "2026-12-14T11:00:00Z",
		RRule:   &rrule,
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}

	if err := eng.ExcludeEventOccurrence(ev.ID, "2026-12-21T10:00:00Z"); err != nil {
		t.Fatalf("ExcludeEventOccurrence: %v", err)
	}

	cal, err := eng.GetCalendarRange(
		time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("GetCalendarRange: %v", err)
	}
	if len(cal.Events) != 2 {
		t.Fatalf("expected 2 occurrences after excluding 12-21, got %+v", cal.Events)
	}
	for _, occ := range cal.Events {
		if occ.StartAt == "2026-12-21T10:00:00Z" {
			t.Fatalf("excluded occurrence still present: %+v", occ)
		}
	}

	if err := eng.RestoreEventOccurrence(ev.ID, "2026-12-21T10:00:00Z"); err != nil {
		t.Fatalf("RestoreEventOccurrence: %v", err)
	}
	calAfter, err := eng.GetCalendarRange(
		time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("GetCalendarRange after restore: %v", err)
	}
	if len(calAfter.Events) != 3 {
		t.Fatalf("expected 3 occurrences after restore, got %+v", calAfter.Events)
	}
}

func TestRecurringEventExceptionMovedAcrossDays(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	eng := openTestEngine(t, "clientmv", now)

	rrule := "FREQ=WEEKLY;INTERVAL=1"
	tmpl, err := eng.CreateEvent(Event{
		Title:   "Design Review",
		StartAt: "2026-12-14T10:00:00Z", // Monday
		EndAt:   "2026-12-14T11:00:00Z",
		RRule:   &rrule,
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}

	origStart := "2026-12-14T10:00:00Z"
	ex1, err := eng.CreateOrUpdateEventException(tmpl.ID, origStart, Event{
		Title:   "Design Review (Moved to Wed)",
		StartAt: "2026-12-16T15:00:00Z", // Wednesday
		EndAt:   "2026-12-16T16:30:00Z",
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateEventException 1: %v", err)
	}

	// Monday's 1-day range should have 0 occurrences (moved away, no phantom!)
	monRange, err := eng.GetCalendarRange(
		time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("GetCalendarRange Monday: %v", err)
	}
	if len(monRange.Events) != 0 {
		t.Fatalf("expected 0 occurrences on Monday after move, got %+v", monRange.Events)
	}

	// Wednesday's 1-day range should include the moved exception
	wedRange, err := eng.GetCalendarRange(
		time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("GetCalendarRange Wednesday: %v", err)
	}
	if len(wedRange.Events) != 1 {
		t.Fatalf("expected 1 moved occurrence on Wednesday, got %+v", wedRange.Events)
	}
	got := wedRange.Events[0]
	if got.EventID != ex1.ID || got.SeriesID == nil || *got.SeriesID != tmpl.ID || got.OriginalStartAt != origStart || got.Title != "Design Review (Moved to Wed)" {
		t.Fatalf("unexpected moved exception occurrence: %+v", got)
	}

	// Updating the same (seriesID, originalStartAt) reuses ex1.ID without creating duplicates
	ex2, err := eng.CreateOrUpdateEventException(tmpl.ID, origStart, Event{
		Title:   "Design Review (Wed Extended)",
		StartAt: "2026-12-16T15:00:00Z",
		EndAt:   "2026-12-16T17:00:00Z",
	})
	if err != nil {
		t.Fatalf("CreateOrUpdateEventException 2: %v", err)
	}
	if ex2.ID != ex1.ID {
		t.Fatalf("expected exception ID reuse %s, got %s", ex1.ID, ex2.ID)
	}
}

func TestMyDayAndTodaySuggestionsPartition(t *testing.T) {
	today := "2026-12-14"
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	eng := openTestEngine(t, "clientday", now)

	tToday, err := eng.CreateTask(Task{Title: "Due Today", DueDate: strPtr(today)})
	if err != nil {
		t.Fatalf("CreateTask today: %v", err)
	}
	tOverdue, err := eng.CreateTask(Task{Title: "Past Deadline", DueDate: strPtr("2026-12-10")})
	if err != nil {
		t.Fatalf("CreateTask overdue: %v", err)
	}
	tNoDate, err := eng.CreateTask(Task{Title: "Someday Idea"})
	if err != nil {
		t.Fatalf("CreateTask nodate: %v", err)
	}
	tFuture, err := eng.CreateTask(Task{Title: "Next Week Demo", DueDate: strPtr("2026-12-20")})
	if err != nil {
		t.Fatalf("CreateTask future: %v", err)
	}

	myDay, err := eng.GetMyDayTasks(today)
	if err != nil || len(myDay) != 1 || myDay[0].ID != tToday.ID {
		t.Fatalf("expected only Due Today in MyDay initially, got %+v err=%v", myDay, err)
	}

	sugg, err := eng.GetTodaySuggestions(today)
	if err != nil {
		t.Fatalf("GetTodaySuggestions: %v", err)
	}
	if len(sugg.Overdue) != 1 || sugg.Overdue[0].ID != tOverdue.ID {
		t.Fatalf("expected 1 overdue suggestion, got %+v", sugg.Overdue)
	}
	if len(sugg.NoDate) != 1 || sugg.NoDate[0].ID != tNoDate.ID {
		t.Fatalf("expected 1 no-date suggestion, got %+v", sugg.NoDate)
	}
	if len(sugg.Upcoming) != 1 || sugg.Upcoming[0].ID != tFuture.ID {
		t.Fatalf("expected 1 upcoming suggestion, got %+v", sugg.Upcoming)
	}

	// Add overdue, no-date, and future tasks to today; original DueDates stay untouched.
	for _, id := range []string{tOverdue.ID, tNoDate.ID, tFuture.ID} {
		if err := eng.AddTaskToToday(id, today); err != nil {
			t.Fatalf("AddTaskToToday %s: %v", id, err)
		}
	}

	myDayAfter, err := eng.GetMyDayTasks(today)
	if err != nil || len(myDayAfter) != 4 {
		t.Fatalf("expected all 4 tasks in MyDay, got %d err=%v", len(myDayAfter), err)
	}
	suggEmpty, err := eng.GetTodaySuggestions(today)
	if err != nil || len(suggEmpty.Overdue) != 0 || len(suggEmpty.NoDate) != 0 || len(suggEmpty.Upcoming) != 0 {
		t.Fatalf("expected empty suggestions after adding all, got %+v err=%v", suggEmpty, err)
	}

	// Remove future task from Today -> returns to Upcoming with DueDate intact
	if err := eng.RemoveTaskFromToday(tFuture.ID); err != nil {
		t.Fatalf("RemoveTaskFromToday: %v", err)
	}
	gotFuture, err := eng.GetTask(tFuture.ID)
	if err != nil || gotFuture.StartDate != nil || gotFuture.DueDate == nil || *gotFuture.DueDate != "2026-12-20" {
		t.Fatalf("expected StartDate cleared and DueDate preserved on tFuture, got %+v err=%v", gotFuture, err)
	}
	suggFinal, err := eng.GetTodaySuggestions(today)
	if err != nil || len(suggFinal.Upcoming) != 1 || suggFinal.Upcoming[0].ID != tFuture.ID {
		t.Fatalf("expected future task back in Upcoming suggestions, got %+v err=%v", suggFinal, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestRefreshSubscriptionKeepsPastAndAllDayHolidays(t *testing.T) {
	now := time.Date(2026, 12, 12, 6, 0, 0, 0, time.UTC)
	eng := openTestEngine(t, "clientics", now)

	sub, err := eng.CreateCalendarSubscription(CalendarSubscription{
		Title:   "中国节假日",
		URL:     "webcal://holidays.example.test/zh-cn.ics",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateCalendarSubscription: %v", err)
	}

	holidayICS := strings.Join([]string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"BEGIN:VEVENT",
		"UID:hol-newyear-rrule",
		"DTSTART;VALUE=DATE:20240101",
		"RRULE:FREQ=YEARLY",
		"EXDATE;VALUE=DATE:20250101",
		"SUMMARY:元旦",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:hol-qingming",
		"DTSTART:20260405",
		"DTEND:20260405",
		"SUMMARY:清明节\\, 踏青",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:hol-labor",
		"DTSTART;VALUE=DATE:20260501",
		"SUMMARY:劳动节",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:hol-national",
		"DTSTART;VALUE=DATE:20261001",
		"DTEND;VALUE=DATE:20261008",
		"SUMMARY:国庆节放假",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:hol-tomorrow",
		"DTSTART;VALUE=DATE:20261213",
		"DTEND;VALUE=DATE:20261214",
		"SUMMARY:国家公祭日",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:hol-spring",
		"DTSTART;VALUE=DATE:20270206",
		"DTEND;VALUE=DATE:20270213",
		"SUMMARY:春节",
		"END:VEVENT",
		"END:VCALENDAR",
		"",
	}, "\r\n")

	var fetchedURL string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			fetchedURL = r.URL.String()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(holidayICS)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	if err := eng.RefreshSubscription(context.Background(), sub.ID, client); err != nil {
		t.Fatalf("RefreshSubscription: %v", err)
	}
	if fetchedURL != "https://holidays.example.test/zh-cn.ics" {
		t.Fatalf("expected webcal normalized to https, got %q", fetchedURL)
	}

	// April 2026: bare 8-digit DTSTART + inclusive DTEND normalized to half-open [04-05, 04-06) + unescaped comma
	apr, err := eng.GetCalendarRange(
		time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
	)
	if err != nil || len(apr.SubscriptionEvents) != 1 {
		t.Fatalf("April 2026 mismatch: %+v err=%v", apr, err)
	}
	qm := apr.SubscriptionEvents[0]
	if !qm.IsAllDay || qm.StartAt != "2026-04-05" || qm.EndAt != "2026-04-06" || qm.Title != "清明节, 踏青" {
		t.Fatalf("unexpected Qingming event: %+v", qm)
	}

	// May 2026: missing DTEND defaults to [05-01, 05-02)
	may, err := eng.GetCalendarRange(
		time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
	)
	if err != nil || len(may.SubscriptionEvents) != 1 || may.SubscriptionEvents[0].EndAt != "2026-05-02" || may.SubscriptionEvents[0].Title != "劳动节" {
		t.Fatalf("May 2026 mismatch: %+v err=%v", may, err)
	}

	// October 2026 (> 60 days in past relative to 2026-12-12)
	oct, err := eng.GetCalendarRange(
		time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
	)
	if err != nil || len(oct.SubscriptionEvents) != 1 || oct.SubscriptionEvents[0].Title != "国庆节放假" {
		t.Fatalf("October 2026 mismatch: %+v err=%v", oct, err)
	}

	// Recurring YEARLY holiday in past years (2024, 2026), excluded in 2025 via EXDATE, and present in 2027
	jan2024, _ := eng.GetCalendarRange(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC))
	jan2025, _ := eng.GetCalendarRange(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC))
	jan2026, _ := eng.GetCalendarRange(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	jan2027, _ := eng.GetCalendarRange(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC))
	if len(jan2024.SubscriptionEvents) != 1 || len(jan2026.SubscriptionEvents) != 1 || len(jan2027.SubscriptionEvents) != 1 {
		t.Fatalf("expected RRULE New Year in 2024/2026/2027: 24=%d 26=%d 27=%d",
			len(jan2024.SubscriptionEvents), len(jan2026.SubscriptionEvents), len(jan2027.SubscriptionEvents))
	}
	if len(jan2025.SubscriptionEvents) != 0 {
		t.Fatalf("expected EXDATE to exclude 2025-01-01, got %+v", jan2025.SubscriptionEvents)
	}

	// Strict half-open check: Today [2026-12-12, 2026-12-13) must NOT leak tomorrow's (2026-12-13) all-day holiday
	todayCal, err := eng.GetCalendarRange(
		time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC),
	)
	if err != nil || len(todayCal.SubscriptionEvents) != 0 {
		t.Fatalf("tomorrow all-day event leaked into today range: %+v err=%v", todayCal, err)
	}

	// Future Feb 2027 holiday
	feb2027, err := eng.GetCalendarRange(
		time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC),
	)
	if err != nil || len(feb2027.SubscriptionEvents) != 1 || feb2027.SubscriptionEvents[0].Title != "春节" {
		t.Fatalf("Feb 2027 mismatch: %+v err=%v", feb2027, err)
	}

	// Ensure zero sync_clocks leaked
	var clockCount int
	if err := eng.db.QueryRow(`SELECT COUNT(*) FROM sync_clocks WHERE entity_type = 'subscription_events_cache'`).Scan(&clockCount); err != nil {
		t.Fatalf("query sync_clocks: %v", err)
	}
	if clockCount != 0 {
		t.Fatalf("expected 0 sync_clocks for subscription cache, got %d", clockCount)
	}
}

func TestTaskDependenciesBlockingAndCycleBreaking(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	eng, err := Open(":memory:", Options{ClientID: "depnode1", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer eng.Close()

	openMouth, err := eng.CreateTask(Task{Title: "张嘴"})
	if err != nil {
		t.Fatalf("CreateTask openMouth: %v", err)
	}
	eatFood, err := eng.CreateTask(Task{Title: "吃饭"})
	if err != nil {
		t.Fatalf("CreateTask eatFood: %v", err)
	}

	// Self-dependency rejected
	if _, err := eng.AddTaskDependency(eatFood.ID, eatFood.ID); err == nil {
		t.Fatalf("expected self dependency rejected")
	}

	// eatFood depends on openMouth
	if _, err := eng.AddTaskDependency(eatFood.ID, openMouth.ID); err != nil {
		t.Fatalf("AddTaskDependency: %v", err)
	}

	// Reverse edge creates cycle -> rejected locally
	if _, err := eng.AddTaskDependency(openMouth.ID, eatFood.ID); err == nil {
		t.Fatalf("expected cycle dependency rejected locally")
	}

	// Completing eatFood before openMouth must fail with *BlockedError
	if _, err := eng.CompleteTask(eatFood.ID, now); err == nil {
		t.Fatalf("expected CompleteTask on blocked task to fail")
	} else if be, ok := AsBlockedError(err); !ok || len(be.Blockers) != 1 || be.Blockers[0].ID != openMouth.ID {
		t.Fatalf("expected BlockedError referencing 张嘴, got %T: %v", err, err)
	}

	// Completing openMouth unblocks eatFood
	if _, err := eng.CompleteTask(openMouth.ID, now); err != nil {
		t.Fatalf("CompleteTask openMouth: %v", err)
	}
	if _, err := eng.CompleteTask(eatFood.ID, now); err != nil {
		t.Fatalf("CompleteTask eatFood after unblock: %v", err)
	}

	// Remote concurrent dependency cycle deterministic breaking (earliest edge disabled without mutating sync_clocks)
	taskA, _ := eng.CreateTask(Task{Title: "Remote A"})
	taskB, _ := eng.CreateTask(Task{Title: "Remote B"})
	edgeAB := protocol.TaskDependencyID(taskA.ID, taskB.ID)
	edgeBA := protocol.TaskDependencyID(taskB.ID, taskA.ID)
	_, err = eng.ApplyRemoteChanges([]protocol.Change{
		{EntityType: protocol.EntityTaskDependency, EntityID: edgeAB, Field: "task_id", Value: json.RawMessage(`"` + taskA.ID + `"`), HLC: "2026-12-14T09:01:00.000Z-0000-nodeaaaa"},
		{EntityType: protocol.EntityTaskDependency, EntityID: edgeAB, Field: "depends_on_id", Value: json.RawMessage(`"` + taskB.ID + `"`), HLC: "2026-12-14T09:01:00.000Z-0000-nodeaaaa"},
		{EntityType: protocol.EntityTaskDependency, EntityID: edgeAB, Field: protocol.FieldDeleted, Value: json.RawMessage(`false`), HLC: "2026-12-14T09:01:00.000Z-0000-nodeaaaa"},
		{EntityType: protocol.EntityTaskDependency, EntityID: edgeBA, Field: "task_id", Value: json.RawMessage(`"` + taskB.ID + `"`), HLC: "2026-12-14T09:02:00.000Z-0000-nodebbbb"},
		{EntityType: protocol.EntityTaskDependency, EntityID: edgeBA, Field: "depends_on_id", Value: json.RawMessage(`"` + taskA.ID + `"`), HLC: "2026-12-14T09:02:00.000Z-0000-nodebbbb"},
		{EntityType: protocol.EntityTaskDependency, EntityID: edgeBA, Field: protocol.FieldDeleted, Value: json.RawMessage(`false`), HLC: "2026-12-14T09:02:00.000Z-0000-nodebbbb"},
	})
	if err != nil {
		t.Fatalf("ApplyRemoteChanges concurrent cycle: %v", err)
	}
	deps, err := eng.GetAllTaskDependencies()
	if err != nil {
		t.Fatalf("GetAllTaskDependencies: %v", err)
	}
	var abAlive, baAlive bool
	for _, d := range deps {
		if d.ID == edgeAB {
			abAlive = true
		}
		if d.ID == edgeBA {
			baAlive = true
		}
	}
	if abAlive || !baAlive {
		t.Fatalf("expected earliest cycle edge AB disabled and later edge BA preserved: abAlive=%v baAlive=%v", abAlive, baAlive)
	}
}

func TestSequentialSubtasksAndParentCascadeCompletion(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	eng, err := Open(":memory:", Options{ClientID: "seqnode1", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer eng.Close()

	workList, err := eng.CreateList(List{Title: "工作"})
	if err != nil {
		t.Fatalf("CreateList work: %v", err)
	}
	lifeList, err := eng.CreateList(List{Title: "生活"})
	if err != nil {
		t.Fatalf("CreateList life: %v", err)
	}

	parent, err := eng.CreateTask(Task{Title: "吃晚饭", ListID: &workList.ID})
	if err != nil {
		t.Fatalf("CreateTask parent: %v", err)
	}
	// Subtasks inherit parent's list_id and auto-append sort_keys
	c1, err := eng.CreateTask(Task{Title: "洗手", ParentID: &parent.ID})
	if err != nil {
		t.Fatalf("CreateTask c1: %v", err)
	}
	c2, err := eng.CreateTask(Task{Title: "张嘴", ParentID: &parent.ID})
	if err != nil {
		t.Fatalf("CreateTask c2: %v", err)
	}
	c3, err := eng.CreateTask(Task{Title: "吃饭", ParentID: &parent.ID})
	if err != nil {
		t.Fatalf("CreateTask c3: %v", err)
	}
	grandchild, err := eng.CreateTask(Task{Title: "咀嚼", ParentID: &c3.ID})
	if err != nil {
		t.Fatalf("CreateTask grandchild: %v", err)
	}

	if c1.ListID == nil || *c1.ListID != workList.ID || grandchild.ListID == nil || *grandchild.ListID != workList.ID {
		t.Fatalf("expected subtasks to inherit parent list_id=%s, got c1=%v gc=%v", workList.ID, c1.ListID, grandchild.ListID)
	}
	if !(c1.SortKey < c2.SortKey && c2.SortKey < c3.SortKey) {
		t.Fatalf("expected ascending auto-appended sort_keys: %q < %q < %q", c1.SortKey, c2.SortKey, c3.SortKey)
	}

	// Moving parent list cascades to all descendants
	if err := eng.UpdateTaskFields(parent.ID, map[string]any{"list_id": lifeList.ID}); err != nil {
		t.Fatalf("UpdateTaskFields list_id: %v", err)
	}
	for _, id := range []string{c1.ID, c2.ID, c3.ID, grandchild.ID} {
		got, _ := eng.GetTask(id)
		if got.ListID == nil || *got.ListID != lifeList.ID {
			t.Fatalf("expected descendant %s moved to list %s, got %v", id, lifeList.ID, got.ListID)
		}
	}

	// Parent-child explicit dependency rejected
	if _, err := eng.AddTaskDependency(parent.ID, c1.ID); err == nil {
		t.Fatalf("expected parent->child dependency rejected")
	}
	if _, err := eng.AddTaskDependency(c1.ID, parent.ID); err == nil {
		t.Fatalf("expected child->parent dependency rejected")
	}

	// Enable sequential mode on parent: c1 -> c2 -> c3
	if err := eng.SetTaskSequential(parent.ID, true); err != nil {
		t.Fatalf("SetTaskSequential: %v", err)
	}
	if _, err := eng.CompleteTask(c2.ID, now); err == nil {
		t.Fatalf("expected c2 blocked by c1 in sequential mode")
	} else if be, ok := AsBlockedError(err); !ok || len(be.Blockers) != 1 || be.Blockers[0].ID != c1.ID {
		t.Fatalf("expected c2 blocked by 洗手, got %v", err)
	}

	// Subtask cannot depend on a top-level task (Rule 1: subtasks only depend on siblings under the same parent)
	inboxBlocker, err := eng.CreateTask(Task{Title: "买菜(收件箱)"})
	if err != nil {
		t.Fatalf("CreateTask inboxBlocker: %v", err)
	}
	if _, err := eng.AddTaskDependency(c2.ID, inboxBlocker.ID); err == nil {
		t.Fatalf("expected subtask->top-level dependency rejected")
	}
	// Grandchild cannot depend on uncle c1 (different parent_id)
	if _, err := eng.AddTaskDependency(grandchild.ID, c1.ID); err == nil {
		t.Fatalf("expected cross-parent subtask dependency rejected")
	}
	// Parent in lifeList cannot depend on top-level task in Inbox (Rule 2: same list/project only)
	if _, err := eng.AddTaskDependency(parent.ID, inboxBlocker.ID); err == nil {
		t.Fatalf("expected cross-list parent dependency rejected")
	}

	// Same-list top-level blocker on parent blocks parent cascade completion
	sameListBlocker, err := eng.CreateTask(Task{Title: "做完饭", ListID: &lifeList.ID})
	if err != nil {
		t.Fatalf("CreateTask sameListBlocker: %v", err)
	}
	if _, err := eng.AddTaskDependency(parent.ID, sameListBlocker.ID); err != nil {
		t.Fatalf("AddTaskDependency parent->sameListBlocker: %v", err)
	}
	if _, err := eng.CompleteTask(parent.ID, now); err == nil {
		t.Fatalf("expected parent cascade completion blocked by same-list top-level blocker")
	} else if be, ok := AsBlockedError(err); !ok || len(be.Blockers) != 1 || be.Blockers[0].ID != sameListBlocker.ID {
		t.Fatalf("expected parent blocked by 做完饭, got %v", err)
	}

	// Complete same-list blocker -> parent cascade completion now succeeds atomically for whole subtree
	if _, err := eng.CompleteTask(sameListBlocker.ID, now); err != nil {
		t.Fatalf("CompleteTask sameListBlocker: %v", err)
	}
	if _, err := eng.CompleteTask(parent.ID, now); err != nil {
		t.Fatalf("CompleteTask parent cascade: %v", err)
	}
	for _, id := range []string{parent.ID, c1.ID, c2.ID, c3.ID, grandchild.ID} {
		got, err := eng.GetTask(id)
		if err != nil || got.Status != "done" || got.CompletedAt == nil {
			t.Fatalf("expected %s cascaded to done with completed_at, got %+v err=%v", id, got, err)
		}
	}

	// Reopening parent does NOT reopen children
	if err := eng.UpdateTaskFields(parent.ID, map[string]any{"status": "todo", "completed_at": nil}); err != nil {
		t.Fatalf("reopen parent: %v", err)
	}
	gotParent, _ := eng.GetTask(parent.ID)
	gotC1, _ := eng.GetTask(c1.ID)
	if gotParent.Status != "todo" || gotC1.Status != "done" {
		t.Fatalf("expected only parent reopened (got parent=%s c1=%s)", gotParent.Status, gotC1.Status)
	}
}

func TestTaskDependencyScopeRulesAndAutoPruning(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	eng, err := Open(":memory:", Options{ClientID: "scopenode1", Now: func() time.Time { return now }})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer eng.Close()

	workList, _ := eng.CreateList(List{Title: "工作"})
	lifeList, _ := eng.CreateList(List{Title: "生活"})

	p1, _ := eng.CreateTask(Task{Title: "工作项目A", ListID: &workList.ID})
	p2, _ := eng.CreateTask(Task{Title: "工作项目B", ListID: &workList.ID})
	pLife, _ := eng.CreateTask(Task{Title: "生活项目C", ListID: &lifeList.ID})
	pInbox1, _ := eng.CreateTask(Task{Title: "收件箱任务1"})
	pInbox2, _ := eng.CreateTask(Task{Title: "收件箱任务2"})

	subA1, _ := eng.CreateTask(Task{Title: "A-子1", ParentID: &p1.ID})
	subA2, _ := eng.CreateTask(Task{Title: "A-子2", ParentID: &p1.ID})
	subB1, _ := eng.CreateTask(Task{Title: "B-子1", ParentID: &p2.ID})
	grandA1, _ := eng.CreateTask(Task{Title: "A-孙1", ParentID: &subA1.ID})
	grandA2, _ := eng.CreateTask(Task{Title: "A-孙2", ParentID: &subA1.ID})

	// Rule 1: Subtask prerequisites strictly limited to direct siblings under same parent
	if _, err := eng.AddTaskDependency(subA2.ID, subA1.ID); err != nil {
		t.Fatalf("expected same-parent sibling dep allowed: %v", err)
	}
	if _, err := eng.AddTaskDependency(grandA2.ID, grandA1.ID); err != nil {
		t.Fatalf("expected same-parent grandchild sibling dep allowed: %v", err)
	}
	for _, tc := range []struct {
		name string
		a, b string
	}{
		{"subtask->cousin", subA2.ID, subB1.ID},
		{"subtask->topLevelSameList", subA2.ID, p2.ID},
		{"subtask->grandchild", subA2.ID, grandA1.ID},
		{"grandchild->uncle", grandA1.ID, subA2.ID},
		{"topLevel->subtaskSameList", p2.ID, subA1.ID},
		{"topLevel->otherListTopLevel", p2.ID, pLife.ID},
		{"topLevel->inboxTopLevel", p2.ID, pInbox1.ID},
		{"inbox->listTopLevel", pInbox1.ID, p1.ID},
	} {
		if _, err := eng.AddTaskDependency(tc.a, tc.b); err == nil {
			t.Fatalf("%s: expected dependency rejected by scope rules", tc.name)
		}
	}

	// Rule 2: Top-level prerequisites allowed within same list or both in Inbox
	if _, err := eng.AddTaskDependency(p2.ID, p1.ID); err != nil {
		t.Fatalf("expected same-list top-level dep allowed: %v", err)
	}
	if _, err := eng.AddTaskDependency(pInbox2.ID, pInbox1.ID); err != nil {
		t.Fatalf("expected same-inbox top-level dep allowed: %v", err)
	}

	// Moving p1 to lifeList must prune p2->p1 (now cross-list), while PRESERVING subA2->subA1 & grandA2->grandA1!
	if err := eng.UpdateTaskFields(p1.ID, map[string]any{"list_id": lifeList.ID}); err != nil {
		t.Fatalf("move p1 to lifeList: %v", err)
	}
	if prereqs, _ := eng.GetTaskPrerequisites(p2.ID); len(prereqs) != 0 {
		t.Fatalf("expected cross-list edge p2->p1 auto-pruned, got %+v", prereqs)
	}
	if prereqs, _ := eng.GetTaskPrerequisites(subA2.ID); len(prereqs) != 1 || prereqs[0].ID != subA1.ID {
		t.Fatalf("expected internal sibling edge subA2->subA1 preserved after parent move, got %+v", prereqs)
	}
	if prereqs, _ := eng.GetTaskPrerequisites(grandA2.ID); len(prereqs) != 1 || prereqs[0].ID != grandA1.ID {
		t.Fatalf("expected internal grandchild edge grandA2->grandA1 preserved after parent move, got %+v", prereqs)
	}

	// Promoting subA2 to top-level (Shift+Tab / drag promote) must auto-prune subA2->subA1
	if err := eng.UpdateTaskFields(subA2.ID, map[string]any{"parent_id": nil}); err != nil {
		t.Fatalf("promote subA2: %v", err)
	}
	if prereqs, _ := eng.GetTaskPrerequisites(subA2.ID); len(prereqs) != 0 {
		t.Fatalf("expected promoted subtask edge subA2->subA1 auto-pruned, got %+v", prereqs)
	}

	// Indenting pInbox2 under pInbox1 (Tab) must auto-prune pInbox2->pInbox1
	if err := eng.UpdateTaskFields(pInbox2.ID, map[string]any{"parent_id": pInbox1.ID}); err != nil {
		t.Fatalf("indent pInbox2 under pInbox1: %v", err)
	}
	if prereqs, _ := eng.GetTaskPrerequisites(pInbox2.ID); len(prereqs) != 0 {
		t.Fatalf("expected indented task edge pInbox2->pInbox1 auto-pruned, got %+v", prereqs)
	}

	// Concurrent remote out-of-scope dependency edge must NOT block CompleteTask
	staleEdgeID := protocol.TaskDependencyID(p2.ID, pLife.ID)
	if _, err := eng.ApplyRemoteChanges([]protocol.Change{
		{EntityType: protocol.EntityTaskDependency, EntityID: staleEdgeID, Field: "task_id", Value: json.RawMessage(`"` + p2.ID + `"`), HLC: "2026-12-14T10:05:00.000Z-0000-nodezzzz"},
		{EntityType: protocol.EntityTaskDependency, EntityID: staleEdgeID, Field: "depends_on_id", Value: json.RawMessage(`"` + pLife.ID + `"`), HLC: "2026-12-14T10:05:00.000Z-0000-nodezzzz"},
		{EntityType: protocol.EntityTaskDependency, EntityID: staleEdgeID, Field: protocol.FieldDeleted, Value: json.RawMessage(`false`), HLC: "2026-12-14T10:05:00.000Z-0000-nodezzzz"},
	}); err != nil {
		t.Fatalf("ApplyRemoteChanges stale cross-list edge: %v", err)
	}
	if blockers, _ := eng.GetEffectiveBlockers(p2.ID); len(blockers) != 0 {
		t.Fatalf("expected out-of-scope remote edge ignored by GetEffectiveBlockers, got %+v", blockers)
	}
	if _, err := eng.CompleteTask(p2.ID, now); err != nil {
		t.Fatalf("expected CompleteTask(p2) not blocked by out-of-scope remote edge: %v", err)
	}
}

func strPtr(s string) *string { return &s }
