package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	calendarHeaderBarStyle = s.Of(
		s.Padding(10, 20),
		s.Gap(10),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)
	dayColDropActiveStyle = s.Of(
		s.BorderColor(s.Palette.Accent),
		s.BorderWidth(2),
	)
	allDayEventPillStyle = s.Of(
		s.Padding(3, 7),
		s.Radius(5),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(thingsCoral),
		s.Background(thingsEventCardBg),
	)
	allDaySubPillStyle = s.Of(
		s.Padding(3, 7),
		s.Radius(5),
		s.BorderWidth(1),
		s.BorderStyle(s.Dashed),
		s.BorderColor(thingsSubAccent),
		s.Background(thingsSubEventCardBg),
	)
	dueTaskCardStyle = s.Of(
		s.Padding(4, 7),
		s.Gap(4),
		s.Align(s.Center),
		s.Radius(5),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Warning),
		s.Background(s.Palette.Background),
	)
	timedEventCardStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Position(s.Relative),
		s.Overflow(s.Clip),
		s.Padding(4, 6),
		s.Gap(1),
		s.Radius(6),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(thingsCoral),
		s.Background(thingsEventCardBg),
		s.Cursor(s.CursorGrab),
	)
	timedBlockCardStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Position(s.Relative),
		s.Overflow(s.Clip),
		s.Padding(4, 6),
		s.Gap(1),
		s.Radius(6),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(thingsGreen),
		s.Background(thingsTimeBlockCardBg),
		s.Cursor(s.CursorGrab),
	)
	timedSubCardStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Position(s.Relative),
		s.Overflow(s.Clip),
		s.Padding(4, 6),
		s.Gap(1),
		s.Radius(6),
		s.BorderWidth(1),
		s.BorderStyle(s.Dashed),
		s.BorderColor(thingsSubAccent),
		s.Background(thingsSubEventCardBg),
	)
)

func weekdayZH(w time.Weekday) string {
	switch w {
	case time.Monday:
		return "周一"
	case time.Tuesday:
		return "周二"
	case time.Wednesday:
		return "周三"
	case time.Thursday:
		return "周四"
	case time.Friday:
		return "周五"
	case time.Saturday:
		return "周六"
	default:
		return "周日"
	}
}

func formatTimeWindow(startStr, endStr string, isAllDay bool) string {
	if isAllDay {
		return "全天"
	}
	st, err1 := time.Parse(time.RFC3339Nano, startStr)
	en, err2 := time.Parse(time.RFC3339Nano, endStr)
	if err1 != nil || err2 != nil {
		return startStr
	}
	return fmt.Sprintf("%s–%s", st.UTC().Format("15:04"), en.UTC().Format("15:04"))
}

func overlapsDay(startStr, endStr string, isAllDay bool, dayDate string, dayStartUTC, dayEndUTC time.Time) bool {
	if isAllDay {
		return startStr <= dayDate && endStr > dayDate
	}
	st, err1 := time.Parse(time.RFC3339Nano, startStr)
	en, err2 := time.Parse(time.RFC3339Nano, endStr)
	if err1 != nil || err2 != nil {
		return strings.HasPrefix(startStr, dayDate)
	}
	return st.Before(dayEndUTC) && en.After(dayStartUTC)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func snapDeltaMinutes(dy float32, hourH float32, snapMins int) int {
	if hourH <= 0 {
		hourH = timelineHourHeight
	}
	raw := (float64(dy) / float64(hourH)) * 60.0
	return int(math.Round(raw/float64(snapMins))) * snapMins
}

func resolveTargetDay(winX float32, origIdx int, days []dayTimelineData, colEls []ui.Element) string {
	for i, el := range colEls {
		b := el.Bounds()
		if b.W > 0 && winX >= b.X && winX <= b.X+b.W {
			return days[i].DayDate
		}
	}
	if len(colEls) > 0 && len(days) == len(colEls) {
		first := colEls[0].Bounds()
		last := colEls[len(colEls)-1].Bounds()
		if first.W > 0 && winX < first.X {
			return days[0].DayDate
		}
		if last.W > 0 && winX > last.X+last.W {
			return days[len(days)-1].DayDate
		}
	}
	if origIdx >= 0 && origIdx < len(days) {
		return days[origIdx].DayDate
	}
	return ""
}

func (a *App) calendarView() {
	c := ui.Current()
	compact := isCompactViewportPeek(c)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		if !compact {
			ui.Box().DragWindow().Style(
				s.Width(s.Fill),
				s.Height(func() float32 {
					tb := c.TitleBar().Get()
					if tb.Bottom > 8 {
						return tb.Bottom - 2
					}
					return 10
				}),
			)
		}

		// Calendar Toolbar
		toolbarStyle := calendarHeaderBarStyle
		if compact {
			toolbarStyle = s.Of(calendarHeaderBarStyle, s.Padding(8, 12), s.Gap(8), s.Wrap(true), s.NoShrink(true))
		}
		ui.Row().DragWindow().Style(toolbarStyle).Children(func() {
			if !compact {
				ui.Icon(iconCalendarCoral).Style(s.Width(20), s.Height(20))
				ui.Text("日程与时间块").Style(s.FontSize(18), s.FontWeight(s.Bold))
			}
			ui.Segmented(a.calViewMode, "月视图", "周视图", "日视图").Label("日历视图模式")

			ui.Button("◀").Label("上一周期").OnClick(func() {
				mode := a.calViewMode.Peek()
				cur := a.calFocusDate.Peek()
				switch mode {
				case calModeMonth:
					a.setCalendarFocusDate(StepMonth(cur, -1))
				case calModeDay:
					a.setCalendarFocusDate(cur.AddDate(0, 0, -1))
				default:
					a.setCalendarFocusDate(cur.AddDate(0, 0, -7))
				}
			})
			ui.Button("今天").OnClick(func() {
				a.setCalendarFocusDate(a.nowFn())
				a.calScrollState.ScrollTo(0, 8*timelineHourHeight)
			})
			ui.Button("▶").Label("下一周期").OnClick(func() {
				mode := a.calViewMode.Peek()
				cur := a.calFocusDate.Peek()
				switch mode {
				case calModeMonth:
					a.setCalendarFocusDate(StepMonth(cur, 1))
				case calModeDay:
					a.setCalendarFocusDate(cur.AddDate(0, 0, 1))
				default:
					a.setCalendarFocusDate(cur.AddDate(0, 0, 7))
				}
			})

			ui.Text(func() string {
				mode := a.calViewMode.Get()
				d := a.calFocusDate.Get()
				switch mode {
				case calModeMonth:
					return d.Format("2006年01月")
				case calModeDay:
					return fmt.Sprintf("%s · %s", d.Format("2006-01-02"), weekdayZH(d.Weekday()))
				default:
					ws := a.weekStart.Get()
					we := ws.AddDate(0, 0, 6)
					return fmt.Sprintf("%s ~ %s", ws.Format("2006-01-02"), we.Format("01-02"))
				}
			}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))

			if !compact {
				ui.Spacer()
			}
			ui.Button("刷新订阅").OnClick(func() {
				a.RefreshSubscriptions(c, func(n int, err error) {
					if err != nil {
						c.Toast("刷新订阅出错: " + err.Error())
					} else {
						c.Toast(fmt.Sprintf("已刷新 %d 个外部订阅", n))
					}
				})
			})
			if !compact {
				ui.PrimaryButton("+ 新建日程").OnClick(func() {
					a.openNewEventModal(a.calFocusDate.Peek().Format("2006-01-02"), "18:00", "20:00", false)
				})
				ui.Button("").
					Label("切换详情栏").
					Tooltip("显示 / 隐藏右侧详情栏 (⌘\\)").
					OnClick(func() { a.ToggleInspector() }).
					Style(s.Padding(6, 8), s.When(a.showInspector, s.Background(thingsRowSelectedBg))).
					Children(func() {
						ui.Icon(iconPanelRight).Style(s.Width(15), s.Height(15))
					})
			}
		})

		// Layer Toggles explaining orthogonal semantics
		layerStyle := s.Of(s.Padding(8, 18), s.Gap(14), s.Align(s.Center), s.Background(s.Palette.Surface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
		if compact {
			layerStyle = s.Of(s.Width(s.Fill), s.Overflow(s.ScrollX), s.Padding(8, 12), s.Gap(10), s.Align(s.Center), s.Background(s.Palette.Surface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), s.NoShrink(true))
		}
		ui.Row().Style(layerStyle).Children(func() {
			ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(thingsCoral))
				ui.Toggle(a.showEvents, "个人日程 Event（无完成状态）")
			})
			ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(thingsGreen))
				ui.Toggle(a.showTimeBlocks, "时间块 Time-Block（任务排期）")
			})
			ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Palette.Warning))
				ui.Toggle(a.showDueTasks, "截止待办 Due（状态驱动）")
			})
			ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(thingsSubAccent))
				ui.Toggle(a.showSubEvents, "外部订阅 ICS（只读缓存）")
			})
		})

		if compact {
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				a.calendarTimelineArea(c)
			})
		} else {
			// Split: Left Task Backlog Dock | Right Interactive Day/Week Timeline
			ui.Split(a.calDockWidth,
				func() { a.calendarTaskPoolDock(c) },
				func() { a.calendarTimelineArea(c) },
			).Reset(220).Limits(ui.SplitLimits{FirstMin: 170, SecondMin: 420}).Style(s.Grow(1), s.Width(s.Fill))
		}
	})
}

