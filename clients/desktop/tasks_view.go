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
	"github.com/egoist/mygo/ui/richtext"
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
		a.RefreshAll()
	})

	// Keep Inspector synchronized whenever List selection changes (click or arrow keys).
	firstSel := true
	ui.Watch(a.selectedTaskID.Get, func(id, _ string) {
		if firstSel {
			firstSel = false
			return
		}
		if id != "" {
			a.selectedEventID.Set("")
		}
		a.RefreshSelection()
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
				ui.Text(a.currentNavTitle).Style(s.FontSize(22), s.FontWeight(s.Bold))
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

		// Today Events Banner pinned at the top of the middle pane (above Quick-Add & Tasks)
		ui.Show(
			func() bool { return a.navID.Get() == "today" && strings.TrimSpace(a.searchQuery.Get()) == "" },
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
				return a.navID.Get() == "today" && strings.TrimSpace(a.searchQuery.Get()) == "" && a.showSuggestions.Get()
			},
			func() { a.todaySuggestionsPanel(c) },
		)

		// Virtualized Things 3 Task List (bounded by s.Grow(1), NOT inside ScrollView)
		ui.Show(
			func() bool { return len(a.tasks.Get()) == 0 },
			func() {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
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
				ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Padding(4, 22, 16, 22)).Children(func() {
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
					if hasParent && parentTask != nil {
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

		// Things 3 Inline Expanded Card: Notes + Subtasks Tree (lives here, NOT in right inspector)
		ui.Show(
			func() bool { return a.expandedTasks.Has(taskID) },
			func() { a.renderInlineExpandedCard(c, taskID, 0) },
		)
	})
}

func (a *App) renderInlineExpandedCard(c *ui.Context, taskID string, depth int) {
	initialNotes := ""
	initialTitle := ""
	if g := a.taskGraph.Peek(); g != nil {
		if cur, ok := g.ByID[taskID]; ok {
			initialNotes = cur.Notes
			initialTitle = cur.Title
		}
	}
	doc := richtext.NewDocument(richtext.ParseMarkdown(initialNotes))
	notesSig := ui.NewSignal(initialNotes)
	rawMode := ui.NewSignal(false) // false=即时渲染(默认), true=Markdown 源码
	newSubTitle := ui.NewSignal("")
	lastSaved := initialNotes

	saveNotesQuiet := func(md string) {
		if md == lastSaved {
			return
		}
		lastSaved = md
		notesSig.Set(md)
		if err := a.eng.UpdateTaskFields(taskID, map[string]any{"notes": md}); err != nil {
			c.Toast("保存备注失败: " + err.Error())
			return
		}
		if n, err := a.eng.PendingDeltaCount(); err == nil {
			a.pendingCount.Set(n)
		}
	}

	firstRawNotes := true
	ui.Watch(notesSig.Get, func(md, _ string) {
		if firstRawNotes {
			firstRawNotes = false
			return
		}
		if rawMode.Peek() {
			saveNotesQuiet(md)
		}
	})

	addSub := func() {
		title := strings.TrimSpace(newSubTitle.Peek())
		if title == "" {
			return
		}
		if _, err := a.AddSubtask(c, taskID, title); err == nil {
			newSubTitle.Set("")
		}
	}

	leftPad := float32(28)
	if depth > 0 {
		leftPad = 16
	}
	ui.Box().Style(s.Width(s.Fill), s.Padding(2, 10, 8, leftPad)).Children(func() {
		ui.Column().
			Label("展开卡片: " + initialTitle).
			// Block unhandled navigation keys from bubbling into the outer ui.List,
			// while NEVER intercepting printable keys so OS IME composition works cleanly.
			OnKey(func(k ui.KeyEvent) bool {
				switch k.Key {
				case ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown:
					return true
				}
				return false
			}).
			Style(
				s.Width(s.Fill),
				s.Padding(12, 14),
				s.Gap(10),
				s.Radius(10),
				s.Background(thingsExpandCardBg),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
			).
			Children(func() {
				// 1. Live-Rendering Markdown Notes (2-in-1 WYSIWYG via richtext.Editor + auto-save + subtle raw fallback)
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Icon(iconFileText).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
							ui.Text("备注").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
							ui.Text(func() string {
								if rawMode.Get() {
									return "Markdown 源码 · 自动保存"
								}
								return "即时渲染 · 自动保存"
							}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						})
						ui.Button(func() string {
							if rawMode.Get() {
								return "即时渲染"
							}
							return "源码"
						}).
							Label("切换备注源码: " + initialTitle).
							Tooltip("在即时渲染与 Markdown 源码视图之间切换").
							OnClick(func() {
								if !rawMode.Peek() {
									md := doc.Text().Markdown()
									saveNotesQuiet(md)
									notesSig.Set(md)
									rawMode.Set(true)
								} else {
									md := notesSig.Peek()
									saveNotesQuiet(md)
									doc.SetText(richtext.ParseMarkdown(md))
									rawMode.Set(false)
								}
							}).
							Style(s.Padding(2, 8), s.FontSize(11))
					})
					ui.Show(
						func() bool { return !rawMode.Get() },
						func() {
							richtext.Editor(doc, richtext.EditorOptions{
								Label:       "任务备注: " + initialTitle,
								Placeholder: "输入备注（支持 # 标题、**加粗**、- [ ] 清单、> 引用、``` 代码块，即时渲染并自动保存）…",
								FontSize:    13,
								OnChange: func() {
									saveNotesQuiet(doc.Text().Markdown())
								},
							}).Style(
								s.Width(s.Fill),
								s.Height(148),
								s.Background(s.Palette.Background),
							)
						},
						func() {
							ui.TextArea(notesSig).
								Lines(4, 10).
								Placeholder("Markdown 源码…").
								OnSubmit(func() {
									md := notesSig.Peek()
									saveNotesQuiet(md)
									doc.SetText(richtext.ParseMarkdown(md))
									rawMode.Set(false)
								}).
								Label("任务备注源码: " + initialTitle).
								Style(s.Width(s.Fill))
						},
					)
				})

			ui.Divider()

			// 2. Inline Subtask Tree Header + Children (reacts to taskGraph & selectedTaskID)
			ui.DynamicOn(func() string {
				return fmt.Sprintf("%p|%s", a.taskGraph.Get(), a.selectedTaskID.Get())
			}, func(_ string) {
				graph := a.taskGraph.Peek()
				if graph == nil {
					return
				}
				parent, ok := graph.ByID[taskID]
				if !ok {
					return
				}
				children := graph.Children(taskID)
				doneCount, totalCount := graph.SubtaskStats(taskID)

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text("子任务").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
							if totalCount > 0 {
								ui.Text(fmt.Sprintf("%d/%d", doneCount, totalCount)).Style(thingsPillStyle, s.TextColor(thingsBlue))
							}
						})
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

					if len(children) == 0 {
						ui.Text("暂无子任务，可在下方直接添加（每个子任务均为独立任务，点击可在右侧编辑完整属性）").
							Style(mutedSmallStyle)
					} else {
						a.renderInlineSubtaskChildren(c, graph, parent.ID, children, depth)
					}
				})
			})

			// 3. Inline Quick-Add Subtask Input (kept outside DynamicOn so typing never loses focus)
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.TextInput(newSubTitle).
					Placeholder("+ 添加子任务…").
					OnSubmit(addSub).
					Label("添加子任务: " + initialTitle).
					Style(s.Grow(1), s.MinWidth(0))
				ui.Button("添加").
					Label("提交子任务: " + initialTitle).
					OnClick(addSub).
					Style(s.Padding(4, 10), s.FontSize(12))
			})
		})
	})
}

