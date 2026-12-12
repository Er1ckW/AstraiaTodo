package main

import (
	"fmt"
	"strings"
	"time"

	"astraia-todo/pkg/engine"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func modalPanelWidth(c *ui.Context, desktopW float32) float32 {
	if isCompactViewportPeek(c) && desktopW > 350 {
		return 350
	}
	return desktopW
}

func (a *App) renderDialogs() {
	c := ui.Current()
	a.newListDialog(c)
	a.newTagDialog(c)
	a.newEventDialog(c)
	a.parentCompleteDialog(c)
}

// parentCompleteDialog implements Rule 3 confirmation when checking a parent task
// that still has unresolved subtasks.
func (a *App) parentCompleteDialog(c *ui.Context) {
	ui.Dialog(a.showParentCompleteModal, func(panel ui.Element) {
		panel.Style(s.Width(modalPanelWidth(c, 420)), s.MaxWidth(s.Percent(94)), s.Padding(18), s.Gap(12))
		pt := a.pendingParentComplete.Peek()
		title := ""
		unfinished := 0
		if pt != nil {
			title = pt.Title
			if g := a.taskGraph.Peek(); g != nil {
				unfinished = g.UnfinishedDescendantCount(pt.ID)
			}
		}
		ui.Text("包含未完成的子任务").Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(fmt.Sprintf("「%s」还有 %d 个未完成子任务，请选择完成方式：", title, unfinished)).
			Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))

		closeDialog := func() {
			a.showParentCompleteModal.Set(false)
			a.pendingParentComplete.Set(nil)
		}

		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").OnClick(closeDialog)
			ui.Button("仅完成父任务").OnClick(func() {
				cur := a.pendingParentComplete.Peek()
				closeDialog()
				if cur != nil {
					a.completeTaskExecuted(c, *cur, false)
				}
			})
			ui.PrimaryButton("连带完成所有子任务").OnClick(func() {
				cur := a.pendingParentComplete.Peek()
				closeDialog()
				if cur != nil {
					a.completeTaskExecuted(c, *cur, true)
				}
			})
		})
	})
}

func (a *App) newListDialog(c *ui.Context) {
	titleSig := ui.NewSignal("")
	kindSig := ui.NewSignal("hybrid")

	ui.Dialog(a.showNewListModal, func(panel ui.Element) {
		panel.Style(s.Width(modalPanelWidth(c, 380)), s.MaxWidth(s.Percent(94)), s.Padding(18), s.Gap(12))
		ui.Text("新建清单 / 日历").Style(s.FontSize(16), s.FontWeight(s.Bold))
		submit := func() {
			title := strings.TrimSpace(titleSig.Peek())
			if title == "" {
				return
			}
			l, err := a.eng.CreateList(engine.List{
				Title: title,
				Kind:  kindSig.Peek(),
			})
			if err != nil {
				c.Toast("创建失败: " + err.Error())
				return
			}
			titleSig.Set("")
			a.showNewListModal.Set(false)
			a.navID.Set("list:" + l.ID)
			a.RefreshAll()
		}
		ui.Form(func() {
			ui.Field("名称", func() {
				ui.TextInput(titleSig).Placeholder("例如：工作项目 / F1 观赛").OnSubmit(submit).Style(s.Width(s.Fill))
			})
			ui.Field("类型", func() {
				ui.Select(kindSig, []string{"hybrid", "task_list", "calendar"})
			})
		})
		ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").OnClick(func() { a.showNewListModal.Set(false) })
			ui.PrimaryButton("创建").OnClick(submit)
		})
	})
}

func (a *App) newTagDialog(c *ui.Context) {
	nameSig := ui.NewSignal("")

	ui.Dialog(a.showNewTagModal, func(panel ui.Element) {
		panel.Style(s.Width(modalPanelWidth(c, 340)), s.MaxWidth(s.Percent(94)), s.Padding(18), s.Gap(12))
		ui.Text("新建标签").Style(s.FontSize(16), s.FontWeight(s.Bold))
		submit := func() {
			name := strings.TrimSpace(nameSig.Peek())
			if name == "" {
				return
			}
			tg, err := a.eng.CreateTag(engine.Tag{Name: name})
			if err != nil {
				c.Toast("创建标签失败: " + err.Error())
				return
			}
			nameSig.Set("")
			a.showNewTagModal.Set(false)
			a.navID.Set("tag:" + tg.ID)
			a.RefreshAll()
		}
		ui.TextInput(nameSig).Placeholder("标签名称").OnSubmit(submit).Label("标签名称").Style(s.Width(s.Fill))
		ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").OnClick(func() { a.showNewTagModal.Set(false) })
			ui.PrimaryButton("创建标签").OnClick(submit)
		})
	})
}