func (a *App) calendarTaskPoolDock(c *ui.Context) {
	compact := isCompactViewportPeek(c)
	dockStyle := s.Of(s.Height(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border))
	if compact {
		dockStyle = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.BorderWidth(0))
	}
	ui.Column().Style(dockStyle).Children(func() {
		ui.Column().Style(s.Padding(10, 12), s.Gap(2), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text("待排期任务池").Style(s.FontSize(13), s.FontWeight(s.Semibold))
			ui.Text("拖拽任务到时间轴任意整刻，或点「+ 排期」创建 Time-Block").Style(mutedSmallStyle)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Padding(8), s.Gap(6)).Children(func() {
				ui.For(a.activePoolTasks, func(t engine.Task) string { return t.ID }, func(t engine.Task) {
					ui.Row().
						Drag(t).
						OnClick(func() {
							if compact {
								a.mobilePoolSheetOpen.Set(false)
							}
							a.SelectTaskAndReveal(c, t.ID)
						}).
						Style(s.Padding(8), s.Gap(6), s.Align(s.Center), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Background)).
						Children(func() {
							ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
								ui.Text(t.Title).Style(s.FontSize(12), s.FontWeight(s.Medium))
								if t.DueDate != nil && *t.DueDate != "" {
									ui.Text("截止 " + *t.DueDate).Style(mutedSmallStyle)
								}
							})
							ui.Button("+ 排期").Label("排期 " + t.Title).OnClick(func() {
								a.scheduleTimeBlockAt(c, t, a.calFocusDate.Peek().Format("2006-01-02"), 14*60, 15*60)
								if compact {
									a.mobilePoolSheetOpen.Set(false)
								}
							}).Style(s.Padding(2, 6), s.FontSize(11))
						})
				})
			})
		})
	})
}

func (a *App) scheduleTimeBlockOnDate(c *ui.Context, t engine.Task, dayDate string) {
	a.scheduleTimeBlockAt(c, t, dayDate, 14*60, 15*60)
}

func (a *App) scheduleTimeBlockAt(c *ui.Context, t engine.Task, dayDate string, startMin, endMin int) {
	if startMin < 0 {
		startMin = 0
	}
	if startMin > 1440-timelineMinDurationMinutes {
		startMin = 1440 - timelineMinDurationMinutes
	}
	if endMin <= startMin {
		endMin = min(startMin+60, 1440)
	}
	if endMin > 1440 {
		endMin = 1440
	}

	startAt := DayMinutesToRFC3339(dayDate, startMin)
	endAt := DayMinutesToRFC3339(dayDate, endMin)
	if _, err := a.eng.CreateTimeBlock(engine.TimeBlock{
		TaskID:  t.ID,
		StartAt: startAt,
		EndAt:   endAt,
	}); err != nil {
		if c != nil {
			c.Toast("创建 Time-Block 失败: " + err.Error())
		}
		return
	}
	a.RefreshAll()
	if c != nil {
		c.Toast(fmt.Sprintf("已为「%s」在 %s 创建时间块 (%s–%s)",
			t.Title, dayDate, FormatMinutesHHMM(startMin), FormatMinutesHHMM(endMin)))
	}
}

func (a *App) excludeOccurrenceWithUndo(c *ui.Context, seriesID, origStartAt, title string) {
	if seriesID == "" || origStartAt == "" {
		return
	}
	if err := a.eng.ExcludeEventOccurrence(seriesID, origStartAt); err != nil {
		if c != nil {
			c.Toast("跳过期次失败: " + err.Error())
		}
		return
	}
	a.RefreshAll()
	if c != nil {
		c.ToastAction("已跳过期次「"+title+"」", "撤销", func() {
			if err := a.eng.RestoreEventOccurrence(seriesID, origStartAt); err != nil {
				c.Toast("撤销失败: " + err.Error())
				return
			}
			a.RefreshAll()
		})
	}
}

func (a *App) openOccurrenceAsException(c *ui.Context, occ engine.EventOccurrence) {
	if occ.SeriesID == nil || *occ.SeriesID == "" {
		return
	}
	if occ.EventID != *occ.SeriesID {
		a.selectedTaskID.Set("")
		a.selectedEventID.Set(occ.EventID)
		a.RefreshAll()
		return
	}
	ex, err := a.eng.CreateOrUpdateEventException(*occ.SeriesID, occ.OriginalStartAt, engine.Event{
		CalendarID: occ.CalendarID,
		Title:      occ.Title,
		Notes:      occ.Notes,
		Location:   occ.Location,
		URL:        occ.URL,
		IsAllDay:   occ.IsAllDay,
		StartAt:    occ.StartAt,
		EndAt:      occ.EndAt,
		Status:     occ.Status,
		Color:      occ.Color,
	})
	if err != nil {
		if c != nil {
			c.Toast("创建单期例外失败: " + err.Error())
		}
		return
	}
	a.selectedTaskID.Set("")
	a.selectedEventID.Set(ex.ID)
	a.RefreshAll()
	if c != nil {
		c.Toast("已生成单期例外，可在右侧详情页独立修改")
	}
}

