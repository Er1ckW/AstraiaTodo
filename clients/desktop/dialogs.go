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
	a.newSubDialog(c)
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

	ui.Dialog(a.showNewListModal, func(panel ui.Element) {
		panel.Style(s.Width(modalPanelWidth(c, 400)), s.MaxWidth(s.Percent(94)), s.Padding(18), s.Gap(12))
		isCal := a.draftNewListKind.Peek() == "calendar"
		colorSig := ui.NewSignal("#2F80ED")

		headerTitle := "新建清单"
		headerDesc := "管理待办任务、子任务与截止时间；设了日期或时间块的任务会自动汇入总日历"
		namePlaceholder := "例如：工作项目 / 生活采购"
		if isCal {
			headerTitle = "新建日历"
			headerDesc = "管理个人日程事件 (Event)，支持在左侧快捷开关是否叠加显示在总日历中"
			namePlaceholder = "例如：个人日程 / 赛事安排"
		}

		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text(headerTitle).Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text(headerDesc).Style(mutedSmallStyle)
		})

		submit := func() {
			title := strings.TrimSpace(titleSig.Peek())
			if title == "" {
				return
			}
			kind := "task_list"
			newList := engine.List{
				Title: title,
				Kind:  kind,
			}
			if isCal {
				newList.Kind = "calendar"
				if col := strings.TrimSpace(colorSig.Peek()); col != "" {
					newList.Color = &col
				}
			}
			l, err := a.eng.CreateList(newList)
			if err != nil {
				c.Toast("创建失败: " + err.Error())
				return
			}
			titleSig.Set("")
			a.showNewListModal.Set(false)
			if isCal {
				a.navID.Set("cal:" + l.ID)
			} else {
				a.navID.Set("list:" + l.ID)
			}
			a.RefreshAll()
		}

		ui.Form(func() {
			ui.Field("名称", func() {
				ui.TextInput(titleSig).Placeholder(namePlaceholder).OnSubmit(submit).Label("新建清单名称").Style(s.Width(s.Fill))
			})
			if isCal {
				ui.Field("日历配色", func() {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
						for _, hex := range calendarColorSwatches {
							h := hex
							ui.Button("").
								Label("日历初始配色 " + h).
								OnClick(func() { colorSig.Set(h) }).
								Style(
									s.Width(20),
									s.Height(20),
									s.Radius(10),
									s.Padding(0),
									s.Background(s.Hex(h)),
									s.BorderWidth(2),
									s.BorderColor(s.Palette.Background),
									s.When(func() bool { return strings.EqualFold(colorSig.Get(), h) }, s.BorderColor(s.Palette.Text)),
								)
						}
					})
				})
			}
		})
		ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").OnClick(func() { a.showNewListModal.Set(false) })
			ui.PrimaryButton("创建").OnClick(submit)
		})
	})
}

