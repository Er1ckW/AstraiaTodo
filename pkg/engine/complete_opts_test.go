package engine

import (
	"path/filepath"
	"testing"
	"time"

	"astraia-todo/pkg/protocol"
)

func TestCompleteTaskWithOptionsAndListExtHelpers(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "engine_opts.db")
	eng, err := Open(dbPath, Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer eng.Close()

	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	// 1. UpdateListFields & List.Notes / List.DueDate helpers
	lst, err := eng.CreateList(List{Title: "路线图", Kind: "hybrid"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	if err := eng.UpdateListFields(lst.ID, map[string]any{
		protocol.ExtPrefix + ExtKeyListNotes:   "核心季度目标",
		protocol.ExtPrefix + ExtKeyListDueDate: "2026-12-31",
	}); err != nil {
		t.Fatalf("UpdateListFields: %v", err)
	}
	gotList, err := eng.GetList(lst.ID)
	if err != nil {
		t.Fatalf("GetList: %v", err)
	}
	if gotList.Notes() != "核心季度目标" || gotList.DueDate() != "2026-12-31" {
		t.Fatalf("unexpected list ext helpers: notes=%q due=%q", gotList.Notes(), gotList.DueDate())
	}

	// 2. CompleteTaskWithOptions(CascadeSubtasks: false) leaves subtasks unresolved
	p1, _ := eng.CreateTask(Task{Title: "Parent Only"})
	p1ID := p1.ID
	c1, _ := eng.CreateTask(Task{Title: "Child Stays Todo", ParentID: &p1ID})
	if _, err := eng.CompleteTaskWithOptions(p1.ID, now, CompleteTaskOptions{CascadeSubtasks: false}); err != nil {
		t.Fatalf("CompleteTaskWithOptions non-cascade: %v", err)
	}
	gotP1, _ := eng.GetTask(p1.ID)
	gotC1, _ := eng.GetTask(c1.ID)
	if gotP1.Status != "done" || gotC1.Status != "todo" {
		t.Fatalf("expected parent=done child=todo, got parent=%s child=%s", gotP1.Status, gotC1.Status)
	}

	// 3. CompleteTaskWithOptions(CascadeSubtasks: true) cascades to descendants
	p2, _ := eng.CreateTask(Task{Title: "Parent Cascade"})
	p2ID := p2.ID
	c2, _ := eng.CreateTask(Task{Title: "Child Cascaded", ParentID: &p2ID})
	if _, err := eng.CompleteTaskWithOptions(p2.ID, now, CompleteTaskOptions{CascadeSubtasks: true}); err != nil {
		t.Fatalf("CompleteTaskWithOptions cascade: %v", err)
	}
	gotP2, _ := eng.GetTask(p2.ID)
	gotC2, _ := eng.GetTask(c2.ID)
	if gotP2.Status != "done" || gotC2.Status != "done" {
		t.Fatalf("expected both done, got parent=%s child=%s", gotP2.Status, gotC2.Status)
	}

	// 4. GetAllTaskTagMap returns tags mapped by task ID
	tg, _ := eng.CreateTag(Tag{Name: "核心"})
	if _, err := eng.AddTaskTag(c1.ID, tg.ID); err != nil {
		t.Fatalf("AddTaskTag: %v", err)
	}
	tagMap, err := eng.GetAllTaskTagMap()
	if err != nil {
		t.Fatalf("GetAllTaskTagMap: %v", err)
	}
	if len(tagMap[c1.ID]) != 1 || tagMap[c1.ID][0].Name != "核心" {
		t.Fatalf("unexpected tagMap for c1: %+v", tagMap[c1.ID])
	}
}

func TestCustomPropertiesAndExtTombstone(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "custom_props.db")
	eng, err := Open(dbPath, Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer eng.Close()

	// Validate CustomPropertyExtKey rules
	if _, err := CustomPropertyExtKey("   "); err == nil {
		t.Fatalf("expected empty custom property name rejected")
	}
	dotKey, err := CustomPropertyExtKey("v1.0 状态")
	if err != nil {
		t.Fatalf("CustomPropertyExtKey dotKey: %v", err)
	}
	if dotKey != "prop.v1·0 状态" {
		t.Fatalf("expected dot replaced with middot, got %q", dotKey)
	}
	if err := protocol.ValidateExtField(protocol.ExtPrefix + dotKey); err != nil {
		t.Fatalf("ValidateExtField(%q): %v", dotKey, err)
	}
	zhKey, err := CustomPropertyExtKey("预计耗时")
	if err != nil || zhKey != "prop.预计耗时" {
		t.Fatalf("expected Chinese key prop.预计耗时, got %q err=%v", zhKey, err)
	}
	if err := protocol.ValidateExtField(protocol.ExtPrefix + zhKey); err != nil {
		t.Fatalf("ValidateExtField(%q): %v", zhKey, err)
	}

	// Task custom properties lifecycle (create empty, update, third-party separation, delete via nil tombstone)
	task, err := eng.CreateTask(Task{Title: "Custom Prop Task"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if err := eng.UpdateTaskFields(task.ID, map[string]any{
		protocol.ExtPrefix + zhKey:          "",
		protocol.ExtPrefix + dotKey:         "Alpha",
		protocol.ExtPrefix + "vendor.score": 42,
	}); err != nil {
		t.Fatalf("UpdateTaskFields create custom props: %v", err)
	}
	gotTask, _ := eng.GetTask(task.ID)
	props := gotTask.CustomProperties()
	if len(props) != 2 || props[0].Key != dotKey || props[0].Value != "Alpha" || props[1].Key != zhKey || props[1].Value != "" {
		t.Fatalf("unexpected sorted task CustomProperties: %+v", props)
	}
	if extra := gotTask.ThirdPartyExtKeys(); len(extra) != 1 || extra[0] != "vendor.score" {
		t.Fatalf("unexpected task ThirdPartyExtKeys: %+v", extra)
	}

	// Update 预计耗时 value & tombstone v1.0 状态 with nil (JSON null)
	if err := eng.UpdateTaskFields(task.ID, map[string]any{
		protocol.ExtPrefix + zhKey:  "2小时",
		protocol.ExtPrefix + dotKey: nil,
	}); err != nil {
		t.Fatalf("UpdateTaskFields update/tombstone: %v", err)
	}
	gotTask, _ = eng.GetTask(task.ID)
	props = gotTask.CustomProperties()
	if len(props) != 1 || props[0].Key != zhKey || props[0].Value != "2小时" {
		t.Fatalf("expected only 预计耗时=2小时 after tombstone, got %+v", props)
	}
	if extra := gotTask.ThirdPartyExtKeys(); len(extra) != 1 || extra[0] != "vendor.score" {
		t.Fatalf("unexpected task ThirdPartyExtKeys after tombstone: %+v", extra)
	}

	// List/Project custom properties lifecycle
	lst, err := eng.CreateList(List{Title: "项目页", Kind: "hybrid"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	if err := eng.UpdateListFields(lst.ID, map[string]any{
		protocol.ExtPrefix + ExtKeyListNotes: "项目说明",
		protocol.ExtPrefix + zhKey:           "3天",
		protocol.ExtPrefix + "vendor.flag":   true,
	}); err != nil {
		t.Fatalf("UpdateListFields: %v", err)
	}
	gotList, _ := eng.GetList(lst.ID)
	lProps := gotList.CustomProperties()
	if len(lProps) != 1 || lProps[0].Name != "预计耗时" || lProps[0].Value != "3天" {
		t.Fatalf("unexpected list CustomProperties: %+v", lProps)
	}
	if extra := gotList.ThirdPartyExtKeys(); len(extra) != 1 || extra[0] != "vendor.flag" {
		t.Fatalf("unexpected list ThirdPartyExtKeys: %+v", extra)
	}

	// Tombstone custom prop & third-party ext key via nil
	if err := eng.UpdateListFields(lst.ID, map[string]any{
		protocol.ExtPrefix + zhKey:         nil,
		protocol.ExtPrefix + "vendor.flag": nil,
	}); err != nil {
		t.Fatalf("UpdateListFields tombstone: %v", err)
	}
	gotList, _ = eng.GetList(lst.ID)
	if len(gotList.CustomProperties()) != 0 || len(gotList.ThirdPartyExtKeys()) != 0 {
		t.Fatalf("expected all tombstoned ext keys hidden, custom=%+v third=%+v", gotList.CustomProperties(), gotList.ThirdPartyExtKeys())
	}
}

func TestGetSubscriptionEventsInRangeIncludesDisabled(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sub_range.db")
	eng, err := Open(dbPath, Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer eng.Close()

	sub, err := eng.CreateCalendarSubscription(CalendarSubscription{
		Title:   "F1 公开赛程",
		URL:     "https://example.com/f1.ics",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateCalendarSubscription: %v", err)
	}
	err = eng.ReplaceSubscriptionCache(sub.ID, []CachedSubEvent{
		{
			SubscriptionID: sub.ID,
			UID:            "race-1",
			Title:          "F1 阿布扎比正赛",
			StartAt:        "2026-12-13T13:00:00Z",
			EndAt:          "2026-12-13T15:00:00Z",
			FetchedAt:      "2026-12-13T08:00:00Z",
		},
		{
			SubscriptionID: sub.ID,
			UID:            "holiday-1",
			Title:          "全天官方测试",
			IsAllDay:       true,
			StartAt:        "2026-12-14",
			EndAt:          "2026-12-15",
			FetchedAt:      "2026-12-13T08:00:00Z",
		},
	})
	if err != nil {
		t.Fatalf("ReplaceSubscriptionCache: %v", err)
	}

	rStart := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	rEnd := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

	// When enabled, both GetCalendarRange and GetSubscriptionEventsInRange see them
	calEnabled, err := eng.GetCalendarRange(rStart, rEnd)
	if err != nil || len(calEnabled.SubscriptionEvents) != 2 {
		t.Fatalf("expected 2 subscription events when enabled, got %+v err=%v", calEnabled, err)
	}

	// Disable subscription -> hidden from GetCalendarRange, still returned for solo inspection via GetSubscriptionEventsInRange
	if err := eng.UpdateEntityFields(protocol.EntityCalendarSubscription, sub.ID, map[string]any{"enabled": false}); err != nil {
		t.Fatalf("disable subscription: %v", err)
	}
	calDisabled, err := eng.GetCalendarRange(rStart, rEnd)
	if err != nil || len(calDisabled.SubscriptionEvents) != 0 {
		t.Fatalf("expected 0 subscription events in unified GetCalendarRange when disabled, got %+v err=%v", calDisabled, err)
	}
	soloEvents, err := eng.GetSubscriptionEventsInRange(sub.ID, rStart, rEnd)
	if err != nil || len(soloEvents) != 2 {
		t.Fatalf("expected 2 cached events from GetSubscriptionEventsInRange when disabled, got %+v err=%v", soloEvents, err)
	}
}