func (a *App) commitBlockTimeUpdate(c *ui.Context, blk timelineBlock, targetDate string, newStart, newEnd int) {
	if targetDate == "" {
		targetDate = blk.DayDate
	}
	newStart = clampInt(newStart, 0, 1440-timelineMinDurationMinutes)
	newEnd = clampInt(newEnd, newStart+timelineMinDurationMinutes, 1440)

	newStartISO := DayMinutesToRFC3339(targetDate, newStart)
	newEndISO := DayMinutesToRFC3339(targetDate, newEnd)

	switch blk.Kind {
	case blockKindTimeBlock:
		if blk.TimeBlock == nil {
			return
		}
		if err := a.eng.UpdateEntityFields(protocol.EntityTimeBlock, blk.TimeBlock.TimeBlock.ID, map[string]any{
			"start_at": newStartISO,
			"end_at":   newEndISO,
		}); err != nil {
			if c != nil {
				c.Toast("更新时间块失败: " + err.Error())
			}
			return
		}
		a.selectedEventID.Set("")
		a.selectedTaskID.Set(blk.TimeBlock.TimeBlock.TaskID)
		a.RefreshAll()
		if c != nil {
			c.Toast(fmt.Sprintf("已调整时间块「%s」至 %s %s–%s",
				blk.Title, targetDate, FormatMinutesHHMM(newStart), FormatMinutesHHMM(newEnd)))
		}
	case blockKindEvent:
		if blk.EventOcc == nil {
			return
		}
		occ := blk.EventOcc
		if occ.SeriesID != nil && *occ.SeriesID != "" {
			ex, err := a.eng.CreateOrUpdateEventException(*occ.SeriesID, occ.OriginalStartAt, engine.Event{
				CalendarID: occ.CalendarID,
				Title:      occ.Title,
				Notes:      occ.Notes,
				Location:   occ.Location,
				URL:        occ.URL,
				IsAllDay:   false,
				StartAt:    newStartISO,
				EndAt:      newEndISO,
				Status:     occ.Status,
				Color:      occ.Color,
			})
			if err != nil {
				if c != nil {
					c.Toast("更新单期例外失败: " + err.Error())
				}
				return
			}
			a.selectedTaskID.Set("")
			a.selectedEventID.Set(ex.ID)
			a.RefreshAll()
			if c != nil {
				c.Toast(fmt.Sprintf("已保存单期例外「%s」(%s %s–%s)",
					ex.Title, targetDate, FormatMinutesHHMM(newStart), FormatMinutesHHMM(newEnd)))
			}
			return
		}

		if err := a.eng.UpdateEntityFields(protocol.EntityEvent, occ.EventID, map[string]any{
			"start_at": newStartISO,
			"end_at":   newEndISO,
		}); err != nil {
			if c != nil {
				c.Toast("调整日程失败: " + err.Error())
			}
			return
		}
		a.selectedTaskID.Set("")
		a.selectedEventID.Set(occ.EventID)
		a.RefreshAll()
		if c != nil {
			c.Toast(fmt.Sprintf("已调整日程「%s」至 %s %s–%s",
				occ.Title, targetDate, FormatMinutesHHMM(newStart), FormatMinutesHHMM(newEnd)))
		}
	}
}

func (a *App) extendBlockByMinutes(c *ui.Context, blk timelineBlock, deltaMins int) {
	a.commitBlockTimeUpdate(c, blk, blk.DayDate, blk.StartMin, blk.EndMin+deltaMins)
}

func (a *App) attachEventOccurrenceContextMenu(c *ui.Context, el ui.Element, occ engine.EventOccurrence, blk *timelineBlock) {
	occCopy := occ
	isRecurring := occCopy.SeriesID != nil && *occCopy.SeriesID != ""
	el.ContextMenu(func(m *ui.Menu) {
		if isRecurring {
			seriesID := *occCopy.SeriesID
			m.Item("编辑此期次（单期例外）").OnClick(func() {
				a.openOccurrenceAsException(c, occCopy)
			})
			m.Item("编辑整个周期系列").OnClick(func() {
				a.selectedTaskID.Set("")
				a.selectedEventID.Set(seriesID)
				a.RefreshAll()
			})
			if blk != nil && !occCopy.IsAllDay {
				blkCopy := *blk
				m.Item("延长 30 分钟").OnClick(func() {
					a.extendBlockByMinutes(c, blkCopy, 30)
				})
			}
			m.Separator()
			m.Item("仅删除此期次").Danger().OnClick(func() {
				a.excludeOccurrenceWithUndo(c, seriesID, occCopy.OriginalStartAt, occCopy.Title)
			})
			m.Item("删除整个周期系列").Danger().OnClick(func() {
				a.DeleteEntityWithUndo(c, protocol.EntityEvent, seriesID, occCopy.Title+"（整系列）")
			})
			return
		}

		m.Item("编辑日程详情").OnClick(func() {
			a.selectedTaskID.Set("")
			a.selectedEventID.Set(occCopy.EventID)
			a.RefreshAll()
		})
		if occCopy.Status == "canceled" {
			m.Item("恢复为已确认").OnClick(func() {
				_ = a.eng.UpdateEntityFields(protocol.EntityEvent, occCopy.EventID, map[string]any{"status": "confirmed"})
				a.RefreshAll()
			})
		} else {
			m.Item("标记为已取消").OnClick(func() {
				_ = a.eng.UpdateEntityFields(protocol.EntityEvent, occCopy.EventID, map[string]any{"status": "canceled"})
				a.RefreshAll()
			})
		}
		if blk != nil && !occCopy.IsAllDay {
			blkCopy := *blk
			m.Item("延长 30 分钟").OnClick(func() {
				a.extendBlockByMinutes(c, blkCopy, 30)
			})
		}
		m.Separator()
		m.Item("删除日程").Danger().OnClick(func() {
			a.DeleteEntityWithUndo(c, protocol.EntityEvent, occCopy.EventID, occCopy.Title)
		})
	})
}

func (a *App) attachTimeBlockContextMenu(c *ui.Context, el ui.Element, tbw engine.TimeBlockWithTask, optBlk *timelineBlock) {
	tbCopy := tbw
	labelTitle := tbCopy.TaskTitle
	if labelTitle == "" {
		labelTitle = "(关联任务)"
	}
	el.ContextMenu(func(m *ui.Menu) {
		m.Item("定位关联任务").OnClick(func() {
			a.selectedEventID.Set("")
			a.selectedTaskID.Set(tbCopy.TimeBlock.TaskID)
			a.RefreshAll()
		})
		if t, err := a.eng.GetTask(tbCopy.TimeBlock.TaskID); err == nil {
			if tbCopy.TaskDone {
				m.Item("取消完成关联任务").OnClick(func() {
					a.CompleteOrToggleTask(c, t, false)
				})
			} else {
				m.Item("标记关联任务完成").OnClick(func() {
					a.CompleteOrToggleTask(c, t, true)
				})
			}
		}
		if optBlk != nil {
			blkCopy := *optBlk
			m.Item("延长 30 分钟").OnClick(func() {
				a.extendBlockByMinutes(c, blkCopy, 30)
			})
		}
		m.Separator()
		m.Item("移除时间块").Danger().OnClick(func() {
			a.DeleteEntityWithUndo(c, protocol.EntityTimeBlock, tbCopy.TimeBlock.ID, labelTitle)
		})
	})
}

func (a *App) selectTimelineBlock(c *ui.Context, blk timelineBlock) {
	switch blk.Kind {
	case blockKindEvent:
		if blk.EventOcc == nil {
			return
		}
		a.SelectEventAndReveal(c, blk.EventOcc.EventID)
	case blockKindTimeBlock:
		if blk.TimeBlock == nil {
			return
		}
		a.SelectTaskAndReveal(c, blk.TimeBlock.TimeBlock.TaskID)
	}
}

