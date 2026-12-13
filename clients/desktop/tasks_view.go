package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

var (
	thingsHeaderStyle = s.Of(
		s.Padding(12, 26, 12, 26),
		s.Gap(12),
		s.Align(s.Center),
	)
	thingsQuickAddCardStyle = s.Of(
		thingsCardStyle,
		s.Margin(0, 26, 10, 26),
		s.Padding(10, 14),
		s.Gap(8),
	)
	thingsTaskRowInnerStyle = s.Of(
		s.Width(s.Fill),
		s.Padding(9, 12),
		s.Gap(10),
		s.Align(s.Center),
	)
)

func priorityLabel(p int) string {
	switch p {
	case 3:
		return "高"
	case 2:
		return "中"
	case 1:
		return "低"
	default:
		return "无"
	}
}

func priorityFromLabel(lbl string) int {
	switch lbl {
	case "高":
		return 3
	case "中":
		return 2
	case "低":
		return 1
	default:
		return 0
	}
}

func (a *App) currentNavTitle() string {
	if q := strings.TrimSpace(a.searchQuery.Get()); q != "" {
		return fmt.Sprintf("搜索: %s", q)
	}
	nav := a.navID.Get()
	switch nav {
	case "today":
		return "今日"
	case "inbox":
		return "收件箱"
	case "calendar":
		return "日程与时间块"
	case "all":
		return "全部待办"
	case "completed":
		return "已完成"
	}
	if strings.HasPrefix(nav, "list:") {
		id := strings.TrimPrefix(nav, "list:")
		for _, l := range a.lists.Get() {
			if l.ID == id {
				return l.Title
			}
		}
		return "清单"
	}
	if strings.HasPrefix(nav, "tag:") {
		id := strings.TrimPrefix(nav, "tag:")
		for _, tag := range a.tags.Get() {
			if tag.ID == id {
				return "#" + tag.Name
			}
		}
		return "标签"
	}
	return "待办"
}

func (a *App) currentNavTitlePeek() string {
	if q := strings.TrimSpace(a.searchQuery.Peek()); q != "" {
		return fmt.Sprintf("搜索: %s", q)
	}
	nav := a.navID.Peek()
	switch nav {
	case "today":
		return "今日"
	case "inbox":
		return "收件箱"
	case "calendar":
		return "日程与时间块"
	case "all":
		return "全部待办"
	case "completed":
		return "已完成"
	}
	if strings.HasPrefix(nav, "list:") {
		id := strings.TrimPrefix(nav, "list:")
		for _, l := range a.lists.Peek() {
			if l.ID == id {
				return l.Title
			}
		}
		return "清单"
	}
	if strings.HasPrefix(nav, "tag:") {
		id := strings.TrimPrefix(nav, "tag:")
		for _, tag := range a.tags.Peek() {
			if tag.ID == id {
				return "#" + tag.Name
			}
		}
		return "标签"
	}
	return "待办"
}