func (a *App) newSubDialog(c *ui.Context) {
	titleSig := ui.NewSignal("")
	urlSig := ui.NewSignal("")

	ui.Dialog(a.showNewSubModal, func(panel ui.Element) {
		panel.Style(s.Width(modalPanelWidth(c, 430)), s.MaxWidth(s.Percent(94)), s.Padding(18), s.Gap(12))
		colorSig := ui.NewSignal("#7C5CFA")

		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("订阅外部日历 (ICS · 只读)").Style(s.FontSize(16), s.FontWeight(s.Bold))
			ui.Text("日程内容来自外部 .ics 源，严格只读且仅缓存本地").Style(mutedSmallStyle)
		})

		submit := func() {
			title := strings.TrimSpace(titleSig.Peek())
			rawURL := strings.TrimSpace(urlSig.Peek())
			if title == "" || rawURL == "" {
				c.Toast("请填写订阅名称与 .ics 地址")
				return
			}
			col := strings.TrimSpace(colorSig.Peek())
			var colPtr *string
			if col != "" {
				colPtr = &col
			}
			created, err := a.eng.CreateCalendarSubscription(engine.CalendarSubscription{
				Title:   title,
				URL:     rawURL,
				Color:   colPtr,
				Enabled: true,
			})
			if err != nil {
				c.Toast("添加订阅失败: " + err.Error())
				return
			}
			titleSig.Set("")
			urlSig.Set("")
			a.showNewSubModal.Set(false)
			a.navID.Set("sub:" + created.ID)
			a.RefreshAll()
			a.RefreshSingleSubscription(c, created.ID, func(err error) {
				if err != nil {
					c.Toast("已添加只读订阅「" + created.Title + "」，但暂未拉取成功: " + err.Error())
				} else {
					c.Toast("已订阅并同步只读日历「" + created.Title + "」")
				}
			})
		}

		ui.Form(func() {
			ui.Field("订阅名称", func() {
				ui.TextInput(titleSig).Placeholder("例如：F1 赛程 / 中国法定节假日").OnSubmit(submit).Label("新建订阅名称").Style(s.Width(s.Fill))
			})
			ui.Field("ICS 地址", func() {
				ui.TextInput(urlSig).Placeholder("https:// 或 webcal:// .ics 订阅地址").OnSubmit(submit).Label("新建订阅地址").Style(s.Width(s.Fill))
			})
			ui.Field("显示配色", func() {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					for _, hex := range calendarColorSwatches {
						h := hex
						ui.Button("").
							Label("订阅初始配色 " + h).
							OnClick(func() { colorSig.Set(h) }).
							Style(
								s.Width(20),
								s.Height(20),
								s.Radius(10),
								s.Padding(0),
								s.Background(s.Hex(h)),
								s.BorderWidth(2),
								s.BorderColor(s.Palette.Background),
								s.When(func() bool { return strings.EqualFold(colorSig.Get(), h) }, s.BorderColor(s.Palette.Text)),
							)
					}
				})
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button("打开 ICS 订阅设置").OnClick(func() {
				a.showNewSubModal.Set(false)
				a.OpenSettings(2)
			}).Style(s.FontSize(12))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(func() { a.showNewSubModal.Set(false) })
				ui.PrimaryButton("添加订阅").OnClick(submit)
			})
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

		calNames := []string{"默认日历"}
		calNameToID := map[string]string{"默认日历": ""}
		selCalName := "默认日历"
		draftCal := a.draftEventCalID.Peek()
		var calContainers []engine.List
		titleCounts := map[string]int{}
		for _, l := range a.lists.Peek() {
			if l.Kind == "calendar" {
				calContainers = append(calContainers, l)
				titleCounts[l.Title]++
			}
		}
		for _, l := range calContainers {
			lbl := l.Title
			if titleCounts[l.Title] > 1 {
				lbl = fmt.Sprintf("%s (%s)", l.Title, listKindLabel(l.Kind))
			}
			calNames = append(calNames, lbl)
			calNameToID[lbl] = l.ID
			if l.ID == draftCal {
				selCalName = lbl
			}
		}
		calNameSig := ui.NewSignal(selCalName)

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
			if cid := calNameToID[calNameSig.Peek()]; cid != "" {
				ev.CalendarID = &cid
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
			a.selectedSubID.Set("")
			a.selectedSubEvent.Set(nil)
			a.selectedEventID.Set(created.ID)
			a.RefreshAll()
			c.Toast("已创建日程「" + created.Title + "」")
		}
		ui.Form(func() {
			ui.Field("日程标题", func() {
				ui.TextInput(titleSig).Placeholder("例如：F1 阿布扎比正赛 / 团队例会").OnSubmit(submit).Label("新建日程标题").Style(s.Width(s.Fill))
			})
			ui.Field("所属日历", func() {
				ui.Select(calNameSig, calNames).Label("新建日程所属日历").Style(s.Width(s.Fill))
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
