package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

var (
	inspectorWrapStyle = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinWidth(0),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 0, 1),
		s.BorderColor(s.Palette.Border),
	)
	sectionHeaderStyle = s.Of(
		s.FontSize(12),
		s.FontWeight(s.Semibold),
		s.TextColor(s.Palette.TextMuted),
	)
	fieldLabelStyle = s.Of(
		s.FontSize(11),
		s.FontWeight(s.Medium),
		s.TextColor(s.Palette.TextMuted),
	)
)

func inspectorField(label string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
		ui.Text(label).Style(fieldLabelStyle)
		body()
	})
}

func statusLabel(st string) string {
	switch st {
	case "doing":
		return "进行中"
	case "done":
		return "已完成"
	case "canceled":
		return "已取消"
	default:
		return "待办"
	}
}

func statusFromLabel(lbl string) string {
	switch lbl {
	case "进行中":
		return "doing"
	case "已完成":
		return "done"
	case "已取消":
		return "canceled"
	default:
		return "todo"
	}
}

func toggleMarkdownTaskLine(src string, line int, checked bool) string {
	lines := strings.Split(src, "\n")
	if line < 1 || line > len(lines) {
		return src
	}
	target := lines[line-1]
	if checked {
		target = strings.Replace(target, "- [ ]", "- [x]", 1)
		target = strings.Replace(target, "* [ ]", "* [x]", 1)
	} else {
		target = strings.Replace(target, "- [x]", "- [ ]", 1)
		target = strings.Replace(target, "- [X]", "- [ ]", 1)
		target = strings.Replace(target, "* [x]", "* [ ]", 1)
		target = strings.Replace(target, "* [X]", "* [ ]", 1)
	}
	lines[line-1] = target
	return strings.Join(lines, "\n")
}

func (a *App) inspectorPane() {
	c := ui.Current()
	compact := isCompactViewportPeek(c)

	wrapStyle := s.Of(inspectorWrapStyle)
	if compact {
		wrapStyle = s.Of(inspectorWrapStyle, s.BorderWidth(0), s.Background(s.Palette.Background))
	}

	ui.Column().Label("属性详情面板").Style(wrapStyle).Children(func() {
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
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(6, 14),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Text("详情抽屉").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				ui.Button("").
					Label("隐藏详情栏").
					Tooltip("收起右侧详情抽屉 (Esc / ⌘\\)").
					OnClick(func() { a.CloseInspectorDrawer(c) }).
					Style(s.Padding(4, 6)).
					Children(func() {
						ui.Icon(iconPanelRight).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					})
			})
		}
		a.inspectorBreadcrumbBar(c)
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(func() string {
				lid := a.selectedListID.Get()
				sl := a.selectedList.Get()
				tid := a.selectedTaskID.Get()
				eid := a.selectedEventID.Get()
				st := a.selectedTask.Get()
				ev := a.selectedEvent.Get()
				g := a.taskGraph.Get()
				wpCount := len(a.workdayProfiles.Get())
				stackLen := len(a.inspectorStack.Get())
				return fmt.Sprintf("l=%s(%p)|t=%s(%p)|e=%s(%p)|g=%p|wp=%d|st=%d", lid, sl, tid, st, eid, ev, g, wpCount, stackLen)
			}, func(_ string) {
				if l := a.selectedList.Peek(); l != nil {
					a.projectInspector(c, *l)
					return
				}
				if t := a.selectedTask.Peek(); t != nil {
					a.taskInspector(c, *t)
					return
				}
				if ev := a.selectedEvent.Peek(); ev != nil {
					a.eventInspector(c, *ev)
					return
				}
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(20), s.Gap(8)).Children(func() {
					ui.Text("未选中事项").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
					ui.Text("点击项目标题、任意任务、子任务或日程以在抽屉中查看与编辑完整属性；按 Esc 可快速收起抽屉").
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
				})
			})
		})
	})
}