func (a *App) tasksView() {
	c := ui.Current()
	compact := isCompactViewportPeek(c)
	quickTitle := a.quickTitle
	quickPriority := a.quickPriority
	quickDueDate := a.quickDueDate
	quickDuePopoverOpen := ui.NewSignal(false)
	quickCalDate := ui.NewSignal(a.nowFn())
	var dueBtn ui.Element

	// Live NLP preview memo
	parsedMemo := ui.NewMemoFunc(
		func() ParsedQuickEntry {
			return ParseQuickEntry(quickTitle.Get(), a.nowFn())
		},
		func(x, y ParsedQuickEntry) bool {
			return x.CleanTitle == y.CleanTitle &&
				x.DueDate == y.DueDate &&
				x.DueTime == y.DueTime &&
				x.Priority == y.Priority &&
				x.RRule == y.RRule &&
				x.RRuleMode == y.RRuleMode &&
				x.IsEvent == y.IsEvent &&
				slices.Equal(x.Tags, y.Tags)
		},
	)

	// Reload filtered tasks when navID or searchQuery changes.
	firstNav := true
	ui.Watch(func() string {
		return a.navID.Get() + "|" + a.searchQuery.Get()
	}, func(_, _ string) {
		if firstNav {
			firstNav = false
			return
		}
		a.focusRootTaskID.Set("")
		a.RefreshAll()
	})

	// Keep Inspector Drawer synchronized whenever List selection changes (click or arrow keys).
	firstSel := true
	ui.Watch(a.selectedTaskID.Get, func(id, _ string) {
		if firstSel {
			firstSel = false
			return
		}
		if id != "" && id == a.suppressAutoOpenTaskID {
			a.suppressAutoOpenTaskID = ""
			a.RefreshSelection()
			return
		}
		if id != "" && id == a.lastSyncedInspectorTask {
			a.lastSyncedInspectorTask = ""
			a.RefreshSelection()
			return
		}
		if id != "" {
			a.OpenTaskInspector(c, id)
		} else {
			a.RefreshSelection()
		}
	})

	createQuickTask := func() {
		raw := strings.TrimSpace(quickTitle.Peek())
		if raw == "" {
			return
		}
		_, _, err := a.CreateFromQuickEntry(c, raw, priorityFromLabel(quickPriority.Peek()), strings.TrimSpace(quickDueDate.Peek()))
		if err != nil {
			c.Toast("创建失败: " + err.Error())
			return
		}
		quickTitle.Set("")
		quickDueDate.Set("")
		quickPriority.Set("无")
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		if !compact {
			// Unified TitleBar drag zone on content pane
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

			// Things 3 Header with jewel-tone icon, large bold title, count & search
			ui.Row().DragWindow().Style(thingsHeaderStyle).Children(func() {
				ui.DynamicOn(func() string { return a.navID.Get() }, func(_ string) {
					ic, _ := navHeaderIconAndColor(a.navID.Peek())
					ui.Icon(ic).Style(s.Width(24), s.Height(24))
				})
				ui.DynamicOn(func() string {
					return a.navID.Get() + "|" + a.currentNavTitle()
				}, func(_ string) {
					nav := a.navID.Peek()
					title := a.currentNavTitlePeek()
					if strings.HasPrefix(nav, "list:") && strings.TrimSpace(a.searchQuery.Peek()) == "" {
						lid := strings.TrimPrefix(nav, "list:")
						ui.Button("").
							Label("项目标题: "+title).
							Tooltip("查看项目详情与进度统计").
							OnClick(func() { a.OpenProjectInspector(c, lid) }).
							Style(
								s.Padding(2, 6),
								s.Radius(6),
								s.Background(s.Transparent),
								s.BorderWidth(0),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
							).
							Children(func() {
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.Text(title).Style(s.FontSize(22), s.FontWeight(s.Bold))
									ui.Icon(iconInfo).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
								})
							})
					} else {
						ui.Text(title).Style(s.FontSize(22), s.FontWeight(s.Bold))
					}
				})
				ui.Show(func() bool {
					return strings.HasPrefix(a.navID.Get(), "list:") && strings.TrimSpace(a.searchQuery.Get()) == ""
				}, func() {
					ui.Button("").
						Label("查看项目详情").
						Tooltip("打开项目详情抽屉").
						OnClick(func() {
							nav := a.navID.Peek()
							if strings.HasPrefix(nav, "list:") {
								a.OpenProjectInspector(c, strings.TrimPrefix(nav, "list:"))
							}
						}).
						Style(s.Padding(4, 6), s.Radius(6), s.Background(s.Transparent), s.BorderWidth(0), s.Hover(s.Background(s.Palette.SurfaceHover))).
						Children(func() {
							ui.Icon(iconInfo).Style(s.Width(15), s.Height(15), s.TextColor(thingsBlue))
						})
				})
				ui.Text(func() string {
					n := len(a.tasks.Get())
					if n == 0 {
						return ""
					}
					return fmt.Sprintf("%d", n)
				}).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.Padding(4, 0, 0, 0))

				ui.Spacer()
				ui.SearchField(a.searchQuery).
					Placeholder("搜索当前或全部任务…").
					Label("搜索任务").
					Style(s.Width(200))
				ui.Show(func() bool { return a.navID.Get() == "today" }, func() {
					ui.Button("").
						Label("规划建议").
						Tooltip("查看已逾期、无日期与未来任务，一键添加到今天").
						OnClick(func() { a.showSuggestions.Update(func(v bool) bool { return !v }) }).
						Style(s.Padding(5, 10), s.Gap(5), s.When(a.showSuggestions, s.Background(thingsRowSelectedBg))).
						Children(func() {
							ui.Icon(iconSparkles).Style(s.Width(14), s.Height(14), s.TextColor(thingsGold))
							ui.Text("规划建议").Style(s.FontSize(12), s.FontWeight(s.Medium))
							ui.Show(func() bool { return a.suggestionCount.Get() > 0 }, func() {
								ui.Badge(func() string { return fmt.Sprint(a.suggestionCount.Get()) })
							})
						})
				})
				ui.Show(a.vaultUnlocked, func() {
					ui.Button("立即同步").
						Disabled(a.syncing).
						OnClick(func() {
							a.RunSync(c, func(stats engine.SyncStats, err error) {
								if err != nil {
									c.Toast("同步失败: " + err.Error())
								} else {
									c.Toast(fmt.Sprintf("同步完成（拉取 %d，推送 %d）", stats.PulledChanges, stats.PushedChanges))
								}
							})
						})
				})
				ui.Button("").
					Label("切换详情栏").
					Tooltip("显示 / 隐藏右侧详情栏 (⌘\\)").
					OnClick(func() { a.ToggleInspector() }).
					Style(s.Padding(6, 8), s.When(a.showInspector, s.Background(thingsRowSelectedBg))).
					Children(func() {
						ui.Icon(iconPanelRight).Style(s.Width(15), s.Height(15))
					})
			})
		} else {
			// Compact mobile search & utility strip (nav title lives in TopBar)
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12, 6, 12), s.Gap(6), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.SearchField(a.searchQuery).
						Placeholder("搜索当前或全部任务…").
						Label("搜索任务").
						Style(s.Grow(1), s.MinWidth(120))
					ui.Text(func() string {
						n := len(a.tasks.Get())
						if n == 0 {
							return ""
						}
						return fmt.Sprintf("%d 项", n)
					}).Style(mutedSmallStyle)
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return a.navID.Get() == "today" }, func() {
						ui.Button("").
							Label("规划建议").
							OnClick(func() { a.showSuggestions.Update(func(v bool) bool { return !v }) }).
							Style(s.Padding(4, 9), s.Gap(5), s.When(a.showSuggestions, s.Background(thingsRowSelectedBg))).
							Children(func() {
								ui.Icon(iconSparkles).Style(s.Width(13), s.Height(13), s.TextColor(thingsGold))
								ui.Text("规划建议").Style(s.FontSize(12), s.FontWeight(s.Medium))
								ui.Show(func() bool { return a.suggestionCount.Get() > 0 }, func() {
									ui.Badge(func() string { return fmt.Sprint(a.suggestionCount.Get()) })
								})
							})
					})
					ui.Show(a.vaultUnlocked, func() {
						ui.Button("立即同步").
							Disabled(a.syncing).
							OnClick(func() {
								a.RunSync(c, func(stats engine.SyncStats, err error) {
									if err != nil {
										c.Toast("同步失败: " + err.Error())
									} else {
										c.Toast(fmt.Sprintf("同步完成（拉取 %d，推送 %d）", stats.PulledChanges, stats.PushedChanges))
									}
								})
							}).
							Style(s.Padding(4, 9), s.FontSize(12))
					})
				})
			})
		}

		// Rule 4: Middle-pane Focus Drill-Down Breadcrumb Bar (shown when drilled into a deep subtask)
		ui.Show(
			func() bool { return a.focusRootTaskID.Get() != "" },
			func() { a.focusDrillDownBar(c, compact) },
		)

		// Today Events Banner pinned at the top of the middle pane (above Quick-Add & Tasks)
		ui.Show(
			func() bool {
				return a.focusRootTaskID.Get() == "" && a.navID.Get() == "today" && strings.TrimSpace(a.searchQuery.Get()) == ""
			},
			func() { a.todayEventsBanner(c) },
		)

		// Things 3 Elevated Quick-Add Card with live NLP preview
		quickCardStyle := thingsQuickAddCardStyle
		quickRowStyle := s.Of(s.Gap(8), s.Align(s.Center))
		quickInputStyle := s.Of(s.Grow(1))
		if compact {
			quickCardStyle = s.Of(thingsCardStyle, s.Margin(0, 12, 8, 12), s.Padding(8, 10), s.Gap(6))
			quickRowStyle = s.Of(s.Gap(6), s.Align(s.Center), s.Wrap(true))
			quickInputStyle = s.Of(s.Grow(1), s.MinWidth(140))
		}
		ui.Show(func() bool { return a.navID.Get() != "completed" }, func() {
			ui.Column().Style(quickCardStyle).Children(func() {
				ui.Row().Style(quickRowStyle).Children(func() {
					in := ui.TextInput(quickTitle).
						Placeholder("新待办（支持：明天 14:30 提交周报 !高 #工作 / 每周一 同步例会）…").
						OnSubmit(createQuickTask).
						Label("新待办标题").
						Style(quickInputStyle)
					a.quickAddFocusEl = &in

					ui.Select(quickPriority, []string{"无", "低", "中", "高"}).
						Label("优先级").
						Style(s.Width(76))

					dueBtn = ui.Button(func() string {
						if d := quickDueDate.Get(); d != "" {
							return d
						}
						return "截止日期"
					}).OnClick(func() {
						quickDuePopoverOpen.Set(!quickDuePopoverOpen.Peek())
					}).Label("选择截止日期")

					ui.Popover(dueBtn, quickDuePopoverOpen, func(ui.Element) {
						ui.Column().Style(s.Padding(8), s.Gap(8)).Children(func() {
							ui.Calendar(quickCalDate).Browse().OnChoose(func(day time.Time) {
								quickDueDate.Set(day.Format("2006-01-02"))
								quickDuePopoverOpen.Set(false)
							})
							ui.Row().Style(s.Justify(s.SpaceBetween)).Children(func() {
								ui.Button("今天").OnClick(func() {
									quickDueDate.Set(a.todayStr())
									quickDuePopoverOpen.Set(false)
								})
								ui.Button("清除").OnClick(func() {
									quickDueDate.Set("")
									quickDuePopoverOpen.Set(false)
								})
							})
						})
					})

					ui.PrimaryButton("添加").OnClick(createQuickTask)
				})

				// Live NLP Parsed Token Preview Strip
				ui.Show(func() bool { return parsedMemo.Get().HasMetadata() }, func() {
					ui.DynamicOn(func() string {
						p := parsedMemo.Get()
						return fmt.Sprintf("%s|%s|%d|%s|%v|%s", p.DueDate, p.DueTime, p.Priority, p.RRule, p.IsEvent, strings.Join(p.Tags, ","))
					}, func(_ string) {
						p := parsedMemo.Peek()
						ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text("智能识别:").Style(mutedSmallStyle)
							if p.IsEvent {
								ui.Text("日程 Event").Style(thingsPillStyle, s.TextColor(thingsCoral))
							}
							if p.DueDate != "" {
								dtText := p.DueDate
								if p.DueTime != "" {
									dtText += " " + p.DueTime
								}
								ui.Text("日期 " + dtText).Style(thingsPillStyle, s.TextColor(thingsBlue))
							}
							if p.Priority > 0 {
								ui.Text("P" + fmt.Sprint(p.Priority) + " " + priorityLabel(p.Priority)).Style(thingsPillStyle, s.Background(thingsWarnPillBg), s.TextColor(s.Palette.Warning))
							}
							if p.RRule != "" {
								ui.Text("重复 " + p.RRule).Style(thingsPillStyle, s.TextColor(thingsBlue))
							}
							for _, tg := range p.Tags {
								ui.Text("#" + tg).Style(thingsPillStyle, s.Background(thingsTagPillBg), s.TextColor(thingsGreen))
							}
						})
					})
				})
			})
		})

		// Microsoft To Do-style My Day Suggestions Panel
		ui.Show(
			func() bool {
				return a.focusRootTaskID.Get() == "" && a.navID.Get() == "today" && strings.TrimSpace(a.searchQuery.Get()) == "" && a.showSuggestions.Get()
			},
			func() { a.todaySuggestionsPanel(c) },
		)

		// Virtualized Things 3 Task List (bounded by s.Grow(1), NOT inside ScrollView)
		promoteDropOver := ui.NewSignal(false)
		handleMiddlePaneDrop := func(dropped engine.Task) {
			promoteDropOver.Set(false)
			if dropped.ParentID == nil || *dropped.ParentID == "" {
				return
			}
			var targetListID *string
			nav := a.navID.Peek()
			if strings.HasPrefix(nav, "list:") {
				lid := strings.TrimPrefix(nav, "list:")
				targetListID = &lid
			} else if nav == "inbox" {
				empty := ""
				targetListID = &empty
			}
			a.PromoteSubtaskToTopLevel(c, dropped, targetListID)
		}

		ui.Show(
			func() bool { return len(a.tasks.Get()) == 0 },
			func() {
				emptyCol := ui.Column().Style(
					s.Grow(1),
					s.Width(s.Fill),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Gap(10),
					s.When(promoteDropOver, s.BorderWidth(2), s.BorderColor(thingsBlue), s.Radius(10)),
				)
				emptyCol.OnDragOver(func(dropped engine.Task, over bool) {
					if dropped.ParentID != nil && *dropped.ParentID != "" {
						promoteDropOver.Set(over)
					}
				}).OnDrop(func(dropped engine.Task, _ ui.Point) {
					handleMiddlePaneDrop(dropped)
				})
				if !compact {
					emptyCol.Label("列表空白安全区").OnClick(func() {
						if a.showInspector.Peek() {
							a.CloseInspectorDrawer(c)
						}
					})
				}
				emptyCol.Children(func() {
					ui.Icon(iconStarGold).Style(s.Width(36), s.Height(36), s.Opacity(0.5))
					ui.Text("当前视图暂无任务").Style(s.FontSize(15), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted))
					ui.Text("在上方直接输入自然语言创建待办，或按 ⌘K 唤起全局命令面板").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.Show(func() bool { return a.navID.Get() == "today" && a.suggestionCount.Get() > 0 && !a.showSuggestions.Get() }, func() {
						ui.Button("打开规划建议（将逾期/无日期/未来任务加入今天）").OnClick(func() {
							a.showSuggestions.Set(true)
						})
					})
				})
			},
			func() {
				if compact {
					ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(4, 12, 88, 12), s.Gap(4)).Children(func() {
							ui.For(a.tasks, func(t engine.Task) string { return t.ID }, func(t engine.Task) {
								a.mobileTaskSwipeRow(c, t)
							})
						})
					})
					return
				}
				ui.Column().
					Label("中栏任务容器").
					OnDragOver(func(dropped engine.Task, over bool) {
						if dropped.ParentID != nil && *dropped.ParentID != "" {
							promoteDropOver.Set(over)
						}
					}).
					OnDrop(func(dropped engine.Task, _ ui.Point) {
						handleMiddlePaneDrop(dropped)
					}).
					OnKey(func(k ui.KeyEvent) bool {
						if k.Key == ui.KeyTab {
							if k.Mods&ui.Shift != 0 {
								return a.OutdentSelectedTask(c)
							}
							return a.IndentSelectedTask(c)
						}
						return false
					}).
					Style(
						s.Grow(1),
						s.Width(s.Fill),
						s.MinHeight(0),
						s.When(promoteDropOver, s.BorderWidth(2), s.BorderColor(thingsBlue), s.Radius(10)),
					).
					Children(func() {
						ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(4, 22, 4, 22)).Children(func() {
							ui.List(a.tasks, func(t engine.Task) string { return t.ID }, func(t engine.Task, r ui.ListRow) {
								a.thingsTaskRow(c, t, r)
							}).
								Select(a.selectedTaskID).
								KeepAccent().
								SelectionColor(thingsRowSelectedBg).
								SelectionTextColor(s.Palette.Text).
								MoveAnimation(ui.Snappy).
								RowStyle(s.Of(s.Radius(8), s.Hover(s.Background(s.Palette.SurfaceHover)))).
								Reorder(func(rows []int, to int) { a.ReorderVisibleTasks(c, rows, to) }).
								Label("任务列表").
								Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
						})
						// Blank safe-area strip at bottom of middle pane: clicking collapses the Inspector Drawer
						ui.Box().
							Label("列表空白安全区").
							OnClick(func() {
								if a.showInspector.Peek() {
									a.CloseInspectorDrawer(c)
								}
							}).
							Style(s.Width(s.Fill), s.Height(28), s.NoShrink(true))
					})
			},
		)
	})
}