func (a *App) renderInlineSubtaskChildren(c *ui.Context, graph *TaskGraph, parentID string, children []engine.Task, depth int) {
	selectedID := a.selectedTaskID.Peek()
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		for idx, sub := range children {
			subCopy := sub
			subID := subCopy.ID
			isDone := subCopy.Status == "done" || subCopy.Status == "canceled"
			blockers := graph.EffectiveBlockers(subID)
			isBlocked := !isDone && len(blockers) > 0
			isSelected := selectedID == subID
			subDone, subTotal := graph.SubtaskStats(subID)

			rowBg := s.Palette.Background
			if isSelected {
				rowBg = thingsRowSelectedBg
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				rowEl := ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(6, 8),
					s.Gap(6),
					s.Align(s.Center),
					s.Radius(7),
					s.Background(rowBg),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				)
				rowEl.ContextMenu(func(m *ui.Menu) {
					m.Item("在右侧属性栏编辑").OnClick(func() {
						a.selectedEventID.Set("")
						a.selectedTaskID.Set(subID)
						a.setShowInspector(true)
						a.RefreshSelection()
					})
					if a.expandedTasks.PeekHas(subID) {
						m.Item("收起子任务详情").OnClick(func() { a.expandedTasks.Delete(subID) })
					} else {
						m.Item("展开子任务备注与下级").OnClick(func() { a.expandedTasks.Add(subID) })
					}
					if isDone {
						m.Item("标记为待办").OnClick(func() { a.CompleteOrToggleTask(c, subCopy, false) })
					} else {
						m.Item("标记为已完成").OnClick(func() { a.CompleteOrToggleTask(c, subCopy, true) })
					}
					m.Separator()
					m.Item("删除任务").Danger().OnClick(func() {
						a.DeleteEntityWithUndo(c, protocol.EntityTask, subCopy.ID, subCopy.Title)
					})
				})

				rowEl.Children(func() {
					// Nested expand chevron (subtasks are first-class tasks with their own notes & sub-subtasks)
					ui.Button("").
						Label("展开任务: " + subCopy.Title).
						Tooltip("展开 / 收起该子任务的备注与下级子任务").
						OnClick(func() { a.expandedTasks.Toggle(subID) }).
						Style(s.Padding(2, 3), s.Background(s.Transparent), s.BorderWidth(0)).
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

					// Completion checkbox or hard-locked padlock button
					if isBlocked {
						bNames := make([]string, 0, len(blockers))
						for _, b := range blockers {
							bNames = append(bNames, b.Title)
						}
						ui.Button("").
							Label("完成任务: " + subCopy.Title).
							Tooltip("已锁定 · 需先完成前置: " + strings.Join(bNames, "、")).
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

					// Clickable subtask title -> selects this first-class task in the right property inspector
					titleTextColor := s.Palette.Text
					if isDone || isBlocked {
						titleTextColor = s.Palette.TextMuted
					}
					titleAttrs := []s.Attr{
						s.FontSize(13),
						s.TextColor(titleTextColor),
					}
					if isDone {
						titleAttrs = append(titleAttrs, s.Strikethrough(true))
					}
					ui.Button("").
						Label("查看子任务: " + subCopy.Title).
						Tooltip("点击在右侧属性栏查看并编辑该子任务的全部属性").
						OnClick(func() {
							a.selectedEventID.Set("")
							a.selectedTaskID.Set(subID)
							a.RefreshSelection()
						}).
						Style(
							s.Grow(1),
							s.MinWidth(0),
							s.Padding(2, 4),
							s.Background(s.Transparent),
							s.BorderWidth(0),
							s.Justify(s.Start),
						).
						Children(func() {
							ui.Row().Style(s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(subCopy.Title).Style(titleAttrs...)
								if subTotal > 0 {
									ui.Text(fmt.Sprintf("%d/%d", subDone, subTotal)).Style(thingsPillStyle, s.TextColor(thingsBlue))
								}
								if isBlocked {
									waitLabel := "等待: " + blockers[0].Title
									if len(blockers) > 1 {
										waitLabel += fmt.Sprintf(" +%d", len(blockers)-1)
									}
									ui.Text(waitLabel).Style(
										s.Padding(1, 6),
										s.Radius(8),
										s.Background(thingsBlockedPillBg),
										s.FontSize(10),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.Danger),
									)
								}
								if strings.TrimSpace(subCopy.Notes) != "" {
									ui.Icon(iconFileText).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
								}
							})
						})

					// Metadata badges (due date, priority)
					if subCopy.DueDate != nil && *subCopy.DueDate != "" {
						ui.Text(*subCopy.DueDate).Style(mutedSmallStyle)
					}
					if subCopy.Priority > 0 {
						ui.Badge("P" + fmt.Sprint(subCopy.Priority))
					}

					// Compact sibling reorder controls (especially useful when sequential mode is enabled)
					if len(children) > 1 {
						ui.Button("").
							Label("上移子任务: " + subCopy.Title).
							Tooltip("上移顺序").
							Disabled(idx == 0).
							OnClick(func() { a.MoveSubtaskSibling(c, parentID, subID, -1) }).
							Style(s.Padding(2, 4)).
							Children(func() {
								ui.Icon(iconArrowUp).Style(s.Width(11), s.Height(11))
							})
						ui.Button("").
							Label("下移子任务: " + subCopy.Title).
							Tooltip("下移顺序").
							Disabled(idx == len(children)-1).
							OnClick(func() { a.MoveSubtaskSibling(c, parentID, subID, 1) }).
							Style(s.Padding(2, 4)).
							Children(func() {
								ui.Icon(iconArrowDown).Style(s.Width(11), s.Height(11))
							})
					}
				})

				// Recursive nested expanded card for multi-level subtasks
				if depth < 4 {
					ui.Show(
						func() bool { return a.expandedTasks.Has(subID) },
						func() { a.renderInlineExpandedCard(c, subID, depth+1) },
					)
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
				return fmt.Sprintf("%p|%s", a.todayCalData.Get(), a.todayStr())
			}, func(_ string) {
				today := a.todayStr()
				cal := a.todayCalData.Peek()
				if cal == nil {
					cal = &engine.CalendarRangeResult{}
				}

				events := append([]engine.EventOccurrence(nil), cal.Events...)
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
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					for _, occ := range events {
						occCopy := occ
						elapsed := IsEventSliceElapsed(occCopy, today, nowUTC)
						rowAttrs := []s.Attr{
							s.Width(s.Fill),
							s.Padding(6, 10),
							s.Gap(8),
							s.Align(s.Center),
							s.Radius(6),
							s.Background(s.Palette.Background),
							s.BorderWidth(0, 0, 0, 3),
							s.BorderColor(thingsCoral),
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
								a.selectedTaskID.Set("")
								a.selectedEventID.Set(occCopy.EventID)
								a.RefreshAll()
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
						if IsSubEventSliceElapsed(sev, today, nowUTC) {
							ui.Row().Style(
								s.Width(s.Fill),
								s.Padding(5, 10),
								s.Gap(8),
								s.Align(s.Center),
								s.Radius(6),
								s.Background(thingsSubPastBg),
								s.BorderWidth(1),
								s.BorderStyle(s.Dashed),
								s.BorderColor(s.Palette.Border),
								s.Opacity(0.62),
							).Children(func() {
								ui.Text("订阅 · "+formatTimeWindow(sev.StartAt, sev.EndAt, sev.IsAllDay)).Style(mutedSmallStyle)
								ui.Text(sev.Title).Style(s.FontSize(12), s.Grow(1), s.TextColor(s.Palette.TextMuted))
								if sev.Location != nil && *sev.Location != "" {
									ui.Text(*sev.Location).Style(mutedSmallStyle)
								}
							})
						} else {
							ui.Row().Style(
								s.Width(s.Fill),
								s.Padding(5, 10),
								s.Gap(8),
								s.Align(s.Center),
								s.Radius(6),
								s.Background(s.Palette.Background),
								s.BorderWidth(1),
								s.BorderStyle(s.Dashed),
								s.BorderColor(thingsSubAccent),
							).Children(func() {
								ui.Text("订阅 · "+formatTimeWindow(sev.StartAt, sev.EndAt, sev.IsAllDay)).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(thingsSubAccent))
								ui.Text(sev.Title).Style(s.FontSize(12), s.Grow(1), s.TextColor(s.Palette.Text))
								if sev.Location != nil && *sev.Location != "" {
									ui.Text(*sev.Location).Style(mutedSmallStyle)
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