func parseHHMMToMinutes(hhmm string) (int, bool) {
	hhmm = strings.TrimSpace(hhmm)
	if hhmm == "24:00" {
		return 1440, true
	}
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

func (a *App) newEventDialog(c *ui.Context) {
	titleSig := ui.NewSignal("")
	allDaySig := a.draftEventAllDay
	dateSig := a.draftEventDate
	startTimeSig := a.draftEventStart
	endTimeSig := a.draftEventEnd
	locSig := ui.NewSignal("")
	rruleSig := ui.NewSignal("")

	ui.Dialog(a.showNewEventModal, func(panel ui.Element) {
		panel.Style(s.Width(modalPanelWidth(c, 440)), s.MaxWidth(s.Percent(94)), s.Padding(18), s.Gap(12))
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("新建日程 (Event)").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text("日程随时间流逝，不会触发逾期或要求勾选完成").Style(mutedSmallStyle)
		})
		submit := func() {
			title := strings.TrimSpace(titleSig.Peek())
			d := strings.TrimSpace(dateSig.Peek())
			if title == "" || d == "" {
				c.Toast("请填写标题和日期")
				return
			}
			var startAt, endAt string
			allDay := allDaySig.Peek()
			if allDay {
				parsedDay, err := time.Parse("2006-01-02", d)
				if err != nil {
					c.Toast("全天日期格式必须为 YYYY-MM-DD")
					return
				}
				startAt = d
				endAt = parsedDay.AddDate(0, 0, 1).Format("2006-01-02")
			} else {
				if _, err := time.Parse("2006-01-02", d); err != nil {
					c.Toast("日期格式必须为 YYYY-MM-DD")
					return
				}
				st := strings.TrimSpace(startTimeSig.Peek())
				en := strings.TrimSpace(endTimeSig.Peek())
				if st == "" {
					st = "09:00"
				}
				if en == "" {
					en = "10:00"
				}
				stMin, ok1 := parseHHMMToMinutes(st)
				enMin, ok2 := parseHHMMToMinutes(en)
				if ok1 && ok2 {
					if enMin <= stMin {
						enMin = min(stMin+60, 1440)
					}
					startAt = DayMinutesToRFC3339(d, stMin)
					endAt = DayMinutesToRFC3339(d, enMin)
				} else {
					startAt = d + "T" + st + ":00Z"
					endAt = d + "T" + en + ":00Z"
				}
			}
			ev := engine.Event{
				Title:    title,
				IsAllDay: allDay,
				StartAt:  startAt,
				EndAt:    endAt,
				Status:   "confirmed",
			}
			if l := strings.TrimSpace(locSig.Peek()); l != "" {
				ev.Location = &l
			}
			if r := strings.TrimSpace(rruleSig.Peek()); r != "" {
				ev.RRule = &r
			}
			created, err := a.eng.CreateEvent(ev)
			if err != nil {
				c.Toast("创建日程失败: " + err.Error())
				return
			}
			titleSig.Set("")
			locSig.Set("")
			rruleSig.Set("")
			a.showNewEventModal.Set(false)
			a.selectedTaskID.Set("")
			a.selectedEventID.Set(created.ID)
			a.RefreshAll()
			c.Toast("已创建日程「" + created.Title + "」")
		}
		ui.Form(func() {
			ui.Field("日程标题", func() {
				ui.TextInput(titleSig).Placeholder("例如：F1 阿布扎比正赛 / 团队例会").OnSubmit(submit).Label("新建日程标题").Style(s.Width(s.Fill))
			})
			ui.Field("全天", func() {
				ui.Switch(allDaySig, "全天事件")
			})
			ui.Field("日期", func() {
				ui.TextInput(dateSig).Placeholder("YYYY-MM-DD").Label("新建日程日期").Style(s.Width(130))
			})
			ui.Field("时间段 (UTC)", func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.TextInput(startTimeSig).Placeholder("18:00").Label("新建日程开始").Style(s.Width(75))
					ui.Text("—")
					ui.TextInput(endTimeSig).Placeholder("20:00").Label("新建日程结束").Style(s.Width(75))
				})
			})
			ui.Field("地点", func() {
				ui.TextInput(locSig).Placeholder("可选").Label("新建日程地点").Style(s.Width(s.Fill))
			})
			ui.Field("重复规则", func() {
				ui.TextInput(rruleSig).Placeholder("可选，如 FREQ=WEEKLY;BYDAY=FR").Label("新建日程重复").Style(s.Width(s.Fill))
			})
		})
		ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").OnClick(func() { a.showNewEventModal.Set(false) })
			ui.PrimaryButton("创建日程").OnClick(submit)
		})
	})
}
