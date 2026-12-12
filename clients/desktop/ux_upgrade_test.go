package main

import (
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

	// Click project info button in middle pane header -> opens Project Inspector Drawer with progress stats
	if err := tt.Click("查看项目详情"); err != nil {
		t.Fatalf("click 查看项目详情: %v", err)
	}
	tt.Frame()
	if !app.showInspector.Peek() || !tt.HasText("项目详情") || !tt.HasText("1 / 2 已完成 (50%)") {
		t.Fatalf("expected Project Inspector Drawer with 50%% progress, texts=%q", tt.Texts())
	}

	// Edit project target due date & save
	if err := tt.Focus("详情项目截止日期"); err != nil {
		t.Fatalf("focus project due date: %v", err)
	}
	tt.Type("2026-12-31")
	tt.Frame()
	if err := tt.Click("保存项目"); err != nil {
		t.Fatalf("click 保存项目: %v", err)
	}
	tt.Frame()
	savedList, err := app.eng.GetList(proj.ID)
	if err != nil {
		t.Fatalf("GetList: %v", err)
	}
	if savedList.DueDate() != "2026-12-31" {
		t.Fatalf("expected saved project due_date=2026-12-31, got %q", savedList.DueDate())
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
	if app.selectedTaskID.Peek() != t2.ID || !tt.HasText("任务属性") || !tt.HasText("面包屑跳转: 产品发布计划") {
		t.Fatalf("expected drawer pushed onto task with project breadcrumb, texts=%q", tt.Texts())
	}

	// Click project breadcrumb -> pops back to Project Inspector
	if err := tt.Click("面包屑跳转: 产品发布计划"); err != nil {
		t.Fatalf("click project breadcrumb: %v", err)
	}
	tt.Frame()
	if app.selectedListID.Peek() != proj.ID || !tt.HasText("项目详情") {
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
	if app.selectedTaskID.Peek() != child.ID || !tt.HasText("面包屑跳转: 重构组件库") || !tt.HasText("子任务属性") {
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