func (a *App) nextAppendTaskSortKey() string {
	active := a.activePoolTasks.Peek()
	last := ""
	for _, t := range active {
		if t.SortKey > last {
			last = t.SortKey
		}
	}
	k, err := protocol.KeyBetween(last, "")
	if err != nil {
		return protocol.InitialKey()
	}
	return k
}

func (a *App) thingsTaskRow(c *ui.Context, t engine.Task, r ui.ListRow) {
	taskID := t.ID

	// Right-click ContextMenu on every task row (reads latest task state lazily on click).
	r.Element().ContextMenu(func(m *ui.Menu) {
		cur := t
		if g := a.taskGraph.Peek(); g != nil {
			if latest, ok := g.ByID[taskID]; ok {
				cur = latest
			}
		}
		isDone := cur.Status == "done" || cur.Status == "canceled"
		isExpanded := a.expandedTasks.PeekHas(taskID)

		if isExpanded {
			m.Item("收起备注与子任务").OnClick(func() { a.expandedTasks.Delete(taskID) })
		} else {
			m.Item("展开备注与子任务").OnClick(func() { a.expandedTasks.Add(taskID) })
		}
		if !a.showInspector.Peek() {
			m.Item("在属性栏查看").OnClick(func() {
				a.selectedEventID.Set("")
				a.selectedTaskID.Set(cur.ID)
				a.setShowInspector(true)
				a.RefreshSelection()
			})
		}
		if isDone {
			m.Item("标记为待办").OnClick(func() { a.CompleteOrToggleTask(c, cur, false) })
		} else {
			m.Item("标记为已完成").OnClick(func() { a.CompleteOrToggleTask(c, cur, true) })
		}
		if cur.SequentialSubtasks() {
			m.Item("关闭子任务按顺序执行").OnClick(func() {
				_ = a.eng.SetTaskSequential(cur.ID, false)
				a.RefreshAll()
			})
		} else {
			m.Item("开启子任务按顺序执行 (1→2→3)").OnClick(func() {
				_ = a.eng.SetTaskSequential(cur.ID, true)
				a.expandedTasks.Add(cur.ID)
				a.RefreshAll()
			})
		}
		m.Separator()
		today := a.todayStr()
		if cur.StartDate != nil && *cur.StartDate == today {
			m.Item("移出今日").OnClick(func() {
				a.RemoveTaskFromTodayWithToast(c, cur)
			})
		} else if cur.DueDate == nil || *cur.DueDate != today {
			m.Item("添加到今天（保留原截止日）").OnClick(func() {
				a.AddTaskToTodayWithToast(c, cur)
			})
		}
		m.Item("将截止日设为今天").OnClick(func() {
			_ = a.eng.UpdateTaskFields(cur.ID, map[string]any{"due_date": today})
			a.RefreshAll()
		})
		m.Item("推迟到明天").OnClick(func() {
			tmr := a.nowFn().AddDate(0, 0, 1).Format("2006-01-02")
			_ = a.eng.UpdateTaskFields(cur.ID, map[string]any{"due_date": tmr})
			a.RefreshAll()
		})
		m.Item("清除截止日期").Disabled(cur.DueDate == nil).OnClick(func() {
			_ = a.eng.UpdateTaskFields(cur.ID, map[string]any{"due_date": nil})
			a.RefreshAll()
		})
		m.Submenu("设置优先级", func(sub *ui.Menu) {
			for _, p := range []int{3, 2, 1, 0} {
				pval := p
				sub.Item(priorityLabel(pval)).Radio(cur.Priority == pval).OnClick(func() {
					_ = a.eng.UpdateTaskFields(cur.ID, map[string]any{"priority": pval})
					a.RefreshAll()
				})
			}
		})
		m.Submenu("移动到清单", func(sub *ui.Menu) {
			sub.Item("收件箱").Radio(cur.ListID == nil).OnClick(func() {
				_ = a.eng.UpdateTaskFields(cur.ID, map[string]any{"list_id": nil})
				a.RefreshAll()
			})
			for _, l := range a.lists.Peek() {
				lCopy := l
				inList := cur.ListID != nil && *cur.ListID == lCopy.ID
				sub.Item(lCopy.Title).Radio(inList).OnClick(func() {
					_ = a.eng.UpdateTaskFields(cur.ID, map[string]any{"list_id": lCopy.ID})
					a.RefreshAll()
				})
			}
		})
		m.Item("今天安排 1 小时时间块").OnClick(func() {
			a.scheduleTimeBlockOnDate(c, cur, a.todayStr())
		})
		m.Separator()
		m.Item("删除任务").Danger().OnClick(func() {
			a.DeleteEntityWithUndo(c, protocol.EntityTask, cur.ID, cur.Title)
		})
	})

	a.thingsTaskRowContent(c, t, false)
}

