package main

import (
	"fmt"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

var projectColorSwatches = []string{
	"#2E7CF6", // Things Blue
	"#F5B700", // Gold
	"#EE4B6A", // Coral
	"#1AA6B7", // Teal
	"#2BB673", // Green
	"#8E8E93", // Neutral Gray
}

func (a *App) inspectorEntryTitle(entry InspectorEntry) string {
	switch entry.Kind {
	case TargetProject:
		for _, l := range a.lists.Peek() {
			if l.ID == entry.ID {
				return l.Title
			}
		}
		if l := a.selectedList.Peek(); l != nil && l.ID == entry.ID {
			return l.Title
		}
		return "项目"
	case TargetTask:
		if g := a.taskGraph.Peek(); g != nil {
			if t, ok := g.ByID[entry.ID]; ok {
				return t.Title
			}
		}
		if t := a.selectedTask.Peek(); t != nil && t.ID == entry.ID {
			return t.Title
		}
		return "任务"
	case TargetEvent:
		if ev := a.selectedEvent.Peek(); ev != nil && ev.ID == entry.ID {
			return ev.Title
		}
		return "日程"
	default:
		return ""
	}
}

// inspectorBreadcrumbBar renders the clickable stack breadcrumb trail at the top of the Inspector Drawer
// (e.g., "📁 项目名 › 父任务标题 › 当前子任务").
func (a *App) inspectorBreadcrumbBar(c *ui.Context) {
	ui.DynamicOn(func() string {
		stack := a.inspectorStack.Get()
		g := a.taskGraph.Get()
		lists := a.lists.Get()
		var b strings.Builder
		fmt.Fprintf(&b, "n=%d|g=%p|l=%d|", len(stack), g, len(lists))
		for _, e := range stack {
			fmt.Fprintf(&b, "%d:%s/", e.Kind, e.ID)
		}
		return b.String()
	}, func(_ string) {
		stack := a.inspectorStack.Peek()
		if len(stack) == 0 {
			return
		}
		ui.Row().
			Label("详情面包屑导航").
			Style(
				s.Width(s.Fill),
				s.Wrap(true),
				s.Padding(7, 12),
				s.Gap(4),
				s.Align(s.Center),
				s.Background(s.Palette.Background),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).
			Children(func() {
				if len(stack) > 1 {
					ui.Button("").
						Label("返回上一级详情").
						Tooltip("返回上一级").
						OnClick(func() { a.PopInspectorBack(c) }).
						Style(s.Padding(2, 5), s.Background(s.Transparent), s.BorderWidth(0)).
						Children(func() {
							ui.Icon(iconArrowLeft).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
						})
				}
				for i, entry := range stack {
					idx := i
					isLast := i == len(stack)-1
					title := a.inspectorEntryTitle(entry)
					if i > 0 {
						ui.Text("›").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
					if isLast {
						ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Padding(2, 4)).Children(func() {
							if entry.Kind == TargetProject {
								ui.Icon(iconFolder).Style(s.Width(12), s.Height(12), s.TextColor(thingsBlue))
							}
							ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
						})
					} else {
						ui.Button("").
							Label("面包屑跳转: "+title).
							OnClick(func() { a.PopInspectorTo(c, idx) }).
							Style(
								s.Padding(2, 6),
								s.Radius(5),
								s.Background(s.Transparent),
								s.BorderWidth(0),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
							).
							Children(func() {
								ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
									if entry.Kind == TargetProject {
										ui.Icon(iconFolder).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
									}
									ui.Text(title).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								})
							})
					}
				}
			})
	})
}

