package main

import (
	"fmt"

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
	switch kind {
	case "task_list":
		return "清单"
	case "calendar":
		return "日历"
	default:
		return "通用"
	}
}

func (a *App) sidebarPane() {
	c := ui.Current()
	listsOpen := ui.NewSignal(true)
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

				ui.SidebarSection("清单与日历", listsOpen, func() {
					ui.For(a.lists, func(l engine.List) string { return l.ID }, func(l engine.List) {
						lCopy := l
						targetKey := "list:" + lCopy.ID
						attachSidebarDrop(ui.SidebarItem(targetKey, iconList, lCopy.Title).
							ContextMenu(func(m *ui.Menu) {
								m.Item("删除清单「" + lCopy.Title + "」").Danger().OnClick(func() {
									a.DeleteEntityWithUndo(c, protocol.EntityList, lCopy.ID, lCopy.Title)
								})
							}).
							Children(func() {
								ui.Text(listKindLabel(lCopy.Kind)).Style(mutedSmallStyle)
							}), targetKey)
					})
					ui.Button("+ 新建清单").
						OnClick(func() { a.showNewListModal.Set(true) }).
						Style(s.Width(s.Fill), s.Justify(s.Start), s.Margin(4, 0, 0, 0))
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