func (a *App) mobileTaskSwipeRow(c *ui.Context, t engine.Task) {
	taskID := t.ID
	latestTask := func() engine.Task {
		if g := a.taskGraph.Peek(); g != nil {
			if cur, ok := g.ByID[taskID]; ok {
				return cur
			}
		}
		return t
	}

	mobile.SwipeRow(nil, mobile.SwipeOptions{
		Rounded: true,
		Leading: []mobile.SwipeAction{
			{
				Label: "今日",
				Icon:  iconToday,
				Color: thingsGold,
				OnTap: func() {
					cur := latestTask()
					if cur.StartDate != nil && *cur.StartDate == a.todayStr() {
						a.RemoveTaskFromTodayWithToast(c, cur)
					} else {
						a.AddTaskToTodayWithToast(c, cur)
					}
				},
			},
		},
		Trailing: []mobile.SwipeAction{
			{
				Label:       "删除",
				Icon:        iconTrash,
				Destructive: true,
				OnTap: func() {
					cur := latestTask()
					a.DeleteEntityWithUndo(c, protocol.EntityTask, cur.ID, cur.Title)
				},
			},
		},
	}, func() {
		a.thingsTaskRowContent(c, t, true)
	})
}

func (a *App) thingsTaskRowContent(c *ui.Context, t engine.Task, compact bool) {
	taskID := t.ID

	rowCol := ui.Column().Style(s.Width(s.Fill))
	if compact {
		rowCol.Style(
			s.Radius(8),
			s.When(func() bool { return a.selectedTaskID.Get() == taskID }, s.Background(thingsRowSelectedBg)),
		)
	}
	rowCol.Children(func() {
		// Primary task header row (reacts to taskGraph mutations)
		ui.DynamicOn(func() string {
			return fmt.Sprintf("%p|%s", a.taskGraph.Get(), taskID)
		}, func(_ string) {
			graph := a.taskGraph.Peek()
			cur := t
			if graph != nil {
				if latest, ok := graph.ByID[taskID]; ok {
					cur = latest
				}
			}
			isDone := cur.Status == "done" || cur.Status == "canceled"
			isOverdue := !isDone && cur.DueDate != nil && *cur.DueDate != "" && *cur.DueDate < a.todayStr()
			blockers := graph.EffectiveBlockers(cur.ID)
			isBlocked := !isDone && len(blockers) > 0
			subDone, subTotal := graph.SubtaskStats(cur.ID)
			parentTask, hasParent := graph.Parent(cur.ID)

			ui.Row().Style(thingsTaskRowInnerStyle).Children(func() {
				// Expand / Collapse chevron for Things 3 inline card (Notes + Subtasks)
				ui.Button("").
					Label("展开任务: " + cur.Title).
					Tooltip("展开 / 收起备注与子任务").
					OnClick(func() { a.expandedTasks.Toggle(cur.ID) }).
					Style(s.Padding(3, 4), s.Background(s.Transparent), s.BorderWidth(0)).
					Children(func() {
						ui.Show(
							func() bool { return a.expandedTasks.Has(cur.ID) },
							func() {
								ui.Icon(iconChevronDown).Style(s.Width(13), s.Height(13), s.TextColor(thingsBlue))
							},
							func() {
								tint := s.Palette.TextMuted
								if subTotal > 0 || cur.Notes != "" {
									tint = s.Palette.Text
								}
								ui.Icon(iconChevronRight).Style(s.Width(13), s.Height(13), s.TextColor(tint))
							},
						)
					})

				// Completion control: locked button when blocked, standard Checkbox otherwise
				if isBlocked {
					blockerNames := make([]string, 0, len(blockers))
					for _, b := range blockers {
						blockerNames = append(blockerNames, b.Title)
					}
					ui.Button("").
						Label("完成任务: " + cur.Title).
						Tooltip("已锁定 · 需先完成前置: " + strings.Join(blockerNames, "、")).
						OnClick(func() { a.CompleteOrToggleTask(c, cur, true) }).
						Style(
							s.Padding(3, 4),
							s.Radius(5),
							s.Background(thingsBlockedPillBg),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Danger),
						).
						Children(func() {
							ui.Icon(iconLock).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.Danger))
						})
				} else {
					checked := ui.NewSignal(isDone)
					firstWatch := true
					reverting := false
					ui.Watch(checked.Get, func(on, _ bool) {
						if firstWatch {
							firstWatch = false
							return
						}
						if reverting {
							return
						}
						if !a.CompleteOrToggleTask(c, cur, on) {
							reverting = true
							checked.Set(!on)
							reverting = false
						}
					})
					ui.Checkbox(checked, "").Label("完成任务: " + cur.Title)
				}

				// Title & inline metadata chips
				titleCol := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3))
				if compact {
					titleCol.Label("查看任务: " + cur.Title).OnClick(func() {
						a.SelectTaskAndReveal(c, cur.ID)
					})
				}
				titleCol.Children(func() {
					ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
						titleStyle := s.Of(s.FontSize(14), s.FontWeight(s.Regular))
						if isDone {
							titleStyle = s.Of(titleStyle, s.Strikethrough(true), s.TextColor(s.Palette.TextMuted))
						} else if isBlocked {
							titleStyle = s.Of(titleStyle, s.TextColor(s.Palette.TextMuted))
						}
						ui.Text(cur.Title).Style(titleStyle)

						if cur.SeriesID != nil && *cur.SeriesID != "" {
							ui.Icon(iconRepeat).Style(s.Width(13), s.Height(13), s.TextColor(thingsBlue))
						}
						if subTotal > 0 {
							subBadge := fmt.Sprintf("%d/%d", subDone, subTotal)
							ui.Text(subBadge).Style(thingsPillStyle, s.TextColor(thingsBlue))
						}
						if cur.SequentialSubtasks() {
							ui.Text("顺序").Style(thingsPillStyle, s.Background(thingsWarnPillBg), s.TextColor(s.Palette.Warning))
						}
						if isBlocked {
							waitLabel := "等待: " + blockers[0].Title
							if len(blockers) > 1 {
								waitLabel += fmt.Sprintf(" +%d", len(blockers)-1)
							}
							ui.Text(waitLabel).Style(
								s.Padding(2, 7),
								s.Radius(10),
								s.Background(thingsBlockedPillBg),
								s.FontSize(11),
								s.FontWeight(s.Medium),
								s.TextColor(s.Palette.Danger),
							)
						}
						if strings.TrimSpace(cur.Notes) != "" {
							ui.Icon(iconFileText).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
						}
					})
					if hasParent && parentTask != nil && parentTask.ID != a.focusRootTaskID.Peek() {
						pID := parentTask.ID
						pTitle := parentTask.Title
						ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
							ui.Button("↳ " + pTitle).
								Label("跳转父任务: " + pTitle).
								OnClick(func() { a.FocusTask(pID) }).
								Style(
									s.Padding(1, 5),
									s.Radius(6),
									s.Background(thingsPillBg),
									s.BorderWidth(0),
									s.FontSize(11),
									s.TextColor(s.Palette.TextMuted),
								)
						})
					}
				})

				// Right-aligned calm Things 3 metadata pills
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					if cur.DueDate != nil && *cur.DueDate != "" {
						dueLabel := *cur.DueDate
						if dueLabel == a.todayStr() {
							dueLabel = "今天"
						}
						if cur.DueTime != nil && *cur.DueTime != "" {
							dueLabel += " " + *cur.DueTime
						}
						if isOverdue {
							ui.Text("已逾期 · "+dueLabel).Style(s.FontSize(11), s.TextColor(s.Palette.Danger), s.FontWeight(s.Semibold))
						} else if *cur.DueDate == a.todayStr() {
							ui.Text(dueLabel).Style(s.FontSize(11), s.TextColor(thingsGold), s.FontWeight(s.Semibold))
						} else {
							ui.Text(dueLabel).Style(mutedSmallStyle)
						}
					}
					if cur.Priority > 0 {
						pColor := s.Palette.TextMuted
						if cur.Priority == 3 {
							pColor = s.Palette.Danger
						} else if cur.Priority == 2 {
							pColor = s.Palette.Warning
						}
						ui.Badge("P" + fmt.Sprint(cur.Priority)).Style(s.TextColor(pColor))
					}
				})
			})
		})

		// Rule 1, 2, 3 & 4: Restrained inline indented subtask tree + Rule 3 gentle parent prompt
		ui.DynamicOn(func() string {
			exp := a.expandedTasks.Has(taskID)
			fr := a.focusRootTaskID.Get()
			nav := a.navID.Get()
			q := strings.TrimSpace(a.searchQuery.Get())
			g := a.taskGraph.Get()
			matched := a.matchedViewTaskIDs.Get()
			promptOn := a.parentCompletePrompts.Get()[taskID]
			mode := ""
			if exp {
				mode = fmt.Sprintf("exp|%p|%s", g, taskID)
			} else {
				isCtx := fr == "" && (q != "" || nav == "today" || strings.HasPrefix(nav, "tag:"))
				if isCtx && g.HasMatchedDescendant(taskID, matched) {
					mode = fmt.Sprintf("ctx|%p|%d|%s", g, len(matched), taskID)
				}
			}
			if promptOn {
				return mode + "|prompt"
			}
			return mode
		}, func(mode string) {
			if mode == "" {
				return
			}
			if strings.HasPrefix(mode, "exp|") {
				a.renderInlineSubtaskPanel(c, taskID, false)
			} else if strings.HasPrefix(mode, "ctx|") {
				a.renderInlineSubtaskPanel(c, taskID, true)
			}
			if strings.HasSuffix(mode, "|prompt") {
				a.renderParentCompletePromptBar(c, taskID, 32)
			}
		})
	})
}