func (a *App) projectInspector(c *ui.Context, list engine.List) {
	graph := a.taskGraph.Peek()
	doneCount, totalCount := graph.ListTaskStats(list.ID)
	pct := float32(0)
	if totalCount > 0 {
		pct = float32(doneCount) * 100 / float32(totalCount)
	}

	titleSig := ui.NewSignal(list.Title)
	kindSig := ui.NewSignal(list.Kind)
	iconStr := ""
	if list.Icon != nil {
		iconStr = *list.Icon
	}
	iconSig := ui.NewSignal(iconStr)
	colorStr := "#2E7CF6"
	if list.Color != nil && strings.TrimSpace(*list.Color) != "" {
		colorStr = *list.Color
	}
	colorSig := ui.NewSignal(colorStr)
	dueSig := ui.NewSignal(list.DueDate())
	duePopOpen := ui.NewSignal(false)
	dueCalSig := ui.NewSignal(a.nowFn())
	var duePopBtn ui.Element

	initialNotes := list.Notes()
	doc := richtext.NewDocument(richtext.ParseMarkdown(initialNotes))
	lastSavedNotes := initialNotes

	saveNotesQuiet := func(md string) {
		if md == lastSavedNotes {
			return
		}
		lastSavedNotes = md
		if err := a.eng.UpdateListFields(list.ID, map[string]any{
			protocol.ExtPrefix + engine.ExtKeyListNotes: md,
		}); err != nil {
			c.Toast("保存项目描述失败: " + err.Error())
			return
		}
		if n, err := a.eng.PendingDeltaCount(); err == nil {
			a.pendingCount.Set(n)
		}
	}

	firstKind := true
	ui.Watch(kindSig.Get, func(k, _ string) {
		if firstKind {
			firstKind = false
			return
		}
		_ = a.eng.UpdateListFields(list.ID, map[string]any{"kind": k})
		a.RefreshAll()
	})

	saveProject := func() {
		fields := map[string]any{
			"title": strings.TrimSpace(titleSig.Peek()),
		}
		if ic := strings.TrimSpace(iconSig.Peek()); ic != "" {
			fields["icon"] = ic
		} else {
			fields["icon"] = nil
		}
		if col := strings.TrimSpace(colorSig.Peek()); col != "" {
			fields["color"] = col
		} else {
			fields["color"] = nil
		}
		if due := strings.TrimSpace(dueSig.Peek()); due != "" {
			fields[protocol.ExtPrefix+engine.ExtKeyListDueDate] = due
		} else {
			fields[protocol.ExtPrefix+engine.ExtKeyListDueDate] = nil
		}
		md := doc.Text().Markdown()
		lastSavedNotes = md
		fields[protocol.ExtPrefix+engine.ExtKeyListNotes] = md

		if err := a.eng.UpdateListFields(list.ID, fields); err != nil {
			c.Toast("保存项目失败: " + err.Error())
			return
		}
		a.RefreshAll()
		c.Toast("已保存项目信息")
	}

	// Collect top-level tasks belonging to this project
	var topTasks []engine.Task
	if graph != nil {
		for _, t := range graph.ByID {
			if t.ListID == nil || *t.ListID != list.ID {
				continue
			}
			if t.ParentID != nil && *t.ParentID != "" {
				if _, ok := graph.ByID[*t.ParentID]; ok {
					continue
				}
			}
			topTasks = append(topTasks, t)
		}
		sortTasksStable(topTasks)
	}

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(14), s.Gap(12)).Children(func() {
			// Header
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconFolder).Style(s.Width(16), s.Height(16), s.TextColor(thingsBlue))
					ui.Text("项目详情").Style(s.FontSize(14), s.FontWeight(s.Bold))
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.PrimaryButton("保存项目").OnClick(saveProject)
					ui.Button("").Label("删除当前项目").Tooltip("删除项目").OnClick(func() {
						a.showDeleteListConfirm.Set(true)
					}).Children(func() {
						ui.Icon(iconTrash).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Danger))
					})
				})
			})

			// Progress Statistics Card
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(10, 12),
				s.Gap(6),
				s.Radius(8),
				s.Background(s.Palette.Background),
				s.BorderWidth(1),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text("项目进度").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
					ui.Text(fmt.Sprintf("%d / %d 已完成 (%.0f%%)", doneCount, totalCount, pct)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(thingsBlue))
				})
				ui.Box().Style(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Background(s.Palette.SurfaceHover), s.Overflow(s.Clip)).Children(func() {
					ui.Box().Style(s.Width(s.Percent(pct)), s.Height(s.Fill), s.Radius(3), s.Background(thingsBlue))
				})
			})

			inspectorField("项目名称", func() {
				ui.TextInput(titleSig).Placeholder("项目名称").OnSubmit(saveProject).Label("详情项目标题").Style(s.Width(s.Fill))
			})

			inspectorField("容器类型", func() {
				ui.Select(kindSig, []string{"hybrid", "task_list", "calendar"}).Label("详情项目类型").Style(s.Width(s.Fill))
			})

			inspectorField("项目图标", func() {
				ui.TextInput(iconSig).Placeholder("例如：📁 / 🚀 / work").OnSubmit(saveProject).Label("详情项目图标").Style(s.Width(s.Fill))
			})

			inspectorField("主题色", func() {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					for _, hex := range projectColorSwatches {
						h := hex
						ui.Button("").
							Label("项目配色 "+h).
							OnClick(func() {
								colorSig.Set(h)
								_ = a.eng.UpdateListFields(list.ID, map[string]any{"color": h})
								a.RefreshAll()
							}).
							Style(
								s.Width(22),
								s.Height(22),
								s.Radius(11),
								s.Padding(0),
								s.Background(s.Hex(h)),
								s.BorderWidth(2),
								s.BorderColor(s.Palette.Background),
								s.When(func() bool { return strings.EqualFold(colorSig.Get(), h) }, s.BorderColor(s.Palette.Text)),
							)
					}
					ui.TextInput(colorSig).Placeholder("#2E7CF6").OnSubmit(saveProject).Label("详情项目颜色").Style(s.Grow(1), s.MinWidth(90))
				})
			})

			inspectorField("截止目标日期", func() {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.TextInput(dueSig).Placeholder("YYYY-MM-DD").OnSubmit(saveProject).Label("详情项目截止日期").Style(s.Grow(1), s.MinWidth(110))
					duePopBtn = ui.Button("日历").OnClick(func() { duePopOpen.Set(!duePopOpen.Peek()) })
					ui.Popover(duePopBtn, duePopOpen, func(ui.Element) {
						ui.Column().Style(s.Padding(6), s.Gap(6)).Children(func() {
							ui.Calendar(dueCalSig).Browse().OnChoose(func(day time.Time) {
								dueSig.Set(day.Format("2006-01-02"))
								duePopOpen.Set(false)
								saveProject()
							})
							ui.Button("清除日期").OnClick(func() {
								dueSig.Set("")
								duePopOpen.Set(false)
								saveProject()
							})
						})
					})
				})
			})

			inspectorField("项目描述 / 备注", func() {
				richtext.Editor(doc, richtext.EditorOptions{
					Label:       "详情项目备注",
					Placeholder: "记录项目目标、背景说明与里程碑（支持 Markdown 即时渲染，自动保存）…",
					FontSize:    13,
					OnChange: func() {
						saveNotesQuiet(doc.Text().Markdown())
					},
				}).Style(
					s.Width(s.Fill),
					s.Height(130),
					s.Background(s.Palette.Background),
				)
			})

			ui.Divider()

			// Project Tasks quick drill-down list
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				ui.Text(fmt.Sprintf("项目任务 (%d)", len(topTasks))).Style(sectionHeaderStyle)
				if len(topTasks) == 0 {
					ui.Text("该项目下暂无任务").Style(mutedSmallStyle)
				} else {
					for _, item := range topTasks {
						tCopy := item
						a.renderMinimalSubtaskRow(c, graph, tCopy, true)
					}
				}
			})
		})
	})

	ui.AlertDialog(a.showDeleteListConfirm, "确认删除该项目？", "将通过同步墓碑 (_deleted: true) 标记删除，可在提示栏点击撤销。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "删除", Destructive: true, OnClick: func() {
			a.DeleteEntityWithUndo(c, protocol.EntityList, list.ID, list.Title)
		}},
	)
}

