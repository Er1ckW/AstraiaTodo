package main

import (
	"fmt"
	"strings"

	"astraia-todo/pkg/engine"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

func (a *App) renderCommandPalette() {
	c := ui.Current()
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		a.paletteState.Open.Set(true)
	})

	items := func() []command.Item {
		out := []command.Item{
			{ID: "nav:today", Title: "前往：今日", Detail: "智能视图", Keywords: "today jinri star"},
			{ID: "nav:inbox", Title: "前往：收件箱", Detail: "智能视图", Keywords: "inbox shoujianxiang"},
			{ID: "nav:calendar", Title: "前往：日程与时间块", Detail: "日历规划", Keywords: "calendar event timeblock richeng"},
			{ID: "view:month", Title: "切换日程月视图", Detail: "整月排期概览", Keywords: "month calendar yueshitu"},
			{ID: "view:week", Title: "切换日程周视图", Detail: "7 天小时时间轴", Keywords: "week timeline zhoushitu"},
			{ID: "view:day", Title: "切换日程日视图", Detail: "单日专注时间轴", Keywords: "day timeline rishitu"},
			{ID: "nav:all", Title: "前往：全部待办", Detail: "智能视图", Keywords: "all anytime quanbu"},
			{ID: "nav:completed", Title: "前往：已完成", Detail: "日志簿", Keywords: "completed logbook done yiwanchen"},

			{ID: "act:new_task", Title: "新建待办任务", Detail: "聚焦快速输入框", Keywords: "new task todo xinjian", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyN}},
			{ID: "act:new_event", Title: "新建日程 (Event)", Detail: "日历时间流事件", Keywords: "new event richeng"},
			{ID: "act:new_list", Title: "新建清单", Detail: "管理待办与子任务", Keywords: "new list project qingdan"},
			{ID: "act:new_calendar", Title: "新建日历", Detail: "管理个人日程事件", Keywords: "new calendar rili"},
			{ID: "act:new_subscription", Title: "订阅外部日历 (ICS)", Detail: "只读赛程与节假日订阅", Keywords: "new subscription ics dingyue"},
			{ID: "act:new_tag", Title: "新建标签", Detail: "标签分类", Keywords: "new tag biaoqian"},
			{ID: "act:toggle_inspector", Title: "显示 / 隐藏右侧详情栏", Detail: "切换三栏右侧面板", Keywords: "inspector panel hide show xiangqing", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyBackslash}},
			{ID: "act:sync", Title: "立即同步", Detail: a.syncStatus.Get(), Keywords: "sync tongbu", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyR}, Disabled: !a.vaultUnlocked.Get()},
			{ID: "act:open_settings", Title: "打开设置", Detail: "外观、同步、订阅与冲突", Keywords: "settings preferences shezhi", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyComma}},
			{ID: "act:open_sync", Title: "同步与 E2EE 加密设置", Detail: "配置服务器与主密码", Keywords: "sync e2ee vault password"},
			{ID: "act:open_subs", Title: "管理外部 ICS 订阅", Detail: "F1 / NBA / 节假日只读订阅", Keywords: "ics subscription feed"},
			{ID: "act:open_conflicts", Title: "查看备注冲突副本", Detail: fmt.Sprintf("%d 项待处理", a.conflictCount.Get()), Keywords: "conflict merge chongtu"},
			{ID: "act:toggle_theme", Title: "切换浅色 / 深色外观", Detail: "Things 3 主题", Keywords: "theme dark light zhuti"},
		}

		for _, l := range a.lists.Get() {
			itemID := "list:" + l.ID
			itemTitle := "清单：" + l.Title
			detail := "清单"
			if l.Kind == "calendar" {
				itemID = "cal:" + l.ID
				itemTitle = "日历：" + l.Title
				detail = "日历"
			}
			out = append(out, command.Item{
				ID:       itemID,
				Title:    itemTitle,
				Detail:   detail,
				Keywords: "list calendar " + l.Title,
			})
		}
		for _, sub := range a.subscriptions.Get() {
			out = append(out, command.Item{
				ID:       "sub:" + sub.ID,
				Title:    "订阅日历：" + sub.Title,
				Detail:   "只读订阅",
				Keywords: "subscription sub calendar ics " + sub.Title,
			})
		}
		for _, tg := range a.tags.Get() {
			out = append(out, command.Item{
				ID:       "tag:" + tg.ID,
				Title:    "标签：#" + tg.Name,
				Detail:   "按标签筛选",
				Keywords: "tag " + tg.Name,
			})
		}
		for _, t := range a.activePoolTasks.Get() {
			detail := "待办"
			if t.DueDate != nil && *t.DueDate != "" {
				detail = "截止 " + *t.DueDate
			}
			if t.Priority > 0 {
				detail += " · P" + fmt.Sprint(t.Priority)
			}
			out = append(out, command.Item{
				ID:       "task:" + t.ID,
				Title:    t.Title,
				Detail:   detail,
				Keywords: t.Notes,
			})
		}
		return out
	}

	command.Palette(a.paletteState, items, func(id string) {
		a.runPaletteCommand(c, id)
	})
}

