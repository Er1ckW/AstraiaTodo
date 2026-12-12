package main

import (
	"strings"
	"testing"
	"time"

	"astraia-todo/pkg/engine"

	"github.com/egoist/mygo/ui"
)

func advanceMobile(tt *ui.Tester, d time.Duration) {
	steps := int(d / (16 * time.Millisecond))
	for range steps {
		tt.Advance(16 * time.Millisecond)
	}
}

func swipeMobile(tt *ui.Tester, from, to ui.Point) {
	tt.FingerDown(from)
	const n = 8
	for i := 1; i <= n; i++ {
		f := float32(i) / n
		tt.FingerMove(ui.Point{X: from.X + (to.X-from.X)*f, Y: from.Y + (to.Y-from.Y)*f})
		tt.Advance(16 * time.Millisecond)
	}
	advanceMobile(tt, 200*time.Millisecond)
	tt.FingerUp(to)
	advanceMobile(tt, time.Second)
}

func TestMobileAdaptiveShellBottomBarAndDrawer(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	_, err := app.eng.CreateList(engine.List{Title: "Work Projects", Kind: "task_list"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 390, 844)
	defer tt.Close()

	if _, ok := tt.Find("底部导航栏"); !ok {
		t.Fatalf("expected 底部导航栏 in 390x844 compact layout")
	}
	if _, ok := tt.Find("打开导航抽屉"); !ok {
		t.Fatalf("expected 打开导航抽屉 in compact TopBar")
	}
	if _, ok := tt.Find("主导航"); ok {
		t.Fatalf("did not expect desktop 主导航 sidebar in 390x844 compact layout")
	}

	if err := tt.Click("收件箱"); err != nil {
		t.Fatalf("click 收件箱 tab: %v", err)
	}
	tt.Frame()
	if got := app.navID.Peek(); got != "inbox" || app.mobileTab.Peek() != 1 {
		t.Fatalf("expected inbox/tab=1, got nav=%q tab=%d", got, app.mobileTab.Peek())
	}

	if err := tt.Click("日程"); err != nil {
		t.Fatalf("click 日程 tab: %v", err)
	}
	tt.Frame()
	if got := app.navID.Peek(); got != "calendar" || app.mobileTab.Peek() != 2 || app.calViewMode.Peek() != calModeDay {
		t.Fatalf("expected calendar/tab=2/dayMode, got nav=%q tab=%d calMode=%d", got, app.mobileTab.Peek(), app.calViewMode.Peek())
	}

	if err := tt.Click("全部"); err != nil {
		t.Fatalf("click 全部 tab: %v", err)
	}
	tt.Frame()
	if got := app.navID.Peek(); got != "all" || app.mobileTab.Peek() != 3 {
		t.Fatalf("expected all/tab=3, got nav=%q tab=%d", got, app.mobileTab.Peek())
	}

	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置 tab: %v", err)
	}
	tt.Frame()
	if got := app.navID.Peek(); got != "settings" || app.mobileTab.Peek() != 4 {
		t.Fatalf("expected settings/tab=4, got nav=%q tab=%d", got, app.mobileTab.Peek())
	}

	if err := tt.Click("今日"); err != nil {
		t.Fatalf("click 今日 tab: %v", err)
	}
	tt.Frame()
	if got := app.navID.Peek(); got != "today" || app.mobileTab.Peek() != 0 {
		t.Fatalf("expected today/tab=0, got nav=%q tab=%d", got, app.mobileTab.Peek())
	}

	if err := tt.Click("打开导航抽屉"); err != nil {
		t.Fatalf("open drawer: %v", err)
	}
	advanceMobile(tt, 600*time.Millisecond)
	if _, ok := tt.Find("关闭抽屉"); !ok {
		t.Fatalf("expected drawer to open with 关闭抽屉 button")
	}

	if err := tt.Click("导航清单: Work Projects"); err != nil {
		t.Fatalf("click drawer list row: %v", err)
	}
	advanceMobile(tt, 600*time.Millisecond)
	if got := app.navID.Peek(); !strings.HasPrefix(got, "list:") {
		t.Fatalf("expected navID list:*, got %q", got)
	}
	if app.mobileTab.Peek() != -1 {
		t.Fatalf("expected mobileTab=-1 when viewing custom list from drawer, got %d", app.mobileTab.Peek())
	}
	if app.mobileDrawerOpen.Peek() {
		t.Fatalf("expected drawer to auto-close after selecting list")
	}

	// Verify tapping 今日 bottom tab after visiting custom list navigates back to today cleanly.
	if err := tt.Click("今日"); err != nil {
		t.Fatalf("return to 今日 from custom list: %v", err)
	}
	tt.Frame()
	if got := app.navID.Peek(); got != "today" || app.mobileTab.Peek() != 0 {
		t.Fatalf("expected today/tab=0 after returning from list, got nav=%q tab=%d", got, app.mobileTab.Peek())
	}

	assertNoUntracked(t, tt)
}

