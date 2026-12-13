package main

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	"github.com/egoist/mygo/ui"
)

func newTestApp(t *testing.T, now time.Time) *App {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := ClientConfig{
		DBPath: filepath.Join(dir, "client.db"),
		KeyID:  "k_2026_01",
		Theme:  "light",
	}
	eng, err := engine.Open(":memory:", engine.Options{
		ClientID:    "desktop1",
		ActiveKeyID: cfg.KeyID,
		Now:         func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close() })

	app := NewApp(eng, cfgPath, cfg, func() time.Time { return now })
	app.inlineAsync = true
	app.argonParams = &protocol.Argon2Params{Time: 1, MemoryKiB: 8 * 1024, Threads: 1}
	return app
}

func assertNoUntracked(t *testing.T, tt *ui.Tester) {
	t.Helper()
	var unexpected []string
	for _, entry := range tt.Untracked() {
		// MyGo v1.0.0-beta.11's internal command.Palette reads c.Theme().FontSize inside palette().
		if strings.Contains(entry, "/ui/command/command.go:") {
			continue
		}
		// MyGo v1.0.0-beta.11's internal mobile.Drawer reads c.Direction() during mount.
		if strings.Contains(entry, "/ui/mobile/bars.go:160") {
			continue
		}
		unexpected = append(unexpected, entry)
	}
	if len(unexpected) > 0 {
		t.Fatalf("unexpected untracked signal reads in UI: %v", unexpected)
	}
}

func TestDesktopTaskLifecycleAndRecurring(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Focus("新待办标题"); err != nil {
		t.Fatalf("focus quick add: %v", err)
	}
	tt.Type("Buy espresso beans")
	if err := tt.Click("添加"); err != nil {
		t.Fatalf("click 添加: %v", err)
	}
	tt.Frame()

	if !tt.HasText("Buy espresso beans") {
		t.Fatalf("expected created task in UI, got texts: %q", tt.Texts())
	}

	rrule := "FREQ=DAILY;INTERVAL=1"
	mode := "SCHEDULE"
	_, _, err := app.eng.CreateRecurringTask(engine.Task{
		Title:     "Daily standup",
		RRule:     &rrule,
		RRuleMode: &mode,
	}, "2026-12-14")
	if err != nil {
		t.Fatalf("CreateRecurringTask: %v", err)
	}
	app.RefreshAll()
	tt.Frame()

	if !tt.HasText("Daily standup") {
		t.Fatalf("expected Daily standup in UI")
	}
	if err := tt.Click("完成任务: Daily standup"); err != nil {
		t.Fatalf("click recurring checkbox: %v", err)
	}
	tt.Frame()

	active, err := app.eng.GetAllActiveTasks()
	if err != nil {
		t.Fatalf("GetAllActiveTasks: %v", err)
	}
	foundNext := false
	for _, item := range active {
		if item.Title == "Daily standup" && item.DueDate != nil && *item.DueDate == "2026-12-15" {
			foundNext = true
		}
	}
	if !foundNext {
		t.Fatalf("expected next recurring instance due 2026-12-15, active=%+v", active)
	}

	assertNoUntracked(t, tt)
}