func (a *App) timelineBlockPointerHandler(
	c *ui.Context,
	card ui.Element,
	blk timelineBlock,
	dayIdx int,
	dayData []dayTimelineData,
	colEls []ui.Element,
) {
	dur := blk.EndMin - blk.StartMin
	if dur < timelineMinDurationMinutes {
		dur = timelineMinDurationMinutes
	}
	var pressX, pressY float32
	var active, moved bool

	card.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			pressX, pressY = ev.Window.X, ev.Window.Y
			active = true
			moved = false
		case ui.PointerMove:
			if !active {
				return
			}
			dx := ev.Window.X - pressX
			dy := ev.Window.Y - pressY
			if !moved && (math.Abs(float64(dx)) >= 4 || math.Abs(float64(dy)) >= 4) {
				moved = true
			}
			if moved {
				deltaMin := snapDeltaMinutes(dy, timelineHourHeight, timelineSnapMinutes)
				newStart := clampInt(blk.StartMin+deltaMin, 0, 1440-dur)
				newEnd := newStart + dur
				targetDate := resolveTargetDay(ev.Window.X, dayIdx, dayData, colEls)
				a.calDragPreview.Set(&timelinePreview{
					DayDate:   targetDate,
					StartMin:  newStart,
					EndMin:    newEnd,
					Label:     blk.Title,
					Kind:      previewMove,
					SourceKey: blk.Key,
				})
			}
		case ui.PointerRelease:
			if !active {
				return
			}
			wasMoved := moved
			dx := ev.Window.X - pressX
			dy := ev.Window.Y - pressY
			if !wasMoved && (math.Abs(float64(dx)) >= 4 || math.Abs(float64(dy)) >= 4) {
				wasMoved = true
			}
			active = false
			moved = false
			a.calDragPreview.Set(nil)

			if !wasMoved {
				a.selectTimelineBlock(c, blk)
				return
			}
			deltaMin := snapDeltaMinutes(dy, timelineHourHeight, timelineSnapMinutes)
			newStart := clampInt(blk.StartMin+deltaMin, 0, 1440-dur)
			newEnd := newStart + dur
			targetDate := resolveTargetDay(ev.Window.X, dayIdx, dayData, colEls)
			if targetDate != blk.DayDate || newStart != blk.StartMin || newEnd != blk.EndMin {
				a.commitBlockTimeUpdate(c, blk, targetDate, newStart, newEnd)
			}
		case ui.PointerCancel:
			active = false
			moved = false
			a.calDragPreview.Set(nil)
		}
	})
}

func (a *App) timelineResizePointerHandler(c *ui.Context, grip ui.Element, blk timelineBlock) {
	var pressY float32
	var active, moved bool

	grip.OnPointer(func(ev ui.PointerEvent) {
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			pressY = ev.Window.Y
			active = true
			moved = false
		case ui.PointerMove:
			if !active {
				return
			}
			dy := ev.Window.Y - pressY
			if !moved && math.Abs(float64(dy)) >= 3 {
				moved = true
			}
			if moved {
				deltaMin := snapDeltaMinutes(dy, timelineHourHeight, timelineSnapMinutes)
				newEnd := clampInt(blk.EndMin+deltaMin, blk.StartMin+timelineMinDurationMinutes, 1440)
				a.calDragPreview.Set(&timelinePreview{
					DayDate:   blk.DayDate,
					StartMin:  blk.StartMin,
					EndMin:    newEnd,
					Label:     blk.Title,
					Kind:      previewResize,
					SourceKey: blk.Key,
				})
			}
		case ui.PointerRelease:
			if !active {
				return
			}
			dy := ev.Window.Y - pressY
			wasMoved := moved || math.Abs(float64(dy)) >= 3
			active = false
			moved = false
			a.calDragPreview.Set(nil)
			if !wasMoved {
				return
			}
			deltaMin := snapDeltaMinutes(dy, timelineHourHeight, timelineSnapMinutes)
			newEnd := clampInt(blk.EndMin+deltaMin, blk.StartMin+timelineMinDurationMinutes, 1440)
			if newEnd != blk.EndMin {
				a.commitBlockTimeUpdate(c, blk, blk.DayDate, blk.StartMin, newEnd)
			}
		case ui.PointerCancel:
			active = false
			moved = false
			a.calDragPreview.Set(nil)
		}
	})
}