func (a *App) taskInspector(c *ui.Context, t engine.Task) {
	graph := a.taskGraph.Peek()
	parentTask := a.selectedTaskParent.Peek()
	prereqEntries := a.selectedTaskPrereqs.Peek()
	dependentEntries := a.selectedTaskDependents.Peek()
	blockers := a.selectedTaskBlockers.Peek()
	isDone := t.Status == "done" || t.Status == "canceled"

	titleSig := ui.NewSignal(t.Title)
	statusSig := ui.NewSignal(statusLabel(t.Status))
	prioSig := ui.NewSignal(priorityLabel(t.Priority))
	seqSig := ui.NewSignal(t.SequentialSubtasks())

	// List options mapping
	allLists := a.lists.Peek()
	listNames := []string{"收件箱"}
	listNameToID := map[string]*string{"收件箱": nil}
	curListName := "收件箱"
	for _, l := range allLists {
		listNames = append(listNames, l.Title)
		lid := l.ID
		listNameToID[l.Title] = &lid
		if t.ListID != nil && *t.ListID == l.ID {
			curListName = l.Title
		}
	}
	listSig := ui.NewSignal(curListName)

	dueStr := ""
	if t.DueDate != nil {
		dueStr = *t.DueDate
	}
	dueSig := ui.NewSignal(dueStr)
	dueTimeStr := ""
	if t.DueTime != nil {
		dueTimeStr = *t.DueTime
	}
	dueTimeSig := ui.NewSignal(dueTimeStr)

	duePopOpen := ui.NewSignal(false)
	dueCalSig := ui.NewSignal(a.nowFn())
	var duePopBtn ui.Element

	tbDateSig := ui.NewSignal(a.todayStr())
	tbStartSig := ui.NewSignal("14:00")
	tbEndSig := ui.NewSignal("15:00")

	// Live-Rendering Markdown Notes editor state (auto-saves silently to SQLite)
	notesDoc := richtext.NewDocument(richtext.ParseMarkdown(t.Notes))
	notesSourceMode := ui.NewSignal(false)
	notesRawSig := ui.NewSignal(t.Notes)
	lastSavedNotes := t.Notes
	saveNotesQuiet := func(md string) {
		if md == lastSavedNotes {
			return
		}
		lastSavedNotes = md
		if err := a.eng.UpdateTaskFields(t.ID, map[string]any{"notes": md}); err != nil {
			c.Toast("保存备注失败: " + err.Error())
			return
		}
		if g := a.taskGraph.Peek(); g != nil {
			if cur, ok := g.ByID[t.ID]; ok {
				cur.Notes = md
				g.ByID[t.ID] = cur
			}
		}
		if n, err := a.eng.PendingDeltaCount(); err == nil {
			a.pendingCount.Set(n)
		}
	}

	firstRawNotes := true
	ui.Watch(notesRawSig.Get, func(md, _ string) {
		if firstRawNotes {
			firstRawNotes = false
			return
		}
		if notesSourceMode.Peek() {
			saveNotesQuiet(md)
		}
	})

	// Quick-add direct subtask state inside Inspector Drawer
	newSubSig := ui.NewSignal("")
	addDrawerSubtask := func() {
		raw := strings.TrimSpace(newSubSig.Peek())
		if raw == "" {
			return
		}
		if _, err := a.AddSubtask(c, t.ID, raw); err == nil {
			newSubSig.Set("")
		}
	}

	// Eligible explicit prerequisites for dropdown (strictly same-scope)
	eligible := graph.EligiblePrerequisites(t.ID)
	isSubtask := t.ParentID != nil && *t.ParentID != ""
	depPlaceholder := "选择同清单/项目内的前置任务…"
	depScopeHint := "仅支持同一清单/项目内的其他父任务"
	if isSubtask {
		depPlaceholder = "选择同父任务下的前置子任务…"
		depScopeHint = "仅支持同一个父任务下的其他子任务"
	}
	depLabels := []string{depPlaceholder}
	depLabelToID := map[string]string{}
	titleCounts := map[string]int{}
	for _, cand := range eligible {
		titleCounts[cand.Title]++
	}
	for _, cand := range eligible {
		lbl := cand.Title
		if titleCounts[cand.Title] > 1 {
			shortID := cand.ID
			if len(shortID) > 6 {
				shortID = shortID[:6]
			}
			lbl = fmt.Sprintf("%s (%s)", cand.Title, shortID)
		}
		depLabels = append(depLabels, lbl)
		depLabelToID[lbl] = cand.ID
	}
	addDepSig := ui.NewSignal(depPlaceholder)

	// Watch select dropdown changes cleanly (skip initial mount)
	firstSt := true
	revertingSt := false
	ui.Watch(statusSig.Get, func(lbl, prev string) {
		if firstSt {
			firstSt = false
			return
		}
		if revertingSt {
			return
		}
		st := statusFromLabel(lbl)
		if st == "done" {
			if !a.CompleteOrToggleTask(c, t, true) {
				revertingSt = true
				statusSig.Set(prev)
				revertingSt = false
			}
		} else {
			_ = a.eng.UpdateTaskFields(t.ID, map[string]any{"status": st, "completed_at": nil})
			a.RefreshAll()
		}
	})

	firstPr := true
	ui.Watch(prioSig.Get, func(lbl, _ string) {
		if firstPr {
			firstPr = false
			return
		}
		_ = a.eng.UpdateTaskFields(t.ID, map[string]any{"priority": priorityFromLabel(lbl)})
		a.RefreshAll()
	})

	firstLs := true
	ui.Watch(listSig.Get, func(lbl, _ string) {
		if firstLs {
			firstLs = false
			return
		}
		lid := listNameToID[lbl]
		var val any
		if lid != nil {
			val = *lid
		}
		_ = a.eng.UpdateTaskFields(t.ID, map[string]any{"list_id": val})
		a.RefreshAll()
	})

	firstSeq := true
	ui.Watch(seqSig.Get, func(on, _ bool) {
		if firstSeq {
			firstSeq = false
			return
		}
		if err := a.eng.SetTaskSequential(t.ID, on); err != nil {
			c.Toast("更新顺序模式失败: " + err.Error())
			return
		}
		a.RefreshAll()
	})

	saveBasics := func() {
		md := notesDoc.Text().Markdown()
		if notesSourceMode.Peek() {
			md = notesRawSig.Peek()
		}
		lastSavedNotes = md
		fields := map[string]any{
			"title": strings.TrimSpace(titleSig.Peek()),
			"notes": md,
		}
		if d := strings.TrimSpace(dueSig.Peek()); d != "" {
			fields["due_date"] = d
		} else {
			fields["due_date"] = nil
		}
		if tm := strings.TrimSpace(dueTimeSig.Peek()); tm != "" {
			fields["due_time"] = tm
		} else {
			fields["due_time"] = nil
		}
		if err := a.eng.UpdateTaskFields(t.ID, fields); err != nil {
			c.Toast("保存失败: " + err.Error())
			return
		}
		a.RefreshAll()
		c.Toast("已保存任务修改")
	}

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(14), s.Gap(12)).Children(func() {
			// Header & Actions (wraps gracefully on narrow widths)
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
				headerTitle := "任务属性"
				if parentTask != nil {
					headerTitle = "子任务属性"
				}
				ui.Text(headerTitle).Style(s.FontSize(14), s.FontWeight(s.Bold))
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.PrimaryButton("保存").OnClick(saveBasics)
					ui.Button("").Label("删除当前任务").Tooltip("删除任务").OnClick(func() {
						a.showDeleteConfirm.Set(true)
					}).Children(func() {
						ui.Icon(iconTrash).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Danger))
					})
				})
			})

			// Hard-Blocked Warning Banner
			if !isDone && len(blockers) > 0 {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					s.Gap(6),
					s.Radius(8),
					s.Background(thingsBlockedPillBg),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Danger),
				).Children(func() {
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						ui.Icon(iconLock).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.Danger))
						ui.Text("当前已锁定 · 需先完成前置任务").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Danger))
					})
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						for _, b := range blockers {
							bCopy := b
							ui.Button("前往: " + bCopy.Title).
								Label("跳转阻塞前置: " + bCopy.Title).
								OnClick(func() { a.FocusTask(bCopy.ID) }).
								Style(s.Padding(2, 8), s.FontSize(11))
						}
					})
				})
			}

			// Responsive vertical-label property fields (never clips even at 260px!)
			inspectorField("标题", func() {
				ui.TextInput(titleSig).Placeholder("任务标题").OnSubmit(saveBasics).Label("详情任务标题").Style(s.Width(s.Fill))
			})

			// Live-Rendering Markdown Notes section (auto-saved)
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text("备注 (Markdown)").Style(fieldLabelStyle)
					ui.Button(func() string {
						if notesSourceMode.Get() {
							return "预览"
						}
						return "源码"
					}).
						Label("切换详情备注模式: "+t.Title).
						OnClick(func() {
							if !notesSourceMode.Peek() {
								notesRawSig.Set(notesDoc.Text().Markdown())
								notesSourceMode.Set(true)
							} else {
								md := notesRawSig.Peek()
								notesDoc.SetText(richtext.ParseMarkdown(md))
								saveNotesQuiet(md)
								notesSourceMode.Set(false)
							}
						}).
						Style(s.Padding(1, 6), s.FontSize(11), s.Background(s.Transparent), s.BorderWidth(0), s.TextColor(s.Palette.TextMuted))
				})
				ui.Show(
					notesSourceMode,
					func() {
						ui.TextArea(notesRawSig).
							Placeholder("使用 Markdown 记录备注、清单与链接…").
							Label("详情备注源码: "+t.Title).
							Style(s.Width(s.Fill), s.MinHeight(88), s.Background(s.Palette.Background))
					},
					func() {
						richtext.Editor(notesDoc, richtext.EditorOptions{
							Label:       "详情任务备注: " + t.Title,
							Placeholder: "添加备注（输入 # 标题、**加粗**、- 列表实时渲染，自动保存）…",
							FontSize:    13,
							OnChange: func() {
								md := notesDoc.Text().Markdown()
								notesRawSig.Set(md)
								saveNotesQuiet(md)
							},
						}).Style(
							s.Width(s.Fill),
							s.Height(112),
							s.Background(s.Palette.Background),
						)
					},
				)
			})

			// Direct Subtasks section (right below Notes for instant access & drag-to-promote!)
			directSubs := graph.Children(t.ID)
			subDone, subTotal := graph.SubtaskStats(t.ID)
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text("子任务").Style(sectionHeaderStyle)
					if subTotal > 0 {
						ui.Text(fmt.Sprintf("%d/%d", subDone, subTotal)).Style(mutedSmallStyle)
					}
				})
				if len(directSubs) > 0 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						for _, sub := range directSubs {
							a.renderMinimalSubtaskRow(c, graph, sub, true)
						}
					})
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.TextInput(newSubSig).
						Placeholder("+ 添加子任务，按 Enter 创建…").
						OnSubmit(addDrawerSubtask).
						Label("详情添加子任务: "+t.Title).
						Style(s.Grow(1), s.MinWidth(0))
					ui.Button("添加").
						Label("确认详情添加子任务: "+t.Title).
						OnClick(addDrawerSubtask).
						Style(s.Padding(4, 10), s.FontSize(12))
				})
				a.renderParentCompletePromptBar(c, t.ID, 0)
			})

			ui.Divider()

			inspectorField("状态", func() {
				ui.Select(statusSig, []string{"待办", "进行中", "已完成", "已取消"}).Label("详情任务状态").Style(s.Width(s.Fill))
			})

			inspectorField("优先级", func() {
				ui.Select(prioSig, []string{"无", "低", "中", "高"}).Label("详情优先级").Style(s.Width(s.Fill))
			})

			inspectorField("所属清单", func() {
				ui.Select(listSig, listNames).Label("详情所属清单").Style(s.Width(s.Fill))
			})

			inspectorField("截止日期", func() {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.TextInput(dueSig).Placeholder("YYYY-MM-DD").OnSubmit(saveBasics).Label("详情截止日期").Style(s.Grow(1), s.MinWidth(110))
					duePopBtn = ui.Button("日历").OnClick(func() { duePopOpen.Set(!duePopOpen.Peek()) })
					ui.Popover(duePopBtn, duePopOpen, func(ui.Element) {
						ui.Column().Style(s.Padding(6)).Children(func() {
							ui.Calendar(dueCalSig).Browse().OnChoose(func(day time.Time) {
								dueSig.Set(day.Format("2006-01-02"))
								duePopOpen.Set(false)
								saveBasics()
							})
						})
					})
				})
			})

			inspectorField("截止时刻", func() {
				ui.TextInput(dueTimeSig).Placeholder("HH:mm").OnSubmit(saveBasics).Label("详情截止时刻").Style(s.Width(s.Fill))
			})

			inspectorField("今日计划", func() {
				today := a.todayStr()
				if t.StartDate != nil && *t.StartDate == today {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text("已加入今天 ("+*t.StartDate+")").Style(s.FontSize(12), s.TextColor(thingsGold), s.FontWeight(s.Semibold))
						ui.Button("移出今日").OnClick(func() { a.RemoveTaskFromTodayWithToast(c, t) }).Style(s.FontSize(11), s.Padding(2, 8))
					})
				} else {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
						lbl := "未加入今日"
						if t.StartDate != nil && *t.StartDate != "" {
							lbl = "计划: " + *t.StartDate
						}
						ui.Text(lbl).Style(mutedSmallStyle)
						ui.Button("加入今日").OnClick(func() { a.AddTaskToTodayWithToast(c, t) }).Style(s.FontSize(11), s.Padding(2, 8))
					})
				}
			})

			ui.Divider()

			// Dependencies & Execution Order section
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(iconLink).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
					ui.Text("前置依赖与执行顺序").Style(sectionHeaderStyle)
				})

				ui.Switch(seqSig, "子任务按顺序执行 (1→2→3)").Label("详情按顺序执行")

				// Direct Prerequisites
				ui.Text("需先完成（前置任务）").Style(fieldLabelStyle)
				if len(prereqEntries) == 0 {
					ui.Text("暂无前置任务，可直接执行").Style(mutedSmallStyle)
				} else {
					for _, entry := range prereqEntries {
						eCopy := entry
						statusMark := "⏳ "
						if eCopy.Resolved {
							statusMark = "✓ "
						}
						ui.Row().Style(
							s.Width(s.Fill),
							s.Wrap(true),
							s.Justify(s.SpaceBetween),
							s.Align(s.Center),
							s.Gap(6),
							s.Padding(6, 8),
							s.Radius(6),
							s.Background(s.Palette.Background),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						).Children(func() {
							ui.Button(statusMark + eCopy.Task.Title).
								Label("查看前置: " + eCopy.Task.Title).
								OnClick(func() { a.FocusTask(eCopy.Task.ID) }).
								Style(
									s.Grow(1),
									s.MinWidth(0),
									s.Padding(2, 4),
									s.Background(s.Transparent),
									s.BorderWidth(0),
									s.Justify(s.Start),
									s.FontSize(12),
								)
							if eCopy.IsSequential {
								ui.Text("顺序前置").Style(thingsPillStyle, s.Background(thingsWarnPillBg), s.TextColor(s.Palette.Warning))
							} else {
								ui.Button("移除").
									Label("移除前置: " + eCopy.Task.Title).
									OnClick(func() {
										if err := a.eng.RemoveTaskDependency(t.ID, eCopy.Task.ID); err != nil {
											c.Toast("移除前置失败: " + err.Error())
											return
										}
										a.RefreshAll()
									}).
									Style(s.FontSize(11), s.Padding(2, 6))
							}
						})
					}
				}

				// Add explicit prerequisite
				if len(eligible) > 0 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.Select(addDepSig, depLabels).Label("选择前置任务").Style(s.Width(s.Fill))
						ui.Button("+ 添加前置任务").
							Label("添加前置依赖").
							OnClick(func() {
								chosen := addDepSig.Peek()
								depID, ok := depLabelToID[chosen]
								if !ok || depID == "" {
									c.Toast("请先选择一个前置任务")
									return
								}
								if _, err := a.eng.AddTaskDependency(t.ID, depID); err != nil {
									c.Toast("添加前置失败: " + err.Error())
									return
								}
								addDepSig.Set(depPlaceholder)
								a.RefreshAll()
								c.Toast("已添加前置依赖")
							}).
							Style(s.Width(s.Fill))
					})
				}
				ui.Text(depScopeHint).Style(mutedSmallStyle)

				// Dependents waiting on this task
				if len(dependentEntries) > 0 {
					ui.Text("等待此任务的后续任务").Style(fieldLabelStyle)
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						for _, dep := range dependentEntries {
							dCopy := dep
							tag := dCopy.Task.Title
							if dCopy.IsSequential {
								tag += " (顺序)"
							}
							ui.Button("→ " + tag).
								Label("查看后续: " + dCopy.Task.Title).
								OnClick(func() { a.FocusTask(dCopy.Task.ID) }).
								Style(s.Padding(2, 8), s.FontSize(11))
						}
					})
				}
			})

			ui.Divider()

			// Recurrence section (extensible, workday-aware, narrow-width responsive)
			a.taskRecurrenceSection(c, t, dueSig)

			ui.Divider()

			// Tags section
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text("标签").Style(sectionHeaderStyle)
				allTags := a.tags.Peek()
				if len(allTags) == 0 {
					ui.Text("暂无标签，可在左侧边栏「+ 新建标签」").Style(mutedSmallStyle)
				} else {
					activeMap := map[string]bool{}
					for _, tg := range a.selectedTaskTags.Peek() {
						activeMap[tg.ID] = true
					}
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						for _, tg := range allTags {
							tagCopy := tg
							onSig := ui.NewSignal(activeMap[tagCopy.ID])
							firstTag := true
							ui.Watch(onSig.Get, func(on, _ bool) {
								if firstTag {
									firstTag = false
									return
								}
								if on {
									_, _ = a.eng.AddTaskTag(t.ID, tagCopy.ID)
								} else {
									_ = a.eng.RemoveTaskTag(t.ID, tagCopy.ID)
								}
								a.RefreshAll()
							})
							ui.Toggle(onSig, "#"+tagCopy.Name)
						}
					})
				}
			})

			ui.Divider()

			// Time-Blocks linked to this Task (responsive multi-line layout, zero narrow overflow)
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text("关联时间块 (Time-Block)").Style(sectionHeaderStyle)
				for _, tb := range a.selectedTaskBlocks.Peek() {
					tbCopy := tb
					datePart := tbCopy.StartAt
					if len(datePart) >= 10 {
						datePart = datePart[:10]
					}
					ui.Row().Style(
						s.Width(s.Fill),
						s.Wrap(true),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Gap(6),
						s.Padding(6, 8),
						s.Radius(6),
						s.Background(s.Palette.Background),
					).Children(func() {
						ui.Text(fmt.Sprintf("%s  %s", datePart, formatTimeWindow(tbCopy.StartAt, tbCopy.EndAt, false))).Style(s.FontSize(12))
						ui.Button("移除").OnClick(func() {
							_ = a.eng.DeleteEntity(protocol.EntityTimeBlock, tbCopy.ID)
							a.RefreshAll()
						}).Style(s.FontSize(11), s.Padding(2, 6))
					})
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.TextInput(tbDateSig).Placeholder("YYYY-MM-DD").Label("时间块日期").Style(s.Width(s.Fill))
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.TextInput(tbStartSig).Placeholder("14:00").Label("开始时刻").Style(s.Grow(1), s.MinWidth(60))
						ui.Text("–").Style(mutedSmallStyle)
						ui.TextInput(tbEndSig).Placeholder("15:00").Label("结束时刻").Style(s.Grow(1), s.MinWidth(60))
						ui.Button("排期").OnClick(func() {
							d := strings.TrimSpace(tbDateSig.Peek())
							sTm := strings.TrimSpace(tbStartSig.Peek())
							eTm := strings.TrimSpace(tbEndSig.Peek())
							if d == "" || sTm == "" || eTm == "" {
								return
							}
							if _, err := a.eng.CreateTimeBlock(engine.TimeBlock{
								TaskID:  t.ID,
								StartAt: d + "T" + sTm + ":00Z",
								EndAt:   d + "T" + eTm + ":00Z",
							}); err != nil {
								c.Toast("创建时间块失败: " + err.Error())
								return
							}
							a.RefreshAll()
							c.Toast("已添加时间块")
						})
					})
				})
			})

			// Attachments & Third-Party Extension Fields (excluding internal astraia.sequential)
			atts := a.selectedTaskAttachments.Peek()
			if len(atts) > 0 {
				ui.Divider()
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text("附件").Style(sectionHeaderStyle)
					for _, att := range atts {
						ui.Text(fmt.Sprintf("%s (%d B)", att.FileName, att.SizeBytes)).Style(mutedSmallStyle)
					}
				})
			}

			var extraExtKeys []string
			for k := range t.Ext {
				if k == engine.ExtKeySequentialSubtasks || k == engine.ExtKeyRecurrence {
					continue
				}
				extraExtKeys = append(extraExtKeys, k)
			}
			if len(extraExtKeys) > 0 {
				ui.Divider()
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text("扩展字段 (ext.* 原样透传)").Style(sectionHeaderStyle)
					for _, k := range extraExtKeys {
						ui.Text(fmt.Sprintf("%s = %s", k, string(t.Ext[k]))).Style(mutedSmallStyle)
					}
				})
			}
		})
	})

	// Delete confirmation AlertDialog (with Undo toast after confirm)
	ui.AlertDialog(a.showDeleteConfirm, "确认删除该任务？", "将通过同步墓碑 (_deleted: true) 标记删除，可在提示栏点击撤销。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "删除", Destructive: true, OnClick: func() {
			a.DeleteEntityWithUndo(c, protocol.EntityTask, t.ID, t.Title)
		}},
	)
}