// renderParentCompletePromptBar displays the Rule 3 gentle inline prompt bar beneath a parent task
// once all of its subtasks are resolved (never auto-completing the parent silently).
func (a *App) renderParentCompletePromptBar(c *ui.Context, taskID string, leftPad float32) {
	ui.Show(func() bool {
		if !a.parentCompletePrompts.Get()[taskID] {
			return false
		}
		g := a.taskGraph.Get()
		if g == nil {
			return false
		}
		cur, ok := g.ByID[taskID]
		return ok && cur.Status != "done" && cur.Status != "canceled"
	}, func() {
		g := a.taskGraph.Peek()
		if g == nil {
			return
		}
		cur, ok := g.ByID[taskID]
		if !ok {
			return
		}
		ui.Box().Style(s.Width(s.Fill), s.Padding(2, 10, 6, leftPad)).Children(func() {
			ui.Column().
				Label("父任务温和完成提示: "+cur.Title).
				Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					s.Gap(6),
					s.Radius(8),
					s.Background(thingsRowSelectedBg),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				).
				Children(func() {
					ui.Text(fmt.Sprintf("所有子任务已完成，是否同时完成「%s」？", cur.Title)).
						Style(s.FontSize(12), s.TextColor(s.Palette.Text))
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Justify(s.End)).Children(func() {
						ui.Button("忽略").
							Label("忽略完成父任务提示: "+cur.Title).
							OnClick(func() { a.dismissParentCompletePrompt(cur.ID) }).
							Style(s.Padding(3, 10), s.FontSize(11))
						ui.PrimaryButton("同时完成").
							Label("确认同时完成父任务: "+cur.Title).
							OnClick(func() {
								a.dismissParentCompletePrompt(cur.ID)
								a.completeTaskExecuted(c, cur, false)
							}).
							Style(s.Padding(3, 10), s.FontSize(11))
					})
				})
		})
	})
}