func TestDesktopCalendarEventTimeBlockAndICSIsolation(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	_, err := app.eng.CreateTask(engine.Task{Title: "Write protocol spec"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Click("日程与时间块"); err != nil {
		t.Fatalf("click 日程与时间块: %v", err)
	}
	tt.Frame()

	if err := tt.Click("+ 新建日程"); err != nil {
		t.Fatalf("click + 新建日程: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("新建日程标题"); err != nil {
		t.Fatalf("focus event title: %v", err)
	}
	tt.Type("F1 Abu Dhabi GP")
	if err := tt.Click("创建日程"); err != nil {
		t.Fatalf("click 创建日程: %v", err)
	}
	tt.Frame()

	if !tt.HasText("F1 Abu Dhabi GP") {
		t.Fatalf("expected Event F1 Abu Dhabi GP in calendar UI")
	}

	if err := tt.Click("排期 Write protocol spec"); err != nil {
		t.Fatalf("click 排期 button: %v", err)
	}
	tt.Frame()
	if !tt.HasText("时间块 · 14:00–15:00") {
		t.Fatalf("expected time block card in calendar UI, texts=%q", tt.Texts())
	}

	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置: %v", err)
	}
	tt.Frame()
	if err := tt.Click("ICS 订阅"); err != nil {
		t.Fatalf("click ICS 订阅: %v", err)
	}
	tt.Frame()
	if err := tt.Click("加载示例 F1 & NBA 赛程缓存"); err != nil {
		t.Fatalf("click seed sample ICS: %v", err)
	}
	tt.Frame()
	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("return from settings: %v", err)
	}
	tt.Frame()

	if !tt.HasText("F1 大奖赛正赛") {
		t.Fatalf("expected cached ICS event in calendar UI")
	}

	var clockCount int
	if err := app.eng.DB().QueryRow(`SELECT COUNT(*) FROM sync_clocks WHERE entity_type = 'subscription_events_cache'`).Scan(&clockCount); err != nil {
		t.Fatalf("query sync_clocks: %v", err)
	}
	if clockCount != 0 {
		t.Fatalf("expected 0 sync_clocks for subscription_events_cache, got %d", clockCount)
	}

	if err := tt.Click("今日"); err != nil {
		t.Fatalf("click 今日: %v", err)
	}
	tt.Frame()
	todayTasks, _ := app.eng.GetTodayTasks(app.todayStr())
	for _, item := range todayTasks {
		if item.Title == "F1 Abu Dhabi GP" {
			t.Fatalf("Event leaked into Today tasks!")
		}
	}

	assertNoUntracked(t, tt)
}

func TestDesktopConflictResolutionUI(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	task, err := app.eng.CreateTask(engine.Task{Title: "Design Doc"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	noteA := "Laptop offline draft with more than twenty characters inside."
	noteB := "Phone offline draft with competing edits exceeding twenty chars."
	_, err = app.eng.ApplyRemoteChanges([]protocol.Change{
		{EntityType: protocol.EntityTask, EntityID: task.ID, Field: "notes", Value: json.RawMessage(`"` + noteA + `"`), HLC: "2026-12-14T09:01:00.000Z-0000-nodeaaaa"},
		{EntityType: protocol.EntityTask, EntityID: task.ID, Field: "notes", Value: json.RawMessage(`"` + noteB + `"`), HLC: "2026-12-14T09:02:00.000Z-0000-nodebbbb"},
	})
	if err != nil {
		t.Fatalf("ApplyRemoteChanges: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if app.conflictCount.Peek() != 1 {
		t.Fatalf("expected 1 conflict copy, got %d", app.conflictCount.Peek())
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置: %v", err)
	}
	tt.Frame()
	if err := tt.Click("冲突副本"); err != nil {
		t.Fatalf("click 冲突副本: %v", err)
	}
	tt.Frame()

	if !tt.HasText(noteA) || !tt.HasText(noteB) {
		t.Fatalf("expected both conflict note texts in dialog")
	}
	if err := tt.Click("追加合并两者"); err != nil {
		t.Fatalf("click 追加合并两者: %v", err)
	}
	tt.Frame()

	updated, err := app.eng.GetTask(task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if !strings.Contains(updated.Notes, noteA) || !strings.Contains(updated.Notes, noteB) {
		t.Fatalf("expected merged notes containing both versions, got %q", updated.Notes)
	}
	if app.conflictCount.Peek() != 0 {
		t.Fatalf("expected 0 unresolved conflicts, got %d", app.conflictCount.Peek())
	}

	assertNoUntracked(t, tt)
}

func TestDesktopNLPQuickAddAndAutoTags(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Focus("新待办标题"); err != nil {
		t.Fatalf("focus quick add: %v", err)
	}
	tt.Type("明天 14:30 提交周报 !高 #工作")
	tt.Frame()

	if !tt.HasText("日期 2026-12-15 14:30") || !tt.HasText("P3 高") || !tt.HasText("#工作") {
		t.Fatalf("expected live NLP preview pills, got texts: %q", tt.Texts())
	}

	if err := tt.Click("添加"); err != nil {
		t.Fatalf("click 添加: %v", err)
	}
	tt.Frame()

	active, err := app.eng.GetAllActiveTasks()
	if err != nil || len(active) != 1 {
		t.Fatalf("expected 1 active task, got %+v err=%v", active, err)
	}
	got := active[0]
	if got.Title != "提交周报" || got.Priority != 3 || got.DueDate == nil || *got.DueDate != "2026-12-15" || got.DueTime == nil || *got.DueTime != "14:30" {
		t.Fatalf("unexpected NLP task fields: %+v", got)
	}
	tags, err := app.eng.GetTagsForTask(got.ID)
	if err != nil || len(tags) != 1 || tags[0].Name != "工作" {
		t.Fatalf("expected auto-created #工作 tag attached, got %+v err=%v", tags, err)
	}

	assertNoUntracked(t, tt)
}

func TestDesktopCommandPalette(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()

	if !app.paletteState.Open.Peek() {
		t.Fatalf("expected command palette open after Cmd+K")
	}

	tt.Type("日程与时间块")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if app.navID.Peek() != "calendar" {
		t.Fatalf("expected navID=calendar after command palette selection, got %q", app.navID.Peek())
	}

	assertNoUntracked(t, tt)
}

func TestDesktopContextMenuAndUndoResurrection(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)
	due := "2026-12-14"
	task, err := app.eng.CreateTask(engine.Task{Title: "Context Menu Target", DueDate: &due})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.RightClick("Context Menu Target"); err != nil {
		t.Fatalf("RightClick task: %v", err)
	}
	tt.Frame()

	if err := tt.ChooseMenuItem("删除任务"); err != nil {
		t.Fatalf("ChooseMenuItem 删除任务: %v", err)
	}
	tt.Frame()

	deletedTask, err := app.eng.GetTask(task.ID)
	if err != nil || !deletedTask.Deleted {
		t.Fatalf("expected task soft-deleted after context menu delete, got %+v err=%v", deletedTask, err)
	}

	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click Undo toast button: %v", err)
	}
	tt.Frame()

	restoredTask, err := app.eng.GetTask(task.ID)
	if err != nil || restoredTask.Deleted {
		t.Fatalf("expected task restored via Undo toast, got %+v err=%v", restoredTask, err)
	}

	assertNoUntracked(t, tt)
}

func TestDesktopListReorderFractionalIndexing(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	due := "2026-12-14"
	t1, _ := app.eng.CreateTask(engine.Task{Title: "First", DueDate: &due, SortKey: "a0"})
	t2, _ := app.eng.CreateTask(engine.Task{Title: "Second", DueDate: &due, SortKey: "a1"})
	t3, _ := app.eng.CreateTask(engine.Task{Title: "Third", DueDate: &due, SortKey: "a2"})
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	app.ReorderVisibleTasks(nil, []int{2}, 0)
	tt.Frame()

	tasks := app.tasks.Peek()
	if len(tasks) != 3 || tasks[0].ID != t3.ID || tasks[1].ID != t1.ID || tasks[2].ID != t2.ID {
		t.Fatalf("unexpected task order after reorder: %+v", tasks)
	}
	if !(tasks[0].SortKey < tasks[1].SortKey && tasks[1].SortKey < tasks[2].SortKey) {
		t.Fatalf("expected strictly ascending fractional sort_keys, got %q, %q, %q",
			tasks[0].SortKey, tasks[1].SortKey, tasks[2].SortKey)
	}

	assertNoUntracked(t, tt)
}

func rectCenter(r ui.Rect) ui.Point {
	return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
}

func TestDesktopTimelineDayWeekSwitchAndOverlap(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	_, err := app.eng.CreateEvent(engine.Event{
		Title:    "All Day Launch",
		IsAllDay: true,
		StartAt:  "2026-12-14",
		EndAt:    "2026-12-15",
	})
	if err != nil {
		t.Fatalf("CreateEvent all-day: %v", err)
	}
	_, err = app.eng.CreateEvent(engine.Event{
		Title:   "Overlap Alpha",
		StartAt: "2026-12-14T09:00:00Z",
		EndAt:   "2026-12-14T10:30:00Z",
	})
	if err != nil {
		t.Fatalf("CreateEvent alpha: %v", err)
	}
	_, err = app.eng.CreateEvent(engine.Event{
		Title:   "Overlap Beta",
		StartAt: "2026-12-14T09:30:00Z",
		EndAt:   "2026-12-14T11:00:00Z",
	})
	if err != nil {
		t.Fatalf("CreateEvent beta: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Click("日程与时间块"); err != nil {
		t.Fatalf("open calendar: %v", err)
	}
	tt.Frame()

	if !tt.HasText("全天 · All Day Launch") || !tt.HasText("Overlap Alpha") || !tt.HasText("Overlap Beta") {
		t.Fatalf("expected all-day and overlapping timed events in timeline, got %q", tt.Texts())
	}

	rAlpha, okA := tt.Find("Overlap Alpha")
	rBeta, okB := tt.Find("Overlap Beta")
	if !okA || !okB {
		t.Fatalf("expected to locate both overlapping blocks: okA=%v okB=%v", okA, okB)
	}
	// Overlapping blocks must occupy distinct horizontal lanes side-by-side.
	sideBySide := (rAlpha.X+rAlpha.W <= rBeta.X+4) || (rBeta.X+rBeta.W <= rAlpha.X+4)
	if !sideBySide {
		t.Fatalf("expected side-by-side lane placement, alpha=%+v beta=%+v", rAlpha, rBeta)
	}

	// Switch Week -> Day view
	if err := tt.Click("日视图"); err != nil {
		t.Fatalf("click 日视图: %v", err)
	}
	tt.Frame()
	if !tt.HasText("2026-12-14 · 周一") {
		t.Fatalf("expected Day view header 2026-12-14 · 周一, got %q", tt.Texts())
	}

	// Next day (2026-12-15) hides 2026-12-14 events
	if err := tt.Click("下一周期"); err != nil {
		t.Fatalf("click 下一周期: %v", err)
	}
	tt.Frame()
	if !tt.HasText("2026-12-15 · 周二") {
		t.Fatalf("expected 2026-12-15 · 周二 after next day, got %q", tt.Texts())
	}
	if tt.HasText("Overlap Alpha") {
		t.Fatalf("did not expect 12-14 event on 12-15 Day view")
	}

	// Jump back to Today
	if err := tt.Click("今天"); err != nil {
		t.Fatalf("click 今天: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Overlap Alpha") {
		t.Fatalf("expected Overlap Alpha after jumping back to Today")
	}

	assertNoUntracked(t, tt)
}

func TestDesktopTimelineDragTaskDropAndResize(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	task, err := app.eng.CreateTask(engine.Task{Title: "Focus Backend"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Click("日程与时间块"); err != nil {
		t.Fatalf("open calendar: %v", err)
	}
	tt.Frame()

	srcRect, ok := tt.Find("Focus Backend")
	if !ok {
		t.Fatalf("expected Focus Backend in dock")
	}
	colRect, ok := tt.Find("时间轴列: 2026-12-14")
	if !ok {
		t.Fatalf("expected timeline column 2026-12-14")
	}

	targetPt := ui.Point{
		X: colRect.X + colRect.W/2,
		Y: colRect.Y + MinutesToY(10*60, timelineHourHeight),
	}
	tt.Drag(rectCenter(srcRect), targetPt)
	tt.Frame()

	blocks, err := app.eng.GetTimeBlocksForTask(task.ID)
	if err != nil || len(blocks) != 1 {
		t.Fatalf("expected 1 dropped time_block, got %+v err=%v", blocks, err)
	}
	if blocks[0].StartAt != "2026-12-14T10:00:00Z" || blocks[0].EndAt != "2026-12-14T11:00:00Z" {
		t.Fatalf("unexpected snapped drop interval: %+v", blocks[0])
	}

	// Bottom resize handle drag (+30 min = +28 DIPs)
	gripRect, ok := tt.Find("调整时长: Focus Backend")
	if !ok {
		t.Fatalf("expected bottom resize grip for Focus Backend")
	}
	gripCenter := rectCenter(gripRect)
	tt.Drag(gripCenter, ui.Point{X: gripCenter.X, Y: gripCenter.Y + timelineHourHeight/2})
	tt.Frame()

	blocksAfter, err := app.eng.GetTimeBlocksForTask(task.ID)
	if err != nil || len(blocksAfter) != 1 {
		t.Fatalf("GetTimeBlocksForTask after resize: %+v err=%v", blocksAfter, err)
	}
	if blocksAfter[0].StartAt != "2026-12-14T10:00:00Z" || blocksAfter[0].EndAt != "2026-12-14T11:30:00Z" {
		t.Fatalf("expected resized time_block 10:00-11:30, got %+v", blocksAfter[0])
	}

	// Horizontal Week-view drag across day columns: Mon 10:00 -> Tue 13:00 (preserving 90-min duration)
	tbCardRect, ok := tt.Find("时间块 · 10:00–11:30")
	if !ok {
		t.Fatalf("expected time block card 时间块 · 10:00–11:30")
	}
	col15Rect, ok := tt.Find("时间轴列: 2026-12-15")
	if !ok {
		t.Fatalf("expected timeline column 2026-12-15")
	}
	cardDragFrom := ui.Point{X: tbCardRect.X + tbCardRect.W/2, Y: tbCardRect.Y + min(tbCardRect.H/2, 16)}
	cardDragTo := ui.Point{X: col15Rect.X + col15Rect.W/2, Y: cardDragFrom.Y + MinutesToY(3*60, timelineHourHeight)}
	tt.Drag(cardDragFrom, cardDragTo)
	tt.Frame()

	blocksMoved, err := app.eng.GetTimeBlocksForTask(task.ID)
	if err != nil || len(blocksMoved) != 1 {
		t.Fatalf("GetTimeBlocksForTask after cross-day move: %+v err=%v", blocksMoved, err)
	}
	if blocksMoved[0].StartAt != "2026-12-15T13:00:00Z" || blocksMoved[0].EndAt != "2026-12-15T14:30:00Z" {
		t.Fatalf("expected moved time_block Tue 13:00-14:30, got %+v", blocksMoved[0])
	}

	assertNoUntracked(t, tt)
}

func TestDesktopTimelineBlankDragToCreateEvent(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Click("日程与时间块"); err != nil {
		t.Fatalf("open calendar: %v", err)
	}
	tt.Frame()
	if err := tt.Click("日视图"); err != nil {
		t.Fatalf("switch to Day view: %v", err)
	}
	tt.Frame()

	colRect, ok := tt.Find("时间轴列: 2026-12-14")
	if !ok {
		t.Fatalf("expected Day column 2026-12-14")
	}

	startPt := ui.Point{
		X: colRect.X + colRect.W/2,
		Y: colRect.Y + MinutesToY(11*60, timelineHourHeight),
	}
	endPt := ui.Point{
		X: colRect.X + colRect.W/2,
		Y: colRect.Y + MinutesToY(12*60+30, timelineHourHeight),
	}
	tt.Drag(startPt, endPt)
	tt.Frame()

	if !app.showNewEventModal.Peek() {
		t.Fatalf("expected New Event modal opened after blank timeline drag")
	}
	if app.draftEventStart.Peek() != "11:00" || app.draftEventEnd.Peek() != "12:30" {
		t.Fatalf("expected prefilled 11:00-12:30, got %s-%s", app.draftEventStart.Peek(), app.draftEventEnd.Peek())
	}

	if err := tt.Focus("新建日程标题"); err != nil {
		t.Fatalf("focus event title: %v", err)
	}
	tt.Type("Architecture Sync")
	if err := tt.Click("创建日程"); err != nil {
		t.Fatalf("click 创建日程: %v", err)
	}
	tt.Frame()

	cal, err := app.eng.GetCalendarRange(
		time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
	)
	if err != nil || len(cal.Events) != 1 {
		t.Fatalf("expected 1 created event, got %+v err=%v", cal, err)
	}
	if cal.Events[0].StartAt != "2026-12-14T11:00:00Z" || cal.Events[0].EndAt != "2026-12-14T12:30:00Z" {
		t.Fatalf("unexpected created event bounds: %+v", cal.Events[0])
	}

	assertNoUntracked(t, tt)
}

func TestDesktopRecurringEventExcludeAndExceptionUI(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	rrule := "FREQ=DAILY;INTERVAL=1"
	tmpl, err := app.eng.CreateEvent(engine.Event{
		Title:   "Morning Standup",
		StartAt: "2026-12-14T09:00:00Z",
		EndAt:   "2026-12-14T10:00:00Z",
		RRule:   &rrule,
	})
	if err != nil {
		t.Fatalf("CreateEvent recurring: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Click("日程与时间块"); err != nil {
		t.Fatalf("open calendar: %v", err)
	}
	tt.Frame()
	if err := tt.Click("日视图"); err != nil {
		t.Fatalf("switch to Day view: %v", err)
	}
	tt.Frame()

	// 1. Exclude single occurrence via ContextMenu, then Undo via toast
	if err := tt.RightClick("Morning Standup"); err != nil {
		t.Fatalf("RightClick Morning Standup: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("仅删除此期次"); err != nil {
		t.Fatalf("ChooseMenuItem 仅删除此期次: %v", err)
	}
	tt.Frame()

	updatedTmpl, err := app.eng.GetEvent(tmpl.ID)
	if err != nil || len(updatedTmpl.Exdates) != 1 || updatedTmpl.Exdates[0] != "2026-12-14T09:00:00Z" {
		t.Fatalf("expected exdates_json updated for 12-14, got %+v err=%v", updatedTmpl.Exdates, err)
	}
	if tt.HasText("日程 · 09:00–10:00 ↻") {
		t.Fatalf("excluded occurrence card still shown in Day view, texts=%q", tt.Texts())
	}

	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click 撤销 toast: %v", err)
	}
	tt.Frame()
	if !tt.HasText("日程 · 09:00–10:00 ↻") || !tt.HasText("Morning Standup") {
		t.Fatalf("expected Morning Standup card restored after Undo, texts=%q", tt.Texts())
	}

	// 2. Drag recurring occurrence down by +60 min (56 DIPs) to create single-occurrence exception
	evRect, ok := tt.Find("Morning Standup")
	if !ok {
		t.Fatalf("expected to find Morning Standup card")
	}
	fromPt := ui.Point{X: evRect.X + evRect.W/2, Y: evRect.Y + min(evRect.H/2, 16)}
	toPt := ui.Point{X: fromPt.X, Y: fromPt.Y + timelineHourHeight}
	tt.Drag(fromPt, toPt)
	tt.Frame()

	// Template remains 09:00-10:00 while 12-14 moved to 10:00-11:00 as exception
	day14, err := app.eng.GetCalendarRange(
		time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
	)
	if err != nil || len(day14.Events) != 1 {
		t.Fatalf("expected 1 occurrence on 12-14, got %+v err=%v", day14, err)
	}
	occ14 := day14.Events[0]
	if occ14.EventID == tmpl.ID || occ14.SeriesID == nil || *occ14.SeriesID != tmpl.ID ||
		occ14.OriginalStartAt != "2026-12-14T09:00:00Z" ||
		occ14.StartAt != "2026-12-14T10:00:00Z" || occ14.EndAt != "2026-12-14T11:00:00Z" {
		t.Fatalf("expected single-occurrence exception at 10:00-11:00, got %+v", occ14)
	}

	// Next day (12-15) still stays on the recurring template time 09:00-10:00
	day15, err := app.eng.GetCalendarRange(
		time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
	)
	if err != nil || len(day15.Events) != 1 || day15.Events[0].EventID != tmpl.ID || day15.Events[0].StartAt != "2026-12-15T09:00:00Z" {
		t.Fatalf("expected 12-15 occurrence unaffected at 09:00, got %+v err=%v", day15, err)
	}

	assertNoUntracked(t, tt)
}

func TestDesktopUnifiedSettingsAndThemePersistence(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Open Settings via Cmd+,
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if app.navID.Peek() != "settings" || !tt.HasText("外观与配色") {
		t.Fatalf("expected unified settings view opened via Cmd+,, nav=%q", app.navID.Peek())
	}

	if err := tt.Click("深色"); err != nil {
		t.Fatalf("click 深色 theme: %v", err)
	}
	tt.Frame()
	savedCfg, err := LoadConfig(app.configPath)
	if err != nil || savedCfg.Theme != "dark" {
		t.Fatalf("expected persisted theme=dark, got %+v err=%v", savedCfg.Theme, err)
	}

	if err := tt.Click("跟随系统"); err != nil {
		t.Fatalf("click 跟随系统 theme: %v", err)
	}
	tt.Frame()
	savedCfg2, err := LoadConfig(app.configPath)
	if err != nil || savedCfg2.Theme != "system" {
		t.Fatalf("expected persisted theme=system, got %+v err=%v", savedCfg2.Theme, err)
	}

	// Switch across Settings tabs cleanly
	for _, tab := range []string{"服务器与同步", "ICS 订阅", "冲突副本"} {
		if err := tt.Click(tab); err != nil {
			t.Fatalf("click tab %s: %v", tab, err)
		}
		tt.Frame()
	}

	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("click ← 返回: %v", err)
	}
	tt.Frame()
	if app.navID.Peek() != "today" {
		t.Fatalf("expected return to today view, got %q", app.navID.Peek())
	}

	assertNoUntracked(t, tt)
}

func TestDesktopCalendarMonthViewAndDrop(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	_, err := app.eng.CreateEvent(engine.Event{
		Title:   "Year End Summit",
		StartAt: "2026-12-28T10:00:00Z",
		EndAt:   "2026-12-28T11:30:00Z",
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	task, err := app.eng.CreateTask(engine.Task{Title: "Monthly Audit"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Click("日程与时间块"); err != nil {
		t.Fatalf("open calendar: %v", err)
	}
	tt.Frame()

	if err := tt.Click("月视图"); err != nil {
		t.Fatalf("switch to 月视图: %v", err)
	}
	tt.Frame()

	if !tt.HasText("2026年12月") || !tt.HasText("Year End Summit") {
		t.Fatalf("expected Dec 2026 month view showing Year End Summit, texts=%q", tt.Texts())
	}

	// Drag task from left dock onto Dec 20 cell
	srcRect, ok := tt.Find("Monthly Audit")
	if !ok {
		t.Fatalf("expected Monthly Audit in dock")
	}
	cell20, ok := tt.Find("月历格: 2026-12-20")
	if !ok {
		t.Fatalf("expected month cell 月历格: 2026-12-20")
	}
	tt.Drag(rectCenter(srcRect), rectCenter(cell20))
	tt.Frame()

	blocks, err := app.eng.GetTimeBlocksForTask(task.ID)
	if err != nil || len(blocks) != 1 || blocks[0].StartAt != "2026-12-20T14:00:00Z" {
		t.Fatalf("expected dropped time_block on 2026-12-20, got %+v err=%v", blocks, err)
	}

	// Navigate next month -> Jan 2027, then Today -> Dec 2026
	if err := tt.Click("下一周期"); err != nil {
		t.Fatalf("click next month: %v", err)
	}
	tt.Frame()
	if !tt.HasText("2027年01月") {
		t.Fatalf("expected 2027年01月 after stepping month, texts=%q", tt.Texts())
	}
	if err := tt.Click("今天"); err != nil {
		t.Fatalf("click 今天 in month view: %v", err)
	}
	tt.Frame()
	if !tt.HasText("2026年12月") {
		t.Fatalf("expected 2026年12月 after jumping back to Today")
	}

	assertNoUntracked(t, tt)
}

func TestDesktopCollapsibleInspectorAndTodayEvents(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	stageLoc := "Main Stage"
	_, err := app.eng.CreateEvent(engine.Event{
		Title:    "Team Townhall",
		StartAt:  "2026-12-14T15:00:00Z",
		EndAt:    "2026-12-14T16:00:00Z",
		Location: &stageLoc,
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	dueToday := "2026-12-14"
	if _, err := app.eng.CreateTask(engine.Task{Title: "Finish Slides", DueDate: &dueToday}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Verify Today Events banner sits cleanly at top of middle pane above Quick-Add & tasks
	if !tt.HasText("今日日程") || !tt.HasText("Team Townhall") {
		t.Fatalf("expected Today Events banner showing Team Townhall, texts=%q", tt.Texts())
	}
	evRect, okE := tt.Find("Team Townhall")
	taskRect, okT := tt.Find("Finish Slides")
	if !okE || !okT || !(evRect.Y < taskRect.Y) {
		t.Fatalf("expected Today Event above Today Task: okE=%v(%+v) okT=%v(%+v)", okE, evRect, okT, taskRect)
	}

	// Right inspector starts collapsed by default for a serene list view; open via Cmd+\
	if tt.HasText("未选中事项") || app.showInspector.Peek() {
		t.Fatalf("expected right inspector collapsed initially by default")
	}
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Frame()
	if !tt.HasText("未选中事项") || !app.showInspector.Peek() {
		t.Fatalf("expected inspector opened after Cmd+\\")
	}

	// Hide via button -> verify removed and persisted
	if err := tt.Click("隐藏详情栏"); err != nil {
		t.Fatalf("click 隐藏详情栏: %v", err)
	}
	tt.Frame()
	if tt.HasText("未选中事项") || app.showInspector.Peek() {
		t.Fatalf("expected inspector hidden after toggle")
	}
	cfgAfter, err := LoadConfig(app.configPath)
	if err != nil || cfgAfter.ShowInspector == nil || *cfgAfter.ShowInspector {
		t.Fatalf("expected ShowInspector=false persisted, got %+v err=%v", cfgAfter.ShowInspector, err)
	}

	// Re-open inspector via Cmd+\ and dismiss cleanly with Esc
	tt.Key(ui.Cmd, ui.KeyBackslash)
	tt.Frame()
	if !tt.HasText("未选中事项") || !app.showInspector.Peek() {
		t.Fatalf("expected inspector restored after Cmd+\\")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("未选中事项") || app.showInspector.Peek() {
		t.Fatalf("expected inspector dismissed after Esc")
	}

	assertNoUntracked(t, tt)
}

func TestDesktopTodaySuggestionsAddAndRemove(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	pastDue := "2026-12-10"
	futureDue := "2026-12-20"
	tOver, err := app.eng.CreateTask(engine.Task{Title: "Overdue Tax Filing", DueDate: &pastDue})
	if err != nil {
		t.Fatalf("CreateTask overdue: %v", err)
	}
	tNone, err := app.eng.CreateTask(engine.Task{Title: "Organize Desk"})
	if err != nil {
		t.Fatalf("CreateTask nodate: %v", err)
	}
	tFut, err := app.eng.CreateTask(engine.Task{Title: "Book Holiday Flight", DueDate: &futureDue})
	if err != nil {
		t.Fatalf("CreateTask future: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// None of overdue/no-date/future should clutter Today before explicitly adding
	if tt.HasText("Overdue Tax Filing") || tt.HasText("Organize Desk") || tt.HasText("Book Holiday Flight") {
		t.Fatalf("unexpected non-today tasks rendered before adding via Suggestions")
	}

	// Open Suggestions panel
	if err := tt.Click("规划建议"); err != nil {
		t.Fatalf("click 规划建议: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Overdue Tax Filing") || !tt.HasText("Organize Desk") || !tt.HasText("Book Holiday Flight") {
		t.Fatalf("expected all 3 suggestions visible in panel, texts=%q", tt.Texts())
	}

	// Add overdue, no-date, and future task to Today via one-click buttons
	for _, title := range []string{"Overdue Tax Filing", "Organize Desk", "Book Holiday Flight"} {
		if err := tt.Click("加入今天: " + title); err != nil {
			t.Fatalf("click 加入今天 for %s: %v", title, err)
		}
		tt.Frame()
	}

	// Close suggestions panel to verify all 3 are in the Today task list cleanly
	if err := tt.Click("收起"); err != nil {
		t.Fatalf("click 收起 suggestions: %v", err)
	}
	tt.Frame()

	for _, id := range []string{tOver.ID, tNone.ID, tFut.ID} {
		got, err := app.eng.GetTask(id)
		if err != nil || got.StartDate == nil || *got.StartDate != "2026-12-14" {
			t.Fatalf("expected start_date=2026-12-14 on %s, got %+v err=%v", id, got, err)
		}
	}
	// Original DueDates must remain intact!
	if gotOver, _ := app.eng.GetTask(tOver.ID); gotOver.DueDate == nil || *gotOver.DueDate != pastDue {
		t.Fatalf("expected overdue due_date preserved, got %+v", gotOver.DueDate)
	}
	if gotNone, _ := app.eng.GetTask(tNone.ID); gotNone.DueDate != nil {
		t.Fatalf("expected nil due_date preserved, got %+v", gotNone.DueDate)
	}
	if gotFut, _ := app.eng.GetTask(tFut.ID); gotFut.DueDate == nil || *gotFut.DueDate != futureDue {
		t.Fatalf("expected future due_date preserved, got %+v", gotFut.DueDate)
	}

	// Right-click future task in Today -> "移出今日" -> verify returned to Suggestions & removed from Today list
	if err := tt.RightClick("Book Holiday Flight"); err != nil {
		t.Fatalf("RightClick future task: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("移出今日"); err != nil {
		t.Fatalf("ChooseMenuItem 移出今日: %v", err)
	}
	tt.Frame()

	gotFutAfter, err := app.eng.GetTask(tFut.ID)
	if err != nil || gotFutAfter.StartDate != nil || gotFutAfter.DueDate == nil || *gotFutAfter.DueDate != futureDue {
		t.Fatalf("expected StartDate cleared and future DueDate preserved, got %+v err=%v", gotFutAfter, err)
	}
	suggAfter, err := app.eng.GetTodaySuggestions("2026-12-14")
	if err != nil || len(suggAfter.Upcoming) != 1 || suggAfter.Upcoming[0].ID != tFut.ID {
		t.Fatalf("expected future task returned to Upcoming suggestions, got %+v err=%v", suggAfter, err)
	}

	assertNoUntracked(t, tt)
}

type desktopRoundTripFunc func(*http.Request) (*http.Response, error)

func (f desktopRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDesktopPastHolidayICSSubscriptionMonthView(t *testing.T) {
	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	holidayICS := strings.Join([]string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"BEGIN:VEVENT",
		"UID:hol-oct",
		"DTSTART:20261001",
		"DTEND:20261001",
		"SUMMARY:国庆节",
		"END:VEVENT",
		"BEGIN:VEVENT",
		"UID:hol-nextday",
		"DTSTART;VALUE=DATE:20261213",
		"DTEND;VALUE=DATE:20261214",
		"SUMMARY:明日全天节日",
		"END:VEVENT",
		"END:VCALENDAR",
		"",
	}, "\r\n")

	app.httpClient = &http.Client{
		Transport: desktopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(holidayICS)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Tomorrow all-day holiday must NOT leak into Today's banner
	if tt.HasText("明日全天节日") {
		t.Fatalf("tomorrow all-day subscription leaked into Today banner initially")
	}

	// Add ICS subscription in Settings -> auto-refreshes offline via mock Transport
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置: %v", err)
	}
	tt.Frame()
	if err := tt.Click("ICS 订阅"); err != nil {
		t.Fatalf("click ICS 订阅: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("订阅名称"); err != nil {
		t.Fatalf("focus sub title: %v", err)
	}
	tt.Type("节假日")
	if err := tt.Focus("订阅地址"); err != nil {
		t.Fatalf("focus sub url: %v", err)
	}
	tt.Type("https://holidays.example.test/cal.ics")
	if err := tt.Click("添加"); err != nil {
		t.Fatalf("click 添加: %v", err)
	}
	tt.Frame()

	// Return to Today view -> ensure tomorrow holiday still doesn't leak into Today banner
	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("click ← 返回: %v", err)
	}
	tt.Frame()
	if tt.HasText("明日全天节日") {
		t.Fatalf("tomorrow all-day holiday leaked into Today banner after adding feed")
	}

	// Open Calendar Month view and step back two months (Dec -> Nov -> Oct 2026)
	if err := tt.Click("日程与时间块"); err != nil {
		t.Fatalf("open calendar: %v", err)
	}
	tt.Frame()
	if err := tt.Click("月视图"); err != nil {
		t.Fatalf("switch to 月视图: %v", err)
	}
	tt.Frame()
	for i := 0; i < 2; i++ {
		if err := tt.Click("上一周期"); err != nil {
			t.Fatalf("click 上一周期 step %d: %v", i, err)
		}
		tt.Frame()
	}

	if !tt.HasText("2026年10月") || !tt.HasText("国庆节") {
		t.Fatalf("expected past holiday 国庆节 rendered in Oct 2026 month view, texts=%q", tt.Texts())
	}

	assertNoUntracked(t, tt)
}

func TestDesktopCalendarPastTimeDesaturationAcrossViews(t *testing.T) {
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	// Earlier elapsed & later upcoming events today
	if _, err := app.eng.CreateEvent(engine.Event{
		Title:   "Morning Standup Done",
		StartAt: "2026-12-14T09:00:00Z",
		EndAt:   "2026-12-14T10:00:00Z",
	}); err != nil {
		t.Fatalf("CreateEvent past: %v", err)
	}
	if _, err := app.eng.CreateEvent(engine.Event{
		Title:   "Afternoon Planning",
		StartAt: "2026-12-14T16:00:00Z",
		EndAt:   "2026-12-14T17:00:00Z",
	}); err != nil {
		t.Fatalf("CreateEvent future: %v", err)
	}

	// Past completed DueTask vs past overdue unresolved DueTask, plus today unresolved DueTask
	pastDue := "2026-12-12"
	todayDue := "2026-12-14"
	tDoneDue, err := app.eng.CreateTask(engine.Task{Title: "Submitted Report", DueDate: &pastDue})
	if err != nil {
		t.Fatalf("CreateTask done due: %v", err)
	}
	if _, err := app.eng.CompleteTask(tDoneDue.ID, now); err != nil {
		t.Fatalf("CompleteTask done due: %v", err)
	}
	if _, err := app.eng.CreateTask(engine.Task{Title: "Overdue Invoice", DueDate: &pastDue}); err != nil {
		t.Fatalf("CreateTask overdue: %v", err)
	}
	if _, err := app.eng.CreateTask(engine.Task{Title: "Submit Sprint Notes", DueDate: &todayDue}); err != nil {
		t.Fatalf("CreateTask today due: %v", err)
	}

	// TimeBlocks today: past completed, elapsed-unresolved, and upcoming
	tPastDoneTB, err := app.eng.CreateTask(engine.Task{Title: "Morning Inbox Zero"})
	if err != nil {
		t.Fatalf("CreateTask past tb: %v", err)
	}
	if _, err := app.eng.CompleteTask(tPastDoneTB.ID, now); err != nil {
		t.Fatalf("CompleteTask past tb: %v", err)
	}
	if _, err := app.eng.CreateTimeBlock(engine.TimeBlock{
		TaskID:  tPastDoneTB.ID,
		StartAt: "2026-12-14T08:00:00Z",
		EndAt:   "2026-12-14T09:00:00Z",
	}); err != nil {
		t.Fatalf("CreateTimeBlock past done: %v", err)
	}

	tElapsedUnresTB, err := app.eng.CreateTask(engine.Task{Title: "Write Architecture RFC"})
	if err != nil {
		t.Fatalf("CreateTask elapsed unres tb: %v", err)
	}
	if _, err := app.eng.CreateTimeBlock(engine.TimeBlock{
		TaskID:  tElapsedUnresTB.ID,
		StartAt: "2026-12-14T10:00:00Z",
		EndAt:   "2026-12-14T11:00:00Z",
	}); err != nil {
		t.Fatalf("CreateTimeBlock elapsed unres: %v", err)
	}

	tUpcomingTB, err := app.eng.CreateTask(engine.Task{Title: "Code Review"})
	if err != nil {
		t.Fatalf("CreateTask upcoming tb: %v", err)
	}
	if _, err := app.eng.CreateTimeBlock(engine.TimeBlock{
		TaskID:  tUpcomingTB.ID,
		StartAt: "2026-12-14T15:00:00Z",
		EndAt:   "2026-12-14T16:00:00Z",
	}); err != nil {
		t.Fatalf("CreateTimeBlock upcoming: %v", err)
	}

	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Today banner shows both earlier and upcoming events cleanly
	if !tt.HasText("Morning Standup Done") || !tt.HasText("Afternoon Planning") {
		t.Fatalf("expected Today banner to show both past and upcoming events, texts=%q", tt.Texts())
	}

	// Switch to Calendar -> Month view
	if err := tt.Click("日程与时间块"); err != nil {
		t.Fatalf("open calendar: %v", err)
	}
	tt.Frame()
	if err := tt.Click("月视图"); err != nil {
		t.Fatalf("switch to 月视图: %v", err)
	}
	tt.Frame()

	for _, want := range []string{
		"逾期",
		"已完成",
		"未完成",
		"Overdue Invoice",
		"Submitted Report",
		"Write Architecture RFC",
		"Morning Standup Done",
		"Afternoon Planning",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected Month view text %q, got texts=%q", want, tt.Texts())
		}
	}

	// Switch to Week view (2026-12-14..20) -> verifies TimeBlocks + Today DueTask
	if err := tt.Click("周视图"); err != nil {
		t.Fatalf("switch to 周视图: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"未完成",
		"时间块 · 10:00–11:00",
		"时间块 · 15:00–16:00",
		"Submit Sprint Notes",
	} {
		if !tt.HasText(want) {
			t.Fatalf("expected Week view text %q, got texts=%q", want, tt.Texts())
		}
	}

	// Previous week (2026-12-07..13) in Week view shows 2026-12-12 past completed vs overdue unresolved DueTasks
	if err := tt.Click("上一周期"); err != nil {
		t.Fatalf("step back week: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"逾期", "已完成", "Overdue Invoice", "Submitted Report"} {
		if !tt.HasText(want) {
			t.Fatalf("expected previous Week view text %q, got texts=%q", want, tt.Texts())
		}
	}
	if err := tt.Click("今天"); err != nil {
		t.Fatalf("jump back to today: %v", err)
	}
	tt.Frame()

	// Switch to Day view -> verifies elapsed-unresolved, past event, and upcoming event
	if err := tt.Click("日视图"); err != nil {
		t.Fatalf("switch to 日视图: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"未完成", "Morning Standup Done", "Afternoon Planning", "Write Architecture RFC", "Code Review"} {
		if !tt.HasText(want) {
			t.Fatalf("expected Day view text %q, got texts=%q", want, tt.Texts())
		}
	}

	// Also render cleanly in Dark theme
	app.themeMode.Set(2)
	tt.Frame()
	if !tt.HasText("Morning Standup Done") || !tt.HasText("未完成") {
		t.Fatalf("expected Day view intact in dark theme")
	}

	assertNoUntracked(t, tt)
}

func TestDesktopInlineExpandSubtasksNotesDependenciesAndNarrowInspector(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	today := "2026-12-14"
	parent, err := app.eng.CreateTask(engine.Task{Title: "吃晚饭", DueDate: &today, Notes: "初始备注"})
	if err != nil {
		t.Fatalf("CreateTask parent: %v", err)
	}
	subOpen, err := app.eng.CreateTask(engine.Task{Title: "张嘴", ParentID: &parent.ID})
	if err != nil {
		t.Fatalf("CreateTask subOpen: %v", err)
	}
	subEat, err := app.eng.CreateTask(engine.Task{Title: "吃饭", ParentID: &parent.ID})
	if err != nil {
		t.Fatalf("CreateTask subEat: %v", err)
	}
	if err := app.eng.SetTaskSequential(parent.ID, true); err != nil {
		t.Fatalf("SetTaskSequential: %v", err)
	}

	// Standalone today subtask whose parent is NOT in Today
	planParent, err := app.eng.CreateTask(engine.Task{Title: "年度计划"})
	if err != nil {
		t.Fatalf("CreateTask planParent: %v", err)
	}
	if _, err := app.eng.CreateTask(engine.Task{Title: "今天提交材料", ParentID: &planParent.ID, DueDate: &today}); err != nil {
		t.Fatalf("CreateTask todaySub: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// 1. Subtasks of 吃晚饭 are folded when collapsed; standalone today subtask surfaces with parent context
	if !tt.HasText("吃晚饭") || !tt.HasText("0/2") || !tt.HasText("顺序") {
		t.Fatalf("expected collapsed parent row with 0/2 and 顺序 badges, texts=%q", tt.Texts())
	}
	if tt.HasText("张嘴") || tt.HasText("吃饭") {
		t.Fatalf("expected subtasks hidden until parent is expanded, texts=%q", tt.Texts())
	}
	if !tt.HasText("今天提交材料") || !tt.HasText("↳ 年度计划") {
		t.Fatalf("expected standalone Today subtask with parent context badge, texts=%q", tt.Texts())
	}

	// 2. Expand 吃晚饭 inline in middle pane -> Notes & Subtasks appear inside the middle pane card
	if err := tt.Click("展开任务: 吃晚饭"); err != nil {
		t.Fatalf("click expand chevron: %v", err)
	}
	tt.Frame()
	if !tt.HasText("张嘴") || !tt.HasText("吃饭") || !tt.HasText("等待: 张嘴") {
		t.Fatalf("expected expanded inline subtasks with 等待: 张嘴 lock badge, texts=%q", tt.Texts())
	}

	// Open parent in Inspector Drawer & edit live-rendering Markdown Notes (auto-saves without needing a Save button)
	if err := tt.Click("吃晚饭"); err != nil {
		t.Fatalf("click parent 吃晚饭 to open inspector drawer: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("详情任务备注: 吃晚饭"); err != nil {
		t.Fatalf("focus drawer notes: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Type("- [ ] 准备餐具")
	tt.Frame()
	savedParent, _ := app.eng.GetTask(parent.ID)
	if !strings.Contains(savedParent.Notes, "准备餐具") {
		t.Fatalf("expected drawer live-rendering notes auto-persisted, got %q", savedParent.Notes)
	}

	// 3. Hard lock: clicking blocked subtask 吃饭 must NOT complete it and must show 前往前置 action
	if err := tt.Click("完成任务: 吃饭"); err != nil {
		t.Fatalf("click locked 吃饭 button: %v", err)
	}
	tt.Frame()
	gotEat, _ := app.eng.GetTask(subEat.ID)
	if gotEat.Status != "todo" {
		t.Fatalf("expected blocked subtask 吃饭 to remain todo, got %q", gotEat.Status)
	}
	if !tt.HasText("前往前置") {
		t.Fatalf("expected toast action 前往前置 when clicking blocked task, texts=%q", tt.Texts())
	}

	// 4. Click 前往前置 -> focuses first-class subtask 张嘴 in right Inspector Drawer with clickable parent breadcrumb
	if err := tt.Click("前往前置"); err != nil {
		t.Fatalf("click 前往前置 toast action: %v", err)
	}
	tt.Frame()
	if app.selectedTaskID.Peek() != subOpen.ID {
		t.Fatalf("expected selectedTaskID=%s after 前往前置, got %s", subOpen.ID, app.selectedTaskID.Peek())
	}
	if !tt.HasText("子任务") || !tt.HasText("详情面包屑导航") || !tt.HasText("面包屑跳转: 吃晚饭") {
		t.Fatalf("expected right inspector showing Notion subtask page & clickable breadcrumb, texts=%q", tt.Texts())
	}

	// 5. Complete 张嘴 -> unlocks 吃饭 -> check parent 吃晚饭 (triggers Rule 3 confirm dialog) -> choose cascade!
	if err := tt.Click("完成任务: 张嘴"); err != nil {
		t.Fatalf("complete 张嘴: %v", err)
	}
	tt.Frame()
	if tt.HasText("等待: 张嘴") {
		t.Fatalf("expected 等待: 张嘴 cleared once 张嘴 is done")
	}
	if err := tt.Click("完成任务: 吃晚饭"); err != nil {
		t.Fatalf("complete parent 吃晚饭: %v", err)
	}
	tt.Frame()
	if !tt.HasText("包含未完成的子任务") {
		t.Fatalf("expected Rule 3 parent completion confirmation dialog, texts=%q", tt.Texts())
	}
	if err := tt.Click("连带完成所有子任务"); err != nil {
		t.Fatalf("confirm cascade complete: %v", err)
	}
	tt.Frame()
	gotParentDone, _ := app.eng.GetTask(parent.ID)
	gotEatDone, _ := app.eng.GetTask(subEat.ID)
	if gotParentDone.Status != "done" || gotEatDone.Status != "done" {
		t.Fatalf("expected parent and remaining subtask cascaded to done, parent=%s eat=%s", gotParentDone.Status, gotEatDone.Status)
	}

	// 6. Narrow inspector layout verification (900x760 window with inspectorW = 260):
	//    Verify minimal Notion Page state first, then reveal all built-in properties & assert none overflow 260px.
	app.navID.Set("all")
	app.OpenTaskInspector(nil, planParent.ID)
	app.inspectorW.Set(260)
	app.RefreshAll()

	narrowTT := ui.NewTester(app.View, 900, 760)
	defer narrowTT.Close()
	narrowTT.Frame()

	panelRect, okP := narrowTT.Find("属性详情面板")
	if !okP || panelRect.W < 240 {
		t.Fatalf("expected inspector panel rect, got ok=%v rect=%+v", okP, panelRect)
	}
	// Minimal Notion Page state: unconfigured properties stay hidden behind "+ 添加属性"
	if _, ok := narrowTT.Find("详情优先级"); ok {
		t.Fatalf("expected unset priority property hidden in minimal Notion Page state")
	}
	if _, ok := narrowTT.Find("应用重复规则"); ok {
		t.Fatalf("expected unset recurrence editor hidden in minimal Notion Page state")
	}
	for _, label := range []string{
		"详情任务标题",
		"添加属性",
		"详情添加子任务: 年度计划",
		"详情任务备注: 年度计划",
	} {
		r, ok := narrowTT.Find(label)
		if !ok {
			t.Fatalf("expected minimal Notion Page control %q visible at 260px, texts=%q", label, narrowTT.Texts())
		}
		if r.X < panelRect.X-1 || r.X+r.W > panelRect.X+panelRect.W+1 {
			t.Fatalf("minimal Notion Page control %q overflows panel horizontally at 260px: ctrl=%+v panel=%+v", label, r, panelRect)
		}
	}

	// Reveal all built-in properties and expand rich editors, then assert all fit cleanly at 260px
	planKey := "task:" + planParent.ID
	for _, k := range []string{"status", "priority", "list", "due", "dependencies", "recurrence", "timeblocks"} {
		app.RevealInspectorProperty(planKey, k)
	}
	for _, k := range []string{"dependencies", "recurrence", "timeblocks"} {
		app.SetInspectorRichExpanded(planKey, k, true)
	}
	narrowTT.Frame()

	for _, label := range []string{
		"详情任务标题",
		"详情任务状态",
		"详情优先级",
		"详情所属清单",
		"详情截止日期",
		"打开截止日期日历",
		"详情截止时刻",
		"详情按顺序执行",
		"重复频率",
		"工作日历方案",
		"重复结束条件",
		"应用重复规则",
		"时间块日期",
		"开始时刻",
		"结束时刻",
		"排期",
	} {
		r, ok := narrowTT.Find(label)
		if !ok {
			t.Fatalf("expected inspector control %q visible at narrow width 260, texts=%q", label, narrowTT.Texts())
		}
		if r.X < panelRect.X-1 || r.X+r.W > panelRect.X+panelRect.W+1 {
			t.Fatalf("inspector control %q overflows panel horizontally at 260px: ctrl=%+v panel=%+v", label, r, panelRect)
		}
	}

	assertNoUntracked(t, tt)
	assertNoUntracked(t, narrowTT)
}

func TestDesktopIMEInExpandedTaskLiveMarkdownAndRecurringSubtask(t *testing.T) {
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	today := "2026-05-01"
	parent, err := app.eng.CreateTask(engine.Task{Title: "喝水计划", DueDate: &today})
	if err != nil {
		t.Fatalf("CreateTask parent: %v", err)
	}
	sub, err := app.eng.CreateTask(engine.Task{Title: "早起一杯水", ParentID: &parent.ID, DueDate: &today})
	if err != nil {
		t.Fatalf("CreateTask sub: %v", err)
	}
	distractor, err := app.eng.CreateTask(engine.Task{Title: "Zebra Distractor", DueDate: &today})
	if err != nil {
		t.Fatalf("CreateTask distractor: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 840)
	defer tt.Close()

	// Expand 喝水计划 in middle pane & open it in Inspector Drawer
	if err := tt.Click("展开任务: 喝水计划"); err != nil {
		t.Fatalf("expand parent: %v", err)
	}
	tt.Frame()
	if err := tt.Click("喝水计划"); err != nil {
		t.Fatalf("open parent in inspector drawer: %v", err)
	}
	tt.Frame()

	// 1. Verify IME composition & live-rendering Markdown auto-save inside Inspector Drawer Notes (richtext.Editor)
	if err := tt.Focus("详情任务备注: 喝水计划"); err != nil {
		t.Fatalf("focus live markdown notes: %v", err)
	}
	active, noIME := tt.TextInputActive()
	if !active || noIME {
		t.Fatalf("expected OS IME enabled on live markdown editor, active=%v noIME=%v", active, noIME)
	}
	// Pressing printable 'z' must NOT trigger outer ui.List typeAhead jump to "Zebra Distractor"
	tt.Key(0, ui.Key('z'))
	if app.selectedTaskID.Peek() == distractor.ID {
		t.Fatalf("outer ui.List typeAhead hijacked printable key and jumped to distractor!")
	}
	if !tt.Focused("详情任务备注: 喝水计划") {
		t.Fatalf("expected live markdown notes to retain focus after printable key")
	}
	// Simulate Chinese IME composition + commit with Markdown heading & checklist
	tt.Compose("heshui", 6)
	tt.Type("# 喝水清单")
	tt.Key(0, ui.KeyEnter)
	tt.Compose("zhongwen", 8)
	tt.Type("- [ ] 中文输入测试")
	tt.Frame()

	gotParent, err := app.eng.GetTask(parent.ID)
	if err != nil {
		t.Fatalf("GetTask parent: %v", err)
	}
	if !strings.Contains(gotParent.Notes, "# 喝水清单") || !strings.Contains(gotParent.Notes, "中文输入测试") {
		t.Fatalf("expected live markdown notes auto-saved with heading and Chinese text, got %q", gotParent.Notes)
	}

	// Verify subtle raw Markdown source toggle works both ways
	if err := tt.Click("切换详情备注模式: 喝水计划"); err != nil {
		t.Fatalf("toggle raw markdown mode: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("详情备注源码: 喝水计划"); !ok {
		t.Fatalf("expected raw markdown source editor visible after toggle")
	}
	if err := tt.Click("切换详情备注模式: 喝水计划"); err != nil {
		t.Fatalf("toggle back to live markdown mode: %v", err)
	}
	tt.Frame()

	// 2. Verify IME composition inside expanded inline Subtask TextInput
	if err := tt.Focus("添加子任务: 喝水计划"); err != nil {
		t.Fatalf("focus inline subtask input: %v", err)
	}
	activeSub, noIMESub := tt.TextInputActive()
	if !activeSub || noIMESub {
		t.Fatalf("expected OS IME enabled on inline subtask input, active=%v noIME=%v", activeSub, noIMESub)
	}
	tt.Key(0, ui.Key('z'))
	if !tt.Focused("添加子任务: 喝水计划") {
		t.Fatalf("expected inline subtask input to retain focus after printable key")
	}
	tt.Compose("bu", 2)
	tt.Type("补充维生素")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	subsAfterAdd, _ := app.eng.GetSubtasks(parent.ID)
	foundAddedSub := false
	for _, sItem := range subsAfterAdd {
		if sItem.Title == "补充维生素" {
			foundAddedSub = true
		}
	}
	if !foundAddedSub {
		t.Fatalf("expected IME-typed subtask 补充维生素 under parent, got %+v", subsAfterAdd)
	}

	// 3. Create custom Workday Profile via Settings -> 工作日历 tab
	app.OpenSettings(4)
	tt.Frame()
	if !tt.HasText("个性化工作日历方案") || !tt.HasText("未来 14 天判定预览") {
		t.Fatalf("expected Workday Profile settings tab visible, texts=%q", tt.Texts())
	}
	if err := tt.Focus("工作日历名称"); err != nil {
		t.Fatalf("focus workday profile name: %v", err)
	}
	tt.Type("大小周方案")
	if err := tt.Click("周期排班"); err != nil {
		t.Fatalf("switch to shift_cycle mode: %v", err)
	}
	tt.Frame()
	if err := tt.Click("大小周 (14天循环)"); err != nil {
		t.Fatalf("pick 大小周 preset: %v", err)
	}
	tt.Frame()
	if err := tt.Click("保存工作日历方案"); err != nil {
		t.Fatalf("save workday profile: %v", err)
	}
	tt.Frame()

	profiles, err := app.eng.ListWorkdayProfiles()
	if err != nil || len(profiles) != 1 || profiles[0].Name != "大小周方案" || profiles[0].ShiftPattern != "WWWWWOOWWWWWWO" {
		t.Fatalf("expected saved 大小周方案 workday profile, got %+v err=%v", profiles, err)
	}

	// Return to Today view and configure recurrence on subtask 早起一杯水
	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("return from settings: %v", err)
	}
	tt.Frame()

	if err := tt.Click("查看子任务: 早起一杯水"); err != nil {
		t.Fatalf("select subtask 早起一杯水 in inspector: %v", err)
	}
	tt.Frame()
	if app.selectedTaskID.Peek() != sub.ID {
		t.Fatalf("expected subtask selected in inspector, got %s", app.selectedTaskID.Peek())
	}
	if err := tt.Click("添加属性"); err != nil {
		t.Fatalf("open add property popover: %v", err)
	}
	tt.Frame()
	if err := tt.Click("添加内置属性: 周期重复"); err != nil {
		t.Fatalf("reveal recurrence property: %v", err)
	}
	tt.Frame()
	if !tt.HasText("未来触发预览（最多 5 次）") || !tt.HasText("子任务开启重复后将保留在原父任务下") {
		t.Fatalf("expected live recurrence preview & subtask hint in inspector, texts=%q", tt.Texts())
	}

	// Scroll right inspector down so the recurrence apply button is within the viewport
	if panelRect, ok := tt.Find("属性详情面板"); ok {
		for step := 0; step < 6; step++ {
			if btnRect, okB := tt.Find("应用重复规则"); okB && btnRect.Y+btnRect.H/2 < 820 && btnRect.Y+btnRect.H/2 > 40 {
				break
			}
			tt.Scroll(rectCenter(panelRect), 0, 240)
			tt.Frame()
		}
	}
	if err := tt.Click("应用重复规则"); err != nil {
		t.Fatalf("apply recurrence to subtask: %v", err)
	}
	tt.Frame()

	newSubID := app.selectedTaskID.Peek()
	newSub, err := app.eng.GetTask(newSubID)
	if err != nil {
		t.Fatalf("GetTask recurring subtask: %v", err)
	}
	if newSub.SeriesID == nil || *newSub.SeriesID == "" {
		t.Fatalf("expected subtask converted to recurring instance, got %+v", newSub)
	}
	if newSub.ParentID == nil || *newSub.ParentID != parent.ID {
		t.Fatalf("recurring subtask detached from parent! got %v want %s", newSub.ParentID, parent.ID)
	}

	// Completing the recurring subtask must spawn next occurrence STILL under the same parent
	nextOcc, err := app.eng.CompleteTask(newSub.ID, now)
	if err != nil || nextOcc == nil {
		t.Fatalf("CompleteTask recurring subtask: next=%+v err=%v", nextOcc, err)
	}
	if nextOcc.ParentID == nil || *nextOcc.ParentID != parent.ID {
		t.Fatalf("next occurrence detached from parent! got %v want %s", nextOcc.ParentID, parent.ID)
	}

	assertNoUntracked(t, tt)
}