func TestMobileTaskQuickAddInspectorSheetAndUndo(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	tt := ui.NewTester(app.View, 390, 844)
	defer tt.Close()

	if err := tt.Focus("新待办标题"); err != nil {
		t.Fatalf("focus quick add: %v", err)
	}
	tt.Type("Buy oat milk")
	if err := tt.Click("添加"); err != nil {
		t.Fatalf("click 添加: %v", err)
	}
	tt.Frame()

	if !tt.HasText("Buy oat milk") {
		t.Fatalf("expected created task in mobile UI, got texts=%q", tt.Texts())
	}
	if app.mobileInspectorOpen.Peek() {
		t.Fatalf("quick-add must NOT auto-open mobile inspector sheet")
	}

	if err := tt.Click("查看任务: Buy oat milk"); err != nil {
		t.Fatalf("tap mobile task row: %v", err)
	}
	advanceMobile(tt, 600*time.Millisecond)
	if !app.mobileInspectorOpen.Peek() {
		t.Fatalf("expected inspector sheet to open on task tap")
	}
	if !tt.HasText("属性详情") {
		t.Fatalf("expected 属性详情 sheet header")
	}

	if err := tt.Click("关闭详情"); err != nil {
		t.Fatalf("close inspector sheet: %v", err)
	}
	advanceMobile(tt, 600*time.Millisecond)
	if app.mobileInspectorOpen.Peek() {
		t.Fatalf("expected inspector sheet to close")
	}

	rowRect, ok := tt.Find("查看任务: Buy oat milk")
	if !ok {
		t.Fatalf("could not locate task row bounds for swipe")
	}
	startX := rowRect.X + rowRect.W - 8
	if startX > 370 {
		startX = 370
	}
	midY := rowRect.Y + rowRect.H/2
	swipeMobile(tt, ui.Point{X: startX, Y: midY}, ui.Point{X: 160, Y: midY})

	if err := tt.Click("删除"); err != nil {
		t.Fatalf("click swipe 删除 action: %v", err)
	}
	advanceMobile(tt, 200*time.Millisecond)

	active, err := app.eng.GetAllActiveTasks()
	if err != nil {
		t.Fatalf("GetAllActiveTasks: %v", err)
	}
	if len(active) != 0 {
		t.Fatalf("expected task soft-deleted after swipe delete, active=%+v", active)
	}
	if !tt.HasText("撤销") {
		t.Fatalf("expected Undo toast after swipe delete, texts=%q", tt.Texts())
	}

	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("click 撤销 toast: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Buy oat milk") {
		t.Fatalf("expected task restored after Undo, texts=%q", tt.Texts())
	}

	assertNoUntracked(t, tt)
}