func (a *App) calendarTimelineArea(c *ui.Context) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.DynamicOn(func() string {
			return fmt.Sprintf("%d|%s|%s|%p|%v|%v|%v|%v",
				a.calViewMode.Get(),
				a.calFocusDate.Get().Format("2006-01-02"),
				a.weekStart.Get().Format("2006-01-02"),
				a.calendarData.Get(),
				a.showEvents.Get(),
				a.showTimeBlocks.Get(),
				a.showDueTasks.Get(),
				a.showSubEvents.Get(),
			)
		}, func(_ string) {
			mode := a.calViewMode.Peek()
			focus := a.calFocusDate.Peek()
			ws := a.weekStart.Peek()
			cal := a.calendarData.Peek()
			if cal == nil {
				cal = &engine.CalendarRangeResult{}
			}
			showEv := a.showEvents.Peek()
			showTB := a.showTimeBlocks.Peek()
			showDue := a.showDueTasks.Peek()
			showSub := a.showSubEvents.Peek()
			nowUTC := a.nowFn().UTC()
			todayDate := a.todayStr()

			if mode == calModeMonth {
				a.calendarMonthGrid(c, focus, todayDate, nowUTC, cal, showEv, showTB, showDue, showSub)
				return
			}

			var visibleDays []time.Time
			if mode == calModeDay {
				visibleDays = []time.Time{focus}
			} else {
				visibleDays = make([]time.Time, 7)
				for i := 0; i < 7; i++ {
					visibleDays[i] = ws.AddDate(0, 0, i)
				}
			}
			dayData := BuildDayTimelineData(visibleDays, todayDate, cal, showEv, showTB, showDue, showSub, timelineHourHeight)
			nCols := len(dayData)
			hasAllDayContent := false
			for _, dd := range dayData {
				if len(dd.AllDayEvents) > 0 || len(dd.AllDaySubEvents) > 0 || len(dd.DueTasks) > 0 {
					hasAllDayContent = true
					break
				}
			}

			// 1. Day Header Bar
			ui.Row().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Box().Style(s.Width(timelineRulerWidth), s.Align(s.Center), s.Justify(s.Center), s.Padding(8, 4)).Children(func() {
					ui.Text("UTC").Style(mutedSmallStyle)
				})
				ui.Box().Style(s.Grow(1), s.Columns(s.Repeat(nCols, s.Fr(1))), s.Gap(0)).Children(func() {
					for _, dd := range dayData {
						dCopy := dd.Day
						isPastDay := IsDayPast(dd.DayDate, todayDate)
						headerAttrs := []s.Attr{
							s.Padding(8, 6),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Gap(5),
							s.BorderWidth(0, 0, 0, 1),
							s.BorderColor(s.Palette.Border),
							s.Cursor(s.CursorPointer),
						}
						if isPastDay {
							headerAttrs = append(headerAttrs, s.Background(thingsPastColBg))
						}
						headerWrap := ui.Row().
							OnClick(func() {
								if mode == calModeWeek {
									a.calViewMode.Set(calModeDay)
									a.setCalendarFocusDate(dCopy)
								}
							}).
							Style(headerAttrs...)
						headerWrap.Children(func() {
							dayTxt := weekdayZH(dd.Day.Weekday())
							numTxt := dd.Day.Format("01/02")
							if dd.IsToday {
								ui.Text(dayTxt).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(thingsCoral))
								ui.Text(numTxt).Style(
									s.FontSize(11),
									s.FontWeight(s.Bold),
									s.Padding(2, 6),
									s.Radius(10),
									s.Background(thingsCoral),
									s.TextColor(s.Hex("#FFFFFF")),
								)
							} else if isPastDay {
								ui.Text(dayTxt+" "+numTxt).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Opacity(0.70))
							} else {
								ui.Text(dayTxt+" "+numTxt).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							}
						})
					}
				})
			})

			// 2. Sticky All-Day & Due Tasks Bar
			if hasAllDayContent {
				ui.Row().Style(s.Width(s.Fill), s.MaxHeight(136), s.Background(s.Palette.Surface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
					ui.Box().Style(s.Width(timelineRulerWidth), s.Padding(8, 4), s.Align(s.Center), s.Justify(s.Start)).Children(func() {
						ui.Text("全天").Style(mutedSmallStyle)
					})
					ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
						ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(nCols, s.Fr(1))), s.Gap(0)).Children(func() {
							for _, dd := range dayData {
								allDayColBg := s.Palette.Surface
								if dd.IsToday {
									allDayColBg = thingsTodayColBg
								} else if IsDayPast(dd.DayDate, todayDate) {
									allDayColBg = thingsPastColBg
								}
								ui.Column().Style(s.Padding(5), s.Gap(4), s.Background(allDayColBg), s.BorderWidth(0, 0, 0, 1), s.BorderColor(s.Palette.Border)).Children(func() {
									for _, occ := range dd.AllDayEvents {
										occCopy := occ
										elapsed := IsEventSliceElapsed(occCopy, dd.DayDate, nowUTC)
										pillAttrs := []s.Attr{allDayEventPillStyle, s.Cursor(s.CursorPointer)}
										if elapsed {
											pillAttrs = append(pillAttrs, s.BorderColor(thingsCoralMuted), s.Background(thingsEventPastBg), s.Opacity(0.76))
										}
										pill := ui.Row().
											OnClick(func() {
												a.SelectEventAndReveal(c, occCopy.EventID)
											}).
											Style(pillAttrs...)
										a.attachEventOccurrenceContextMenu(c, pill, occCopy, nil)
										pill.Children(func() {
											tStyle := s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
											if elapsed {
												tStyle = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
											}
											if occCopy.Status == "canceled" {
												tStyle = s.Of(tStyle, s.Strikethrough(true))
											}
											ui.Text("全天 · " + occCopy.Title).Style(tStyle)
										})
									}
									for _, sev := range dd.AllDaySubEvents {
										if IsSubEventSliceElapsed(sev, dd.DayDate, nowUTC) {
											ui.Row().Style(allDaySubPillStyle, s.BorderColor(s.Palette.Border), s.Background(thingsSubPastBg), s.Opacity(0.62)).Children(func() {
												ui.Text("订阅 · " + sev.Title).Style(mutedSmallStyle)
											})
										} else {
											ui.Row().Style(allDaySubPillStyle).Children(func() {
												ui.Text("订阅 · " + sev.Title).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
											})
										}
									}
									for _, dt := range dd.DueTasks {
										dtCopy := dt
										dueState := DueTaskVisualState(dtCopy, todayDate)
										cardAttrs := []s.Attr{dueTaskCardStyle, s.Cursor(s.CursorPointer)}
										switch dueState {
										case dueVisualResolved:
											cardAttrs = append(cardAttrs, s.BorderColor(thingsAmberMuted), s.Background(thingsDueResolvedBg), s.Opacity(0.66))
										case dueVisualOverdue:
											cardAttrs = append(cardAttrs, s.BorderColor(s.Palette.Danger), s.Background(thingsDueOverdueBg))
										default:
											cardAttrs = append(cardAttrs, s.BorderColor(s.Palette.Warning), s.Background(thingsDueActiveBg))
										}
										ui.Row().
											OnClick(func() {
												a.SelectTaskAndReveal(c, dtCopy.ID)
											}).
											Style(cardAttrs...).
											Children(func() {
												dueChecked := ui.NewSignal(dtCopy.Status == "done")
												firstCalWatch := true
												ui.Watch(dueChecked.Get, func(on, _ bool) {
													if firstCalWatch {
														firstCalWatch = false
														return
													}
													a.CompleteOrToggleTask(c, dtCopy, on)
												})
												ui.Checkbox(dueChecked, "").Label("完成日历待办: " + dtCopy.Title)
												switch dueState {
												case dueVisualResolved:
													prefix := "已完成"
													if dtCopy.Status == "canceled" {
														prefix = "已取消"
													}
													ui.Text(prefix).Style(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
													ui.Text(dtCopy.Title).Style(s.FontSize(11), s.Grow(1), s.TextColor(s.Palette.TextMuted), s.Strikethrough(true))
												case dueVisualOverdue:
													ui.Text("逾期").Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.Danger))
													ui.Text(dtCopy.Title).Style(s.FontSize(11), s.Grow(1), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
												default:
													ui.Text("截止").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Warning))
													ui.Text(dtCopy.Title).Style(s.FontSize(11), s.Grow(1), s.TextColor(s.Palette.Text))
												}
											})
									}
								})
							}
						})
					})
				})
			}

			// 3. Scrollable 24-Hour Interactive Timeline Grid (00:00 - 24:00)
			gridHeight := float32(24) * timelineHourHeight
			nowMins := nowUTC.Hour()*60 + nowUTC.Minute()
			nowTop := MinutesToY(nowMins, timelineHourHeight)

			ui.ScrollView().TrackScroll(a.calScrollState).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(gridHeight), s.Position(s.Relative)).Children(func() {
					// Left Hour Ruler (00:00 .. 23:00)
					ui.Box().Style(
						s.Width(timelineRulerWidth),
						s.Height(gridHeight),
						s.Position(s.Relative),
						s.Background(s.Palette.Surface),
					).Children(func() {
						for h := 0; h < 24; h++ {
							yPos := MinutesToY(h*60, timelineHourHeight) - 7
							if h == 0 {
								yPos = 2
							}
							ui.Text(fmt.Sprintf("%02d:00", h)).Style(
								s.Position(s.Absolute),
								s.Top(yPos),
								s.Right(8),
								s.FontSize(10),
								s.TextColor(s.Palette.TextMuted),
							)
						}
					})

					// Day Columns Area
					colEls := make([]ui.Element, nCols)
					ui.Box().Style(s.Grow(1), s.Height(gridHeight), s.Columns(s.Repeat(nCols, s.Fr(1))), s.Gap(0)).Children(func() {
						for dayIdx, dd := range dayData {
							ddCopy := dd
							idxCopy := dayIdx
							dragOver := ui.NewSignal(false)

							colBg := s.Palette.Background
							if ddCopy.IsToday {
								colBg = thingsTodayColBg
							} else if IsDayPast(ddCopy.DayDate, todayDate) {
								colBg = thingsPastColBg
							}
							colAttrs := []s.Attr{
								s.Position(s.Relative),
								s.Width(s.Fill),
								s.Height(gridHeight),
								s.BorderWidth(0, 0, 0, 1),
								s.BorderColor(s.Palette.Border),
								s.Background(colBg),
								s.When(dragOver, dayColDropActiveStyle),
							}

							colEl := ui.Box().Label("时间轴列: " + ddCopy.DayDate).Style(colAttrs...)
							colEls[idxCopy] = colEl

							// Drag Task from Backlog Dock onto exact 15-min hour slot
							colEl.OnDragOver(func(_ engine.Task, over bool) {
								dragOver.Set(over)
								if !over {
									if cur := a.calDragPreview.Peek(); cur != nil && cur.DayDate == ddCopy.DayDate && cur.Kind == previewDropTask {
										a.calDragPreview.Set(nil)
									}
								}
							}).OnDragMove(func(t engine.Task, at ui.Point) {
								bounds := colEl.Bounds()
								startMin := 14 * 60
								if bounds.H > 0 {
									startMin = clampInt(YToSnappedMinutes(at.Y-bounds.Y, timelineHourHeight, timelineSnapMinutes), 0, 1440-60)
								}
								a.calDragPreview.Set(&timelinePreview{
									DayDate:  ddCopy.DayDate,
									StartMin: startMin,
									EndMin:   min(startMin+60, 1440),
									Label:    t.Title,
									Kind:     previewDropTask,
								})
							}).OnDrop(func(t engine.Task, at ui.Point) {
								dragOver.Set(false)
								a.calDragPreview.Set(nil)
								bounds := colEl.Bounds()
								startMin := 14 * 60
								if bounds.H > 0 {
									startMin = clampInt(YToSnappedMinutes(at.Y-bounds.Y, timelineHourHeight, timelineSnapMinutes), 0, 1440-timelineMinDurationMinutes)
								}
								a.scheduleTimeBlockAt(c, t, ddCopy.DayDate, startMin, min(startMin+60, 1440))
							})

							// Blank Slot Drag-to-Create Event
							var createActive, createMoved bool
							var createAnchorMin int
							var createPressWinY float32
							colEl.OnPointer(func(ev ui.PointerEvent) {
								switch ev.Kind {
								case ui.PointerPress:
									if ev.Button != 0 {
										return
									}
									bounds := colEl.Bounds()
									localY := ev.Window.Y - bounds.Y
									createAnchorMin = clampInt(YToSnappedMinutes(localY, timelineHourHeight, timelineSnapMinutes), 0, 1440-timelineMinDurationMinutes)
									createPressWinY = ev.Window.Y
									createActive = true
									createMoved = false
								case ui.PointerMove:
									if !createActive {
										return
									}
									if !createMoved && math.Abs(float64(ev.Window.Y-createPressWinY)) >= 6 {
										createMoved = true
									}
									if createMoved {
										bounds := colEl.Bounds()
										curMin := YToSnappedMinutes(ev.Window.Y-bounds.Y, timelineHourHeight, timelineSnapMinutes)
										lo, hi := createAnchorMin, curMin
										if hi < lo {
											lo, hi = hi, lo
										}
										if hi-lo < timelineMinDurationMinutes {
											hi = min(lo+timelineMinDurationMinutes, 1440)
										}
										a.calDragPreview.Set(&timelinePreview{
											DayDate:  ddCopy.DayDate,
											StartMin: lo,
											EndMin:   hi,
											Label:    "新建日程",
											Kind:     previewCreate,
										})
									}
								case ui.PointerRelease:
									if !createActive {
										return
									}
									dy := ev.Window.Y - createPressWinY
									wasMoved := createMoved || math.Abs(float64(dy)) >= 6
									bounds := colEl.Bounds()
									curMin := YToSnappedMinutes(ev.Window.Y-bounds.Y, timelineHourHeight, timelineSnapMinutes)
									createActive = false
									createMoved = false
									a.calDragPreview.Set(nil)

									if !wasMoved && ev.Clicks < 2 {
										return
									}
									lo, hi := createAnchorMin, curMin
									if hi < lo {
										lo, hi = hi, lo
									}
									if !wasMoved && ev.Clicks >= 2 {
										hi = min(lo+60, 1440)
									} else if hi-lo < timelineMinDurationMinutes {
										hi = min(lo+timelineMinDurationMinutes, 1440)
									}
									if hi-lo < timelineMinDurationMinutes {
										lo = max(hi-timelineMinDurationMinutes, 0)
									}
									a.openNewEventModal(ddCopy.DayDate, FormatMinutesHHMM(lo), FormatMinutesHHMM(hi), false)
								case ui.PointerCancel:
									createActive = false
									createMoved = false
									a.calDragPreview.Set(nil)
								}
							})

							colEl.Children(func() {
								// Hour & half-hour gridlines (ignore pointer input so column takes hits)
								for h := 0; h < 24; h++ {
									if h > 0 {
										ui.Box().IgnoreInput(true).Style(
											s.Position(s.Absolute),
											s.Top(MinutesToY(h*60, timelineHourHeight)),
											s.Left(s.Px(0)),
											s.Right(s.Px(0)),
											s.Height(1),
											s.Background(thingsHourLineColor),
										)
									}
									ui.Box().IgnoreInput(true).Style(
										s.Position(s.Absolute),
										s.Top(MinutesToY(h*60+30, timelineHourHeight)),
										s.Left(s.Px(0)),
										s.Right(s.Px(0)),
										s.Height(1),
										s.Background(thingsHalfHourLineColor),
									)
								}

								// Elapsed-Time Subtle Wash Veil on Today Column
								if ddCopy.IsToday && nowTop > 0 {
									ui.Box().IgnoreInput(true).Style(
										s.Position(s.Absolute),
										s.Top(s.Px(0)),
										s.Left(s.Px(0)),
										s.Right(s.Px(0)),
										s.Height(nowTop),
										s.Background(thingsPastTimeWash),
										s.ZIndex(1),
									)
								}

								// Current Time Coral Indicator on Today
								if ddCopy.IsToday {
									ui.Box().IgnoreInput(true).Style(
										s.Position(s.Absolute),
										s.Top(nowTop),
										s.Left(s.Px(0)),
										s.Right(s.Px(0)),
										s.Height(2),
										s.Background(thingsCoral),
										s.ZIndex(30),
									).Children(func() {
										ui.Box().IgnoreInput(true).Style(
											s.Position(s.Absolute),
											s.Top(s.Offset(-3)),
											s.Left(s.Offset(-4)),
											s.Width(8),
											s.Height(8),
											s.Radius(4),
											s.Background(thingsCoral),
										)
									})
								}

								// Lane-packed Timed Blocks (Events, TimeBlocks, Subscription Events)
								for _, pb := range ddCopy.TimedBlocks {
									pbCopy := pb
									blk := pbCopy.Block
									winTxt := FormatMinutesHHMM(blk.StartMin) + "–" + FormatMinutesHHMM(blk.EndMin)

									wrap := ui.Box().Style(
										s.Position(s.Absolute),
										s.Top(pbCopy.Top),
										s.Height(pbCopy.Height),
										s.Left(s.Percent(pbCopy.LeftPct)),
										s.Width(s.Percent(pbCopy.WidthPct)),
										s.Padding(1, 2),
										s.ZIndex(10),
									)
									wrap.Children(func() {
										switch blk.Kind {
										case blockKindEvent:
											occ := *blk.EventOcc
											elapsed := IsEventSliceElapsed(occ, ddCopy.DayDate, nowUTC)
											cardAttrs := []s.Attr{timedEventCardStyle}
											if elapsed {
												cardAttrs = append(cardAttrs, s.BorderColor(thingsCoralMuted), s.Background(thingsEventPastBg), s.Opacity(0.76))
											}
											card := ui.Column().Style(cardAttrs...)
											a.timelineBlockPointerHandler(c, card, blk, idxCopy, dayData, colEls)
											a.attachEventOccurrenceContextMenu(c, card, occ, &blk)
											card.Children(func() {
												badge := "日程 · " + winTxt
												if occ.SeriesID != nil && *occ.SeriesID != "" {
													if occ.EventID != *occ.SeriesID {
														badge += " · 单期例外"
													} else {
														badge += " ↻"
													}
												}
												badgeColor := thingsCoral
												tStyle := s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
												if elapsed {
													badgeColor = thingsCoralMuted
													tStyle = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
												}
												if occ.Status == "canceled" {
													tStyle = s.Of(tStyle, s.Strikethrough(true))
												}
												ui.Text(badge).Style(s.FontSize(10), s.TextColor(badgeColor), s.FontWeight(s.Medium))
												ui.Text(occ.Title).Style(tStyle)
												if pbCopy.Height >= 54 && occ.Location != nil && *occ.Location != "" {
													ui.Text(*occ.Location).Style(mutedSmallStyle)
												}

												grip := ui.Box().Label("调整时长: " + occ.Title).Style(
													s.Position(s.Absolute),
													s.Bottom(s.Px(0)),
													s.Left(s.Px(0)),
													s.Right(s.Px(0)),
													s.Height(8),
													s.Cursor(s.CursorResizeNS),
												)
												a.timelineResizePointerHandler(c, grip, blk)
											})

										case blockKindTimeBlock:
											tbw := *blk.TimeBlock
											tbState := TimeBlockVisualState(tbw, ddCopy.DayDate, nowUTC)
											cardAttrs := []s.Attr{timedBlockCardStyle}
											if tbState == tbVisualDone {
												cardAttrs = append(cardAttrs, s.BorderColor(thingsGreenMuted), s.Background(thingsTimeBlockPastBg), s.Opacity(0.70))
											}
											card := ui.Column().Style(cardAttrs...)
											a.timelineBlockPointerHandler(c, card, blk, idxCopy, dayData, colEls)
											a.attachTimeBlockContextMenu(c, card, tbw, &blk)
											card.Children(func() {
												switch tbState {
												case tbVisualDone:
													ui.Text("时间块 · "+winTxt).Style(s.FontSize(10), s.TextColor(thingsGreenMuted), s.FontWeight(s.Medium))
													ui.Text(blk.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Strikethrough(true))
												case tbVisualElapsedUnresolved:
													ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
														ui.Text("时间块 · "+winTxt).Style(s.FontSize(10), s.TextColor(thingsGreen), s.FontWeight(s.Medium))
														ui.Text("未完成").Style(s.FontSize(9), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning))
													})
													ui.Text(blk.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
												default:
													ui.Text("时间块 · "+winTxt).Style(s.FontSize(10), s.TextColor(thingsGreen), s.FontWeight(s.Medium))
													ui.Text(blk.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
												}

												grip := ui.Box().Label("调整时长: " + blk.Title).Style(
													s.Position(s.Absolute),
													s.Bottom(s.Px(0)),
													s.Left(s.Px(0)),
													s.Right(s.Px(0)),
													s.Height(8),
													s.Cursor(s.CursorResizeNS),
												)
												a.timelineResizePointerHandler(c, grip, blk)
											})

										case blockKindSubEvent:
											sev := *blk.SubEvent
											elapsed := IsSubEventSliceElapsed(sev, ddCopy.DayDate, nowUTC)
											cardAttrs := []s.Attr{timedSubCardStyle}
											if elapsed {
												cardAttrs = append(cardAttrs, s.BorderColor(s.Palette.Border), s.Background(thingsSubPastBg), s.Opacity(0.62))
											}
											ui.Column().Style(cardAttrs...).Children(func() {
												if elapsed {
													ui.Text("订阅 · " + winTxt).Style(mutedSmallStyle)
													ui.Text(sev.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
												} else {
													ui.Text("订阅 · "+winTxt).Style(s.FontSize(10), s.TextColor(thingsSubAccent), s.FontWeight(s.Medium))
													ui.Text(sev.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
												}
												if pbCopy.Height >= 54 && sev.Location != nil && *sev.Location != "" {
													ui.Text(*sev.Location).Style(mutedSmallStyle)
												}
											})
										}
									})
								}

								// Live 15-min Snapped Drag / Drop / Create / Resize Preview Overlay
								ui.Show(
									func() bool {
										p := a.calDragPreview.Get()
										return p != nil && p.DayDate == ddCopy.DayDate
									},
									func() {
										ui.Column().
											IgnoreInput(true).
											Style(
												s.Position(s.Absolute),
												s.Left(2),
												s.Right(2),
												s.Top(func() float32 {
													p := a.calDragPreview.Get()
													if p == nil || p.DayDate != ddCopy.DayDate {
														return 0
													}
													return MinutesToY(p.StartMin, timelineHourHeight)
												}),
												s.Height(func() float32 {
													p := a.calDragPreview.Get()
													if p == nil || p.DayDate != ddCopy.DayDate {
														return 0
													}
													h := MinutesToY(p.EndMin-p.StartMin, timelineHourHeight)
													if h < 20 {
														return 20
													}
													return h
												}),
												s.Padding(4, 6),
												s.Radius(6),
												s.Background(thingsDragPreviewBg),
												s.BorderWidth(1.5),
												s.BorderStyle(s.Dashed),
												s.BorderColor(s.Palette.Accent),
												s.ZIndex(40),
											).
											Children(func() {
												ui.Text(func() string {
													p := a.calDragPreview.Get()
													if p == nil {
														return ""
													}
													win := FormatMinutesHHMM(p.StartMin) + "–" + FormatMinutesHHMM(p.EndMin)
													if p.Label != "" {
														return win + " · " + p.Label
													}
													return win
												}).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent))
											})
									},
								)
							})
						}
					})
				})
			})
		})
	})
}

