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
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Padding(10, 14),
		s.Gap(8),
		s.Wrap(true),
		s.Justify(s.SpaceBetween),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
		s.NoShrink(true),
	)
	dayColDropActiveStyle = s.Of(
		s.BorderColor(s.Palette.Accent),
		s.BorderWidth(2),
	)
	allDayEventPillStyle = s.Of(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Overflow(s.Clip),
		s.Padding(2, 5),
		s.Radius(4),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(notionCalBlue),
		s.Background(thingsEventCardBg),
	)
	allDaySubPillStyle = s.Of(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Overflow(s.Clip),
		s.Padding(2, 5),
		s.Radius(4),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(notionCalPurple),
		s.Background(thingsSubEventCardBg),
	)
	dueTaskCardStyle = s.Of(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Overflow(s.Clip),
		s.Padding(2, 4),
		s.Gap(3),
		s.Align(s.Center),
		s.Radius(4),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(s.Palette.Warning),
		s.Background(s.Palette.Background),
	)
	timedEventCardStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.Position(s.Relative),
		s.Overflow(s.Clip),
		s.Padding(4, 6),
		s.Gap(1),
		s.Radius(5),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(notionCalBlue),
		s.Background(thingsEventCardBg),
		s.Cursor(s.CursorGrab),
	)
	timedBlockCardStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.Position(s.Relative),
		s.Overflow(s.Clip),
		s.Padding(4, 6),
		s.Gap(1),
		s.Radius(5),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(thingsGreen),
		s.Background(thingsTimeBlockCardBg),
		s.Cursor(s.CursorGrab),
	)
	timedSubCardStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.Position(s.Relative),
		s.Overflow(s.Clip),
		s.Padding(4, 6),
		s.Gap(1),
		s.Radius(5),
		s.BorderWidth(0, 0, 0, 3),
		s.BorderColor(notionCalPurple),
		s.Background(thingsSubEventCardBg),
	)
)

func eventAccentAndTint(evColor, calID *string, lists []engine.List) (s.Color, s.Color) {
	if evColor != nil && strings.TrimSpace(*evColor) != "" {
		return calendarAccentAndTint(*evColor)
	}
	if calID != nil && *calID != "" {
		for _, l := range lists {
			if l.ID == *calID && l.Color != nil && strings.TrimSpace(*l.Color) != "" {
				return calendarAccentAndTint(*l.Color)
			}
		}
	}
	return notionCalBlue, thingsEventCardBg
}

func subEventAccentAndTint(subID string, subs []engine.CalendarSubscription) (s.Color, s.Color) {
	if subID != "" {
		for _, sub := range subs {
			if sub.ID == subID && sub.Color != nil && strings.TrimSpace(*sub.Color) != "" {
				return calendarAccentAndTint(*sub.Color)
			}
		}
	}
	return notionCalPurple, thingsSubEventCardBg
}