// renderMinimalSubtaskRow renders a restrained single-line [Checkbox] + [Title] row
// with tiny grayscale trailing metadata badges ONLY when due_date, non-empty notes,
// tags, or nested child subtasks exist (Rule 1).
// When inInspector is true, clicking the title pushes the task onto the Inspector Drawer stack.
func (a *App) renderMinimalSubtaskRow(c *ui.Context, graph *TaskGraph, sub engine.Task, inInspector bool) {
	subCopy := sub
	subID := subCopy.ID
	isDone := subCopy.Status == "done" || subCopy.Status == "canceled"
	blockers := graph.EffectiveBlockers(subID)
	isBlocked := !isDone && len(blockers) > 0
	subTags := graph.Tags(subID)
	children := graph.Children(subID)
	hasDue := subCopy.DueDate != nil && strings.TrimSpace(*subCopy.DueDate) != ""
	hasNotes := strings.TrimSpace(subCopy.Notes) != ""
	hasTags := len(subTags) > 0
	hasChildren := len(children) > 0

	rowEl := ui.Row().
		Drag(subCopy).
		Style(
			s.Width(s.Fill),
			s.Padding(5, 6),
			s.Gap(8),
			s.Align(s.Center),
			s.Radius(6),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.When(func() bool { return a.selectedTaskID.Get() == subID }, s.Background(thingsRowSelectedBg)),
		)

	rowEl.ContextMenu(func(m *ui.Menu) {
		m.Item("在详情抽屉查看").OnClick(func() {
			if inInspector {
				a.PushInspectorTask(c, subID)
			} else {
				a.OpenTaskInspector(c, subID)
			}
		})
		if isDone {
			m.Item("标记为待办").OnClick(func() { a.CompleteOrToggleTask(c, subCopy, false) })
		} else {
			m.Item("标记为已完成").OnClick(func() { a.CompleteOrToggleTask(c, subCopy, true) })
		}
		if subCopy.ParentID != nil && *subCopy.ParentID != "" {
			m.Item("升级为独立顶级任务").OnClick(func() {
				a.PromoteSubtaskToTopLevel(c, subCopy, nil)
			})
		}
		m.Separator()
		m.Item("删除任务").Danger().OnClick(func() {
			a.DeleteEntityWithUndo(c, protocol.EntityTask, subCopy.ID, subCopy.Title)
		})
	})

	rowEl.Children(func() {
		// 1. Minimal Checkbox or hard-blocked lock button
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

		// 2. Clickable Title (pushes into drawer stack when inInspector, opens drawer otherwise)
		titleColor := s.Palette.Text
		if isDone || isBlocked {
			titleColor = s.Palette.TextMuted
		}
		titleAttrs := []s.Attr{s.FontSize(13), s.TextColor(titleColor), s.MaxLines(1)}
		if isDone {
			titleAttrs = append(titleAttrs, s.Strikethrough(true))
		}
		btnLabel := "查看子任务: " + subCopy.Title
		if inInspector {
			btnLabel = "抽屉下钻子任务: " + subCopy.Title
		}
		ui.Box().
			Drag(subCopy).
			Label(btnLabel).
			OnClick(func() {
				if inInspector {
					a.PushInspectorTask(c, subID)
				} else {
					a.OpenTaskInspector(c, subID)
				}
			}).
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

		// 3. Progressive disclosure trailing grayscale badges ONLY when extended fields exist
		if hasDue || hasNotes || hasTags || hasChildren {
			ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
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
						OnClick(func() {
							if inInspector {
								a.PushInspectorTask(c, subID)
							} else {
								a.FocusSubtaskRoot(subID)
							}
						}).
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
}