func TestMobileCalendarDayMonthPoolSheetAndFAB(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	if _, err := app.eng.CreateTask(engine.Task{Title: "Prepare sprint demo"}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 390, 844)
	defer tt.Close()

	if err := tt.Click("日程"); err != nil {
		t.Fatalf("switch to 日程 tab: %v", err)
	}
	tt.Frame()
	if app.calViewMode.Peek() != calModeDay {
		t.Fatalf("expected calModeDay in compact layout, got %d", app.calViewMode.Peek())
	}

	if err := tt.Click("打开待排期任务"); err != nil {
		t.Fatalf("open backlog pool sheet: %v", err)
	}
	advanceMobile(tt, 600*time.Millisecond)
	if !app.mobilePoolSheetOpen.Peek() || !tt.HasText("待排期任务池") {
		t.Fatalf("expected pool sheet to open with 待排期任务池")
	}

	if err := tt.Click("排期 Prepare sprint demo"); err != nil {
		t.Fatalf("click + 排期 in sheet: %v", err)
	}
	advanceMobile(tt, 600*time.Millisecond)
	if app.mobilePoolSheetOpen.Peek() {
		t.Fatalf("expected pool sheet to auto-close after scheduling task")
	}
	if !tt.HasText("时间块 · 14:00–15:00") {
		t.Fatalf("expected scheduled time block on day timeline, texts=%q", tt.Texts())
	}

	if err := tt.Click("快速添加"); err != nil {
		t.Fatalf("click calendar FAB: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("新建日程标题"); err != nil {
		t.Fatalf("focus event modal title from FAB: %v", err)
	}
	tt.Type("Evening Run")
	if err := tt.Click("创建日程"); err != nil {
		t.Fatalf("click 创建日程: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Evening Run") {
		t.Fatalf("expected created event Evening Run in calendar view, texts=%q", tt.Texts())
	}

	if err := tt.Click("月视图"); err != nil {
		t.Fatalf("switch to 月视图: %v", err)
	}
	tt.Frame()
	if app.calViewMode.Peek() != calModeMonth {
		t.Fatalf("expected calModeMonth, got %d", app.calViewMode.Peek())
	}
	if !tt.HasText("Evening Run") {
		t.Fatalf("expected Evening Run chip in month view, texts=%q", tt.Texts())
	}

	assertNoUntracked(t, tt)
}

func TestMobileSettingsFiveTabsCompact(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	tt := ui.NewTester(app.View, 390, 844)
	defer tt.Close()

	if err := tt.Click("设置"); err != nil {
		t.Fatalf("click 设置 tab: %v", err)
	}
	tt.Frame()
	if !tt.HasText("外观与配色") {
		t.Fatalf("expected tab 0 外观与配色 content")
	}

	cases := []struct {
		tabButton string
		wantIdx   int
		wantText  string
	}{
		{"服务器与同步", 1, "端到端加密库 (E2EE)"},
		{"ICS 订阅", 2, "外部 ICS 日历订阅"},
		{"冲突副本", 3, "备注冲突副本处理"},
		{"工作日历", 4, "个性化工作日历方案"},
		{"外观与偏好", 0, "外观与配色"},
	}
	for _, tc := range cases {
		if err := tt.Click(tc.tabButton); err != nil {
			t.Fatalf("click settings tab %q: %v", tc.tabButton, err)
		}
		tt.Frame()
		if app.settingsTab.Peek() != tc.wantIdx {
			t.Fatalf("after clicking %q: expected settingsTab=%d, got %d", tc.tabButton, tc.wantIdx, app.settingsTab.Peek())
		}
		if !tt.HasText(tc.wantText) {
			t.Fatalf("after clicking %q: expected text %q, texts=%q", tc.tabButton, tc.wantText, tt.Texts())
		}
	}

	assertNoUntracked(t, tt)
}

func TestResponsiveBreakpointDesktopVsMobile(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if _, ok := tt.Find("主导航"); !ok {
		t.Fatalf("expected desktop 主导航 at 1280x820")
	}
	if _, ok := tt.Find("底部导航栏"); ok {
		t.Fatalf("did not expect 底部导航栏 at 1280x820")
	}

	tt.Resize(390, 844)
	tt.Frame()
	if _, ok := tt.Find("底部导航栏"); !ok {
		t.Fatalf("expected 底部导航栏 after resize to 390x844")
	}
	if _, ok := tt.Find("主导航"); ok {
		t.Fatalf("did not expect 主导航 after resize to 390x844")
	}

	tt.Resize(1280, 820)
	tt.Frame()
	if _, ok := tt.Find("主导航"); !ok {
		t.Fatalf("expected desktop 主导航 restored after resize back to 1280x820")
	}
	if _, ok := tt.Find("底部导航栏"); ok {
		t.Fatalf("did not expect 底部导航栏 after resize back to 1280x820")
	}

	assertNoUntracked(t, tt)
}