// focusDrillDownBar renders the Rule 4 middle-pane top breadcrumb bar when drilled into a deep subtask.
func (a *App) focusDrillDownBar(c *ui.Context, compact bool) {
	marginH := float32(26)
	if compact {
		marginH = 12
	}
	ui.DynamicOn(func() string {
		return fmt.Sprintf("%s|%p|%s", a.focusRootTaskID.Get(), a.taskGraph.Get(), a.navID.Get())
	}, func(_ string) {
		rootID := a.focusRootTaskID.Peek()
		if rootID == "" {
			return
		}
		graph := a.taskGraph.Peek()
		if graph == nil {
			return
		}
		cur, ok := graph.ByID[rootID]
		if !ok {
			return
		}
		ancestors := graph.AncestorChain(rootID)
		viewLabel := a.currentNavTitlePeek()

		ui.Row().
			Label("聚焦下钻面包屑").
			Style(
				thingsCardStyle,
				s.Margin(0, marginH, 10, marginH),
				s.Padding(8, 12),
				s.Gap(6),
				s.Wrap(true),
				s.Align(s.Center),
				s.Background(s.Palette.Surface),
			).
			Children(func() {
				ui.Button("").
					Label("下钻返回上级").
					Tooltip("返回上一层级").
					OnClick(func() {
						if len(ancestors) > 0 {
							a.FocusSubtaskRoot(ancestors[len(ancestors)-1].ID)
						} else {
							a.ExitFocusSubtaskRoot()
						}
					}).
					Style(s.Padding(3, 8), s.Gap(4), s.FontSize(12)).
					Children(func() {
						ui.Icon(iconArrowLeft).Style(s.Width(13), s.Height(13))
						ui.Text("返回上级").Style(s.FontSize(12), s.FontWeight(s.Medium))
					})

				ui.Button(viewLabel).
					Label("下钻回到视图").
					OnClick(func() { a.ExitFocusSubtaskRoot() }).
					Style(s.Padding(2, 6), s.Background(s.Transparent), s.BorderWidth(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))

				for _, anc := range ancestors {
					ancCopy := anc
					ui.Text("›").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.Button(ancCopy.Title).
						Label("下钻面包屑: "+ancCopy.Title).
						OnClick(func() { a.FocusSubtaskRoot(ancCopy.ID) }).
						Style(s.Padding(2, 6), s.Background(s.Transparent), s.BorderWidth(0), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}

				ui.Text("›").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Button(cur.Title).
					Label("在抽屉查看聚焦任务: "+cur.Title).
					Tooltip("在右侧详情抽屉编辑该任务").
					OnClick(func() { a.OpenTaskInspector(c, cur.ID) }).
					Style(s.Padding(2, 6), s.Background(s.Transparent), s.BorderWidth(0), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(thingsBlue))
			})
	})
}

// renderInlineSubtaskPanel renders the restrained inline subtask tree directly below a top-level task row.
// When matchedOnly is true (Rule 2 contextual auto-fold), only matched subtasks are rendered with zero extra chrome.
// When matchedOnly is false (manually expanded), all children (up to 2 inline levels per Rule 4) plus a compact
// quick-add input and sequential toggle are displayed.
func (a *App) renderInlineSubtaskPanel(c *ui.Context, taskID string, matchedOnly bool) {
	graph := a.taskGraph.Peek()
	if graph == nil {
		return
	}
	parent, ok := graph.ByID[taskID]
	if !ok {
		return
	}
	matched := a.matchedViewTaskIDs.Peek()
	var children []engine.Task
	if matchedOnly {
		children = graph.MatchedBranchChildren(taskID, matched)
		if len(children) == 0 {
			return
		}
	} else {
		children = graph.Children(taskID)
	}

	newSubTitle := ui.NewSignal("")
	addSub := func() {
		title := strings.TrimSpace(newSubTitle.Peek())
		if title == "" {
			return
		}
		if _, err := a.AddSubtask(c, taskID, title); err == nil {
			newSubTitle.Set("")
		}
	}

	ui.Box().Style(s.Width(s.Fill), s.Padding(2, 10, 6, 32)).Children(func() {
		ui.Column().
			Label("子任务列表区域: " + parent.Title).
			// Block unhandled navigation keys from bubbling into outer ui.List while keeping OS IME intact.
			OnKey(func(k ui.KeyEvent) bool {
				switch k.Key {
				case ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
					return true
				}
				return false
			}).
			Style(
				s.Width(s.Fill),
				s.Padding(4, 0, 4, 10),
				s.Gap(3),
				s.BorderWidth(0, 0, 0, 1),
				s.BorderColor(s.Palette.Border),
			).
			Children(func() {
				if len(children) > 0 {
					a.renderInlineSubtaskLevel(c, graph, parent.ID, children, 1, matchedOnly, matched)
				}
				if !matchedOnly {
					// Subtle inline quick-add + sequential mode switch
					ui.Row().Style(s.Width(s.Fill), s.Padding(4, 4, 0, 4), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.TextInput(newSubTitle).
							Placeholder("+ 添加子任务…").
							OnSubmit(addSub).
							Label("添加子任务: " + parent.Title).
							Style(s.Grow(1), s.MinWidth(0))
						ui.Button("添加").
							Label("提交子任务: " + parent.Title).
							OnClick(addSub).
							Style(s.Padding(3, 8), s.FontSize(11))
						seqSig := ui.NewSignal(parent.SequentialSubtasks())
						firstSeq := true
						ui.Watch(seqSig.Get, func(on, _ bool) {
							if firstSeq {
								firstSeq = false
								return
							}
							if err := a.eng.SetTaskSequential(parent.ID, on); err != nil {
								c.Toast("更新顺序模式失败: " + err.Error())
								return
							}
							a.RefreshAll()
						})
						ui.Switch(seqSig, "按顺序执行").Label("按顺序执行: " + parent.Title)
					})
				}
			})
	})
}

// renderInlineSubtaskLevel renders inline subtasks with Rule 1 (minimal single-line + progressive
// disclosure grayscale badges) and Rule 4 (strictly capped at 2 inline indent levels: depth=1 and depth=2;
// deeper children show a clickable "N ›" drill-down badge instead of indenting further).
func (a *App) renderInlineSubtaskLevel(c *ui.Context, graph *TaskGraph, parentID string, children []engine.Task, depth int, matchedOnly bool, matched map[string]bool) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for idx, sub := range children {
			subCopy := sub
			subID := subCopy.ID
			isDone := subCopy.Status == "done" || subCopy.Status == "canceled"
			blockers := graph.EffectiveBlockers(subID)
			isBlocked := !isDone && len(blockers) > 0
			subTags := graph.Tags(subID)
			subChildren := graph.Children(subID)
			hasDue := subCopy.DueDate != nil && strings.TrimSpace(*subCopy.DueDate) != ""
			hasNotes := strings.TrimSpace(subCopy.Notes) != ""
			hasTags := len(subTags) > 0
			hasChildren := len(subChildren) > 0

			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				rowEl := ui.Row().
					Drag(subCopy).
					Style(
						s.Width(s.Fill),
						s.Padding(4, 6),
						s.Gap(6),
						s.Align(s.Center),
						s.Radius(6),
						s.Hover(s.Background(s.Palette.SurfaceHover)),
						s.When(func() bool { return a.selectedTaskID.Get() == subID }, s.Background(thingsRowSelectedBg)),
					)

				rowEl.ContextMenu(func(m *ui.Menu) {
					m.Item("在详情抽屉查看").OnClick(func() { a.OpenTaskInspector(c, subID) })
					if hasChildren {
						m.Item("聚焦下钻子任务").OnClick(func() { a.FocusSubtaskRoot(subID) })
					}
					if depth < 2 && hasChildren {
						if a.expandedTasks.PeekHas(subID) {
							m.Item("收起下级子任务").OnClick(func() { a.expandedTasks.Delete(subID) })
						} else {
							m.Item("展开下级子任务").OnClick(func() { a.expandedTasks.Add(subID) })
						}
					}
					if isDone {
						m.Item("标记为待办").OnClick(func() { a.CompleteOrToggleTask(c, subCopy, false) })
					} else {
						m.Item("标记为已完成").OnClick(func() { a.CompleteOrToggleTask(c, subCopy, true) })
					}
					if len(children) > 1 {
						m.Separator()
						m.Item("上移顺序").Disabled(idx == 0).OnClick(func() { a.MoveSubtaskSibling(c, parentID, subID, -1) })
						m.Item("下移顺序").Disabled(idx == len(children)-1).OnClick(func() { a.MoveSubtaskSibling(c, parentID, subID, 1) })
					}
					m.Separator()
					m.Item("升级为独立顶级任务").OnClick(func() {
						a.PromoteSubtaskToTopLevel(c, subCopy, nil)
					})
					m.Item("删除任务").Danger().OnClick(func() {
						a.DeleteEntityWithUndo(c, protocol.EntityTask, subCopy.ID, subCopy.Title)
					})
				})

				rowEl.Children(func() {
					// Level 1 only: show subtle expand chevron ONLY if this subtask actually has children (Rule 1 + Rule 4).
					// At Level 2 (depth == 2), NEVER indent deeper; use trailing "N ›" drill-down badge instead.
					if depth < 2 && hasChildren {
						ui.Button("").
							Label("展开任务: "+subCopy.Title).
							Tooltip("展开 / 收起下级子任务").
							OnClick(func() { a.expandedTasks.Toggle(subID) }).
							Style(s.Padding(2, 2), s.Background(s.Transparent), s.BorderWidth(0)).
							Children(func() {
								ui.Show(
									func() bool { return a.expandedTasks.Has(subID) },
									func() {
										ui.Icon(iconChevronDown).Style(s.Width(11), s.Height(11), s.TextColor(thingsBlue))
									},
									func() {
										ui.Icon(iconChevronRight).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
									},
								)
							})
					}

					// 1. Minimal Checkbox (or hard-blocked lock indicator)
					if isBlocked {
						bNames := make([]string, 0, len(blockers))
						for _, b := range blockers {
							bNames = append(bNames, b.Title)
						}
						ui.Button("").
							Label("完成任务: "+subCopy.Title).
							Tooltip("已锁定 · 需先完成前置: "+strings.Join(bNames, "、")).
							OnClick(func() { a.CompleteOrToggleTask(c, subCopy, true) }).
							Style(
								s.Padding(2, 3),
								s.Radius(4),
								s.Background(thingsBlockedPillBg),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Danger),
							).
							Children(func() {
								ui.Icon(iconLock).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.Danger))
							})
					} else {
						subChecked := ui.NewSignal(isDone)
						firstSub := true
						reverting := false
						ui.Watch(subChecked.Get, func(on, _ bool) {
							if firstSub {
								firstSub = false
								return
							}
							if reverting {
								return
							}
							if !a.CompleteOrToggleTask(c, subCopy, on) {
								reverting = true
								subChecked.Set(!on)
								reverting = false
							}
						})
						ui.Checkbox(subChecked, "").Label("完成任务: " + subCopy.Title)
					}

					// 2. Clean single-line clickable Title -> opens unified Inspector Drawer on this subtask
					titleColor := s.Palette.Text
					if isDone || isBlocked {
						titleColor = s.Palette.TextMuted
					}
					titleAttrs := []s.Attr{s.FontSize(13), s.TextColor(titleColor), s.MaxLines(1)}
					if isDone {
						titleAttrs = append(titleAttrs, s.Strikethrough(true))
					}
					ui.Box().
						Drag(subCopy).
						Label("查看子任务: "+subCopy.Title).
						OnClick(func() { a.OpenTaskInspector(c, subID) }).
						Style(
							s.Grow(1),
							s.MinWidth(0),
							s.Padding(3, 4),
							s.Radius(4),
							s.Cursor(s.CursorPointer),
						).
						Children(func() {
							ui.Text(subCopy.Title).Style(titleAttrs...)
						})

					// 3. Rule 1: Trailing muted grayscale badges ONLY when extended fields (or lock) exist;
					//    otherwise trailing space stays completely blank!
					if isBlocked || hasDue || hasNotes || hasTags || hasChildren {
						ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							if isBlocked {
								waitLabel := "等待: " + blockers[0].Title
								if len(blockers) > 1 {
									waitLabel += fmt.Sprintf(" +%d", len(blockers)-1)
								}
								ui.Text(waitLabel).Style(
									s.Padding(1, 5),
									s.Radius(6),
									s.Background(thingsBlockedPillBg),
									s.FontSize(10),
									s.TextColor(s.Palette.Danger),
								)
							}
							if hasDue {
								dueTxt := *subCopy.DueDate
								if dueTxt == a.todayStr() {
									dueTxt = "今天"
								}
								ui.Text(dueTxt).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted))
							}
							if hasNotes {
								ui.Icon(iconFileText).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
							}
							if hasTags {
								tagTxt := "#" + subTags[0].Name
								if len(subTags) > 1 {
									tagTxt += fmt.Sprintf("+%d", len(subTags)-1)
								}
								ui.Text(tagTxt).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted))
							}
							if hasChildren {
								_, totalDesc := graph.SubtaskStats(subID)
								badgeTxt := fmt.Sprintf("%d ›", totalDesc)
								ui.Button(badgeTxt).
									Label("下钻子任务: "+subCopy.Title).
									Tooltip("聚焦下钻查看下级子任务").
									OnClick(func() { a.FocusSubtaskRoot(subID) }).
									Style(
										s.Padding(1, 5),
										s.Radius(6),
										s.Background(s.Palette.SurfaceHover),
										s.BorderWidth(0),
										s.FontSize(10.5),
										s.TextColor(s.Palette.TextMuted),
									)
							}
						})
					}
				})

				// Rule 4: Inline indent is strictly capped at 2 levels (depth 1 -> depth 2).
				if depth < 2 && hasChildren {
					ui.DynamicOn(func() string {
						if a.expandedTasks.Has(subID) {
							return "all"
						}
						if matchedOnly && graph.HasMatchedDescendant(subID, matched) {
							return "matched"
						}
						return ""
					}, func(subMode string) {
						if subMode == "" {
							return
						}
						nextChildren := subChildren
						if subMode == "matched" {
							nextChildren = graph.MatchedBranchChildren(subID, matched)
						}
						if len(nextChildren) == 0 {
							return
						}
						ui.Box().Style(s.Width(s.Fill), s.Padding(1, 0, 2, 22)).Children(func() {
							a.renderInlineSubtaskLevel(c, graph, subID, nextChildren, depth+1, subMode == "matched", matched)
						})
					})
				}
			})
		}
	})
}