func (a *App) runPaletteCommand(c *ui.Context, id string) {
	switch {
	case strings.HasPrefix(id, "nav:"):
		a.navID.Set(strings.TrimPrefix(id, "nav:"))
		a.RefreshAll()
	case id == "view:month":
		a.navID.Set("calendar")
		a.SetCalendarViewMode(calModeMonth)
	case id == "view:week":
		a.navID.Set("calendar")
		a.SetCalendarViewMode(calModeWeek)
	case id == "view:day":
		a.navID.Set("calendar")
		a.SetCalendarViewMode(calModeDay)
	case strings.HasPrefix(id, "list:"):
		a.navID.Set(id)
		a.RefreshAll()
	case strings.HasPrefix(id, "cal:"):
		a.navID.Set(id)
		a.RefreshAll()
	case strings.HasPrefix(id, "sub:"):
		a.navID.Set(id)
		a.RefreshAll()
	case strings.HasPrefix(id, "tag:"):
		a.navID.Set(id)
		a.RefreshAll()
	case strings.HasPrefix(id, "task:"):
		taskID := strings.TrimPrefix(id, "task:")
		a.navID.Set("all")
		a.RefreshAll()
		a.SelectTaskAndReveal(c, taskID)
	case id == "act:new_task":
		if isCalendarNav(a.navID.Peek()) || a.navID.Peek() == "completed" {
			a.navID.Set("today")
			a.RefreshAll()
		}
		ui.Flush()
		if a.quickAddFocusEl != nil {
			a.quickAddFocusEl.Focus()
		}
	case id == "act:new_event":
		a.openNewEventModal(a.calFocusDate.Peek().Format("2006-01-02"), "18:00", "20:00", false)
	case id == "act:new_list":
		a.draftNewListKind.Set("task_list")
		a.showNewListModal.Set(true)
	case id == "act:new_calendar":
		a.draftNewListKind.Set("calendar")
		a.showNewListModal.Set(true)
	case id == "act:new_subscription":
		a.showNewSubModal.Set(true)
	case id == "act:new_tag":
		a.showNewTagModal.Set(true)
	case id == "act:toggle_inspector":
		if isCompactViewportPeek(c) {
			if a.selectedTaskID.Peek() != "" || a.selectedEventID.Peek() != "" {
				a.mobileInspectorOpen.Set(!a.mobileInspectorOpen.Peek())
			}
			return
		}
		a.ToggleInspector()
	case id == "act:sync":
		a.RunSync(c, func(stats engine.SyncStats, err error) {
			if err != nil {
				c.Toast("同步失败: " + err.Error())
			} else {
				c.Toast(fmt.Sprintf("同步完成（拉取 %d，推送 %d）", stats.PulledChanges, stats.PushedChanges))
			}
		})
	case id == "act:open_settings":
		a.OpenSettings(0)
	case id == "act:open_sync":
		a.OpenSettings(1)
	case id == "act:open_subs":
		a.OpenSettings(2)
	case id == "act:open_conflicts":
		a.OpenSettings(3)
	case id == "act:toggle_theme":
		a.themeMode.Update(func(m int) int {
			if m == 2 {
				return 1
			}
			return 2
		})
	}
}