// filterCalendarRangeForView narrows CalendarRangeResult cleanly for:
// - unified "calendar": hides toggled-off self-created calendars while keeping DueTasks, TimeBlocks, enabled subscriptions
// - "cal:<id>": shows strictly that self-created calendar's editable Events
// - "sub:<id>": shows strictly that subscription's read-only cached events (even if hidden from unified view)
func filterCalendarRangeForView(rawCal *engine.CalendarRangeResult, nav string, hiddenCal map[string]bool, soloSubEvents []engine.CachedSubEvent) *engine.CalendarRangeResult {
	if rawCal == nil {
		rawCal = &engine.CalendarRangeResult{}
	}
	switch {
	case strings.HasPrefix(nav, "sub:"):
		subID := strings.TrimPrefix(nav, "sub:")
		var outSubs []engine.CachedSubEvent
		for _, sev := range soloSubEvents {
			if sev.SubscriptionID == subID {
				outSubs = append(outSubs, sev)
			}
		}
		return &engine.CalendarRangeResult{
			SubscriptionEvents: outSubs,
		}
	case strings.HasPrefix(nav, "cal:"):
		calID := strings.TrimPrefix(nav, "cal:")
		out := &engine.CalendarRangeResult{}
		for _, ev := range rawCal.Events {
			if ev.CalendarID != nil && *ev.CalendarID == calID {
				out.Events = append(out.Events, ev)
			}
		}
		return out
	default:
		out := &engine.CalendarRangeResult{
			TimeBlocks:         rawCal.TimeBlocks,
			DueTasks:           rawCal.DueTasks,
			SubscriptionEvents: rawCal.SubscriptionEvents,
		}
		for _, ev := range rawCal.Events {
			if ev.CalendarID != nil && hiddenCal[*ev.CalendarID] {
				continue
			}
			out.Events = append(out.Events, ev)
		}
		return out
	}
}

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

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Overflow(s.Clip), s.Background(s.Palette.Background)).Children(func() {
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

		// Notion Calendar Toolbar (Row 1): wraps gracefully and never clips action buttons
		toolbarStyle := calendarHeaderBarStyle
		if compact {
			toolbarStyle = s.Of(calendarHeaderBarStyle, s.Padding(8, 12), s.Gap(6))
		}
		ui.Row().DragWindow().Style(toolbarStyle).Children(func() {
			// Left Group: Month/Day Title, Period Range Pill, Navigation & Active Calendar Context
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true), s.MinWidth(0)).Children(func() {
				ui.Text(func() string {
					mode := a.calViewMode.Get()
					d := a.calFocusDate.Get()
					ws := a.weekStart.Get()
					switch mode {
					case calModeMonth:
						return d.Format("2006年01月")
					case calModeDay:
						return fmt.Sprintf("%s · %s", d.Format("2006-01-02"), weekdayZH(d.Weekday()))
					default:
						return ws.Format("2006年01月")
					}
				}).Label("日历主标题").Style(s.FontSize(16), s.FontWeight(s.Bold), s.NoWrap(true), s.NoShrink(true))

				ui.Show(func() bool { return a.calViewMode.Get() == calModeWeek }, func() {
					ui.Text(func() string {
						ws := a.weekStart.Get()
						we := ws.AddDate(0, 0, 6)
						return fmt.Sprintf("%s–%s", ws.Format("01/02"), we.Format("01/02"))
					}).Style(thingsPillStyle, s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.NoShrink(true))
				})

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
				}).Style(s.Padding(4, 7), s.FontSize(11), s.NoShrink(true))

				ui.Button("今天").OnClick(func() {
					a.setCalendarFocusDate(a.nowFn())
					a.calScrollState.ScrollTo(0, 7*timelineHourHeight+timelineHourHeight/2)
				}).Style(s.Padding(4, 8), s.FontSize(12), s.NoWrap(true), s.NoShrink(true))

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
				}).Style(s.Padding(4, 7), s.FontSize(11), s.NoShrink(true))

				ui.DynamicOn(func() string {
					var b strings.Builder
					fmt.Fprintf(&b, "%s|%d|", a.navID.Get(), a.hiddenCalRev.Get())
					for _, l := range a.lists.Get() {
						col := ""
						if l.Color != nil {
							col = *l.Color
						}
						fmt.Fprintf(&b, "%s:%s:%s:%s;", l.ID, l.Title, l.Kind, col)
					}
					for _, sub := range a.subscriptions.Get() {
						col := ""
						if sub.Color != nil {
							col = *sub.Color
						}
						fmt.Fprintf(&b, "S%s:%s:%v:%s;", sub.ID, sub.Title, sub.Enabled, col)
					}
					return b.String()
				}, func(_ string) {
					nav := a.navID.Peek()
					switch {
					case strings.HasPrefix(nav, "cal:"):
						calID := strings.TrimPrefix(nav, "cal:")
						activeList, ok := a.listByID(calID)
						if !ok {
							return
						}
						calCol := notionCalBlue
						if activeList.Color != nil && strings.TrimSpace(*activeList.Color) != "" {
							calCol = s.Hex(*activeList.Color)
						}
						ui.Button("").
							Label("查看日历详情: "+activeList.Title).
							Tooltip("点击查看或编辑日历详情与配色").
							OnClick(func() { a.OpenProjectInspector(c, activeList.ID) }).
							Style(s.Padding(3, 8), s.Radius(12), s.Background(thingsPillBg), s.BorderWidth(0), s.NoShrink(true)).
							Children(func() {
								ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
									ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(calCol), s.NoShrink(true))
									ui.Text(activeList.Title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.NoWrap(true))
								})
							})
						if a.IsCalendarHidden(calID) {
							ui.Text("总日历已隐藏").Style(
								s.FontSize(10),
								s.Padding(2, 6),
								s.Radius(8),
								s.Background(thingsWarnPillBg),
								s.TextColor(s.Palette.Warning),
								s.NoWrap(true),
								s.NoShrink(true),
							)
						}
						ui.Button("全部日历").
							OnClick(func() {
								a.navID.Set("calendar")
								a.RefreshAll()
							}).
							Style(s.Padding(3, 7), s.FontSize(11), s.NoWrap(true), s.NoShrink(true))
					case strings.HasPrefix(nav, "sub:"):
						subID := strings.TrimPrefix(nav, "sub:")
						activeSub, ok := a.subByID(subID)
						if !ok {
							return
						}
						subCol := notionCalPurple
						if activeSub.Color != nil && strings.TrimSpace(*activeSub.Color) != "" {
							subCol = s.Hex(*activeSub.Color)
						}
						ui.Button("").
							Label("查看订阅详情: "+activeSub.Title).
							Tooltip("点击查看外部订阅详情与本地配色（内容只读）").
							OnClick(func() { a.OpenSubscriptionInspector(c, activeSub.ID) }).
							Style(s.Padding(3, 8), s.Radius(12), s.Background(thingsPillBg), s.BorderWidth(0), s.NoShrink(true)).
							Children(func() {
								ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
									ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(subCol), s.NoShrink(true))
									ui.Icon(iconLock).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
									ui.Text(activeSub.Title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.NoWrap(true))
									ui.Text("只读").Style(s.FontSize(9.5), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
								})
							})
						if !activeSub.Enabled {
							ui.Text("总日历已隐藏").Style(
								s.FontSize(10),
								s.Padding(2, 6),
								s.Radius(8),
								s.Background(thingsWarnPillBg),
								s.TextColor(s.Palette.Warning),
								s.NoWrap(true),
								s.NoShrink(true),
							)
						}
						ui.Button("全部日历").
							OnClick(func() {
								a.navID.Set("calendar")
								a.RefreshAll()
							}).
							Style(s.Padding(3, 7), s.FontSize(11), s.NoWrap(true), s.NoShrink(true))
					}
				})
			})

			// Right Group: Mode Segmented, Dock Toggle, Sync, Primary "+ 新建日程", Inspector Toggle
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true), s.MinWidth(0)).Children(func() {
				ui.Segmented(a.calViewMode, "月视图", "周视图", "日视图").Label("日历视图模式")

				if !compact {
					ui.Show(func() bool { return !isReadOnlySubNav(a.navID.Get()) }, func() {
						ui.Button("待排期").
							Label("切换待排期任务池").
							Tooltip("显示 / 隐藏左侧待排期任务池").
							OnClick(func() { a.showCalDock.Set(!a.showCalDock.Peek()) }).
							Style(
								s.Padding(4, 8),
								s.FontSize(12),
								s.NoWrap(true),
								s.NoShrink(true),
								s.When(a.showCalDock, s.Background(thingsRowSelectedBg)),
							)
					})
				}

				ui.Button("").
					Label("刷新订阅").
					Tooltip("刷新外部 ICS 订阅").
					OnClick(func() {
						nav := a.navID.Peek()
						if strings.HasPrefix(nav, "sub:") {
							a.RefreshSingleSubscription(c, strings.TrimPrefix(nav, "sub:"), func(err error) {
								if err != nil {
									c.Toast("刷新订阅出错: " + err.Error())
								} else {
									c.Toast("已刷新当前外部订阅")
								}
							})
							return
						}
						a.RefreshSubscriptions(c, func(n int, err error) {
							if err != nil {
								c.Toast("刷新订阅出错: " + err.Error())
							} else {
								c.Toast(fmt.Sprintf("已刷新 %d 个外部订阅", n))
							}
						})
					}).
					Style(s.Padding(5, 7), s.NoShrink(true)).
					Children(func() {
						ui.Icon(iconSync).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					})

				if !compact {
					ui.Show(func() bool { return !isReadOnlySubNav(a.navID.Get()) }, func() {
						ui.PrimaryButton("+ 新建日程").
							OnClick(func() {
								a.openNewEventModal(a.calFocusDate.Peek().Format("2006-01-02"), "18:00", "20:00", false)
							}).
							Style(s.Padding(5, 10), s.FontSize(12), s.NoWrap(true), s.NoShrink(true))
					})

					ui.Button("").
						Label("切换详情栏").
						Tooltip("显示 / 隐藏右侧详情栏 (⌘\\)").
						OnClick(func() { a.ToggleInspector() }).
						Style(s.Padding(5, 7), s.NoShrink(true), s.When(a.showInspector, s.Background(thingsRowSelectedBg))).
						Children(func() {
							ui.Icon(iconPanelRight).Style(s.Width(14), s.Height(14))
						})
				}
			})
		})

		// Compact Notion-Style Layer & Calendar Filter Strip (Row 2)
		ui.Row().Style(
			s.Width(s.Fill),
			s.MinWidth(0),
			s.Padding(6, 14),
			s.Gap(6),
			s.Wrap(true),
			s.Align(s.Center),
			s.Background(s.Palette.Background),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
			s.NoShrink(true),
		).Children(func() {
			layerChip := func(label string, sig *ui.Signal[bool], dot s.Color) {
				ui.Button("").
					Label("图层: "+label).
					OnClick(func() { sig.Set(!sig.Peek()) }).
					Style(
						s.Padding(3, 8),
						s.Radius(12),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Background(s.Transparent),
						s.NoShrink(true),
						s.When(sig, s.Background(s.Palette.Surface)),
					).
					Children(func() {
						ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							ui.Box().Style(
								s.Width(7),
								s.Height(7),
								s.Radius(4),
								s.Background(dot),
								s.NoShrink(true),
								s.When(func() bool { return !sig.Get() }, s.Opacity(0.35)),
							)
							ui.Text(label).Style(
								s.FontSize(11),
								s.NoWrap(true),
								s.TextColor(s.Palette.TextMuted),
								s.When(sig, s.TextColor(s.Palette.Text)),
							)
						})
					})
			}
			ui.Show(
				func() bool { return !isReadOnlySubNav(a.navID.Get()) },
				func() {
					layerChip("日程", a.showEvents, notionCalBlue)
					layerChip("时间块", a.showTimeBlocks, thingsGreen)
					layerChip("截止待办", a.showDueTasks, s.Palette.Warning)
					layerChip("订阅", a.showSubEvents, notionCalPurple)
				},
				func() {
					ui.Row().Style(
						s.Gap(5),
						s.Align(s.Center),
						s.Padding(3, 8),
						s.Radius(12),
						s.Background(thingsPillBg),
						s.NoShrink(true),
					).Children(func() {
						ui.Icon(iconLock).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
						ui.Text("只读订阅 · 仅可查看，不可编辑或拖拽").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
					})
				},
			)

			// Quick Calendar & Subscription Filter Chips
			ui.DynamicOn(func() string {
				var b strings.Builder
				fmt.Fprintf(&b, "%s|%d|", a.navID.Get(), a.hiddenCalRev.Get())
				for _, l := range a.lists.Get() {
					if l.Kind == "calendar" {
						col := ""
						if l.Color != nil {
							col = *l.Color
						}
						fmt.Fprintf(&b, "%s:%s:%s;", l.ID, l.Title, col)
					}
				}
				for _, sub := range a.subscriptions.Get() {
					col := ""
					if sub.Color != nil {
						col = *sub.Color
					}
					fmt.Fprintf(&b, "S%s:%s:%v:%s;", sub.ID, sub.Title, sub.Enabled, col)
				}
				return b.String()
			}, func(_ string) {
				var calLists []engine.List
				for _, l := range a.lists.Peek() {
					if l.Kind == "calendar" {
						calLists = append(calLists, l)
					}
				}
				subs := a.subscriptions.Peek()
				if len(calLists) == 0 && len(subs) == 0 {
					return
				}
				curNav := a.navID.Peek()
				ui.Box().Style(s.Width(1), s.Height(14), s.Background(s.Palette.Border), s.Margin(0, 2))
				allActive := curNav == "calendar"
				allAttrs := []s.Attr{s.Padding(3, 8), s.Radius(12), s.FontSize(11), s.NoWrap(true), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(s.Palette.Border)}
				if allActive {
					allAttrs = append(allAttrs, s.Background(thingsRowSelectedBg), s.TextColor(notionCalBlue), s.FontWeight(s.Semibold))
				} else {
					allAttrs = append(allAttrs, s.Background(s.Transparent), s.TextColor(s.Palette.TextMuted))
				}
				ui.Button("全部").
					Label("筛选日历: 全部").
					OnClick(func() {
						a.navID.Set("calendar")
						a.RefreshAll()
					}).
					Style(allAttrs...)

				for _, cl := range calLists {
					clCopy := cl
					dotCol := notionCalBlue
					if clCopy.Color != nil && strings.TrimSpace(*clCopy.Color) != "" {
						dotCol = s.Hex(*clCopy.Color)
					}
					hidden := a.IsCalendarHidden(clCopy.ID)
					active := curNav == "cal:"+clCopy.ID
					chipAttrs := []s.Attr{s.Padding(3, 8), s.Radius(12), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.NoShrink(true)}
					txtCol := s.Palette.TextMuted
					if active {
						chipAttrs = append(chipAttrs, s.Background(thingsRowSelectedBg))
						txtCol = s.Palette.Text
					} else {
						chipAttrs = append(chipAttrs, s.Background(s.Transparent))
					}
					ui.Button("").
						Label("筛选日历: "+clCopy.Title).
						OnClick(func() {
							a.navID.Set("cal:" + clCopy.ID)
							a.RefreshAll()
						}).
						Style(chipAttrs...).
						Children(func() {
							ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								dotAttrs := []s.Attr{s.Width(7), s.Height(7), s.Radius(4), s.Background(dotCol), s.NoShrink(true)}
								if hidden {
									dotAttrs = append(dotAttrs, s.Opacity(0.28))
								}
								ui.Box().Style(dotAttrs...)
								ui.Text(clCopy.Title).Style(s.FontSize(11), s.NoWrap(true), s.TextColor(txtCol))
							})
						})
				}

				for _, sub := range subs {
					subCopy := sub
					dotCol := notionCalPurple
					if subCopy.Color != nil && strings.TrimSpace(*subCopy.Color) != "" {
						dotCol = s.Hex(*subCopy.Color)
					}
					active := curNav == "sub:"+subCopy.ID
					chipAttrs := []s.Attr{s.Padding(3, 8), s.Radius(12), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.NoShrink(true)}
					txtCol := s.Palette.TextMuted
					if active {
						chipAttrs = append(chipAttrs, s.Background(thingsRowSelectedBg))
						txtCol = s.Palette.Text
					} else {
						chipAttrs = append(chipAttrs, s.Background(s.Transparent))
					}
					ui.Button("").
						Label("筛选订阅: "+subCopy.Title).
						OnClick(func() {
							a.navID.Set("sub:" + subCopy.ID)
							a.RefreshAll()
						}).
						Style(chipAttrs...).
						Children(func() {
							ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								dotAttrs := []s.Attr{s.Width(7), s.Height(7), s.Radius(4), s.Background(dotCol), s.NoShrink(true)}
								if !subCopy.Enabled {
									dotAttrs = append(dotAttrs, s.Opacity(0.28))
								}
								ui.Box().Style(dotAttrs...)
								ui.Icon(iconLock).Style(s.Width(10), s.Height(10), s.TextColor(txtCol))
								ui.Text(subCopy.Title).Style(s.FontSize(11), s.NoWrap(true), s.TextColor(txtCol))
							})
						})
				}
			})
		})

		if compact {
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				a.calendarTimelineArea(c)
			})
		} else {
			ui.Show(
				func() bool { return a.showCalDock.Get() && !isReadOnlySubNav(a.navID.Get()) },
				func() {
					ui.Split(a.calDockWidth,
						func() { a.calendarTaskPoolDock(c) },
						func() { a.calendarTimelineArea(c) },
					).Reset(196).Limits(ui.SplitLimits{FirstMin: 140, SecondMin: 240}).Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0))
				},
				func() {
					ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0)).Children(func() {
						a.calendarTimelineArea(c)
					})
				},
			)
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
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								ui.Text(t.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.MaxLines(1), s.Overflow(s.Clip))
								if t.DueDate != nil && *t.DueDate != "" {
									ui.Text("截止 " + *t.DueDate).Style(mutedSmallStyle, s.NoWrap(true))
								}
							})
							ui.Button("+ 排期").Label("排期 " + t.Title).OnClick(func() {
								a.scheduleTimeBlockAt(c, t, a.calFocusDate.Peek().Format("2006-01-02"), 14*60, 15*60)
								if compact {
									a.mobilePoolSheetOpen.Set(false)
								}
							}).Style(s.Padding(2, 6), s.FontSize(11), s.NoWrap(true), s.NoShrink(true))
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
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.DynamicOn(func() string {
			var lb strings.Builder
			for _, l := range a.lists.Get() {
				col := ""
				if l.Color != nil {
					col = *l.Color
				}
				fmt.Fprintf(&lb, "%s:%s:%s;", l.ID, l.Kind, col)
			}
			for _, sub := range a.subscriptions.Get() {
				col := ""
				if sub.Color != nil {
					col = *sub.Color
				}
				fmt.Fprintf(&lb, "S%s:%v:%s;", sub.ID, sub.Enabled, col)
			}
			return fmt.Sprintf("%d|%s|%s|%p|%v|%v|%v|%v|%s|%p|%d|%p|%s",
				a.calViewMode.Get(),
				a.calFocusDate.Get().Format("2006-01-02"),
				a.weekStart.Get().Format("2006-01-02"),
				a.calendarData.Get(),
				a.showEvents.Get(),
				a.showTimeBlocks.Get(),
				a.showDueTasks.Get(),
				a.showSubEvents.Get(),
				a.navID.Get(),
				a.taskGraph.Get(),
				a.hiddenCalRev.Get(),
				a.soloSubEvents.Get(),
				lb.String(),
			)
		}, func(_ string) {
			mode := a.calViewMode.Peek()
			focus := a.calFocusDate.Peek()
			ws := a.weekStart.Peek()
			rawCal := a.calendarData.Peek()
			if rawCal == nil {
				rawCal = &engine.CalendarRangeResult{}
			}
			lists := a.lists.Peek()
			subs := a.subscriptions.Peek()
			nav := a.navID.Peek()
			readOnlySub := isReadOnlySubNav(nav)
			cal := filterCalendarRangeForView(rawCal, nav, a.hiddenCalIDs, a.soloSubEvents.Peek())

			showEv := a.showEvents.Peek()
			showTB := a.showTimeBlocks.Peek()
			showDue := a.showDueTasks.Peek()
			showSub := a.showSubEvents.Peek()
			if readOnlySub {
				showEv = false
				showTB = false
				showDue = false
				showSub = true
			}
			nowUTC := a.nowFn().UTC()
			todayDate := a.todayStr()

			if mode == calModeMonth {
				a.calendarMonthGrid(c, focus, todayDate, nowUTC, cal, lists, subs, readOnlySub, showEv, showTB, showDue, showSub)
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

			_, offsetSec := a.nowFn().Zone()
			tzLabel := "UTC"
			if offsetSec != 0 {
				tzLabel = fmt.Sprintf("GMT%+d", offsetSec/3600)
			}

			// 1. Notion Calendar Stacked 2-Line Day Header Bar
			ui.Row().Style(
				s.Width(s.Fill),
				s.MinWidth(0),
				s.Background(s.Palette.Background),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(func() {
				ui.Box().Style(s.Width(timelineRulerWidth), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Padding(6, 4)).Children(func() {
					ui.Text(tzLabel).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
				})
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Columns(s.Repeat(nCols, s.Fr(1))), s.Gap(0)).Children(func() {
					for _, dd := range dayData {
						dCopy := dd.Day
						isPastDay := IsDayPast(dd.DayDate, todayDate)
						headerAttrs := []s.Attr{
							s.MinWidth(0),
							s.Overflow(s.Clip),
							s.Padding(6, 2),
							s.Gap(2),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.BorderWidth(0, 0, 0, 1),
							s.BorderColor(s.Palette.Border),
							s.Cursor(s.CursorPointer),
						}
						if isPastDay {
							headerAttrs = append(headerAttrs, s.Background(thingsPastColBg))
						}
						headerWrap := ui.Column().
							OnClick(func() {
								if mode == calModeWeek {
									a.calViewMode.Set(calModeDay)
									a.setCalendarFocusDate(dCopy)
								}
							}).
							Style(headerAttrs...)
						headerWrap.Children(func() {
							dayTxt := weekdayZH(dd.Day.Weekday())
							numTxt := dd.Day.Format("2")
							if dd.IsToday {
								ui.Text(dayTxt).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(notionCalRed), s.NoWrap(true))
								ui.Box().Style(
									s.Width(24),
									s.Height(24),
									s.Radius(12),
									s.Background(notionCalRed),
									s.Align(s.Center),
									s.Justify(s.Center),
								).Children(func() {
									ui.Text(numTxt).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
								})
							} else if isPastDay {
								ui.Text(dayTxt).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Opacity(0.65), s.NoWrap(true))
								ui.Text(numTxt).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Opacity(0.70), s.NoWrap(true))
							} else {
								ui.Text(dayTxt).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
								ui.Text(numTxt).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true))
							}
						})
					}
				})
			})

			// 2. Sticky Clipped All-Day & Due Tasks Bar
			if hasAllDayContent {
				ui.Row().Style(
					s.Width(s.Fill),
					s.MinWidth(0),
					s.MaxHeight(104),
					s.NoShrink(true),
					s.Overflow(s.Clip),
					s.Background(s.Palette.Background),
					s.BorderWidth(0, 0, 1, 0),
					s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Box().Style(s.Width(timelineRulerWidth), s.NoShrink(true), s.Padding(6, 4), s.Align(s.Center), s.Justify(s.Start)).Children(func() {
						ui.Text("全天").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
					})
					ui.ScrollView().Style(s.Grow(1), s.MinWidth(0), s.Width(s.Fill)).Children(func() {
						ui.Box().Style(s.Width(s.Fill), s.MinWidth(0), s.Columns(s.Repeat(nCols, s.Fr(1))), s.Gap(0)).Children(func() {
							for _, dd := range dayData {
								allDayColBg := s.Palette.Background
								if dd.IsToday {
									allDayColBg = thingsTodayColBg
								} else if IsDayPast(dd.DayDate, todayDate) {
									allDayColBg = thingsPastColBg
								}
								ui.Column().Style(
									s.MinWidth(0),
									s.Overflow(s.Clip),
									s.Padding(3, 3),
									s.Gap(3),
									s.Background(allDayColBg),
									s.BorderWidth(0, 0, 0, 1),
									s.BorderColor(s.Palette.Border),
								).Children(func() {
									for _, occ := range dd.AllDayEvents {
										occCopy := occ
										elapsed := IsEventSliceElapsed(occCopy, dd.DayDate, nowUTC)
										accent, tint := eventAccentAndTint(occCopy.Color, occCopy.CalendarID, lists)
										pillAttrs := []s.Attr{allDayEventPillStyle, s.BorderColor(accent), s.Background(tint), s.Cursor(s.CursorPointer)}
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
											tStyle := s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
											if elapsed {
												tStyle = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
											}
											if occCopy.Status == "canceled" {
												tStyle = s.Of(tStyle, s.Strikethrough(true))
											}
											ui.Text("全天 · " + occCopy.Title).Style(tStyle)
										})
									}
									for _, sev := range dd.AllDaySubEvents {
										sevCopy := sev
										subAccent, subTint := subEventAccentAndTint(sevCopy.SubscriptionID, subs)
										if IsSubEventSliceElapsed(sevCopy, dd.DayDate, nowUTC) {
											ui.Row().
												OnClick(func() { a.OpenSubEventInspector(c, sevCopy) }).
												Style(allDaySubPillStyle, s.BorderColor(s.Palette.Border), s.Background(thingsSubPastBg), s.Opacity(0.62), s.Cursor(s.CursorPointer)).
												Children(func() {
													ui.Text("订阅 · " + sevCopy.Title).Style(mutedSmallStyle, s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
												})
										} else {
											ui.Row().
												OnClick(func() { a.OpenSubEventInspector(c, sevCopy) }).
												Style(allDaySubPillStyle, s.BorderColor(subAccent), s.Background(subTint), s.Cursor(s.CursorPointer)).
												Children(func() {
													ui.Text("订阅 · " + sevCopy.Title).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
												})
										}
									}
									for _, dt := range dd.DueTasks {
										dtCopy := dt
										dueState := DueTaskVisualState(dtCopy, todayDate)
										cardAttrs := []s.Attr{dueTaskCardStyle, s.Cursor(s.CursorPointer)}
										switch dueState {
										case dueVisualResolved:
											cardAttrs = append(cardAttrs, s.BorderColor(thingsAmberMuted), s.Background(thingsDueResolvedBg), s.Opacity(0.68))
										case dueVisualOverdue:
											cardAttrs = append(cardAttrs, s.BorderColor(notionCalRed), s.Background(thingsDueOverdueBg))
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
												ui.Box().Style(s.NoShrink(true)).Children(func() {
													ui.Checkbox(dueChecked, "").Label("完成日历待办: " + dtCopy.Title)
												})
												switch dueState {
												case dueVisualResolved:
													prefix := "已完成"
													if dtCopy.Status == "canceled" {
														prefix = "已取消"
													}
													ui.Text(prefix).Style(s.FontSize(9.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.NoShrink(true))
													ui.Text(dtCopy.Title).Style(s.FontSize(11), s.Grow(1), s.MinWidth(0), s.NoWrap(true), s.MaxLines(1), s.TextColor(s.Palette.TextMuted), s.Strikethrough(true))
												case dueVisualOverdue:
													ui.Text("逾期").Style(s.FontSize(9.5), s.FontWeight(s.Bold), s.TextColor(notionCalRed), s.NoWrap(true), s.NoShrink(true))
													ui.Text(dtCopy.Title).Style(s.FontSize(11), s.Grow(1), s.MinWidth(0), s.NoWrap(true), s.MaxLines(1), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
												default:
													ui.Text("截止").Style(s.FontSize(9.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Warning), s.NoWrap(true), s.NoShrink(true))
													ui.Text(dtCopy.Title).Style(s.FontSize(11), s.Grow(1), s.MinWidth(0), s.NoWrap(true), s.MaxLines(1), s.TextColor(s.Palette.Text))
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

			ui.ScrollView().TrackScroll(a.calScrollState).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Height(gridHeight), s.Position(s.Relative)).Children(func() {
					// Left Hour Ruler (00:00 .. 23:00)
					ui.Box().Style(
						s.Width(timelineRulerWidth),
						s.Height(gridHeight),
						s.NoShrink(true),
						s.Position(s.Relative),
						s.Background(s.Palette.Background),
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
								s.NoWrap(true),
							)
						}
					})

					// Day Columns Area
					colEls := make([]ui.Element, nCols)
					ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(gridHeight), s.Columns(s.Repeat(nCols, s.Fr(1))), s.Gap(0)).Children(func() {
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
								s.MinWidth(0),
								s.Overflow(s.Clip),
								s.Height(gridHeight),
								s.BorderWidth(0, 0, 0, 1),
								s.BorderColor(s.Palette.Border),
								s.Background(colBg),
								s.When(dragOver, dayColDropActiveStyle),
							}

							colEl := ui.Box().Label("时间轴列: " + ddCopy.DayDate).Style(colAttrs...)
							colEls[idxCopy] = colEl

							if !readOnlySub {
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
							}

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

								// Current Time Notion Red Indicator on Today
								if ddCopy.IsToday {
									ui.Box().IgnoreInput(true).Style(
										s.Position(s.Absolute),
										s.Top(nowTop),
										s.Left(s.Px(0)),
										s.Right(s.Px(0)),
										s.Height(2),
										s.Background(notionCalRed),
										s.ZIndex(30),
									).Children(func() {
										ui.Box().IgnoreInput(true).Style(
											s.Position(s.Absolute),
											s.Top(s.Offset(-3)),
											s.Left(s.Offset(-4)),
											s.Width(8),
											s.Height(8),
											s.Radius(4),
											s.Background(notionCalRed),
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
										s.MinWidth(0),
										s.Overflow(s.Clip),
										s.ZIndex(10),
									)
									wrap.Children(func() {
										switch blk.Kind {
										case blockKindEvent:
											occ := *blk.EventOcc
											elapsed := IsEventSliceElapsed(occ, ddCopy.DayDate, nowUTC)
											accent, tint := eventAccentAndTint(occ.Color, occ.CalendarID, lists)
											cardAttrs := []s.Attr{timedEventCardStyle, s.BorderColor(accent), s.Background(tint)}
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
														badge += " · 例外"
													} else {
														badge += " ↻"
													}
												}
												badgeColor := accent
												tStyle := s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
												if elapsed {
													badgeColor = thingsCoralMuted
													tStyle = s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
												}
												if occ.Status == "canceled" {
													tStyle = s.Of(tStyle, s.Strikethrough(true))
												}
												ui.Text(badge).Style(s.FontSize(10), s.TextColor(badgeColor), s.FontWeight(s.Medium), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
												ui.Text(occ.Title).Style(tStyle)
												if pbCopy.Height >= 54 && occ.Location != nil && *occ.Location != "" {
													ui.Text(*occ.Location).Style(mutedSmallStyle, s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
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
													ui.Text("时间块 · "+winTxt).Style(s.FontSize(10), s.TextColor(thingsGreenMuted), s.FontWeight(s.Medium), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
													ui.Text(blk.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Strikethrough(true), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
												case tbVisualElapsedUnresolved:
													ui.Row().Style(s.Gap(4), s.Align(s.Center), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
														ui.Text("时间块 · "+winTxt).Style(s.FontSize(10), s.TextColor(thingsGreen), s.FontWeight(s.Medium), s.NoWrap(true), s.MinWidth(0))
														ui.Text("未完成").Style(s.FontSize(9), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning), s.NoWrap(true), s.NoShrink(true))
													})
													ui.Text(blk.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
												default:
													ui.Text("时间块 · "+winTxt).Style(s.FontSize(10), s.TextColor(thingsGreen), s.FontWeight(s.Medium), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
													ui.Text(blk.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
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
											sevCopy := sev
											elapsed := IsSubEventSliceElapsed(sevCopy, ddCopy.DayDate, nowUTC)
											subAccent, subTint := subEventAccentAndTint(sevCopy.SubscriptionID, subs)
											cardAttrs := []s.Attr{timedSubCardStyle, s.BorderColor(subAccent), s.Background(subTint), s.Cursor(s.CursorPointer)}
											if elapsed {
												cardAttrs = append(cardAttrs, s.BorderColor(s.Palette.Border), s.Background(thingsSubPastBg), s.Opacity(0.62))
											}
											ui.Column().
												OnClick(func() { a.OpenSubEventInspector(c, sevCopy) }).
												Style(cardAttrs...).
												Children(func() {
													if elapsed {
														ui.Text("订阅 · " + winTxt).Style(mutedSmallStyle, s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
														ui.Text(sevCopy.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
													} else {
														ui.Text("订阅 · "+winTxt).Style(s.FontSize(10), s.TextColor(subAccent), s.FontWeight(s.Medium), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
														ui.Text(sevCopy.Title).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
													}
													if pbCopy.Height >= 54 && sevCopy.Location != nil && *sevCopy.Location != "" {
														ui.Text(*sevCopy.Location).Style(mutedSmallStyle, s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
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
												s.Radius(5),
												s.Background(thingsDragPreviewBg),
												s.BorderWidth(1.5),
												s.BorderStyle(s.Dashed),
												s.BorderColor(s.Palette.Accent),
												s.Overflow(s.Clip),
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
												}).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent), s.NoWrap(true), s.MaxLines(1))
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
	lists []engine.List,
	subs []engine.CalendarSubscription,
	readOnlySub bool,
	showEv, showTB, showDue, showSub bool,
) {
	cells := BuildMonthGridData(focus, todayDate, cal, showEv, showTB, showDue, showSub)

	// 1. Weekday Header Bar (Mon..Sun)
	ui.Box().Style(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Columns(s.Repeat(7, s.Fr(1))),
		s.Gap(0),
		s.Background(s.Palette.Background),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
		s.NoShrink(true),
	).Children(func() {
		weekdays := []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"}
		for _, wd := range weekdays {
			ui.Row().Style(s.MinWidth(0), s.Padding(7, 4), s.Justify(s.Center), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Text(wd).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			})
		}
	})

	// 2. Scrollable 7-column Month Grid
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.MinWidth(0), s.Columns(s.Repeat(7, s.Fr(1))), s.Gap(0)).Children(func() {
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
					Label("月历格: " + cellCopy.DayDate)
				if !readOnlySub {
					cellEl.OnDragOver(func(_ engine.Task, over bool) {
						dragOver.Set(over)
					}).
						OnDrop(func(t engine.Task, _ ui.Point) {
							dragOver.Set(false)
							a.scheduleTimeBlockAt(c, t, cellCopy.DayDate, 14*60, 15*60)
						})
				}
				cellEl.Style(
					s.MinHeight(114),
					s.Width(s.Fill),
					s.MinWidth(0),
					s.Overflow(s.Clip),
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
									s.Background(notionCalRed),
									s.TextColor(s.Hex("#FFFFFF")),
									s.NoWrap(true),
								)
							} else if !cellCopy.InCurrentMonth {
								numAttrs := []s.Attr{s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true)}
								if isPast {
									numAttrs = append(numAttrs, s.Opacity(0.62))
								}
								ui.Text(dayLabel).Style(numAttrs...)
							} else if isPast {
								ui.Text(dayLabel).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.Opacity(0.75), s.NoWrap(true))
							} else {
								ui.Text(dayLabel).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true))
							}
						})

						if !readOnlySub {
							ui.Button("+").
								Label("新增日程: " + cellCopy.DayDate).
								OnClick(func() {
									a.openNewEventModal(cellCopy.DayDate, "09:00", "10:00", false)
								}).
								Style(s.Padding(0, 5), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						}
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
						accent, tint := eventAccentAndTint(occCopy.Color, occCopy.CalendarID, lists)
						chipAttrs := []s.Attr{allDayEventPillStyle, s.BorderColor(accent), s.Background(tint), s.Width(s.Fill), s.Cursor(s.CursorPointer), s.Overflow(s.Clip)}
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
							tStyle := s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0), s.TextColor(s.Palette.Text))
							if elapsed {
								tStyle = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted))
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
							s.Padding(2, 5),
							s.Radius(4),
							s.BorderWidth(0, 0, 0, 3),
							s.Width(s.Fill),
							s.MinWidth(0),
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
								ui.Text(prefix + " · " + title).Style(s.FontSize(11), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0), s.TextColor(s.Palette.TextMuted), s.Strikethrough(true))
							case tbVisualElapsedUnresolved:
								ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
									ui.Text("未完成").Style(s.FontSize(9), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning), s.NoWrap(true), s.NoShrink(true))
									ui.Text(prefix + " · " + title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
								})
							default:
								ui.Text(prefix + " · " + title).Style(s.FontSize(11), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0), s.TextColor(s.Palette.Text))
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
							s.Padding(2, 5),
							s.Radius(4),
							s.BorderWidth(0, 0, 0, 3),
							s.Width(s.Fill),
							s.MinWidth(0),
							s.Cursor(s.CursorPointer),
							s.Overflow(s.Clip),
						}
						switch dueState {
						case dueVisualResolved:
							chipAttrs = append(chipAttrs, s.BorderColor(thingsAmberMuted), s.Background(thingsDueResolvedBg), s.Opacity(0.68))
						case dueVisualOverdue:
							chipAttrs = append(chipAttrs, s.BorderColor(notionCalRed), s.Background(thingsDueOverdueBg))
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
										s.MaxLines(1),
										s.MinWidth(0),
										s.TextColor(s.Palette.TextMuted),
										s.Strikethrough(true),
									)
								case dueVisualOverdue:
									ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
										ui.Text("逾期").Style(s.FontSize(9.5), s.FontWeight(s.Bold), s.TextColor(notionCalRed), s.NoWrap(true), s.NoShrink(true))
										ui.Text(dtCopy.Title).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
									})
								default:
									ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
										ui.Text("截止").Style(s.FontSize(9.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Warning), s.NoWrap(true), s.NoShrink(true))
										ui.Text(dtCopy.Title).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
									})
								}
							})
					}

					for _, sev := range cellCopy.SubEvents {
						if rendered >= maxChips {
							break
						}
						rendered++
						sevCopy := sev
						prefix := formatMonthChipPrefix(sevCopy.StartAt, sevCopy.IsAllDay)
						subAccent, subTint := subEventAccentAndTint(sevCopy.SubscriptionID, subs)
						if IsSubEventSliceElapsed(sevCopy, cellCopy.DayDate, nowUTC) {
							ui.Row().
								OnClick(func() { a.OpenSubEventInspector(c, sevCopy) }).
								Style(allDaySubPillStyle, s.BorderColor(s.Palette.Border), s.Background(thingsSubPastBg), s.Opacity(0.62), s.Width(s.Fill), s.Overflow(s.Clip), s.Cursor(s.CursorPointer)).
								Children(func() {
									ui.Text(prefix + " · " + sevCopy.Title).Style(mutedSmallStyle, s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
								})
						} else {
							ui.Row().
								OnClick(func() { a.OpenSubEventInspector(c, sevCopy) }).
								Style(allDaySubPillStyle, s.BorderColor(subAccent), s.Background(subTint), s.Width(s.Fill), s.Overflow(s.Clip), s.Cursor(s.CursorPointer)).
								Children(func() {
									ui.Text(prefix + " · " + sevCopy.Title).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.NoWrap(true), s.MaxLines(1), s.MinWidth(0))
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