func (a *App) todayEventsBanner(c *ui.Context) {
	ui.Column().
		Label("今日日程横幅").
		Style(
			thingsCardStyle,
			s.Margin(0, 26, 10, 26),
			s.Padding(10, 14),
			s.Gap(8),
			s.Background(s.Palette.Surface),
		).
		Children(func() {
			ui.DynamicOn(func() string {
				var sb strings.Builder
				for _, sub := range a.subscriptions.Get() {
					col := ""
					if sub.Color != nil {
						col = *sub.Color
					}
					fmt.Fprintf(&sb, "%s:%v:%s;", sub.ID, sub.Enabled, col)
				}
				return fmt.Sprintf("%p|%s|%d|%s", a.todayCalData.Get(), a.todayStr(), a.hiddenCalRev.Get(), sb.String())
			}, func(_ string) {
				today := a.todayStr()
				cal := a.todayCalData.Peek()
				if cal == nil {
					cal = &engine.CalendarRangeResult{}
				}

				var events []engine.EventOccurrence
				for _, occ := range cal.Events {
					if occ.CalendarID != nil && a.IsCalendarHidden(*occ.CalendarID) {
						continue
					}
					events = append(events, occ)
				}
				sort.Slice(events, func(i, j int) bool {
					if events[i].IsAllDay != events[j].IsAllDay {
						return events[i].IsAllDay
					}
					if events[i].StartAt != events[j].StartAt {
						return events[i].StartAt < events[j].StartAt
					}
					return events[i].EventID < events[j].EventID
				})
				subs := append([]engine.CachedSubEvent(nil), cal.SubscriptionEvents...)
				sort.Slice(subs, func(i, j int) bool {
					if subs[i].IsAllDay != subs[j].IsAllDay {
						return subs[i].IsAllDay
					}
					return subs[i].StartAt < subs[j].StartAt
				})

				total := len(events) + len(subs)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Icon(iconCalendarCoral).Style(s.Width(15), s.Height(15))
						ui.Text("今日日程").Style(s.FontSize(13), s.FontWeight(s.Semibold))
						if total > 0 {
							ui.Badge(fmt.Sprint(total))
						}
					})
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Button("+ 新建日程").OnClick(func() {
							a.openNewEventModal(today, "18:00", "20:00", false)
						}).Style(s.Padding(2, 8), s.FontSize(11))
						ui.Button("前往日历").OnClick(func() {
							a.calViewMode.Set(calModeDay)
							a.setCalendarFocusDate(a.nowFn())
							a.navID.Set("calendar")
						}).Style(s.Padding(2, 8), s.FontSize(11))
					})
				})

				if total == 0 {
					ui.Text("今天暂无日程安排").Style(mutedSmallStyle)
					return
				}

				nowUTC := a.nowFn().UTC()
				lists := a.lists.Peek()
				subsMeta := a.subscriptions.Peek()
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					for _, occ := range events {
						occCopy := occ
						elapsed := IsEventSliceElapsed(occCopy, today, nowUTC)
						accent, _ := eventAccentAndTint(occCopy.Color, occCopy.CalendarID, lists)
						rowAttrs := []s.Attr{
							s.Width(s.Fill),
							s.Padding(6, 10),
							s.Gap(8),
							s.Align(s.Center),
							s.Radius(6),
							s.Background(s.Palette.Background),
							s.BorderWidth(0, 0, 0, 3),
							s.BorderColor(accent),
							s.Cursor(s.CursorPointer),
						}
						if elapsed {
							rowAttrs = []s.Attr{
								s.Width(s.Fill),
								s.Padding(6, 10),
								s.Gap(8),
								s.Align(s.Center),
								s.Radius(6),
								s.Background(thingsEventPastBg),
								s.BorderWidth(0, 0, 0, 3),
								s.BorderColor(thingsCoralMuted),
								s.Cursor(s.CursorPointer),
								s.Opacity(0.76),
							}
						}
						rowEl := ui.Row().
							OnClick(func() {
								a.SelectEventAndReveal(c, occCopy.EventID)
							}).
							Style(rowAttrs...)
						a.attachEventOccurrenceContextMenu(c, rowEl, occCopy, nil)
						rowEl.Children(func() {
							timeColor := thingsCoral
							tStyle := s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.Grow(1), s.TextColor(s.Palette.Text))
							if elapsed {
								timeColor = thingsCoralMuted
								tStyle = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.Grow(1), s.TextColor(s.Palette.TextMuted))
							}
							ui.Text(formatTimeWindow(occCopy.StartAt, occCopy.EndAt, occCopy.IsAllDay)).
								Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(timeColor))
							if occCopy.Status == "canceled" {
								tStyle = s.Of(tStyle, s.Strikethrough(true))
							}
							ui.Text(occCopy.Title).Style(tStyle)
							if occCopy.Location != nil && *occCopy.Location != "" {
								ui.Text(*occCopy.Location).Style(mutedSmallStyle)
							}
							if occCopy.SeriesID != nil && *occCopy.SeriesID != "" {
								tagTxt := "↻"
								if occCopy.EventID != *occCopy.SeriesID {
									tagTxt = "单期例外"
								}
								ui.Text(tagTxt).Style(mutedSmallStyle)
							}
						})
					}
					for _, sev := range subs {
						sevCopy := sev
						subAccent, _ := subEventAccentAndTint(sevCopy.SubscriptionID, subsMeta)
						if IsSubEventSliceElapsed(sevCopy, today, nowUTC) {
							ui.Row().
								OnClick(func() { a.OpenSubEventInspector(c, sevCopy) }).
								Style(
									s.Width(s.Fill),
									s.Padding(5, 10),
									s.Gap(8),
									s.Align(s.Center),
									s.Radius(6),
									s.Background(thingsSubPastBg),
									s.BorderWidth(1),
									s.BorderStyle(s.Dashed),
									s.BorderColor(s.Palette.Border),
									s.Cursor(s.CursorPointer),
									s.Opacity(0.62),
								).Children(func() {
									ui.Text("订阅 · "+formatTimeWindow(sevCopy.StartAt, sevCopy.EndAt, sevCopy.IsAllDay)).Style(mutedSmallStyle)
									ui.Text(sevCopy.Title).Style(s.FontSize(12), s.Grow(1), s.TextColor(s.Palette.TextMuted))
									if sevCopy.Location != nil && *sevCopy.Location != "" {
										ui.Text(*sevCopy.Location).Style(mutedSmallStyle)
									}
								})
						} else {
							ui.Row().
								OnClick(func() { a.OpenSubEventInspector(c, sevCopy) }).
								Style(
									s.Width(s.Fill),
									s.Padding(5, 10),
									s.Gap(8),
									s.Align(s.Center),
									s.Radius(6),
									s.Background(s.Palette.Background),
									s.BorderWidth(1),
									s.BorderStyle(s.Dashed),
									s.BorderColor(subAccent),
									s.Cursor(s.CursorPointer),
								).Children(func() {
									ui.Text("订阅 · "+formatTimeWindow(sevCopy.StartAt, sevCopy.EndAt, sevCopy.IsAllDay)).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(subAccent))
									ui.Text(sevCopy.Title).Style(s.FontSize(12), s.Grow(1), s.TextColor(s.Palette.Text))
									if sevCopy.Location != nil && *sevCopy.Location != "" {
										ui.Text(*sevCopy.Location).Style(mutedSmallStyle)
									}
								})
						}
					}
				})
			})
		})
}