var (
	rruleDayCodes  = [7]string{"MO", "TU", "WE", "TH", "FR", "SA", "SU"}
	rruleDayLabels = [7]string{"一", "二", "三", "四", "五", "六", "日"}
)

func holidayPolicyLabel(p string) string {
	switch p {
	case "skip_offday":
		return "跳过非工作日"
	case "next_workday":
		return "遇休顺延至下一工作日"
	case "prev_workday":
		return "遇休提前至上一工作日"
	case "only_offday":
		return "仅非工作日触发"
	default:
		return "忽略节假日"
	}
}

func holidayPolicyFromLabel(lbl string) string {
	switch lbl {
	case "跳过非工作日":
		return "skip_offday"
	case "遇休顺延至下一工作日":
		return "next_workday"
	case "遇休提前至上一工作日":
		return "prev_workday"
	case "仅非工作日触发":
		return "only_offday"
	default:
		return ""
	}
}

func endTypeLabel(et string) string {
	switch et {
	case "count":
		return "重复次数"
	case "until":
		return "截止日期"
	default:
		return "永不结束"
	}
}

func endTypeFromLabel(lbl string) string {
	switch lbl {
	case "重复次数":
		return "count"
	case "截止日期":
		return "until"
	default:
		return "never"
	}
}

func rruleWeekdayCodeForTime(d time.Time) string {
	switch d.Weekday() {
	case time.Monday:
		return "MO"
	case time.Tuesday:
		return "TU"
	case time.Wednesday:
		return "WE"
	case time.Thursday:
		return "TH"
	case time.Friday:
		return "FR"
	case time.Saturday:
		return "SA"
	default:
		return "SU"
	}
}

