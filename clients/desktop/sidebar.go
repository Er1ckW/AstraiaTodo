package main

import (
	"fmt"
	"strings"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	sidebarWrapStyle = s.Of(
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(s.Palette.Border),
	)
	sidebarFooterStyle = s.Of(
		s.Padding(10, 12),
		s.Gap(6),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	)
	sidebarActionBtnStyle = s.Of(
		s.Width(s.Fill),
		s.Justify(s.Start),
		s.Gap(8),
		s.Padding(6, 10),
	)
	mutedSmallStyle = s.Of(
		s.FontSize(11),
		s.TextColor(s.Palette.TextMuted),
	)
)

func listKindLabel(kind string) string {
	if kind == "calendar" {
		return "日历"
	}
	return "清单"
}

func (a *App) sidebarPane() {
	c := ui.Current()
	listsOpen := ui.NewSignal(true)
	calendarsOpen := ui.NewSignal(true)
	tagsOpen := ui.NewSignal(true)

	ui.Column().Style(
		sidebarWrapStyle,
		s.When(func() bool { return c.Vibrancy().Get() }, s.Background(s.Transparent)),
	).Children(func() {
		// Unified TitleBar drag area (clears macOS traffic lights / Windows caption controls).
		ui.Box().DragWindow().Style(
			s.Width(s.Fill),
			s.Height(func() float32 {
				tb := c.TitleBar().Get()
				if tb.Bottom > 8 {
					return tb.Bottom + 4
				}
				return 12
			}),
		)

		// Brand Header + Quick Command Palette trigger (⌘K)
		ui.Column().Style(s.Padding(4, 12, 10, 12), s.Gap(8)).Children(func() {
			ui.Row().DragWindow().Style(s.Gap(8), s.Align(s.Center), s.Padding(2, 4)).Children(func() {
				ui.Icon(iconStarGold).Style(s.Width(16), s.Height(16))
				ui.Text("AstraiaTodo").Style(s.FontSize(15), s.FontWeight(s.Bold))
			})
			ui.Button("").
				Label("命令面板 ⌘K").
				OnClick(func() { a.paletteState.Open.Set(true) }).
				Style(
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Radius(8),
					s.Background(s.Palette.Background),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Justify(s.SpaceBetween),
				).
				Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Icon(iconSearchCmd).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
						ui.Text("快速跳转 / 命令").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					ui.Text("⌘K").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
		})

		// Scrollable Navigation Sidebar with Things 3 jewel-tone icons + Rule 5 drag-to-promote drop zones
		dropTargetID := ui.NewSignal("")
		attachSidebarDrop := func(el ui.Element, navTarget string) ui.Element {
			return el.
				OnDragOver(func(_ engine.Task, over bool) {
					if over {
						dropTargetID.Set(navTarget)
					} else if dropTargetID.Peek() == navTarget {
						dropTargetID.Set("")
					}
				}).
				OnDrop(func(dropped engine.Task, _ ui.Point) {
					dropTargetID.Set("")
					a.DropTaskOnSidebarTarget(c, dropped, navTarget)
				}).
				Style(s.When(func() bool { return dropTargetID.Get() == navTarget }, s.Background(thingsRowSelectedBg), s.Radius(6)))
		}

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Sidebar(a.navID, func() {
				ui.SidebarSection("规划视图", nil, func() {
					attachSidebarDrop(ui.SidebarItem("today", iconStarGold, "今日").Children(func() {
						ui.Show(func() bool { return a.todayCount.Get() > 0 }, func() {
							ui.Badge(func() string { return fmt.Sprint(a.todayCount.Get()) })
						})
					}), "today")
					attachSidebarDrop(ui.SidebarItem("inbox", iconInboxBlue, "收件箱").Children(func() {
						ui.Show(func() bool { return a.inboxCount.Get() > 0 }, func() {
							ui.Badge(func() string { return fmt.Sprint(a.inboxCount.Get()) })
						})
					}), "inbox")
					ui.SidebarItem("calendar", iconCalendarCoral, "日程与时间块")
					attachSidebarDrop(ui.SidebarItem("all", iconAnytimeTeal, "全部待办"), "all")
					ui.SidebarItem("completed", iconLogbookGreen, "已完成")
				})

				ui.SidebarSection("清单", listsOpen, func() {
					taskListsFn := func() []engine.List {
						var out []engine.List
						for _, l := range a.lists.Get() {
							if l.Kind != "calendar" {
								out = append(out, l)
							}
						}
						return out
					}
					ui.For(taskListsFn, func(l engine.List) string { return l.ID }, func(l engine.List) {
						lCopy := l
						targetKey := "list:" + lCopy.ID
						attachSidebarDrop(ui.SidebarItem(targetKey, iconList, lCopy.Title).
							ContextMenu(func(m *ui.Menu) {
								m.Item("删除清单「" + lCopy.Title + "」").Danger().OnClick(func() {
									a.DeleteEntityWithUndo(c, protocol.EntityList, lCopy.ID, lCopy.Title)
								})
							}).
							Children(func() {
								if lCopy.Color != nil && strings.TrimSpace(*lCopy.Color) != "" {
									ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Hex(*lCopy.Color)), s.NoShrink(true))
								}
							}), targetKey)
					})
					ui.Button("+ 新建清单").
						OnClick(func() {
							a.draftNewListKind.Set("task_list")
							a.showNewListModal.Set(true)
						}).
						Style(s.Width(s.Fill), s.Justify(s.Start), s.Margin(4, 0, 0, 0))
				})

				ui.SidebarSection("日历", calendarsOpen, func() {
					calListsFn := func() []engine.List {
						var out []engine.List
						for _, l := range a.lists.Get() {
							if l.Kind == "calendar" {
								out = append(out, l)
							}
						}
						return out
					}
					calVisualKey := func(calID string) string {
						_ = a.hiddenCalRev.Get()
						col := ""
						for _, x := range a.lists.Get() {
							if x.ID == calID && x.Color != nil {
								col = strings.TrimSpace(*x.Color)
								break
							}
						}
						return fmt.Sprintf("%s|%v", col, a.IsCalendarHidden(calID))
					}
					subVisualKey := func(subID string) string {
						for _, x := range a.subscriptions.Get() {
							if x.ID == subID {
								col := ""
								if x.Color != nil {
									col = strings.TrimSpace(*x.Color)
								}
								return fmt.Sprintf("%s|%v", col, x.Enabled)
							}
						}
						return "|false"
					}
					resolveListColor := func(calID string, fallback *string) s.Color {
						if l, ok := a.listByID(calID); ok && l.Color != nil && strings.TrimSpace(*l.Color) != "" {
							return s.Hex(*l.Color)
						}
						if fallback != nil && strings.TrimSpace(*fallback) != "" {
							return s.Hex(*fallback)
						}
						return notionCalBlue
					}

					ui.For(calListsFn, func(l engine.List) string { return l.ID }, func(l engine.List) {
						calID := l.ID
						calTitle := l.Title
						fallbackColor := l.Color
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2)).Children(func() {
							ui.SidebarItem("cal:"+calID, iconCalendar, calTitle).
								ContextMenu(func(m *ui.Menu) {
									lbl := "在总日历中隐藏"
									if a.IsCalendarHidden(calID) {
										lbl = "在总日历中显示"
									}
									m.Item(lbl).OnClick(func() {
										a.ToggleCalendarVisibility(calID)
									})
									m.Item("查看日历详情与配色").OnClick(func() {
										a.OpenProjectInspector(c, calID)
									})
									m.Separator()
									m.Item("删除日历「" + calTitle + "」").Danger().OnClick(func() {
										a.DeleteEntityWithUndo(c, protocol.EntityList, calID, calTitle)
									})
								}).
								Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).
								Children(func() {
									ui.DynamicOn(func() string { return calVisualKey(calID) }, func(_ string) {
										calColor := resolveListColor(calID, fallbackColor)
										dotAttrs := []s.Attr{s.Width(8), s.Height(8), s.Radius(4), s.Background(calColor), s.NoShrink(true)}
										if a.IsCalendarHidden(calID) {
											dotAttrs = append(dotAttrs, s.Opacity(0.28))
										}
										ui.Box().Style(dotAttrs...)
									})
								})

							ui.Button("").
								Label("切换日历显示: " + calTitle).
								Tooltip("在「日程与时间块」总视图中显示 / 隐藏").
								OnClick(func() { a.ToggleCalendarVisibility(calID) }).
								Style(
									s.Padding(4, 5),
									s.Radius(6),
									s.Background(s.Transparent),
									s.BorderWidth(0),
									s.NoShrink(true),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								).
								Children(func() {
									ui.DynamicOn(func() string { return calVisualKey(calID) }, func(_ string) {
										if !a.IsCalendarHidden(calID) {
											ui.Icon(iconEye).Style(s.Width(13), s.Height(13), s.TextColor(resolveListColor(calID, fallbackColor)))
										} else {
											ui.Icon(iconEyeOff).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.Opacity(0.6))
										}
									})
								})
						})
					})

					ui.Show(func() bool { return len(a.subscriptions.Get()) > 0 }, func() {
						ui.Text("外部订阅 · 只读").Style(
							s.FontSize(10.5),
							s.FontWeight(s.Semibold),
							s.TextColor(s.Palette.TextMuted),
							s.Padding(6, 6, 2, 6),
						)
					})

					ui.For(a.subscriptions, func(sub engine.CalendarSubscription) string { return sub.ID }, func(sub engine.CalendarSubscription) {
						subID := sub.ID
						subTitle := sub.Title
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2)).Children(func() {
							ui.SidebarItem("sub:"+subID, iconRss, subTitle).
								ContextMenu(func(m *ui.Menu) {
									cur, ok := a.subByID(subID)
									enabled := sub.Enabled
									if ok {
										enabled = cur.Enabled
									}
									m.Item("立即刷新订阅").OnClick(func() {
										a.RefreshSingleSubscription(c, subID, func(err error) {
											if err != nil {
												c.Toast("刷新订阅失败: " + err.Error())
											} else {
												c.Toast("已刷新订阅「" + subTitle + "」")
											}
										})
									})
									toggleLbl := "在总日历中隐藏"
									if !enabled {
										toggleLbl = "在总日历中显示"
									}
									m.Item(toggleLbl).OnClick(func() {
										a.SetSubscriptionEnabled(c, subID, !enabled)
									})
									m.Item("查看订阅信息与配色").OnClick(func() {
										a.OpenSubscriptionInspector(c, subID)
									})
									m.Separator()
									m.Item("前往设置管理订阅").OnClick(func() {
										a.OpenSettings(2)
									})
								}).
								Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).
								Children(func() {
									ui.DynamicOn(func() string { return subVisualKey(subID) }, func(_ string) {
										cur, ok := a.subByID(subID)
										if !ok {
											cur = sub
										}
										dotCol := notionCalPurple
										if cur.Color != nil && strings.TrimSpace(*cur.Color) != "" {
											dotCol = s.Hex(*cur.Color)
										}
										dotAttrs := []s.Attr{s.Width(7), s.Height(7), s.Radius(4), s.Background(dotCol), s.NoShrink(true)}
										if !cur.Enabled {
											dotAttrs = append(dotAttrs, s.Opacity(0.28))
										}
										ui.Box().Style(dotAttrs...)
										ui.Text("只读").Style(
											s.FontSize(9.5),
											s.Padding(1, 4),
											s.Radius(4),
											s.Background(thingsPillBg),
											s.TextColor(s.Palette.TextMuted),
											s.NoWrap(true),
											s.NoShrink(true),
										)
									})
								})

							ui.Button("").
								Label("切换订阅显示: " + subTitle).
								Tooltip("在「日程与时间块」总视图中显示 / 隐藏此只读订阅").
								OnClick(func() {
									cur, ok := a.subByID(subID)
									enabled := sub.Enabled
									if ok {
										enabled = cur.Enabled
									}
									a.SetSubscriptionEnabled(c, subID, !enabled)
								}).
								Style(
									s.Padding(4, 5),
									s.Radius(6),
									s.Background(s.Transparent),
									s.BorderWidth(0),
									s.NoShrink(true),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
								).
								Children(func() {
									ui.DynamicOn(func() string { return subVisualKey(subID) }, func(_ string) {
										cur, ok := a.subByID(subID)
										if !ok {
											cur = sub
										}
										subCol := notionCalPurple
										if cur.Color != nil && strings.TrimSpace(*cur.Color) != "" {
											subCol = s.Hex(*cur.Color)
										}
										if cur.Enabled {
											ui.Icon(iconEye).Style(s.Width(13), s.Height(13), s.TextColor(subCol))
										} else {
											ui.Icon(iconEyeOff).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.Opacity(0.6))
										}
									})
								})
						})
					})

					ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Margin(4, 0, 0, 0)).Children(func() {
						ui.Button("+ 新建日历").
							OnClick(func() {
								a.draftNewListKind.Set("calendar")
								a.showNewListModal.Set(true)
							}).
							Style(s.Grow(1), s.MinWidth(0), s.Justify(s.Start))
						ui.Button("+ 订阅").
							Label("+ 订阅日历").
							Tooltip("添加外部只读 ICS 日历订阅").
							OnClick(func() {
								a.showNewSubModal.Set(true)
							}).
							Style(s.Padding(6, 8), s.NoShrink(true))
					})
				})

				ui.SidebarSection("标签", tagsOpen, func() {
					ui.For(a.tags, func(tag engine.Tag) string { return tag.ID }, func(tag engine.Tag) {
						tagCopy := tag
						ui.SidebarItem("tag:"+tagCopy.ID, iconTag, "#"+tagCopy.Name).
							ContextMenu(func(m *ui.Menu) {
								m.Item("删除标签「#" + tagCopy.Name + "」").Danger().OnClick(func() {
									a.DeleteEntityWithUndo(c, protocol.EntityTag, tagCopy.ID, "#"+tagCopy.Name)
								})
							})
					})
					ui.Button("+ 新建标签").
						OnClick(func() { a.showNewTagModal.Set(true) }).
						Style(s.Width(s.Fill), s.Justify(s.Start), s.Margin(4, 0, 0, 0))
				})
			}).Label("主导航")
		})

		// Footer Utility: Unified Settings button (Themes, Sync/E2EE, ICS Subscriptions, Conflicts)
		ui.Column().Style(sidebarFooterStyle).Children(func() {
			ui.Button("").
				Label("设置").
				OnClick(func() { a.OpenSettings(0) }).
				Style(
					sidebarActionBtnStyle,
					s.Radius(8),
					s.When(func() bool { return a.navID.Get() == "settings" }, s.Background(thingsRowSelectedBg)),
				).
				Children(func() {
					ui.Icon(iconSettings).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
					ui.Column().Style(s.Gap(1), s.Grow(1)).Children(func() {
						ui.Text("设置").Style(s.FontSize(13), s.FontWeight(s.Medium))
						ui.Text(func() string {
							return fmt.Sprintf("%s · 待推 %d", a.syncStatus.Get(), a.pendingCount.Get())
						}).Style(mutedSmallStyle)
					})
					ui.Show(func() bool { return a.conflictCount.Get() > 0 }, func() {
						ui.Badge(func() string { return fmt.Sprint(a.conflictCount.Get()) })
					})
				})
		})
	})
}
