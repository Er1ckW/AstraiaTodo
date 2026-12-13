package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"astraia-todo/pkg/engine"

	"github.com/egoist/mygo/ui"
)

func TestUXPhase1ProjectInspectorDrawerAndProgress(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	proj, err := app.eng.CreateList(engine.List{
		Title: "产品发布计划",
		Kind:  "hybrid",
	})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	lid := proj.ID
	t1, err := app.eng.CreateTask(engine.Task{Title: "完成核心重构", ListID: &lid})
	if err != nil {
		t.Fatalf("CreateTask t1: %v", err)
	}
	t2, err := app.eng.CreateTask(engine.Task{Title: "编写发布文档", ListID: &lid})
	if err != nil {
		t.Fatalf("CreateTask t2: %v", err)
	}
	if _, err := app.eng.CompleteTask(t1.ID, now); err != nil {
		t.Fatalf("CompleteTask t1: %v", err)
	}
	app.navID.Set("list:" + proj.ID)
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Drawer starts collapsed for a clean list view
	if app.showInspector.Peek() || tt.HasText("项目进度") {
		t.Fatalf("expected inspector drawer collapsed initially, open=%v", app.showInspector.Peek())
	}

	// Click project info button in middle pane header -> opens Project Notion Page Drawer with progress stats
	if err := tt.Click("查看项目详情"); err != nil {
		t.Fatalf("click 查看项目详情: %v", err)
	}
	tt.Frame()
	if !app.showInspector.Peek() || !tt.HasText("项目进度") || !tt.HasText("1 / 2 已完成 (50%)") {
		t.Fatalf("expected Project Inspector Drawer with 50%% progress, texts=%q", tt.Texts())
	}

	// Unset project target due date is hidden initially, then revealed via "+ 添加属性" & auto-saved on Enter
	if _, ok := tt.Find("详情项目截止日期"); ok {
		t.Fatalf("expected unset project target due date hidden initially")
	}
	if err := tt.Click("添加属性"); err != nil {
		t.Fatalf("click 添加属性: %v", err)
	}
	tt.Frame()
	if err := tt.Click("添加内置属性: 截止目标"); err != nil {
		t.Fatalf("add project target due date property: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("详情项目截止日期"); err != nil {
		t.Fatalf("focus project due date: %v", err)
	}
	tt.Type("2026-12-31")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	savedList, err := app.eng.GetList(proj.ID)
	if err != nil {
		t.Fatalf("GetList: %v", err)
	}
	if savedList.DueDate() != "2026-12-31" {
		t.Fatalf("expected auto-saved project due_date=2026-12-31, got %q", savedList.DueDate())
	}

	// Edit project notes live -> auto-saved to ext.astraia.notes
	if err := tt.Focus("详情项目备注"); err != nil {
		t.Fatalf("focus project notes: %v", err)
	}
	tt.Type("Q4 里程碑说明")
	tt.Frame()
	savedList, _ = app.eng.GetList(proj.ID)
	if !strings.Contains(savedList.Notes(), "Q4 里程碑说明") {
		t.Fatalf("expected project notes persisted, got %q", savedList.Notes())
	}

	// Drill from Project Drawer into one of its tasks (Push onto stack)
	if err := tt.Click("抽屉下钻子任务: " + t2.Title); err != nil {
		t.Fatalf("drill into project task: %v", err)
	}
	tt.Frame()
	if app.selectedTaskID.Peek() != t2.ID || !tt.HasText("添加属性") || !tt.HasText("面包屑跳转: 产品发布计划") {
		t.Fatalf("expected drawer pushed onto task with project breadcrumb, texts=%q", tt.Texts())
	}

	// Click project breadcrumb -> pops back to Project Inspector
	if err := tt.Click("面包屑跳转: 产品发布计划"); err != nil {
		t.Fatalf("click project breadcrumb: %v", err)
	}
	tt.Frame()
	if app.selectedListID.Peek() != proj.ID || !tt.HasText("项目进度") {
		t.Fatalf("expected popped back to Project Inspector, selectedListID=%q texts=%q", app.selectedListID.Peek(), tt.Texts())
	}

	assertNoUntracked(t, tt)
}

func TestUXPhase1DrawerStackDrillDownBreadcrumbsAndClose(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	proj, err := app.eng.CreateList(engine.List{Title: "设计系统", Kind: "hybrid"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	lid := proj.ID
	root, err := app.eng.CreateTask(engine.Task{Title: "重构组件库", ListID: &lid})
	if err != nil {
		t.Fatalf("CreateTask root: %v", err)
	}
	rid := root.ID
	child, err := app.eng.CreateTask(engine.Task{Title: "设计按钮规范", ParentID: &rid, ListID: &lid})
	if err != nil {
		t.Fatalf("CreateTask child: %v", err)
	}
	cid := child.ID
	grand, err := app.eng.CreateTask(engine.Task{Title: "核对暗色对比度", ParentID: &cid, ListID: &lid})
	if err != nil {
		t.Fatalf("CreateTask grand: %v", err)
	}
	app.navID.Set("list:" + proj.ID)
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Click root task in list -> opens Inspector Drawer with breadcrumb [设计系统 > 重构组件库]
	if err := tt.Click("重构组件库"); err != nil {
		t.Fatalf("click root task: %v", err)
	}
	tt.Frame()
	if !app.showInspector.Peek() || app.selectedTaskID.Peek() != root.ID {
		t.Fatalf("expected drawer opened on root task, open=%v selected=%q", app.showInspector.Peek(), app.selectedTaskID.Peek())
	}
	if !tt.HasText("面包屑跳转: 设计系统") {
		t.Fatalf("expected project breadcrumb in drawer, texts=%q", tt.Texts())
	}

	// Push to child inside drawer
	if err := tt.Click("抽屉下钻子任务: 设计按钮规范"); err != nil {
		t.Fatalf("push child in drawer: %v", err)
	}
	tt.Frame()
	if app.selectedTaskID.Peek() != child.ID || !tt.HasText("面包屑跳转: 重构组件库") || !tt.HasText("子任务") {
		t.Fatalf("expected drawer pushed to child with parent breadcrumb, texts=%q", tt.Texts())
	}

	// Push to grandchild inside drawer
	if err := tt.Click("抽屉下钻子任务: 核对暗色对比度"); err != nil {
		t.Fatalf("push grandchild in drawer: %v", err)
	}
	tt.Frame()
	if app.selectedTaskID.Peek() != grand.ID || !tt.HasText("面包屑跳转: 设计按钮规范") {
		t.Fatalf("expected drawer pushed to grandchild, texts=%q", tt.Texts())
	}

	// Edit notes on grandchild directly inside drawer -> auto-saves
	if err := tt.Focus("详情任务备注: 核对暗色对比度"); err != nil {
		t.Fatalf("focus drawer notes: %v", err)
	}
	tt.Type("WCAG AA >= 4.5:1")
	tt.Frame()
	savedGrand, _ := app.eng.GetTask(grand.ID)
	if !strings.Contains(savedGrand.Notes, "WCAG AA") {
		t.Fatalf("expected grandchild notes saved from drawer, got %q", savedGrand.Notes)
	}

	// Jump straight back to root via breadcrumb
	if err := tt.Click("面包屑跳转: 重构组件库"); err != nil {
		t.Fatalf("jump via breadcrumb to root: %v", err)
	}
	tt.Frame()
	if app.selectedTaskID.Peek() != root.ID {
		t.Fatalf("expected back at root=%s, got %s", root.ID, app.selectedTaskID.Peek())
	}

	// Click blank safe area -> closes drawer cleanly
	if err := tt.Click("列表空白安全区"); err != nil {
		t.Fatalf("click safe area: %v", err)
	}
	tt.Frame()
	if app.showInspector.Peek() || app.selectedTaskID.Peek() != "" {
		t.Fatalf("expected drawer closed on safe-area click, open=%v sel=%q", app.showInspector.Peek(), app.selectedTaskID.Peek())
	}

	// Re-open by clicking root, then dismiss with Esc
	if err := tt.Click("重构组件库"); err != nil {
		t.Fatalf("re-click root task: %v", err)
	}
	tt.Frame()
	if !app.showInspector.Peek() {
		t.Fatalf("expected drawer re-opened")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.showInspector.Peek() {
		t.Fatalf("expected drawer closed on Esc")
	}

	assertNoUntracked(t, tt)
}

func TestUXPhase2Rule1MinimalSubtaskProgressiveDisclosure(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	parent, err := app.eng.CreateTask(engine.Task{Title: "上线检查清单"})
	if err != nil {
		t.Fatalf("CreateTask parent: %v", err)
	}
	pid := parent.ID
	_, err = app.eng.CreateTask(engine.Task{Title: "纯标题子任务", ParentID: &pid})
	if err != nil {
		t.Fatalf("CreateTask plain: %v", err)
	}
	dueFuture := "2026-12-20"
	rich, err := app.eng.CreateTask(engine.Task{
		Title:    "富属性子任务",
		ParentID: &pid,
		DueDate:  &dueFuture,
		Notes:    "包含备注说明",
	})
	if err != nil {
		t.Fatalf("CreateTask rich: %v", err)
	}
	tg, err := app.eng.CreateTag(engine.Tag{Name: "重要"})
	if err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	if _, err := app.eng.AddTaskTag(rich.ID, tg.ID); err != nil {
		t.Fatalf("AddTaskTag: %v", err)
	}
	rid := rich.ID
	if _, err := app.eng.CreateTask(engine.Task{Title: "更深子项", ParentID: &rid}); err != nil {
		t.Fatalf("CreateTask leaf: %v", err)
	}

	app.navID.Set("all")
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	if err := tt.Click("展开任务: 上线检查清单"); err != nil {
		t.Fatalf("expand parent: %v", err)
	}
	tt.Frame()

	// Plain subtask must stay ultra-minimal: no expand chevron, no drill badge
	if !tt.HasText("纯标题子任务") {
		t.Fatalf("expected plain subtask visible")
	}
	if _, ok := tt.Find("展开任务: 纯标题子任务"); ok {
		t.Fatalf("plain subtask without children must not render expand chevron")
	}
	if _, ok := tt.Find("下钻子任务: 纯标题子任务"); ok {
		t.Fatalf("plain subtask without children must not render drill badge")
	}

	// Rich subtask progressively discloses due_date, tag, and child count badge
	if !tt.HasText("富属性子任务") || !tt.HasText("2026-12-20") || !tt.HasText("#重要") || !tt.HasText("1 ›") {
		t.Fatalf("expected rich subtask progressive disclosure badges, texts=%q", tt.Texts())
	}

	assertNoUntracked(t, tt)
}

func TestUXPhase2Rule2TodaySmartFoldingAndParentBreadcrumb(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	today := "2026-12-14"
	future := "2026-12-22"

	// Case A: Both parent and child match Today -> fold matched child indented under parent, no duplicate card
	parentToday, err := app.eng.CreateTask(engine.Task{Title: "发布 V2 版本", DueDate: &today})
	if err != nil {
		t.Fatalf("CreateTask parentToday: %v", err)
	}
	ptID := parentToday.ID
	_, err = app.eng.CreateTask(engine.Task{Title: "核对变更日志", ParentID: &ptID, DueDate: &today})
	if err != nil {
		t.Fatalf("CreateTask childToday: %v", err)
	}
	_, err = app.eng.CreateTask(engine.Task{Title: "下周复盘总结", ParentID: &ptID, DueDate: &future})
	if err != nil {
		t.Fatalf("CreateTask childFuture: %v", err)
	}

	// Case B: Only subtask matches Today (parent unscheduled) -> standalone row with clickable ↳ parent badge
	unschedParent, err := app.eng.CreateTask(engine.Task{Title: "年度规划总纲"})
	if err != nil {
		t.Fatalf("CreateTask unschedParent: %v", err)
	}
	upID := unschedParent.ID
	_, err = app.eng.CreateTask(engine.Task{Title: "提交 Q4 预算", ParentID: &upID, DueDate: &today})
	if err != nil {
		t.Fatalf("CreateTask subOnlyToday: %v", err)
	}

	app.navID.Set("today")
	app.RefreshAll()

	// Top-level slice must NOT duplicate 核对变更日志 as a standalone card
	top := app.tasks.Peek()
	if len(top) != 2 {
		t.Fatalf("expected 2 top-level Today items (parentToday + subOnlyToday), got %d: %+v", len(top), top)
	}

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Without manual expansion, 核对变更日志 is auto-folded beneath 发布 V2 版本, while 下周复盘总结 stays hidden
	if !tt.HasText("发布 V2 版本") || !tt.HasText("核对变更日志") {
		t.Fatalf("expected matched child auto-folded under parent in Today view, texts=%q", tt.Texts())
	}
	if tt.HasText("下周复盘总结") {
		t.Fatalf("unmatched future sibling must stay hidden in auto-folded Today view")
	}
	parentRect, okP := tt.Find("发布 V2 版本")
	childRect, okC := tt.Find("核对变更日志")
	if !okP || !okC || !(childRect.X > parentRect.X && childRect.Y > parentRect.Y) {
		t.Fatalf("expected matched child indented below parent: parent=%+v child=%+v", parentRect, childRect)
	}

	// Subtask-only match renders standalone with clickable ↳ parent breadcrumb
	if !tt.HasText("提交 Q4 预算") || !tt.HasText("↳ 年度规划总纲") {
		t.Fatalf("expected standalone subtask with ↳ parent badge, texts=%q", tt.Texts())
	}
	if err := tt.Click("跳转父任务: 年度规划总纲"); err != nil {
		t.Fatalf("click ↳ parent badge: %v", err)
	}
	tt.Frame()
	if app.selectedTaskID.Peek() != unschedParent.ID {
		t.Fatalf("expected clicking ↳ badge to focus parent=%s, got %s", unschedParent.ID, app.selectedTaskID.Peek())
	}

	assertNoUntracked(t, tt)
}

func TestUXPhase2Rule4MaxTwoLevelsInlineAndFocusDrillDown(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	l0, _ := app.eng.CreateTask(engine.Task{Title: "L0 顶级目标"})
	l0ID := l0.ID
	l1, _ := app.eng.CreateTask(engine.Task{Title: "L1 一级子任务", ParentID: &l0ID})
	l1ID := l1.ID
	l2, _ := app.eng.CreateTask(engine.Task{Title: "L2 二级孙任务", ParentID: &l1ID})
	l2ID := l2.ID
	_, _ = app.eng.CreateTask(engine.Task{Title: "L3 三级深层任务", ParentID: &l2ID})

	app.navID.Set("all")
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Expand L0 -> shows L1 (depth 1)
	if err := tt.Click("展开任务: L0 顶级目标"); err != nil {
		t.Fatalf("expand L0: %v", err)
	}
	tt.Frame()
	if !tt.HasText("L1 一级子任务") {
		t.Fatalf("expected L1 visible under L0")
	}

	// Expand L1 -> shows L2 (depth 2) indented further, but L3 MUST NOT indent inline!
	if err := tt.Click("展开任务: L1 一级子任务"); err != nil {
		t.Fatalf("expand L1: %v", err)
	}
	tt.Frame()
	if !tt.HasText("L2 二级孙任务") {
		t.Fatalf("expected L2 visible under L1")
	}
	if tt.HasText("L3 三级深层任务") {
		t.Fatalf("Rule 4 violation: L3 must NOT render inline beyond 2 indent levels!")
	}
	if _, ok := tt.Find("展开任务: L2 二级孙任务"); ok {
		t.Fatalf("Rule 4 violation: Level 2 row must not render inline expand chevron")
	}
	r1, ok1 := tt.Find("L1 一级子任务")
	r2, ok2 := tt.Find("L2 二级孙任务")
	if !ok1 || !ok2 || !(r2.X > r1.X) {
		t.Fatalf("expected L2 indented deeper than L1: r1=%+v r2=%+v", r1, r2)
	}

	// Click "1 ›" drill-down badge on L2 -> middle pane focuses on L2 with breadcrumb bar and shows L3
	if err := tt.Click("下钻子任务: L2 二级孙任务"); err != nil {
		t.Fatalf("click L2 drill badge: %v", err)
	}
	tt.Frame()
	if app.focusRootTaskID.Peek() != l2.ID {
		t.Fatalf("expected focusRootTaskID=%s, got %s", l2.ID, app.focusRootTaskID.Peek())
	}
	if !tt.HasText("聚焦下钻面包屑") || !tt.HasText("L3 三级深层任务") || !tt.HasText("下钻面包屑: L0 顶级目标") || !tt.HasText("下钻面包屑: L1 一级子任务") {
		t.Fatalf("expected drilled-down view showing L3 & top breadcrumb, texts=%q", tt.Texts())
	}

	// Quick-Add inside drilled-down view creates a direct child under L2
	if err := tt.Focus("新待办标题"); err != nil {
		t.Fatalf("focus quick add: %v", err)
	}
	tt.Type("L3 新增兄弟项")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	l2Children, _ := app.eng.GetSubtasks(l2.ID)
	if len(l2Children) != 2 {
		t.Fatalf("expected Quick-Add inside drilled root to create child under L2, got %d children", len(l2Children))
	}

	// Click breadcrumb to step back up to L0, then exit drill-down back to All view
	if err := tt.Click("下钻面包屑: L0 顶级目标"); err != nil {
		t.Fatalf("click breadcrumb L0: %v", err)
	}
	tt.Frame()
	if app.focusRootTaskID.Peek() != l0.ID || !tt.HasText("L1 一级子任务") {
		t.Fatalf("expected drilled view at L0, focus=%q", app.focusRootTaskID.Peek())
	}
	if err := tt.Click("下钻回到视图"); err != nil {
		t.Fatalf("click exit drill-down: %v", err)
	}
	tt.Frame()
	if app.focusRootTaskID.Peek() != "" || !tt.HasText("L0 顶级目标") {
		t.Fatalf("expected back to normal All view, focus=%q", app.focusRootTaskID.Peek())
	}

	assertNoUntracked(t, tt)
}

func TestUXPhase3Rule3GentlePromptsAndParentConfirm(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	// 1. Completing the last subtask must NOT silently auto-complete parent; shows gentle prompt bar
	pTalk, _ := app.eng.CreateTask(engine.Task{Title: "准备演讲"})
	pTalkID := pTalk.ID
	sSlide, _ := app.eng.CreateTask(engine.Task{Title: "导出 PPT", ParentID: &pTalkID})

	// 2. Parent with unfinished subtasks -> test "仅完成父任务"
	pAudit, _ := app.eng.CreateTask(engine.Task{Title: "季度审计"})
	pAuditID := pAudit.ID
	sAudit1, _ := app.eng.CreateTask(engine.Task{Title: "核对报表", ParentID: &pAuditID})
	sAudit2, _ := app.eng.CreateTask(engine.Task{Title: "归档凭证", ParentID: &pAuditID})

	// 3. Parent with unfinished subtask -> test "连带完成所有子任务"
	pMove, _ := app.eng.CreateTask(engine.Task{Title: "搬家清单"})
	pMoveID := pMove.ID
	sMove1, _ := app.eng.CreateTask(engine.Task{Title: "打包书架", ParentID: &pMoveID})

	app.navID.Set("all")
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Expand 准备演讲 and complete its only subtask 导出 PPT
	if err := tt.Click("展开任务: 准备演讲"); err != nil {
		t.Fatalf("expand 准备演讲: %v", err)
	}
	tt.Frame()
	if err := tt.Click("完成任务: 导出 PPT"); err != nil {
		t.Fatalf("complete 导出 PPT: %v", err)
	}
	tt.Frame()
	tt.Advance(400 * time.Millisecond) // let MoveAnimation(ui.Snappy) finish gliding sibling rows below the new prompt bar

	gotTalk, _ := app.eng.GetTask(pTalk.ID)
	if gotTalk.Status != "todo" {
		t.Fatalf("Rule 3 violation: completing last subtask must NOT silently complete parent, status=%q", gotTalk.Status)
	}
	if !tt.HasText("所有子任务已完成，是否同时完成「准备演讲」？") {
		t.Fatalf("expected gentle inline prompt under 准备演讲, texts=%q", tt.Texts())
	}

	// Dismiss prompt with 忽略 -> prompt disappears, parent stays todo
	if err := tt.Click("忽略完成父任务提示: 准备演讲"); err != nil {
		t.Fatalf("dismiss prompt: %v", err)
	}
	tt.Frame()
	if tt.HasText("所有子任务已完成，是否同时完成「准备演讲」？") {
		t.Fatalf("expected prompt dismissed after clicking 忽略")
	}
	gotTalk, _ = app.eng.GetTask(pTalk.ID)
	if gotTalk.Status != "todo" {
		t.Fatalf("expected parent still todo after dismissing prompt")
	}

	// Uncheck and re-check 导出 PPT -> prompt reappears -> click 同时完成 -> parent becomes done
	if err := tt.Click("完成任务: 导出 PPT"); err != nil {
		t.Fatalf("uncheck 导出 PPT: %v", err)
	}
	tt.Frame()
	if err := tt.Click("完成任务: 导出 PPT"); err != nil {
		t.Fatalf("recheck 导出 PPT: %v", err)
	}
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	if err := tt.Click("确认同时完成父任务: 准备演讲"); err != nil {
		t.Fatalf("confirm 同时完成: %v", err)
	}
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	gotTalk, _ = app.eng.GetTask(pTalk.ID)
	gotSlide, _ := app.eng.GetTask(sSlide.ID)
	if gotTalk.Status != "done" || gotSlide.Status != "done" {
		t.Fatalf("expected both parent and subtask done after confirm, parent=%s sub=%s", gotTalk.Status, gotSlide.Status)
	}

	// Check 季度审计 (2 unfinished subtasks) -> modal appears -> pick 仅完成父任务
	if err := tt.Click("完成任务: 季度审计"); err != nil {
		t.Fatalf("check 季度审计: %v", err)
	}
	tt.Frame()
	if !tt.HasText("包含未完成的子任务") || !tt.HasText("还有 2 个未完成子任务") {
		t.Fatalf("expected confirmation modal for 季度审计, texts=%q", tt.Texts())
	}
	if err := tt.Click("仅完成父任务"); err != nil {
		t.Fatalf("click 仅完成父任务: %v", err)
	}
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	gotAudit, _ := app.eng.GetTask(pAudit.ID)
	gotA1, _ := app.eng.GetTask(sAudit1.ID)
	gotA2, _ := app.eng.GetTask(sAudit2.ID)
	if gotAudit.Status != "done" || gotA1.Status != "todo" || gotA2.Status != "todo" {
		t.Fatalf("expected only parent done and subtasks preserved todo, got p=%s c1=%s c2=%s", gotAudit.Status, gotA1.Status, gotA2.Status)
	}

	// Check 搬家清单 (1 unfinished subtask) -> modal appears -> pick 连带完成所有子任务
	if err := tt.Click("完成任务: 搬家清单"); err != nil {
		t.Fatalf("check 搬家清单: %v", err)
	}
	tt.Frame()
	if err := tt.Click("连带完成所有子任务"); err != nil {
		t.Fatalf("click 连带完成所有子任务: %v", err)
	}
	tt.Frame()
	gotMove, _ := app.eng.GetTask(pMove.ID)
	gotM1, _ := app.eng.GetTask(sMove1.ID)
	if gotMove.Status != "done" || gotM1.Status != "done" {
		t.Fatalf("expected cascade done for 搬家清单, got p=%s c=%s", gotMove.Status, gotM1.Status)
	}

	assertNoUntracked(t, tt)
}

func TestUXPhase3Rule5TabIndentOutdentAndDragPromote(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	workList, err := app.eng.CreateList(engine.List{Title: "工作清单", Kind: "hybrid"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	taskA, _ := app.eng.CreateTask(engine.Task{Title: "主任务 Alpha", SortKey: "a0"})
	taskB, _ := app.eng.CreateTask(engine.Task{Title: "同级任务 Beta", SortKey: "a1"})

	app.navID.Set("all")
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// 1. Select Beta in task list -> press Tab -> Beta indents under Alpha!
	if err := tt.Click("同级任务 Beta"); err != nil {
		t.Fatalf("select Beta: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()

	gotB, _ := app.eng.GetTask(taskB.ID)
	if gotB.ParentID == nil || *gotB.ParentID != taskA.ID {
		t.Fatalf("expected Tab to indent Beta under Alpha (%s), got parent=%v", taskA.ID, gotB.ParentID)
	}

	// 2. Press Shift+Tab -> Beta promotes back to top-level (parent_id = nil)!
	// Click Beta inline row (keeping focus inside middle-pane list) and press Shift+Tab
	if err := tt.Click("查看子任务: 同级任务 Beta"); err != nil {
		t.Fatalf("click inline Beta: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()

	gotB, _ = app.eng.GetTask(taskB.ID)
	if gotB.ParentID != nil {
		t.Fatalf("expected Shift+Tab to outdent Beta back to top-level, got parent=%v", *gotB.ParentID)
	}

	// 3. Re-indent Beta under Alpha, open Alpha in Inspector Drawer, and drag Beta from Inspector Drawer
	//    onto the middle-pane top-level task area -> clears parent_id to promote to standalone top-level task!
	if err := tt.Click("同级任务 Beta"); err != nil {
		t.Fatalf("re-select Beta: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if err := tt.Click("主任务 Alpha"); err != nil {
		t.Fatalf("open Alpha in inspector drawer: %v", err)
	}
	tt.Frame()

	srcRect, okS := tt.Find("抽屉下钻子任务: 同级任务 Beta")
	dstRect, okD := tt.Find("中栏任务容器")
	if !okS || !okD {
		t.Fatalf("expected drag source and middle-pane drop target: okS=%v okD=%v texts=%q", okS, okD, tt.Texts())
	}
	tt.Drag(rectCenter(srcRect), ui.Point{X: dstRect.X + dstRect.W/2, Y: dstRect.Y + 240})
	tt.Frame()

	gotB, _ = app.eng.GetTask(taskB.ID)
	if gotB.ParentID != nil {
		t.Fatalf("expected dragging subtask from drawer onto middle pane to promote it (parent_id=nil), got %v", *gotB.ParentID)
	}

	// 4. Create a subtask Gamma under Alpha and drag it onto left sidebar list "工作清单"
	//    -> clears parent_id AND moves it into 工作清单!
	aID := taskA.ID
	gamma, _ := app.eng.CreateTask(engine.Task{Title: "子任务 Gamma", ParentID: &aID})
	app.RefreshAll()
	tt.Frame()

	gammaRect, okG := tt.Find("抽屉下钻子任务: 子任务 Gamma")
	sidebarListRect, okL := tt.Find("工作清单")
	if !okG || !okL {
		t.Fatalf("expected Gamma in drawer and 工作清单 in sidebar: okG=%v okL=%v", okG, okL)
	}
	tt.Drag(rectCenter(gammaRect), rectCenter(sidebarListRect))
	tt.Frame()

	gotGamma, _ := app.eng.GetTask(gamma.ID)
	if gotGamma.ParentID != nil {
		t.Fatalf("expected dragging subtask to sidebar list to clear parent_id, got %v", *gotGamma.ParentID)
	}
	if gotGamma.ListID == nil || *gotGamma.ListID != workList.ID {
		t.Fatalf("expected dragging subtask to 工作清单 to set list_id=%s, got %v", workList.ID, gotGamma.ListID)
	}

	assertNoUntracked(t, tt)
}

func TestNotionPageInspectorDynamicPropsCustomExtAndFullPage(t *testing.T) {
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)

	task, err := app.eng.CreateTask(engine.Task{Title: "撰写架构方案"})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	app.navID.Set("all")
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	// Open task in Side Peek Notion Page drawer
	if err := tt.Click("撰写架构方案"); err != nil {
		t.Fatalf("open task page: %v", err)
	}
	tt.Frame()
	if !app.showInspector.Peek() || app.inspectorFullPage.Peek() {
		t.Fatalf("expected Side Peek drawer opened (show=%v fullPage=%v)", app.showInspector.Peek(), app.inspectorFullPage.Peek())
	}

	// 1. Vertical Notion Page order: Title -> "+ 添加属性" -> Subtasks -> Markdown Notes
	titleRect, okT := tt.Find("详情任务标题")
	addPropRect, okA := tt.Find("添加属性")
	subInputRect, okS := tt.Find("详情添加子任务: 撰写架构方案")
	notesRect, okN := tt.Find("详情任务备注: 撰写架构方案")
	if !okT || !okA || !okS || !okN {
		t.Fatalf("expected Notion Page sections present: T=%v A=%v S=%v N=%v", okT, okA, okS, okN)
	}
	if !(titleRect.Y < addPropRect.Y && addPropRect.Y < subInputRect.Y && subInputRect.Y < notesRect.Y) {
		t.Fatalf("expected vertical Notion Page order Title < AddProp < Subtasks < Notes, got T=%+v A=%+v S=%+v N=%+v", titleRect, addPropRect, subInputRect, notesRect)
	}

	// 2. Unconfigured built-in properties stay hidden by default
	for _, hiddenLabel := range []string{"详情优先级", "详情截止日期", "详情所属清单"} {
		if _, ok := tt.Find(hiddenLabel); ok {
			t.Fatalf("expected unconfigured property %q hidden by default", hiddenLabel)
		}
	}

	// 3. Borderless title auto-saves cleanly on type + Enter (no Save button needed)
	if err := tt.Focus("详情任务标题"); err != nil {
		t.Fatalf("focus title input: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("撰写同步架构 V2")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	savedTask, _ := app.eng.GetTask(task.ID)
	if savedTask.Title != "撰写同步架构 V2" {
		t.Fatalf("expected auto-saved title '撰写同步架构 V2', got %q", savedTask.Title)
	}

	// 4. Add built-in "截止日期" via "+ 添加属性", edit date, auto-save, then remove via "移除属性: 截止日期"
	if err := tt.Click("添加属性"); err != nil {
		t.Fatalf("click 添加属性: %v", err)
	}
	tt.Frame()
	if err := tt.Click("添加内置属性: 截止日期"); err != nil {
		t.Fatalf("add due date property: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("详情截止日期"); err != nil {
		t.Fatalf("focus due date input: %v", err)
	}
	tt.Type("2026-12-25")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	savedTask, _ = app.eng.GetTask(task.ID)
	if savedTask.DueDate == nil || *savedTask.DueDate != "2026-12-25" {
		t.Fatalf("expected auto-saved due_date=2026-12-25, got %v", savedTask.DueDate)
	}
	if err := tt.Click("移除属性: 截止日期"); err != nil {
		t.Fatalf("remove due date property: %v", err)
	}
	tt.Frame()
	savedTask, _ = app.eng.GetTask(task.ID)
	if savedTask.DueDate != nil {
		t.Fatalf("expected due_date cleared on remove, got %v", *savedTask.DueDate)
	}
	if _, ok := tt.Find("详情截止日期"); ok {
		t.Fatalf("expected 截止日期 hidden again after remove")
	}

	// 5. Create custom property "预计耗时" -> edit "2小时" -> persisted in ext.prop.* -> remove tombstones it
	if err := tt.Click("添加属性"); err != nil {
		t.Fatalf("open add property popover for custom prop: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("新自定义属性名称"); err != nil {
		t.Fatalf("focus custom prop name input: %v", err)
	}
	tt.Type("预计耗时")
	if err := tt.Click("确认新建自定义属性"); err != nil {
		t.Fatalf("confirm create custom property: %v", err)
	}
	tt.Frame()

	if err := tt.Focus("自定义属性: 预计耗时"); err != nil {
		t.Fatalf("focus custom property value input: %v", err)
	}
	tt.Type("2小时")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	savedTask, _ = app.eng.GetTask(task.ID)
	cProps := savedTask.CustomProperties()
	if len(cProps) != 1 || cProps[0].Name != "预计耗时" || cProps[0].Value != "2小时" {
		t.Fatalf("expected custom property 预计耗时=2小时 in ext.prop.*, got %+v", cProps)
	}

	if err := tt.Click("移除属性: 预计耗时"); err != nil {
		t.Fatalf("remove custom property: %v", err)
	}
	tt.Frame()
	savedTask, _ = app.eng.GetTask(task.ID)
	if len(savedTask.CustomProperties()) != 0 {
		t.Fatalf("expected custom property tombstoned after remove, got %+v", savedTask.CustomProperties())
	}
	if _, ok := tt.Find("自定义属性: 预计耗时"); ok {
		t.Fatalf("expected custom property input hidden after remove")
	}

	// 6. Toggle Side Peek -> Full Page mode & test Esc stepping (Full Page -> Side Peek -> Closed)
	if err := tt.Click("切换全页模式"); err != nil {
		t.Fatalf("toggle full page mode: %v", err)
	}
	tt.Frame()
	if !app.inspectorFullPage.Peek() {
		t.Fatalf("expected inspectorFullPage=true after toggle")
	}
	if _, ok := tt.Find("中栏任务容器"); ok {
		t.Fatalf("expected middle task list hidden in Full Page mode")
	}
	fullPanelRect, okFP := tt.Find("属性详情面板")
	if !okFP || fullPanelRect.W <= 800 {
		t.Fatalf("expected wide inspector panel (>800px) in Full Page mode, ok=%v rect=%+v", okFP, fullPanelRect)
	}

	// First Esc steps back to Side Peek
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.inspectorFullPage.Peek() || !app.showInspector.Peek() {
		t.Fatalf("expected first Esc to return to Side Peek, fullPage=%v show=%v", app.inspectorFullPage.Peek(), app.showInspector.Peek())
	}
	if _, ok := tt.Find("中栏任务容器"); !ok {
		t.Fatalf("expected middle task list restored in Side Peek mode")
	}

	// Second Esc closes the drawer completely
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.showInspector.Peek() {
		t.Fatalf("expected second Esc to close inspector drawer")
	}

	assertNoUntracked(t, tt)
}

func TestNotionCalendarLayoutOverflowAndContainerKinds(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	app := newTestApp(t, now)
	app.httpClient = &http.Client{
		Transport: desktopRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			ics := strings.Join([]string{
				"BEGIN:VCALENDAR",
				"VERSION:2.0",
				"BEGIN:VEVENT",
				"UID:f1-yas-2026",
				"DTSTART:20261213T090000Z",
				"DTEND:20261213T110000Z",
				"SUMMARY:F1 大奖赛正赛",
				"LOCATION:Yas Marina Circuit",
				"DESCRIPTION:不可修改测试赛程",
				"URL:https://example.com/f1-race",
				"END:VEVENT",
				"END:VCALENDAR",
				"",
			}, "\r\n")
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(ics)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	pastDue := "2026-12-12"
	overdueTask, err := app.eng.CreateTask(engine.Task{
		Title:   "这是一个新任务",
		DueDate: &pastDue,
	})
	if err != nil {
		t.Fatalf("CreateTask overdue: %v", err)
	}
	app.RefreshAll()

	tt := ui.NewTester(app.View, 1280, 820)
	defer tt.Close()

	findListByTitle := func(title string) engine.List {
		t.Helper()
		lists, err := app.eng.ListLists()
		if err != nil {
			t.Fatalf("ListLists: %v", err)
		}
		for _, l := range lists {
			if l.Title == title {
				return l
			}
		}
		t.Fatalf("expected list %q to exist, got %+v", title, lists)
		return engine.List{}
	}

	countListItem := func(name string) int {
		n := 0
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleListItem && info.Selectable && info.Name == name {
				n++
			}
		}
		return n
	}

	// 1. Orthogonal creation: "+ 新建清单" directly creates task_list (no 3-way kind dropdown)
	if err := tt.Click("+ 新建清单"); err != nil {
		t.Fatalf("click + 新建清单: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("新建容器类型"); ok {
		t.Fatalf("expected 3-way container type select removed from new list dialog")
	}
	if err := tt.Focus("新建清单名称"); err != nil {
		t.Fatalf("focus 新建清单名称: %v", err)
	}
	tt.Type("纯工作清单")
	if err := tt.Click("创建"); err != nil {
		t.Fatalf("click 创建 task_list: %v", err)
	}
	tt.Frame()

	taskList := findListByTitle("纯工作清单")
	if taskList.Kind != "task_list" {
		t.Fatalf("expected 纯工作清单 kind=task_list, got %q", taskList.Kind)
	}
	if app.navID.Peek() != "list:"+taskList.ID {
		t.Fatalf("expected navID list:%s, got %q", taskList.ID, app.navID.Peek())
	}
	if _, ok := tt.Find("查看项目日历"); ok {
		t.Fatalf("task_list must not show 查看项目日历 button")
	}

	// Legacy hybrid record still works cleanly as a task list without "清单+日历" UI clutter
	hybridList, err := app.eng.CreateList(engine.List{
		Title: "历史混合项目",
		Kind:  "hybrid",
	})
	if err != nil {
		t.Fatalf("CreateList legacy hybrid: %v", err)
	}
	app.navID.Set("list:" + hybridList.ID)
	app.RefreshAll()
	tt.Frame()
	if _, ok := tt.Find("查看项目日历"); ok {
		t.Fatalf("legacy hybrid list should behave orthogonally without 查看项目日历 toggle")
	}
	if tt.HasExactText("清单+日历") {
		t.Fatalf("expected 清单+日历 badge removed from sidebar")
	}

	// 2. "+ 新建日历" creates a self-created editable calendar container
	if err := tt.Click("+ 新建日历"); err != nil {
		t.Fatalf("click + 新建日历: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("新建容器类型"); ok {
		t.Fatalf("expected 3-way container type select removed from new calendar dialog")
	}
	if err := tt.Focus("新建清单名称"); err != nil {
		t.Fatalf("focus 新建日历名称: %v", err)
	}
	tt.Type("赛事日历")
	if err := tt.Click("创建"); err != nil {
		t.Fatalf("click 创建 calendar: %v", err)
	}
	tt.Frame()

	calList := findListByTitle("赛事日历")
	if calList.Kind != "calendar" {
		t.Fatalf("expected 赛事日历 kind=calendar, got %q", calList.Kind)
	}
	if app.navID.Peek() != "cal:"+calList.ID {
		t.Fatalf("expected navID cal:%s, got %q", calList.ID, app.navID.Peek())
	}
	if _, ok := tt.Find("日历主标题"); !ok {
		t.Fatalf("expected 日历主标题 rendered on cal:%s view, texts=%q", calList.ID, tt.Texts())
	}
	if err := tt.Click("查看日历详情: 赛事日历"); err != nil {
		t.Fatalf("click 查看日历详情: 赛事日历: %v", err)
	}
	tt.Frame()
	if !app.showInspector.Peek() || !tt.HasText("主题色") || !tt.HasText("日程日历") || tt.HasText("项目进度") {
		t.Fatalf("expected pure calendar inspector with 主题色 & 日程日历 without 项目进度, texts=%q", tt.Texts())
	}
	if _, ok := tt.Find("详情项目类型"); ok {
		t.Fatalf("expected container kind property removed from project/calendar inspector")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	greenHex := "#2BB673"
	teamCal, err := app.eng.CreateList(engine.List{
		Title: "团队日历",
		Kind:  "calendar",
		Color: &greenHex,
	})
	if err != nil {
		t.Fatalf("CreateList teamCal: %v", err)
	}
	if _, err := app.eng.CreateEvent(engine.Event{
		CalendarID: &teamCal.ID,
		Title:      "研发周会",
		StartAt:    "2026-12-13T10:00:00Z",
		EndAt:      "2026-12-13T11:00:00Z",
		Status:     "confirmed",
	}); err != nil {
		t.Fatalf("CreateEvent 研发周会: %v", err)
	}
	app.RefreshAll()
	tt.Frame()

	// 3. Subscribe to external read-only ICS calendar via "+ 订阅日历" dialog -> routed to sub:<id>
	if err := tt.Click("+ 订阅日历"); err != nil {
		t.Fatalf("click + 订阅日历: %v", err)
	}
	tt.Frame()
	if err := tt.Focus("新建订阅名称"); err != nil {
		t.Fatalf("focus 新建订阅名称: %v", err)
	}
	tt.Type("F1 公开赛程")
	if err := tt.Focus("新建订阅地址"); err != nil {
		t.Fatalf("focus 新建订阅地址: %v", err)
	}
	tt.Type("https://example.com/f1.ics")
	if err := tt.Click("添加订阅"); err != nil {
		t.Fatalf("click 添加订阅: %v", err)
	}
	tt.Frame()

	subsList, err := app.eng.ListCalendarSubscriptions()
	if err != nil || len(subsList) != 1 {
		t.Fatalf("expected 1 subscription created, got %+v err=%v", subsList, err)
	}
	sub := subsList[0]
	if app.navID.Peek() != "sub:"+sub.ID {
		t.Fatalf("expected navID sub:%s, got %q", sub.ID, app.navID.Peek())
	}
	if !tt.HasExactText("F1 大奖赛正赛") || !tt.HasExactText("只读") {
		t.Fatalf("expected read-only subscribed event & 只读 badge on sub:<id>, texts=%q", tt.Texts())
	}

	// 4. Create event on cal:<calList.ID> via "+ 新建日程" and verify dropdown excludes task_list/hybrid/subscriptions
	app.navID.Set("cal:" + calList.ID)
	app.calViewMode.Set(calModeWeek)
	app.RefreshAll()
	tt.Frame()

	if err := tt.Click("+ 新建日程"); err != nil {
		t.Fatalf("click + 新建日程: %v", err)
	}
	tt.Frame()
	if app.draftEventCalID.Peek() != calList.ID {
		t.Fatalf("expected draftEventCalID=%q, got %q", calList.ID, app.draftEventCalID.Peek())
	}
	beforeEvCal := countListItem("赛事日历")
	beforeEvTeam := countListItem("团队日历")
	beforeEvTaskList := countListItem("纯工作清单")
	beforeEvSub := countListItem("F1 公开赛程")
	if err := tt.Click("新建日程所属日历"); err != nil {
		t.Fatalf("click 新建日程所属日历: %v", err)
	}
	tt.Frame()
	if countListItem("赛事日历") <= beforeEvCal || countListItem("团队日历") <= beforeEvTeam {
		t.Fatalf("expected self-created calendars offered in event dropdown")
	}
	if countListItem("纯工作清单") != beforeEvTaskList || countListItem("F1 公开赛程") != beforeEvSub {
		t.Fatalf("expected task_list and read-only subscription excluded from 新建日程所属日历")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	if err := tt.Focus("新建日程标题"); err != nil {
		t.Fatalf("focus 新建日程标题: %v", err)
	}
	tt.Type("车手见面会")
	if err := tt.Click("创建日程"); err != nil {
		t.Fatalf("click 创建日程: %v", err)
	}
	tt.Frame()
	createdEv, err := app.eng.GetEvent(app.selectedEventID.Peek())
	if err != nil || createdEv.CalendarID == nil || *createdEv.CalendarID != calList.ID {
		t.Fatalf("expected created event CalendarID=%q, got %+v err=%v", calList.ID, createdEv.CalendarID, err)
	}

	// 5. Sidebar Visibility Toggles (A2) in unified "calendar" view
	if err := tt.Click("筛选日历: 全部"); err != nil {
		t.Fatalf("click 筛选日历: 全部: %v", err)
	}
	tt.Frame()
	if !tt.HasExactText("车手见面会") || !tt.HasExactText("研发周会") || !tt.HasExactText("F1 大奖赛正赛") {
		t.Fatalf("expected all 3 calendars visible in unified calendar view, texts=%q", tt.Texts())
	}

	// Hide 赛事日历 via sidebar eye toggle -> stays in unified view, hides 车手见面会 only
	if err := tt.Click("切换日历显示: 赛事日历"); err != nil {
		t.Fatalf("click 切换日历显示: 赛事日历: %v", err)
	}
	tt.Frame()
	if app.navID.Peek() != "calendar" || !app.IsCalendarHidden(calList.ID) {
		t.Fatalf("expected 赛事日历 toggled hidden while staying on unified calendar")
	}
	if tt.HasExactText("车手见面会") || !tt.HasExactText("研发周会") || !tt.HasExactText("F1 大奖赛正赛") {
		t.Fatalf("expected 车手见面会 hidden while 研发周会 and F1 大奖赛正赛 remain visible, texts=%q", tt.Texts())
	}

	// Hide F1 公开赛程 subscription via sidebar eye toggle -> hides F1 大奖赛正赛 in unified view
	if err := tt.Click("切换订阅显示: F1 公开赛程"); err != nil {
		t.Fatalf("click 切换订阅显示: F1 公开赛程: %v", err)
	}
	tt.Frame()
	subAfterHide, _ := app.eng.GetCalendarSubscription(sub.ID)
	if subAfterHide.Enabled {
		t.Fatalf("expected subscription enabled=false after sidebar eye toggle")
	}
	if tt.HasExactText("F1 大奖赛正赛") || !tt.HasExactText("研发周会") {
		t.Fatalf("expected F1 大奖赛正赛 hidden from unified view after disabling, texts=%q", tt.Texts())
	}

	// Solo-viewing hidden subscription ("sub:<id>") STILL shows its cached schedule + "总日历已隐藏" badge
	if err := tt.Click("筛选订阅: F1 公开赛程"); err != nil {
		t.Fatalf("click 筛选订阅: F1 公开赛程: %v", err)
	}
	tt.Frame()
	if app.navID.Peek() != "sub:"+sub.ID {
		t.Fatalf("expected navID sub:%s, got %q", sub.ID, app.navID.Peek())
	}
	if !tt.HasExactText("F1 大奖赛正赛") || !tt.HasExactText("总日历已隐藏") {
		t.Fatalf("expected solo view of hidden subscription to still show events + hidden indicator, texts=%q", tt.Texts())
	}

	// 6. Strict Read-Only Subscription View & Inspector (A3)
	if _, ok := tt.Find("+ 新建日程"); ok {
		t.Fatalf("read-only subscription view must hide + 新建日程 button")
	}
	if _, ok := tt.Find("切换待排期任务池"); ok || tt.HasExactText("待排期任务池") {
		t.Fatalf("read-only subscription view must hide backlog task pool dock")
	}
	app.showNewEventModal.Set(false)
	tt.Key(ui.Cmd, ui.KeyN)
	tt.Frame()
	if app.showNewEventModal.Peek() {
		t.Fatalf("Cmd+N must not open new event modal inside read-only subscription view")
	}

	if err := tt.Click("F1 大奖赛正赛"); err != nil {
		t.Fatalf("click subscribed event card: %v", err)
	}
	tt.Frame()
	if !app.showInspector.Peek() || !tt.HasExactText("订阅日程 · 只读") || !tt.HasText("不可修改测试赛程") {
		t.Fatalf("expected read-only subEventInspector open, texts=%q", tt.Texts())
	}
	if tt.HasExactText("保存") {
		t.Fatalf("read-only subEventInspector must not show 保存 button")
	}
	if _, ok := tt.Find("详情日程所属日历"); ok {
		t.Fatalf("read-only subEventInspector must not render editable fields")
	}

	// Breadcrumb back to subscriptionInspector -> verify info & change local color swatch
	if err := tt.Click("面包屑跳转: F1 公开赛程"); err != nil {
		t.Fatalf("click breadcrumb to subscription inspector: %v", err)
	}
	tt.Frame()
	if !tt.HasText("外部 ICS 只读订阅") || !tt.HasText("本地主题色") || !tt.HasText("前往设置管理 / 退订") {
		t.Fatalf("expected subscriptionInspector controls, texts=%q", tt.Texts())
	}
	if err := tt.Click("订阅配色 #EE4B6A"); err != nil {
		t.Fatalf("click 订阅配色 #EE4B6A: %v", err)
	}
	tt.Frame()
	subRecolored, _ := app.eng.GetCalendarSubscription(sub.ID)
	if subRecolored.Color == nil || *subRecolored.Color != "#EE4B6A" {
		t.Fatalf("expected subscription local color persisted #EE4B6A, got %+v", subRecolored.Color)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Re-enable both hidden calendars and return to unified calendar view
	if err := tt.Click("切换日历显示: 赛事日历"); err != nil {
		t.Fatalf("re-enable 赛事日历: %v", err)
	}
	if err := tt.Click("切换订阅显示: F1 公开赛程"); err != nil {
		t.Fatalf("re-enable F1 公开赛程: %v", err)
	}
	if err := tt.Click("筛选日历: 全部"); err != nil {
		t.Fatalf("click 筛选日历: 全部: %v", err)
	}
	tt.Frame()
	if !tt.HasExactText("车手见面会") || !tt.HasExactText("研发周会") || !tt.HasExactText("F1 大奖赛正赛") {
		t.Fatalf("expected all 3 calendars visible again after re-enabling, texts=%q", tt.Texts())
	}

	// 7. Open Backlog Dock + Right Inspector on overdue task in Week View, and verify pure calendar/subscription excluded from task "所属清单"
	app.calViewMode.Set(calModeWeek)
	app.showCalDock.Set(true)
	app.selectedListID.Set("")
	app.selectedEventID.Set("")
	app.selectedSubID.Set("")
	app.selectedSubEvent.Set(nil)
	app.inspectorStack.Set(nil)
	app.selectedTaskID.Set(overdueTask.ID)
	app.showInspector.Set(true)
	app.RefreshAll()
	tt.Frame()

	if err := tt.Click("添加属性"); err != nil {
		t.Fatalf("click 添加属性 on overdue task: %v", err)
	}
	tt.Frame()
	if err := tt.Click("添加内置属性: 所属清单"); err != nil {
		t.Fatalf("click 添加内置属性: 所属清单: %v", err)
	}
	tt.Frame()
	beforeInbox := countListItem("收件箱")
	beforePureWork := countListItem("纯工作清单")
	beforeHybrid := countListItem("历史混合项目")
	beforePureCal := countListItem("赛事日历")
	beforeSubItem := countListItem("F1 公开赛程")

	if err := tt.Click("详情所属清单"); err != nil {
		t.Fatalf("click 详情所属清单 dropdown: %v", err)
	}
	tt.Frame()
	if countListItem("收件箱") <= beforeInbox {
		t.Fatalf("expected 详情所属清单 dropdown popup to open with 收件箱 option")
	}
	if countListItem("纯工作清单") <= beforePureWork || countListItem("历史混合项目") <= beforeHybrid {
		t.Fatalf("expected 纯工作清单 and 历史混合项目 in task 所属清单 options")
	}
	if countListItem("赛事日历") != beforePureCal || countListItem("F1 公开赛程") != beforeSubItem {
		t.Fatalf("calendars and subscriptions must be excluded from task 所属清单 options")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !app.showInspector.Peek() {
		t.Fatalf("expected inspector drawer to remain open after closing Select popup")
	}

	// 8. Geometry assertions at both 1280x820 and 1024x760 (Sidebar + Dock + Week Grid + Inspector ALL open)
	assertCalendarGeometry := func(viewLabel string) {
		t.Helper()
		panelRect, okP := tt.Find("属性详情面板")
		if !okP || panelRect.W < 240 {
			t.Fatalf("[%s] expected inspector panel rect W>=240, got ok=%v rect=%+v", viewLabel, okP, panelRect)
		}
		titleRect, okT := tt.Find("日历主标题")
		if !okT || titleRect.H <= 0 || titleRect.H >= 36 {
			t.Fatalf("[%s] expected single-line 日历主标题 (0 < H < 36), got ok=%v rect=%+v", viewLabel, okT, titleRect)
		}
		addRect, okA := tt.Find("+ 新建日程")
		if !okA || addRect.X+addRect.W > panelRect.X+1 || addRect.H >= 40 {
			t.Fatalf("[%s] expected + 新建日程 inside pane & unclipped (right<=%v, H<40), got ok=%v rect=%+v", viewLabel, panelRect.X+1, okA, addRect)
		}
		inspToggleRect, okI := tt.Find("切换详情栏")
		if !okI || inspToggleRect.X+inspToggleRect.W > panelRect.X+1 {
			t.Fatalf("[%s] expected 切换详情栏 inside pane (right<=%v), got ok=%v rect=%+v", viewLabel, panelRect.X+1, okI, inspToggleRect)
		}

		weekdays := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}
		prevX := float32(-1)
		for i, wd := range weekdays {
			wr, okW := tt.Find(wd)
			if !okW {
				t.Fatalf("[%s] missing weekday header %q", viewLabel, wd)
			}
			if wr.H <= 0 || wr.H >= 32 {
				t.Fatalf("[%s] expected single-line weekday label %q (H<32), got rect=%+v", viewLabel, wd, wr)
			}
			if wr.X <= prevX {
				t.Fatalf("[%s] expected strictly increasing X for %q (prevX=%v), got rect=%+v", viewLabel, wd, prevX, wr)
			}
			prevX = wr.X
			if i == len(weekdays)-1 && wr.X+wr.W > panelRect.X+1 {
				t.Fatalf("[%s] expected 周日 inside pane (right<=%v), got rect=%+v", viewLabel, panelRect.X+1, wr)
			}
		}

		overdueRect, okO := tt.Find("逾期")
		if !okO || overdueRect.H <= 0 || overdueRect.H >= 28 {
			t.Fatalf("[%s] expected single-line compact 逾期 badge (H<28), got ok=%v rect=%+v", viewLabel, okO, overdueRect)
		}
		cbRect, okCB := tt.Find("完成日历待办: 这是一个新任务")
		if !okCB || cbRect.H <= 0 || cbRect.H >= 36 {
			t.Fatalf("[%s] expected compact due task checkbox row (H<36), got ok=%v rect=%+v", viewLabel, okCB, cbRect)
		}
		satColRect, okCol := tt.Find("时间轴列: 2026-12-12")
		if !okCol {
			t.Fatalf("[%s] missing timeline column 时间轴列: 2026-12-12", viewLabel)
		}
		if cbRect.X < satColRect.X-1 || cbRect.X+cbRect.W > satColRect.X+satColRect.W+1 {
			t.Fatalf("[%s] expected due task checkbox %+v bounded within Saturday column %+v", viewLabel, cbRect, satColRect)
		}
	}

	assertCalendarGeometry("1280x820")

	tt.Resize(1024, 760)
	tt.Frame()
	assertCalendarGeometry("1024x760")

	// 9. Collapsible Backlog Dock toggle
	if err := tt.Click("切换待排期任务池"); err != nil {
		t.Fatalf("click 切换待排期任务池 (hide): %v", err)
	}
	tt.Frame()
	if app.showCalDock.Peek() || tt.HasExactText("待排期任务池") {
		t.Fatalf("expected backlog dock hidden after toggle (showCalDock=%v)", app.showCalDock.Peek())
	}
	if err := tt.Click("切换待排期任务池"); err != nil {
		t.Fatalf("click 切换待排期任务池 (show): %v", err)
	}
	tt.Frame()
	if !app.showCalDock.Peek() || !tt.HasExactText("待排期任务池") {
		t.Fatalf("expected backlog dock restored after second toggle (showCalDock=%v)", app.showCalDock.Peek())
	}

	assertNoUntracked(t, tt)
}