func (a *App) taskRecurrenceSection(c *ui.Context, t engine.Task, dueSig *ui.Signal[string]) {
	isRecurring := t.SeriesID != nil && *t.SeriesID != ""

	var tmpl *engine.Task
	if isRecurring {
		if loaded, err := a.eng.GetTask(*t.SeriesID); err == nil && !loaded.Deleted {
			tmpl = &loaded
		}
	}

	// Derive initial UI state from existing template + policy (or sensible defaults)
	initCadence := "每周"
	initInterval := "1"
	initMode := "按计划日期"
	initMonthlySub := "按日期"
	initHolidayPol := "忽略节假日"
	initEndType := "永不结束"
	initEndCount := "10"
	initEndUntil := ""
	initProfileID := ""
	var initWeekDays [7]bool

	var curPol *engine.RecurrencePolicy
	if tmpl != nil {
		curPol = tmpl.RecurrencePolicy()
	}
	if curPol == nil {
		curPol = t.RecurrencePolicy()
	}
	if curPol != nil {
		initProfileID = curPol.ProfileID
		initHolidayPol = holidayPolicyLabel(curPol.HolidayPolicy)
		initEndType = endTypeLabel(curPol.EndType)
		if curPol.EndCount > 0 {
			initEndCount = strconv.Itoa(curPol.EndCount)
		}
		initEndUntil = curPol.EndUntil
	}

	if tmpl != nil && tmpl.RRuleMode != nil && strings.EqualFold(*tmpl.RRuleMode, "COMPLETION") {
		initMode = "按完成日期"
	}
	if tmpl != nil && tmpl.RRule != nil && *tmpl.RRule != "" {
		rawRule := strings.TrimPrefix(strings.TrimSpace(*tmpl.RRule), "RRULE:")
		freq := ""
		byDay := ""
		byMonthDay := ""
		for _, part := range strings.Split(rawRule, ";") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) != 2 {
				continue
			}
			k := strings.ToUpper(kv[0])
			v := strings.ToUpper(kv[1])
			switch k {
			case "FREQ":
				freq = v
			case "INTERVAL":
				if n, err := strconv.Atoi(v); err == nil && n >= 1 {
					initInterval = strconv.Itoa(n)
				}
			case "BYDAY":
				byDay = v
			case "BYMONTHDAY":
				byMonthDay = v
			}
		}
		switch {
		case curPol != nil && curPol.MonthlySpecial == "first_workday":
			initCadence = "每月首个工作日"
		case curPol != nil && curPol.MonthlySpecial == "last_workday":
			initCadence = "每月最后一个工作日"
		case freq == "DAILY" && curPol != nil && curPol.HolidayPolicy == "skip_offday":
			initCadence = "每个工作日"
		case freq == "DAILY" && curPol != nil && curPol.HolidayPolicy == "only_offday":
			initCadence = "每个休息日"
		case freq == "DAILY":
			initCadence = "每天"
		case freq == "WEEKLY":
			initCadence = "每周"
			for _, tok := range strings.Split(byDay, ",") {
				for idx, code := range rruleDayCodes {
					if tok == code {
						initWeekDays[idx] = true
					}
				}
			}
		case freq == "MONTHLY":
			initCadence = "每月"
			if byMonthDay == "-1" {
				initMonthlySub = "月末最后一天"
			} else if byDay != "" {
				initMonthlySub = "按星期第N周"
			}
		case freq == "YEARLY":
			initCadence = "每年"
		}
	}

	// Build workday profile options
	profiles := a.workdayProfiles.Peek()
	profileOptions := []string{"默认工作日历"}
	profileLabelToID := map[string]string{"默认工作日历": ""}
	initProfileLabel := "默认工作日历"
	for _, p := range profiles {
		lbl := p.Name
		if p.IsDefault {
			lbl += " (默认)"
		}
		profileOptions = append(profileOptions, lbl)
		profileLabelToID[lbl] = p.ID
		if initProfileID != "" && p.ID == initProfileID {
			initProfileLabel = lbl
		}
	}

	cadenceSig := ui.NewSignal(initCadence)
	intervalSig := ui.NewSignal(initInterval)
	modeSig := ui.NewSignal(initMode)
	monthlySubSig := ui.NewSignal(initMonthlySub)
	profileSig := ui.NewSignal(initProfileLabel)
	holidayPolSig := ui.NewSignal(initHolidayPol)
	endTypeSig := ui.NewSignal(initEndType)
	endCountSig := ui.NewSignal(initEndCount)
	endUntilSig := ui.NewSignal(initEndUntil)
	var wdSigs [7]*ui.Signal[bool]
	for i := 0; i < 7; i++ {
		wdSigs[i] = ui.NewSignal(initWeekDays[i])
	}
	wdRev := ui.NewSignal(0)

	cadenceIsWorkdayNative := func(cad string) bool {
		return cad == "每个工作日" || cad == "每个休息日" || cad == "每月首个工作日" || cad == "每月最后一个工作日"
	}

	buildRule := func() (string, string, *engine.RecurrencePolicy, string) {
		cad := cadenceSig.Peek()
		interval, err := strconv.Atoi(strings.TrimSpace(intervalSig.Peek()))
		if err != nil || interval < 1 {
			interval = 1
		}
		mode := "SCHEDULE"
		if modeSig.Peek() == "按完成日期" {
			mode = "COMPLETION"
		}
		startDate := strings.TrimSpace(dueSig.Peek())
		if startDate == "" {
			startDate = a.todayStr()
		}

		pol := engine.RecurrencePolicy{
			ProfileID: profileLabelToID[profileSig.Peek()],
			EndType:   endTypeFromLabel(endTypeSig.Peek()),
		}
		if pol.EndType == "count" {
			if n, nErr := strconv.Atoi(strings.TrimSpace(endCountSig.Peek())); nErr == nil && n >= 1 {
				pol.EndCount = n
			}
		} else if pol.EndType == "until" {
			pol.EndUntil = strings.TrimSpace(endUntilSig.Peek())
		}

		var rruleStr string
		switch cad {
		case "每天":
			rruleStr = fmt.Sprintf("FREQ=DAILY;INTERVAL=%d", interval)
			pol.HolidayPolicy = holidayPolicyFromLabel(holidayPolSig.Peek())
		case "每个工作日":
			rruleStr = fmt.Sprintf("FREQ=DAILY;INTERVAL=%d", interval)
			pol.HolidayPolicy = "skip_offday"
		case "每个休息日":
			rruleStr = fmt.Sprintf("FREQ=DAILY;INTERVAL=%d", interval)
			pol.HolidayPolicy = "only_offday"
		case "每周":
			var days []string
			for i := 0; i < 7; i++ {
				if wdSigs[i].Peek() {
					days = append(days, rruleDayCodes[i])
				}
			}
			rruleStr = fmt.Sprintf("FREQ=WEEKLY;INTERVAL=%d", interval)
			if len(days) > 0 {
				rruleStr += ";BYDAY=" + strings.Join(days, ",")
			}
			pol.HolidayPolicy = holidayPolicyFromLabel(holidayPolSig.Peek())
		case "每月":
			switch monthlySubSig.Peek() {
			case "月末最后一天":
				rruleStr = fmt.Sprintf("FREQ=MONTHLY;INTERVAL=%d;BYMONTHDAY=-1", interval)
			case "按星期第N周":
				refDay, pErr := time.Parse("2006-01-02", startDate)
				if pErr != nil {
					refDay = a.nowFn()
				}
				nth := (refDay.Day()-1)/7 + 1
				rruleStr = fmt.Sprintf("FREQ=MONTHLY;INTERVAL=%d;BYDAY=%d%s", interval, nth, rruleWeekdayCodeForTime(refDay))
			default:
				rruleStr = fmt.Sprintf("FREQ=MONTHLY;INTERVAL=%d", interval)
			}
			pol.HolidayPolicy = holidayPolicyFromLabel(holidayPolSig.Peek())
		case "每月首个工作日":
			rruleStr = fmt.Sprintf("FREQ=MONTHLY;INTERVAL=%d", interval)
			pol.MonthlySpecial = "first_workday"
		case "每月最后一个工作日":
			rruleStr = fmt.Sprintf("FREQ=MONTHLY;INTERVAL=%d", interval)
			pol.MonthlySpecial = "last_workday"
		case "每年":
			rruleStr = fmt.Sprintf("FREQ=YEARLY;INTERVAL=%d", interval)
			pol.HolidayPolicy = holidayPolicyFromLabel(holidayPolSig.Peek())
		default:
			rruleStr = fmt.Sprintf("FREQ=WEEKLY;INTERVAL=%d", interval)
		}

		var polPtr *engine.RecurrencePolicy
		if pol.ProfileID != "" || pol.HolidayPolicy != "" || pol.MonthlySpecial != "" || (pol.EndType != "" && pol.EndType != "never") {
			polPtr = &pol
		}
		return rruleStr, mode, polPtr, startDate
	}

	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text("周期重复").Style(sectionHeaderStyle)
				if isRecurring {
					occ := ""
					if t.OccurrenceKey != nil {
						occ = *t.OccurrenceKey
					}
					ui.Text("已启用 · " + occ).Style(thingsPillStyle, s.TextColor(thingsBlue))
				}
			})
			ui.Button("管理工作日历").
				Label("管理工作日历").
				OnClick(func() { a.OpenSettings(4) }).
				Style(s.Padding(2, 7), s.FontSize(11))
		})

		if t.ParentID != nil && *t.ParentID != "" {
			ui.Text("子任务开启重复后将保留在原父任务下，完成当期后下一期仍在同一父任务内").Style(mutedSmallStyle)
		}

		inspectorField("重复频率", func() {
			ui.Select(cadenceSig, []string{
				"每天", "每周", "每月", "每年",
				"每个工作日", "每个休息日", "每月首个工作日", "每月最后一个工作日",
			}).Label("重复频率").Style(s.Width(s.Fill))
		})

		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text("每").Style(mutedSmallStyle)
			ui.TextInput(intervalSig).Placeholder("1").Label("重复间隔").Style(s.Width(48))
			ui.Text(func() string {
				switch cadenceSig.Get() {
				case "每天":
					return "天"
				case "每周":
					return "周"
				case "每月", "每月首个工作日", "每月最后一个工作日":
					return "月"
				case "每年":
					return "年"
				case "每个工作日":
					return "天(仅工作日)"
				case "每个休息日":
					return "天(仅休息日)"
				default:
					return "次"
				}
			}).Style(mutedSmallStyle)
			ui.Select(modeSig, []string{"按计划日期", "按完成日期"}).Label("重复模式").Style(s.Grow(1), s.MinWidth(100))
		})

		// Weekly weekday multi-select chips
		ui.Show(func() bool { return cadenceSig.Get() == "每周" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Children(func() {
				for i := 0; i < 7; i++ {
					idx := i
					ws := wdSigs[idx]
					ui.Button("周" + rruleDayLabels[idx]).
						Label("重复星期: 周" + rruleDayLabels[idx]).
						OnClick(func() {
							ws.Set(!ws.Peek())
							wdRev.Set(wdRev.Peek() + 1)
						}).
						Style(
							s.Padding(3, 7),
							s.Radius(6),
							s.FontSize(11),
							s.When(ws, s.Of(s.Background(thingsRowSelectedBg), s.TextColor(thingsBlue), s.FontWeight(s.Semibold))),
						)
				}
			})
		})

		// Monthly sub-rule selector
		ui.Show(func() bool { return cadenceSig.Get() == "每月" }, func() {
			inspectorField("每月方式", func() {
				ui.Select(monthlySubSig, []string{"按日期", "月末最后一天", "按星期第N周"}).Label("每月规则").Style(s.Width(s.Fill))
			})
		})

		// Workday Profile selector
		inspectorField("工作日历方案", func() {
			ui.Select(profileSig, profileOptions).Label("工作日历方案").Style(s.Width(s.Fill))
		})

		// Holiday Collision Policy (shown for standard cadences)
		ui.Show(func() bool { return !cadenceIsWorkdayNative(cadenceSig.Get()) }, func() {
			inspectorField("遇节假日 / 休息日策略", func() {
				ui.Select(holidayPolSig, []string{
					"忽略节假日", "跳过非工作日", "遇休顺延至下一工作日", "遇休提前至上一工作日", "仅非工作日触发",
				}).Label("节假日策略").Style(s.Width(s.Fill))
			})
		})

		// End condition
		inspectorField("结束条件", func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Select(endTypeSig, []string{"永不结束", "重复次数", "截止日期"}).Label("重复结束条件").Style(s.Width(s.Fill))
				ui.Show(func() bool { return endTypeSig.Get() == "重复次数" }, func() {
					ui.TextInput(endCountSig).Placeholder("总次数（如 10）").Label("重复总次数").Style(s.Width(s.Fill))
				})
				ui.Show(func() bool { return endTypeSig.Get() == "截止日期" }, func() {
					ui.TextInput(endUntilSig).Placeholder("截止日期 YYYY-MM-DD").Label("重复截止日期").Style(s.Width(s.Fill))
				})
			})
		})

		// Live Next-5 Occurrences Preview
		ui.DynamicOn(func() string {
			return fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%d",
				cadenceSig.Get(), intervalSig.Get(), modeSig.Get(), monthlySubSig.Get(),
				profileSig.Get(), holidayPolSig.Get(), endTypeSig.Get(), endCountSig.Get(),
				endUntilSig.Get(), dueSig.Get(), wdRev.Get())
		}, func(_ string) {
			rruleStr, mode, pol, startDate := buildRule()
			previews, err := a.eng.PreviewTaskRecurrence(rruleStr, mode, pol, startDate, 5)
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(8, 10),
				s.Gap(4),
				s.Radius(6),
				s.Background(s.Palette.Background),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Text("未来触发预览（最多 5 次）").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
				if err != nil {
					ui.Text("规则解析提示: "+err.Error()).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
				} else if len(previews) == 0 {
					ui.Text("当前条件下无未来触发日期（可能已超过截止日期）").Style(mutedSmallStyle)
				} else {
					for i, pv := range previews {
						wdLabel := ""
						if parsed, pErr := time.Parse("2006-01-02", pv.Date); pErr == nil {
							wdLabel = " " + chineseWeekdaysShort[int(parsed.Weekday())]
						}
						line := fmt.Sprintf("#%d  %s%s", i+1, pv.Date, wdLabel)
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(4)).Children(func() {
							ui.Text(line).Style(s.FontSize(11), s.FontWeight(s.Medium))
							if pv.Note != "" {
								ui.Text(pv.Note).Style(s.FontSize(10), s.TextColor(thingsBlue))
							}
						})
					}
				}
			})
		})

		// Apply / Stop actions
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
			applyText := "设为重复任务"
			if isRecurring {
				applyText = "更新重复规则"
			}
			ui.Button(applyText).
				Label("应用重复规则").
				OnClick(func() {
					rruleStr, mode, pol, startDate := buildRule()
					if isRecurring {
						if err := a.eng.UpdateRecurringSeriesRule(t.ID, rruleStr, mode, pol); err != nil {
							c.Toast("更新重复规则失败: " + err.Error())
							return
						}
						a.RefreshAll()
						c.Toast("已更新周期重复规则")
						return
					}
					_, inst, err := a.eng.ConvertTaskToRecurring(t.ID, rruleStr, mode, pol, startDate)
					if err != nil {
						c.Toast("设置重复任务失败: " + err.Error())
						return
					}
					if a.expandedTasks.PeekHas(t.ID) {
						a.expandedTasks.Delete(t.ID)
						a.expandedTasks.Add(inst.ID)
					}
					a.selectedTaskID.Set(inst.ID)
					a.RefreshAll()
					c.Toast("已设置重复任务并保留任务归属")
				}).
				Style(s.Grow(1), s.MinWidth(100))

			if isRecurring {
				ui.Button("停止重复").
					Label("停止重复").
					OnClick(func() {
						if err := a.eng.ClearRecurringSeries(t.ID); err != nil {
							c.Toast("取消重复失败: " + err.Error())
							return
						}
						a.RefreshAll()
						c.Toast("已取消该任务的周期重复")
					}).
					Style(s.TextColor(s.Palette.Danger))
			}
		})
	})
}

