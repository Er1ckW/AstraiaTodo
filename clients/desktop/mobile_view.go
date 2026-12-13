package main

import (
	"fmt"
	"strings"

	"astraia-todo/pkg/engine"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

func svgBarIcon(svg *ui.SVG) func(p *ui.Painter, r ui.Rect, color s.Color) {
	return func(p *ui.Painter, r ui.Rect, color s.Color) {
		p.Icon(svg, r, color)
	}
}

func (a *App) mobileHeaderTitle() string {
	nav := a.navID.Get()
	switch {
	case nav == "settings":
		return "设置"
	case nav == "calendar":
		return "日程与时间块"
	case strings.HasPrefix(nav, "cal:"):
		id := strings.TrimPrefix(nav, "cal:")
		for _, l := range a.lists.Get() {
			if l.ID == id {
				return l.Title
			}
		}
		return "日程与时间块"
	case strings.HasPrefix(nav, "sub:"):
		id := strings.TrimPrefix(nav, "sub:")
		for _, sub := range a.subscriptions.Get() {
			if sub.ID == id {
				return sub.Title + " (只读)"
			}
		}
		return "只读订阅日历"
	default:
		return a.currentNavTitle()
	}
}

func (a *App) mobileShellView(c *ui.Context) {
	a.syncMobileTabFromNav(a.navID.Peek())

	syncingTab := false
	firstTab := true
	ui.Watch(a.mobileTab.Get, func(idx, _ int) {
		if firstTab {
			firstTab = false
			return
		}
		if syncingTab || idx < 0 {
			return
		}
		syncingTab = true
		a.NavigateMobileTab(c, idx)
		syncingTab = false
	})

	firstNav := true
	ui.Watch(a.navID.Get, func(nav, _ string) {
		if firstNav {
			firstNav = false
			return
		}
		if syncingTab {
			return
		}
		syncingTab = true
		a.syncMobileTabFromNav(nav)
		syncingTab = false
	})

	ui.Column().
		Label("移动端工作区").
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).
		Children(func() {
			// When running narrow on desktop macOS (no hardware top SafeArea), clear TitleBar controls.
			ui.Box().DragWindow().Style(
				s.Width(s.Fill),
				s.NoShrink(true),
				s.Background(s.Palette.Surface),
				s.Height(func() float32 {
					if c.SafeArea().Get().Top > 0 {
						return 0
					}
					tb := c.TitleBar().Get()
					if tb.Bottom > 8 {
						return tb.Bottom - 2
					}
					return 0
				}),
			)

			// Adaptive Top Navigation Bar
			ui.DynamicOn(a.mobileHeaderTitle, func(title string) {
				mobile.TopBar(mobile.TopBarOptions{
					Title:      title,
					Background: s.Palette.Surface,
					Leading: func() {
						ui.Button("").
							Label("打开导航抽屉").
							OnClick(func() { a.mobileDrawerOpen.Set(true) }).
							Style(s.Padding(6, 10), s.Background(s.Transparent), s.BorderWidth(0)).
							Children(func() {
								ui.Icon(iconMenu).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Text))
							})
					},
					Trailing: func() {
						ui.Show(func() bool {
							nav := a.navID.Get()
							return strings.HasPrefix(nav, "list:") || strings.HasPrefix(nav, "cal:")
						}, func() {
							ui.Button("").
								Label("查看项目详情").
								OnClick(func() {
									nav := a.navID.Peek()
									if strings.HasPrefix(nav, "list:") {
										a.OpenProjectInspector(c, strings.TrimPrefix(nav, "list:"))
									} else if strings.HasPrefix(nav, "cal:") {
										a.OpenProjectInspector(c, strings.TrimPrefix(nav, "cal:"))
									}
								}).
								Style(s.Padding(6, 8), s.Background(s.Transparent), s.BorderWidth(0)).
								Children(func() {
									ui.Icon(iconInfo).Style(s.Width(18), s.Height(18), s.TextColor(thingsBlue))
								})
						})
						ui.Show(func() bool { return strings.HasPrefix(a.navID.Get(), "sub:") }, func() {
							ui.Button("").
								Label("查看订阅详情").
								OnClick(func() {
									nav := a.navID.Peek()
									if strings.HasPrefix(nav, "sub:") {
										a.OpenSubscriptionInspector(c, strings.TrimPrefix(nav, "sub:"))
									}
								}).
								Style(s.Padding(6, 8), s.Background(s.Transparent), s.BorderWidth(0)).
								Children(func() {
									ui.Icon(iconInfo).Style(s.Width(18), s.Height(18), s.TextColor(notionCalPurple))
								})
						})
						ui.Show(func() bool {
							nav := a.navID.Get()
							return isCalendarNav(nav) && !isReadOnlySubNav(nav)
						}, func() {
							ui.Button("待排期").
								Label("打开待排期任务").
								OnClick(func() { a.mobilePoolSheetOpen.Set(true) }).
								Style(s.Padding(5, 8), s.FontSize(12))
						})
						ui.Button("").
							Label("命令面板").
							OnClick(func() { a.paletteState.Open.Set(true) }).
							Style(s.Padding(6, 10), s.Background(s.Transparent), s.BorderWidth(0)).
							Children(func() {
								ui.Icon(iconSearchCmd).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Text))
							})
					},
				}).Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
			})

			// Active Content Pane + Overlaid Floating Action Button
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
				ui.Show(
					func() bool { return a.navID.Get() == "settings" },
					func() { a.settingsView() },
					func() { a.middlePaneView() },
				)

				ui.Show(
					func() bool {
						nav := a.navID.Get()
						return nav != "settings" && nav != "completed" && !isReadOnlySubNav(nav)
					},
					func() {
						mobile.FloatingButton("快速添加", svgBarIcon(iconPlus)).
							Style(s.Position(s.Absolute), s.Right(16), s.Bottom(16)).
							OnClick(func() {
								if isCalendarNav(a.navID.Peek()) {
									a.openNewEventModal(a.calFocusDate.Peek().Format("2006-01-02"), "18:00", "20:00", false)
									return
								}
								if a.quickAddFocusEl != nil {
									a.quickAddFocusEl.Focus()
								}
							})
					},
				)
			})

			// Mobile Bottom Tab Bar (5 primary destinations)
			mobile.BottomBar(
				a.mobileTab,
				mobile.BarButton{Label: "今日", Icon: svgBarIcon(iconToday)},
				mobile.BarButton{Label: "收件箱", Icon: svgBarIcon(iconInbox)},
				mobile.BarButton{Label: "日程", Icon: svgBarIcon(iconCalendar)},
				mobile.BarButton{Label: "全部", Icon: svgBarIcon(iconTasks)},
				mobile.BarButton{Label: "设置", Icon: svgBarIcon(iconSettings)},
			).Label("底部导航栏").Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
		})

	// Left Navigation Drawer (Lists, Tags, Completed, Sync)
	mobile.Drawer(a.mobileDrawerOpen, mobile.DrawerOptions{Width: 290}, func() {
		a.mobileDrawerContent(c)
	})

	// Bottom Inspector Sheet
	mobile.Sheet(a.mobileInspectorOpen, mobile.SheetOptions{
		Detents: []float32{0.68, 0.94},
		Label:   "详情抽屉",
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(4, 16, 10, 16),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(func() {
				ui.Text("属性详情").Style(s.FontSize(15), s.FontWeight(s.Semibold))
				ui.Button("完成").
					Label("关闭详情").
					OnClick(func() { a.mobileInspectorOpen.Set(false) })
			})
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				a.inspectorPane()
			})
		})
	})

	// Calendar Backlog Task Pool Bottom Sheet
	mobile.Sheet(a.mobilePoolSheetOpen, mobile.SheetOptions{
		Detents: []float32{0.6, 0.9},
		Label:   "待排期任务抽屉",
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(4, 16, 10, 16),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(func() {
				ui.Text("待排期任务").Style(s.FontSize(15), s.FontWeight(s.Semibold))
				ui.Button("完成").
					Label("关闭待排期").
					OnClick(func() { a.mobilePoolSheetOpen.Set(false) })
			})
			ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				a.calendarTaskPoolDock(c)
			})
		})
	})
}