func formatMonthChipPrefix(startStr string, isAllDay bool) string {
	if isAllDay {
		return "全天"
	}
	if ts, err := time.Parse(time.RFC3339Nano, startStr); err == nil {
		return ts.UTC().Format("15:04")
	}
	return ""
}

func (a *App) calendarMonthGrid(
	c *ui.Context,
	focus time.Time,
	todayDate string,
	nowUTC time.Time,
	cal *engine.CalendarRangeResult,
	showEv, showTB, showDue, showSub bool,
) {
	cells := BuildMonthGridData(focus, todayDate, cal, showEv, showTB, showDue, showSub)

	// 1. Weekday Header Bar (Mon..Sun)
	ui.Box().Style(
		s.Width(s.Fill),
		s.Columns(s.Repeat(7, s.Fr(1))),
		s.Gap(0),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		weekdays := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}
		for _, wd := range weekdays {
			ui.Row().Style(s.Padding(7, 8), s.Justify(s.Center), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Text(wd).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			})
		}
	})

	// 2. Scrollable 7-column Month Grid
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(7, s.Fr(1))), s.Gap(0)).Children(func() {
			for _, cell := range cells {
				cellCopy := cell
				dragOver := ui.NewSignal(false)
				isPast := IsDayPast(cellCopy.DayDate, todayDate)

				bg := s.Palette.Background
				if cellCopy.IsToday {
					bg = thingsTodayColBg
				} else if !cellCopy.InCurrentMonth {
					bg = s.Palette.Surface
				} else if isPast {
					bg = thingsPastColBg
				}

				cellEl := ui.Column().
					Label("月历格: " + cellCopy.DayDate).
					OnDragOver(func(_ engine.Task, over bool) {
						dragOver.Set(over)
					}).
					OnDrop(func(t engine.Task, _ ui.Point) {
						dragOver.Set(false)
						a.scheduleTimeBlockAt(c, t, cellCopy.DayDate, 14*60, 15*60)
					}).
					Style(
						s.MinHeight(114),
						s.Width(s.Fill),
						s.Padding(6),
						s.Gap(3),
						s.Background(bg),
						s.BorderWidth(0, 1, 1, 0),
						s.BorderColor(s.Palette.Border),
						s.When(dragOver, dayColDropActiveStyle),
					)

				cellEl.Children(func() {
					// Cell Top Header: Day Number (jumps to Day view) + Quick Add Event "+"
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
						dayLabel := cellCopy.Day.Format("2")
						if cellCopy.Day.Day() == 1 {
							dayLabel = cellCopy.Day.Format("1月2日")
						}
						dayBtn := ui.Row().
							OnClick(func() {
								a.calViewMode.Set(calModeDay)
								a.setCalendarFocusDate(cellCopy.Day)
							}).
							Style(s.Cursor(s.CursorPointer), s.Align(s.Center))
						dayBtn.Children(func() {
							if cellCopy.IsToday {
								ui.Text(dayLabel).Style(
									s.FontSize(11),
									s.FontWeight(s.Bold),
									s.Padding(1, 6),
									s.Radius(10),
									s.Background(thingsCoral),
									s.TextColor(s.Hex("#FFFFFF")),
								)
							} else if !cellCopy.InCurrentMonth {
								numAttrs := []s.Attr{s.FontSize(11), s.TextColor(s.Palette.TextMuted)}
								if isPast {
									numAttrs = append(numAttrs, s.Opacity(0.62))
								}
								ui.Text(dayLabel).Style(numAttrs...)
							} else if isPast {
								ui.Text(dayLabel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Opacity(0.75))
							} else {
								ui.Text(dayLabel).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							}
						})

						ui.Button("+").
							Label("新增日程: " + cellCopy.DayDate).
							OnClick(func() {
								a.openNewEventModal(cellCopy.DayDate, "09:00", "10:00", false)
							}).
							Style(s.Padding(0, 5), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})

					const maxChips = 4
					total := len(cellCopy.Events) + len(cellCopy.TimeBlocks) + len(cellCopy.DueTasks) + len(cellCopy.SubEvents)
					rendered := 0

					for _, occ := range cellCopy.Events {
						if rendered >= maxChips {
							break
						}
						rendered++
						occCopy := occ
						prefix := formatMonthChipPrefix(occCopy.StartAt, occCopy.IsAllDay)
						label := occCopy.Title
						if prefix != "" {
							label = prefix + " · " + occCopy.Title
						}
						elapsed := IsEventSliceElapsed(occCopy, cellCopy.DayDate, nowUTC)
						chipAttrs := []s.Attr{allDayEventPillStyle, s.Width(s.Fill), s.Cursor(s.CursorPointer), s.Overflow(s.Clip)}
						if elapsed {
							chipAttrs = append(chipAttrs, s.BorderColor(thingsCoralMuted), s.Background(thingsEventPastBg), s.Opacity(0.76))
						}
						chip := ui.Row().
							OnClick(func() {
								a.SelectEventAndReveal(c, occCopy.EventID)
							}).
							Style(chipAttrs...)
						a.attachEventOccurrenceContextMenu(c, chip, occCopy, nil)
						chip.Children(func() {
							tStyle := s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.NoWrap(true), s.TextColor(s.Palette.Text))
							if elapsed {
								tStyle = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.NoWrap(true), s.TextColor(s.Palette.TextMuted))
							}
							if occCopy.Status == "canceled" {
								tStyle = s.Of(tStyle, s.Strikethrough(true))
							}
							ui.Text(label).Style(tStyle)
						})
					}

					for _, tbw := range cellCopy.TimeBlocks {
						if rendered >= maxChips {
							break
						}
						rendered++
						tbCopy := tbw
						prefix := formatMonthChipPrefix(tbCopy.TimeBlock.StartAt, false)
						title := tbCopy.TaskTitle
						if title == "" {
							title = "(关联任务)"
						}
						tbState := TimeBlockVisualState(tbCopy, cellCopy.DayDate, nowUTC)
						borderCol := thingsGreen
						bgCol := thingsTimeBlockCardBg
						chipAttrs := []s.Attr{
							s.Padding(3, 6),
							s.Radius(5),
							s.BorderWidth(0, 0, 0, 3),
							s.Width(s.Fill),
							s.Cursor(s.CursorPointer),
							s.Overflow(s.Clip),
						}
						if tbState == tbVisualDone {
							borderCol = thingsGreenMuted
							bgCol = thingsTimeBlockPastBg
							chipAttrs = append(chipAttrs, s.BorderColor(borderCol), s.Background(bgCol), s.Opacity(0.70))
						} else {
							chipAttrs = append(chipAttrs, s.BorderColor(borderCol), s.Background(bgCol))
						}
						chip := ui.Row().
							OnClick(func() {
								a.SelectTaskAndReveal(c, tbCopy.TimeBlock.TaskID)
							}).
							Style(chipAttrs...)
						a.attachTimeBlockContextMenu(c, chip, tbCopy, nil)
						chip.Children(func() {
							switch tbState {
							case tbVisualDone:
								ui.Text(prefix + " · " + title).Style(s.FontSize(11), s.NoWrap(true), s.TextColor(s.Palette.TextMuted), s.Strikethrough(true))
							case tbVisualElapsedUnresolved:
								ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
									ui.Text("未完成").Style(s.FontSize(9), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning), s.NoWrap(true))
									ui.Text(prefix + " · " + title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true))
								})
							default:
								ui.Text(prefix + " · " + title).Style(s.FontSize(11), s.NoWrap(true), s.TextColor(s.Palette.Text))
							}
						})
					}

					for _, dt := range cellCopy.DueTasks {
						if rendered >= maxChips {
							break
						}
						rendered++
						dtCopy := dt
						dueState := DueTaskVisualState(dtCopy, todayDate)
						chipAttrs := []s.Attr{
							s.Padding(2, 6),
							s.Radius(5),
							s.BorderWidth(1),
							s.Width(s.Fill),
							s.Cursor(s.CursorPointer),
							s.Overflow(s.Clip),
						}
						switch dueState {
						case dueVisualResolved:
							chipAttrs = append(chipAttrs, s.BorderColor(thingsAmberMuted), s.Background(thingsDueResolvedBg), s.Opacity(0.66))
						case dueVisualOverdue:
							chipAttrs = append(chipAttrs, s.BorderColor(s.Palette.Danger), s.Background(thingsDueOverdueBg))
						default:
							chipAttrs = append(chipAttrs, s.BorderColor(s.Palette.Warning), s.Background(thingsDueActiveBg))
						}
						ui.Row().
							OnClick(func() {
								a.SelectTaskAndReveal(c, dtCopy.ID)
							}).
							Style(chipAttrs...).
							Children(func() {
								switch dueState {
								case dueVisualResolved:
									prefix := "已完成"
									if dtCopy.Status == "canceled" {
										prefix = "已取消"
									}
									ui.Text(prefix + " · " + dtCopy.Title).Style(
										s.FontSize(11),
										s.NoWrap(true),
										s.TextColor(s.Palette.TextMuted),
										s.Strikethrough(true),
									)
								case dueVisualOverdue:
									ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
										ui.Text("逾期").Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.Danger), s.NoWrap(true))
										ui.Text(dtCopy.Title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true))
									})
								default:
									ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
										ui.Text("截止").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Warning), s.NoWrap(true))
										ui.Text(dtCopy.Title).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.NoWrap(true))
									})
								}
							})
					}

					for _, sev := range cellCopy.SubEvents {
						if rendered >= maxChips {
							break
						}
						rendered++
						prefix := formatMonthChipPrefix(sev.StartAt, sev.IsAllDay)
						if IsSubEventSliceElapsed(sev, cellCopy.DayDate, nowUTC) {
							ui.Row().
								Style(allDaySubPillStyle, s.BorderColor(s.Palette.Border), s.Background(thingsSubPastBg), s.Opacity(0.62), s.Width(s.Fill), s.Overflow(s.Clip)).
								Children(func() {
									ui.Text(prefix + " · " + sev.Title).Style(mutedSmallStyle, s.NoWrap(true))
								})
						} else {
							ui.Row().
								Style(allDaySubPillStyle, s.Width(s.Fill), s.Overflow(s.Clip)).
								Children(func() {
									ui.Text(prefix + " · " + sev.Title).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.NoWrap(true))
								})
						}
					}

					if total > rendered {
						ui.Row().
							OnClick(func() {
								a.calViewMode.Set(calModeDay)
								a.setCalendarFocusDate(cellCopy.Day)
							}).
							Style(s.Cursor(s.CursorPointer), s.Padding(1, 4)).
							Children(func() {
								ui.Text(fmt.Sprintf("+%d 项", total-rendered)).Style(s.FontSize(10), s.TextColor(thingsBlue), s.FontWeight(s.Semibold))
							})
					}
				})
			}
		})
	})
}