func (a *App) eventInspector(c *ui.Context, ev engine.Event) {
	titleSig := ui.NewSignal(ev.Title)
	allDaySig := ui.NewSignal(ev.IsAllDay)
	startSig := ui.NewSignal(ev.StartAt)
	endSig := ui.NewSignal(ev.EndAt)
	locVal := ""
	if ev.Location != nil {
		locVal = *ev.Location
	}
	locSig := ui.NewSignal(locVal)
	statusSig := ui.NewSignal(ev.Status)
	rruleVal := ""
	if ev.RRule != nil {
		rruleVal = *ev.RRule
	}
	rruleSig := ui.NewSignal(rruleVal)
	notesSig := ui.NewSignal(ev.Notes)

	saveEvent := func() {
		fields := map[string]any{
			"title":      strings.TrimSpace(titleSig.Peek()),
			"is_all_day": allDaySig.Peek(),
			"start_at":   strings.TrimSpace(startSig.Peek()),
			"end_at":     strings.TrimSpace(endSig.Peek()),
			"status":     statusSig.Peek(),
			"notes":      notesSig.Peek(),
		}
		if l := strings.TrimSpace(locSig.Peek()); l != "" {
			fields["location"] = l
		} else {
			fields["location"] = nil
		}
		if r := strings.TrimSpace(rruleSig.Peek()); r != "" {
			fields["rrule"] = r
		} else {
			fields["rrule"] = nil
		}
		if err := a.eng.UpdateEntityFields(protocol.EntityEvent, ev.ID, fields); err != nil {
			c.Toast("保存日程失败: " + err.Error())
			return
		}
		a.RefreshAll()
		c.Toast("已保存日程")
	}

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(14), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("日程属性 (Event)").Style(s.FontSize(14), s.FontWeight(s.Bold))
					ui.Text("时间流客观发生，无完成/逾期状态").Style(mutedSmallStyle)
				})
				ui.Row().Style(s.Gap(6)).Children(func() {
					ui.PrimaryButton("保存").OnClick(saveEvent)
					ui.Button("删除").OnClick(func() {
						a.DeleteEntityWithUndo(c, protocol.EntityEvent, ev.ID, ev.Title)
					})
				})
			})

			if ev.SeriesID != nil && *ev.SeriesID != "" {
				orig := ""
				if ev.OriginalStartAt != nil {
					orig = *ev.OriginalStartAt
				}
				seriesID := *ev.SeriesID
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Padding(8, 10), s.Radius(8), s.Background(thingsWarnPillBg), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text("单期例外记录").Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Text("原期次: "+orig).Style(mutedSmallStyle)
					})
					ui.Button("查看所属周期系列").OnClick(func() {
						a.selectedTaskID.Set("")
						a.selectedEventID.Set(seriesID)
						a.RefreshAll()
					}).Style(s.FontSize(11), s.Padding(3, 8))
				})
			} else if ev.RRule != nil && *ev.RRule != "" {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Padding(8, 10), s.Radius(8), s.Background(thingsPillBg), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text("周期日程系列").Style(s.FontSize(12), s.FontWeight(s.Semibold))
						if len(ev.Exdates) > 0 {
							ui.Text(fmt.Sprintf("已排除 %d 个期次", len(ev.Exdates))).Style(mutedSmallStyle)
						} else {
							ui.Text("可在时间轴右键单期修改例外或排除单期").Style(mutedSmallStyle)
						}
					})
					if len(ev.Exdates) > 0 {
						ui.Button("恢复全部排除期次").OnClick(func() {
							if err := a.eng.UpdateEntityFields(protocol.EntityEvent, ev.ID, map[string]any{"exdates_json": "[]"}); err != nil {
								c.Toast("恢复失败: " + err.Error())
								return
							}
							a.RefreshAll()
							c.Toast("已恢复全部排除期次")
						}).Style(s.FontSize(11), s.Padding(3, 8))
					}
				})
			}

			inspectorField("标题", func() {
				ui.TextInput(titleSig).OnSubmit(saveEvent).Style(s.Width(s.Fill))
			})
			inspectorField("全天日程", func() {
				ui.Switch(allDaySig, "全天")
			})
			inspectorField("开始时间", func() {
				ui.TextInput(startSig).Placeholder("2026-12-14T18:00:00Z").Style(s.Width(s.Fill))
			})
			inspectorField("结束时间", func() {
				ui.TextInput(endSig).Placeholder("2026-12-14T20:00:00Z").Style(s.Width(s.Fill))
			})
			inspectorField("地点", func() {
				ui.TextInput(locSig).Placeholder("物理地址或会议链接").Style(s.Width(s.Fill))
			})
			inspectorField("状态", func() {
				ui.Select(statusSig, []string{"confirmed", "tentative", "canceled"}).Style(s.Width(s.Fill))
			})
			inspectorField("重复规则", func() {
				ui.TextInput(rruleSig).Placeholder("FREQ=WEEKLY;BYDAY=MO").Style(s.Width(s.Fill))
			})
			inspectorField("日程备注", func() {
				ui.TextArea(notesSig).Lines(4, 10).OnSubmit(saveEvent).Style(s.Width(s.Fill))
			})
		})
	})
}