func (a *App) mobileDrawerContent(c *ui.Context) {
	navTo := func(navID string) {
		if isCalendarNav(navID) && isCompactViewportPeek(c) && a.calViewMode.Peek() == calModeWeek {
			a.calViewMode.Set(calModeDay)
		}
		a.navID.Set(navID)
		a.RefreshAll()
		a.mobileDrawerOpen.Set(false)
	}

	drawerNavRow := func(navTarget, label, title string, svg *ui.SVG, countFn func() int) {
		row := mobile.ListRow(mobile.RowOptions{
			Title: title,
			Leading: func() {
				ui.Icon(svg).Style(s.Width(18), s.Height(18))
			},
			Trailing: func() {
				if countFn == nil {
					return
				}
				ui.Show(func() bool { return countFn() > 0 }, func() {
					ui.Badge(func() string { return fmt.Sprint(countFn()) })
				})
			},
		}).Label(label).Style(s.When(func() bool { return a.navID.Get() == navTarget }, s.Background(thingsRowSelectedBg)))
		row.OnClick(func() { navTo(navTarget) })
	}

	ui.Column().
		Label("导航抽屉").
		Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).
		Children(func() {
			// Drawer Header
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(12, 16),
				s.Gap(10),
				s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(func() {
				ui.Icon(iconStarGold).Style(s.Width(20), s.Height(20))
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text("AstraiaTodo").Style(s.FontSize(16), s.FontWeight(s.Bold))
					ui.Text(func() string {
						return fmt.Sprintf("%s · 待推 %d", a.syncStatus.Get(), a.pendingCount.Get())
					}).Style(mutedSmallStyle)
				})
				ui.Button("关闭").
					Label("关闭抽屉").
					OnClick(func() { a.mobileDrawerOpen.Set(false) })
			})

			// Scrollable Sections
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(12, 0), s.Gap(14)).Children(func() {
					mobile.Section("规划视图", func() {
						drawerNavRow("today", "抽屉: 今日", "今日", iconStarGold, a.todayCount.Get)
						drawerNavRow("inbox", "抽屉: 收件箱", "收件箱", iconInboxBlue, a.inboxCount.Get)
						drawerNavRow("calendar", "抽屉: 日程与时间块", "日程与时间块", iconCalendarCoral, nil)
						drawerNavRow("all", "抽屉: 全部待办", "全部待办", iconAnytimeTeal, nil)
						drawerNavRow("completed", "抽屉: 已完成", "已完成", iconLogbookGreen, nil)
					})

					mobile.Section("清单", func() {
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
							navTarget := "list:" + lCopy.ID
							mobile.ListRow(mobile.RowOptions{
								Title:      lCopy.Title,
								Disclosure: true,
								Leading: func() {
									ui.Icon(iconList).Style(s.Width(17), s.Height(17))
								},
							}).
								Label("导航清单: "+lCopy.Title).
								Style(s.When(func() bool { return a.navID.Get() == navTarget }, s.Background(thingsRowSelectedBg))).
								OnClick(func() { navTo(navTarget) })
						})
						ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16)).Children(func() {
							ui.Button("+ 新建清单").
								Style(s.Width(s.Fill), s.Justify(s.Start)).
								OnClick(func() {
									a.mobileDrawerOpen.Set(false)
									a.draftNewListKind.Set("task_list")
									a.showNewListModal.Set(true)
								})
						})
					})

					mobile.Section("日历", func() {
						calListsFn := func() []engine.List {
							var out []engine.List
							for _, l := range a.lists.Get() {
								if l.Kind == "calendar" {
									out = append(out, l)
								}
							}
							return out
						}
						ui.For(calListsFn, func(l engine.List) string { return l.ID }, func(l engine.List) {
							lCopy := l
							navTarget := "cal:" + lCopy.ID
							mobile.ListRow(mobile.RowOptions{
								Title:      lCopy.Title,
								Disclosure: true,
								Leading: func() {
									ui.Icon(iconCalendar).Style(s.Width(17), s.Height(17))
								},
							}).
								Label("导航日历: "+lCopy.Title).
								Style(s.When(func() bool { return a.navID.Get() == navTarget }, s.Background(thingsRowSelectedBg))).
								OnClick(func() { navTo(navTarget) })
						})
						ui.For(a.subscriptions, func(sub engine.CalendarSubscription) string {
							return fmt.Sprintf("%s|%v|%s", sub.ID, sub.Enabled, sub.Title)
						}, func(sub engine.CalendarSubscription) {
							subCopy := sub
							navTarget := "sub:" + subCopy.ID
							subDesc := "只读订阅"
							if !subCopy.Enabled {
								subDesc = "只读订阅 · 总日历已隐藏"
							}
							mobile.ListRow(mobile.RowOptions{
								Title:      subCopy.Title,
								Subtitle:   subDesc,
								Disclosure: true,
								Leading: func() {
									ui.Icon(iconRss).Style(s.Width(17), s.Height(17), s.TextColor(notionCalPurple))
								},
							}).
								Label("导航订阅: "+subCopy.Title).
								Style(s.When(func() bool { return a.navID.Get() == navTarget }, s.Background(thingsRowSelectedBg))).
								OnClick(func() { navTo(navTarget) })
						})
						ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16), s.Gap(8)).Children(func() {
							ui.Button("+ 新建日历").
								Style(s.Grow(1), s.Justify(s.Start)).
								OnClick(func() {
									a.mobileDrawerOpen.Set(false)
									a.draftNewListKind.Set("calendar")
									a.showNewListModal.Set(true)
								})
							ui.Button("+ 订阅日历").
								Style(s.Justify(s.Center)).
								OnClick(func() {
									a.mobileDrawerOpen.Set(false)
									a.showNewSubModal.Set(true)
								})
						})
					})

					mobile.Section("标签", func() {
						ui.For(a.tags, func(tg engine.Tag) string { return tg.ID }, func(tg engine.Tag) {
							tgCopy := tg
							navTarget := "tag:" + tgCopy.ID
							mobile.ListRow(mobile.RowOptions{
								Title:      "#" + tgCopy.Name,
								Disclosure: true,
								Leading: func() {
									ui.Icon(iconTag).Style(s.Width(17), s.Height(17))
								},
							}).
								Label("导航标签: #"+tgCopy.Name).
								Style(s.When(func() bool { return a.navID.Get() == navTarget }, s.Background(thingsRowSelectedBg))).
								OnClick(func() { navTo(navTarget) })
						})
						ui.Row().Style(s.Width(s.Fill), s.Padding(8, 16)).Children(func() {
							ui.Button("+ 新建标签").
								Style(s.Width(s.Fill), s.Justify(s.Start)).
								OnClick(func() {
									a.mobileDrawerOpen.Set(false)
									a.showNewTagModal.Set(true)
								})
						})
					})
				})
			})

			// Drawer Footer Utilities
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(10, 16),
				s.Gap(8),
				s.Justify(s.SpaceBetween),
				s.BorderWidth(1, 0, 0, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(func() {
				ui.Button("立即同步").
					Disabled(func() bool { return a.syncing.Get() || !a.vaultUnlocked.Get() }).
					OnClick(func() {
						a.mobileDrawerOpen.Set(false)
						a.RunSync(c, func(stats engine.SyncStats, err error) {
							if err != nil {
								c.Toast("同步失败: " + err.Error())
							} else {
								c.Toast(fmt.Sprintf("同步完成（拉取 %d，推送 %d）", stats.PulledChanges, stats.PushedChanges))
							}
						})
					})
				ui.Button("打开设置").OnClick(func() {
					a.mobileDrawerOpen.Set(false)
					a.OpenSettings(0)
				})
			})
		})
}