func (a *App) todaySuggestionsPanel(c *ui.Context) {
	ui.Column().
		Label("今日规划建议面板").
		Style(
			thingsCardStyle,
			s.Margin(0, 26, 10, 26),
			s.Padding(12, 14),
			s.Gap(8),
		).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconSparkles).Style(s.Width(15), s.Height(15), s.TextColor(thingsGold))
					ui.Text("规划我的一天 · 建议").Style(s.FontSize(13), s.FontWeight(s.Bold))
				})
				ui.Segmented(a.suggestionsFilter, "全部", "已逾期", "无日期", "未来").Label("建议分类")
				ui.Spacer()
				ui.Show(func() bool { return a.overdueSuggestionCount.Get() > 0 }, func() {
					ui.Button("全部逾期加入今天").OnClick(func() {
						sugg := a.todaySuggestions.Peek()
						if sugg == nil {
							return
						}
						today := a.todayStr()
						for _, t := range sugg.Overdue {
							_ = a.eng.AddTaskToToday(t.ID, today)
						}
						a.RefreshAll()
						c.Toast(fmt.Sprintf("已将 %d 项逾期任务添加到今天", len(sugg.Overdue)))
					}).Style(s.Padding(3, 8), s.FontSize(11), s.TextColor(s.Palette.Danger))
				})
				ui.Button("收起").OnClick(func() { a.showSuggestions.Set(false) }).Style(s.Padding(3, 8), s.FontSize(11))
			})

			ui.DynamicOn(func() string {
				return fmt.Sprintf("%p|%d", a.todaySuggestions.Get(), a.suggestionsFilter.Get())
			}, func(_ string) {
				sugg := a.todaySuggestions.Peek()
				if sugg == nil {
					sugg = &engine.TodaySuggestions{}
				}
				filter := a.suggestionsFilter.Peek()

				showOverdue := (filter == 0 || filter == 1) && len(sugg.Overdue) > 0
				showNoDate := (filter == 0 || filter == 2) && len(sugg.NoDate) > 0
				showUpcoming := (filter == 0 || filter == 3) && len(sugg.Upcoming) > 0

				if !showOverdue && !showNoDate && !showUpcoming {
					ui.Text("当前分类下没有可添加到今天的建议任务。").Style(mutedSmallStyle, s.Padding(6, 0))
					return
				}

				renderBucket := func(tagLabel string, tagColor s.Color, items []engine.Task) {
					for _, t := range items {
						tCopy := t
						dateMeta := ""
						if tCopy.DueDate != nil && *tCopy.DueDate != "" {
							dateMeta = "截止 " + *tCopy.DueDate
						} else if tCopy.StartDate != nil && *tCopy.StartDate != "" {
							dateMeta = "计划 " + *tCopy.StartDate
						}
						ui.Row().
							OnClick(func() {
								a.selectedEventID.Set("")
								a.selectedTaskID.Set(tCopy.ID)
								a.RefreshAll()
							}).
							Style(
								s.Width(s.Fill),
								s.Padding(6, 10),
								s.Gap(8),
								s.Align(s.Center),
								s.Radius(6),
								s.Background(s.Palette.Surface),
							).
							Children(func() {
								ui.Text(tagLabel).Style(
									s.FontSize(10),
									s.FontWeight(s.Semibold),
									s.Padding(2, 6),
									s.Radius(8),
									s.Background(s.Palette.Background),
									s.TextColor(tagColor),
								)
								ui.Text(tCopy.Title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.Grow(1))
								if dateMeta != "" {
									ui.Text(dateMeta).Style(mutedSmallStyle)
								}
								if tCopy.Priority > 0 {
									ui.Badge("P" + fmt.Sprint(tCopy.Priority))
								}
								ui.Button("+ 加入今天").
									Label("加入今天: " + tCopy.Title).
									OnClick(func() { a.AddTaskToTodayWithToast(c, tCopy) }).
									Style(s.Padding(3, 8), s.FontSize(11))
							})
					}
				}

				ui.ScrollView().Style(s.MaxHeight(220), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
						if showOverdue {
							renderBucket("已逾期", s.Palette.Danger, sugg.Overdue)
						}
						if showNoDate {
							renderBucket("无日期", s.Palette.TextMuted, sugg.NoDate)
						}
						if showUpcoming {
							renderBucket("未来", thingsBlue, sugg.Upcoming)
						}
					})
				})
			})
		})
}
