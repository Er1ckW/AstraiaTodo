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
	case TargetSubscription:
		for _, sub := range a.subscriptions.Peek() {
			if sub.ID == entry.ID {
				return sub.Title
			}
		}
		if sub := a.selectedSub.Peek(); sub != nil && sub.ID == entry.ID {
			return sub.Title
		}
		return "只读订阅"
	case TargetSubEvent:
		if sev := a.selectedSubEvent.Peek(); sev != nil && subEventKey(*sev) == entry.ID {
			return sev.Title
		}
		return "订阅日程"
	default:
		return ""
	}
}

func (a *App) breadcrumbEntryIcon(entry InspectorEntry) *ui.SVG {
	switch entry.Kind {
	case TargetProject:
		if l, ok := a.listByID(entry.ID); ok && l.Kind == "calendar" {
			return iconCalendar
		}
		return iconFolder
	case TargetSubscription:
		return iconRss
	case TargetSubEvent:
		return iconLock
	default:
		return nil
	}
}

// inspectorBreadcrumbBar renders the clickable stack breadcrumb trail at the top of the Inspector Drawer
// (e.g., "📁 项目名 › 父任务标题 › 当前子任务").
func (a *App) inspectorBreadcrumbBar(c *ui.Context) {
	ui.DynamicOn(func() string {
		stack := a.inspectorStack.Get()
		g := a.taskGraph.Get()
		lists := a.lists.Get()
		subs := a.subscriptions.Get()
		se := a.selectedSubEvent.Get()
		var b strings.Builder
		fmt.Fprintf(&b, "n=%d|g=%p|l=%d|s=%d|se=%p|", len(stack), g, len(lists), len(subs), se)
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
					ic := a.breadcrumbEntryIcon(entry)
					if i > 0 {
						ui.Text("›").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
					if isLast {
						ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Padding(2, 4)).Children(func() {
							if ic != nil {
								ui.Icon(ic).Style(s.Width(12), s.Height(12), s.TextColor(thingsBlue))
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
									if ic != nil {
										ui.Icon(ic).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
									}
									ui.Text(title).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								})
							})
					}
				}
			})
	})
}

func (a *App) projectInspector(c *ui.Context, list engine.List, fullPage bool) {
	graph := a.taskGraph.Peek()
	doneCount, totalCount := graph.ListTaskStats(list.ID)
	pct := float32(0)
	if totalCount > 0 {
		pct = float32(doneCount) * 100 / float32(totalCount)
	}
	entityKey := "project:" + list.ID

	titleSig := ui.NewSignal(list.Title)
	lastSavedTitle := list.Title
	lastRefreshedTitle := list.Title
	saveTitleQuiet := func() {
		trimmed := strings.TrimSpace(titleSig.Peek())
		if trimmed == "" || trimmed == lastSavedTitle {
			return
		}
		lastSavedTitle = trimmed
		if err := a.eng.UpdateListFields(list.ID, map[string]any{"title": trimmed}); err != nil {
			c.Toast("保存项目名称失败: " + err.Error())
			return
		}
		if n, err := a.eng.PendingDeltaCount(); err == nil {
			a.pendingCount.Set(n)
		}
	}
	commitTitleRefresh := func() {
		saveTitleQuiet()
		if lastSavedTitle != lastRefreshedTitle {
			lastRefreshedTitle = lastSavedTitle
			a.RefreshAll()
		}
	}

	iconStr := ""
	if list.Icon != nil {
		iconStr = *list.Icon
	}
	iconSig := ui.NewSignal(iconStr)
	lastSavedIcon := iconStr
	lastRefreshedIcon := iconStr
	saveIconQuiet := func() {
		ic := strings.TrimSpace(iconSig.Peek())
		if ic == lastSavedIcon {
			return
		}
		lastSavedIcon = ic
		var val any
		if ic != "" {
			val = ic
		}
		if err := a.eng.UpdateListFields(list.ID, map[string]any{"icon": val}); err != nil {
			c.Toast("保存图标失败: " + err.Error())
			return
		}
		if n, err := a.eng.PendingDeltaCount(); err == nil {
			a.pendingCount.Set(n)
		}
	}
	commitIconRefresh := func() {
		saveIconQuiet()
		if lastSavedIcon != lastRefreshedIcon {
			lastRefreshedIcon = lastSavedIcon
			a.RefreshAll()
		}
	}

	colorStr := ""
	if list.Color != nil {
		colorStr = strings.TrimSpace(*list.Color)
	}
	colorSig := ui.NewSignal(colorStr)
	lastSavedColor := colorStr
	lastRefreshedColor := colorStr
	saveColorQuiet := func() {
		col := strings.TrimSpace(colorSig.Peek())
		if col == lastSavedColor {
			return
		}
		lastSavedColor = col
		var val any
		if col != "" {
			val = col
		}
		if err := a.eng.UpdateListFields(list.ID, map[string]any{"color": val}); err != nil {
			c.Toast("保存配色失败: " + err.Error())
			return
		}
		if n, err := a.eng.PendingDeltaCount(); err == nil {
			a.pendingCount.Set(n)
		}
	}
	commitColorRefresh := func() {
		saveColorQuiet()
		if lastSavedColor != lastRefreshedColor {
			lastRefreshedColor = lastSavedColor
			a.RefreshAll()
		}
	}

	dueStr := list.DueDate()
	dueSig := ui.NewSignal(dueStr)
	lastSavedDue := dueStr
	lastRefreshedDue := dueStr
	saveDueQuiet := func() {
		d := strings.TrimSpace(dueSig.Peek())
		if d != "" && !isValidISODate(d) {
			return
		}
		if d == lastSavedDue {
			return
		}
		lastSavedDue = d
		var val any
		if d != "" {
			val = d
		}
		if err := a.eng.UpdateListFields(list.ID, map[string]any{
			protocol.ExtPrefix + engine.ExtKeyListDueDate: val,
		}); err != nil {
			c.Toast("保存目标日期失败: " + err.Error())
			return
		}
		if n, err := a.eng.PendingDeltaCount(); err == nil {
			a.pendingCount.Set(n)
		}
	}
	commitDueRefresh := func() {
		d := strings.TrimSpace(dueSig.Peek())
		if d != "" && !isValidISODate(d) {
			c.Toast("目标日期格式需为 YYYY-MM-DD")
			return
		}
		saveDueQuiet()
		if lastSavedDue != lastRefreshedDue {
			lastRefreshedDue = lastSavedDue
			a.RefreshAll()
		}
	}
	duePopOpen := ui.NewSignal(false)
	dueCalSig := ui.NewSignal(a.nowFn())
	var duePopBtn ui.Element

	initialNotes := list.Notes()
	notesDoc := richtext.NewDocument(richtext.ParseMarkdown(initialNotes))
	notesSourceMode := ui.NewSignal(false)
	notesRawSig := ui.NewSignal(initialNotes)
	lastSavedNotes := initialNotes

	saveNotesQuiet := func(md string) {
		if md == lastSavedNotes {
			return
		}
		lastSavedNotes = md
		if err := a.eng.UpdateListFields(list.ID, map[string]any{
			protocol.ExtPrefix + engine.ExtKeyListNotes: md,
		}); err != nil {
			c.Toast("保存项目说明失败: " + err.Error())
			return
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

	// Quick-add project task state
	newTaskSig := ui.NewSignal("")
	addProjectTask := func() {
		raw := strings.TrimSpace(newTaskSig.Peek())
		if raw == "" {
			return
		}
		lid := list.ID
		if _, err := a.eng.CreateTask(engine.Task{
			Title:   raw,
			ListID:  &lid,
			SortKey: a.nextAppendTaskSortKey(),
		}); err != nil {
			c.Toast("添加项目任务失败: " + err.Error())
			return
		}
		newTaskSig.Set("")
		a.RefreshAll()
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

	accentColor := thingsBlue
	if colorStr != "" {
		accentColor = s.Hex(colorStr)
	}

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
		outerCol := ui.Column().Style(s.Width(s.Fill), s.MinWidth(0))
		if fullPage {
			outerCol.Style(s.Align(s.Center), s.Padding(24, 36))
		}
		outerCol.Children(func() {
			pageStyle := s.Of(s.Width(s.Fill), s.MinWidth(0), s.Padding(12, 12), s.Gap(12))
			if fullPage {
				pageStyle = s.Of(s.Width(s.Fill), s.MaxWidth(760), s.MinWidth(0), s.Gap(16))
			}
			isPureCal := list.Kind == "calendar"
			ui.Column().Style(pageStyle).Children(func() {
				// Zone 1: Project / Calendar Page Header — Jewel Icon Badge + Big Borderless Auto-Saving Title + Summary Card
				titleFontSize := float32(19)
				if fullPage {
					titleFontSize = 22
				}
				ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Gap(10)).Children(func() {
					if iconStr != "" {
						ui.Text(iconStr).Style(s.FontSize(titleFontSize), s.NoShrink(true))
					} else if isPureCal {
						ui.Icon(iconCalendar).Style(s.Width(20), s.Height(20), s.TextColor(accentColor), s.NoShrink(true))
					} else {
						ui.Icon(iconFolder).Style(s.Width(20), s.Height(20), s.TextColor(accentColor), s.NoShrink(true))
					}
					ui.TextInput(titleSig).
						Placeholder("无标题项目").
						OnChange(saveTitleQuiet).
						OnSubmit(commitTitleRefresh).
						Label("详情项目标题").
						Style(
							s.Grow(1),
							s.MinWidth(0),
							s.BorderWidth(0),
							s.Background(s.Transparent),
							s.Padding(2, 0),
							s.FontSize(titleFontSize),
							s.FontWeight(s.Bold),
							s.Focused(s.BorderWidth(0), s.Background(s.Palette.Surface)),
						).
						OnFocusLeave(commitTitleRefresh)
				})

				if isPureCal {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Gap(6),
						s.Radius(8),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Column().Style(s.Gap(2), s.MinWidth(0)).Children(func() {
								ui.Text("日程日历").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(accentColor))
								ui.Text("仅承载日程事件，可在下方设置日历主题色与说明").Style(mutedSmallStyle)
							})
							ui.Button("+ 在此日历新建日程").
								OnClick(func() {
									a.openNewEventModal(a.todayStr(), "18:00", "20:00", false)
									a.draftEventCalID.Set(list.ID)
								}).
								Style(s.FontSize(11), s.Padding(3, 8), s.NoShrink(true))
						})
					})
				} else {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Gap(5),
						s.Radius(8),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
							ui.Text("项目进度").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
							ui.Text(fmt.Sprintf("%d / %d 已完成 (%.0f%%)", doneCount, totalCount, pct)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(accentColor))
						})
						ui.Box().Style(s.Width(s.Fill), s.Height(5), s.Radius(3), s.Background(s.Palette.SurfaceHover), s.Overflow(s.Clip)).Children(func() {
							ui.Box().Style(s.Width(s.Percent(pct)), s.Height(s.Fill), s.Radius(3), s.Background(accentColor))
						})
					})
				}

				// Zone 2: Notion Dynamic Properties Block (strictly only populated / revealed properties + custom ext.prop.*)
				ui.DynamicOn(func() string {
					return fmt.Sprintf("%d", a.inspectorPropsRev.Get())
				}, func(_ string) {
					showProp := func(key string, hasVal bool) bool {
						return hasVal || a.IsInspectorPropertyRevealed(entityKey, key)
					}

					hasDue := dueStr != ""
					hasColor := colorStr != "" || isPureCal
					hasIcon := iconStr != ""
					customProps := list.CustomProperties()
					extraExtKeys := list.ThirdPartyExtKeys()

					ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(4)).Children(func() {
						// 1. Target Due Date
						if showProp("due", hasDue) {
							pagePropertyRow(iconCalendar, "截止目标", fullPage, func() {
								ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.TextInput(dueSig).
										Placeholder("YYYY-MM-DD").
										OnChange(saveDueQuiet).
										OnSubmit(commitDueRefresh).
										Label("详情项目截止日期").
										Style(s.Grow(1), s.MinWidth(80)).
										OnFocusLeave(commitDueRefresh)
									duePopBtn = ui.Button("日历").
										Label("打开项目截止日历").
										OnClick(func() { duePopOpen.Set(!duePopOpen.Peek()) }).
										Style(s.Padding(3, 7), s.FontSize(11))
									ui.Popover(duePopBtn, duePopOpen, func(ui.Element) {
										ui.Column().Style(s.Padding(6), s.Gap(6)).Children(func() {
											ui.Calendar(dueCalSig).Browse().OnChoose(func(day time.Time) {
												chosen := day.Format("2006-01-02")
												dueSig.Set(chosen)
												duePopOpen.Set(false)
												_ = a.eng.UpdateListFields(list.ID, map[string]any{
													protocol.ExtPrefix + engine.ExtKeyListDueDate: chosen,
												})
												a.RefreshAll()
											})
											ui.Button("清除日期").OnClick(func() {
												dueSig.Set("")
												duePopOpen.Set(false)
												_ = a.eng.UpdateListFields(list.ID, map[string]any{
													protocol.ExtPrefix + engine.ExtKeyListDueDate: nil,
												})
												a.RefreshAll()
											})
										})
									})
								})
							}, func() {
								a.HideInspectorProperty(entityKey, "due")
								_ = a.eng.UpdateListFields(list.ID, map[string]any{
									protocol.ExtPrefix + engine.ExtKeyListDueDate: nil,
								})
								a.RefreshAll()
							})
						}

						// 2. Color Swatches & Hex
						if showProp("color", hasColor) {
							pagePropertyRow(iconSparkles, "主题色", fullPage, func() {
								ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
									for _, hex := range projectColorSwatches {
										h := hex
										ui.Button("").
											Label("项目配色 "+h).
											OnClick(func() {
												colorSig.Set(h)
												lastSavedColor = h
												lastRefreshedColor = h
												_ = a.eng.UpdateListFields(list.ID, map[string]any{"color": h})
												a.RefreshAll()
											}).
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
									ui.TextInput(colorSig).
										Placeholder("#2E7CF6").
										OnChange(saveColorQuiet).
										OnSubmit(commitColorRefresh).
										Label("详情项目颜色").
										Style(s.Grow(1), s.MinWidth(76)).
										OnFocusLeave(commitColorRefresh)
								})
							}, func() {
								a.HideInspectorProperty(entityKey, "color")
								_ = a.eng.UpdateListFields(list.ID, map[string]any{"color": nil})
								a.RefreshAll()
							})
						}

						// 3. Project Icon
						if showProp("icon", hasIcon) {
							pagePropertyRow(iconStarGold, "项目图标", fullPage, func() {
								ui.TextInput(iconSig).
									Placeholder("例如：📁 / 🚀 / work").
									OnChange(saveIconQuiet).
									OnSubmit(commitIconRefresh).
									Label("详情项目图标").
									Style(s.Width(s.Fill), s.MinWidth(0)).
									OnFocusLeave(commitIconRefresh)
							}, func() {
								a.HideInspectorProperty(entityKey, "icon")
								_ = a.eng.UpdateListFields(list.ID, map[string]any{"icon": nil})
								a.RefreshAll()
							})
						}

						// 4. User Custom Properties (ext.prop.*)
						a.renderCustomPropertyRows(c, protocol.EntityList, list.ID, customProps, fullPage, a.RefreshAll)

						// 5. Third-Party Extension Fields (read-only)
						for _, k := range extraExtKeys {
							extKey := k
							pagePropertyRow(iconSliders, extKey, fullPage, func() {
								ui.Text(string(list.Ext[extKey])).Style(mutedSmallStyle)
							}, nil)
						}

						// Build "+ 添加属性" menu options for unshown built-in properties
						var addOpts []pagePropOption
						if !showProp("due", hasDue) {
							addOpts = append(addOpts, pagePropOption{
								Key: "due", Label: "截止目标", Icon: iconCalendar,
								OnAdd: func() { a.RevealInspectorProperty(entityKey, "due") },
							})
						}
						if !showProp("color", hasColor) {
							addOpts = append(addOpts, pagePropOption{
								Key: "color", Label: "主题色", Icon: iconSparkles,
								OnAdd: func() { a.RevealInspectorProperty(entityKey, "color") },
							})
						}
						if !showProp("icon", hasIcon) {
							addOpts = append(addOpts, pagePropOption{
								Key: "icon", Label: "项目图标", Icon: iconStarGold,
								OnAdd: func() { a.RevealInspectorProperty(entityKey, "icon") },
							})
						}

						ui.Box().Style(s.Padding(2, 0)).Children(func() {
							a.pageAddPropertyControl(c, protocol.EntityList, list.ID, addOpts, a.RefreshAll)
						})
					})
				})

				if !isPureCal {
					ui.Divider()

					// Zone 3: Middle — Project Tasks quick drill-down list + inline quick-add
					ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
						ui.Text(fmt.Sprintf("项目任务 (%d)", len(topTasks))).Style(sectionHeaderStyle)
						if len(topTasks) == 0 {
							ui.Text("该项目下暂无任务").Style(mutedSmallStyle)
						} else {
							ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
								for _, item := range topTasks {
									tCopy := item
									a.renderMinimalSubtaskRow(c, graph, tCopy, true)
								}
							})
						}
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.TextInput(newTaskSig).
								Placeholder("+ 添加项目任务，按 Enter 创建…").
								OnSubmit(addProjectTask).
								Label("详情添加项目任务: "+list.Title).
								Style(s.Grow(1), s.MinWidth(0))
							ui.Button("添加").
								Label("确认详情添加项目任务: "+list.Title).
								OnClick(addProjectTask).
								Style(s.Padding(4, 10), s.FontSize(12))
						})
					})
				}

				ui.Divider()

				// Zone 4: Bottom — Spacious Project Markdown Description (auto-saved)
				notesH := float32(240)
				if fullPage {
					notesH = 360
				}
				ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
						ui.Text("项目说明").Style(sectionHeaderStyle)
						ui.Button(func() string {
							if notesSourceMode.Get() {
								return "预览"
							}
							return "源码"
						}).
							Label("切换详情项目备注模式").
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
								Placeholder("使用 Markdown 记录项目目标、背景说明与里程碑…").
								Label("详情项目备注源码").
								Style(s.Width(s.Fill), s.MinHeight(notesH), s.Background(s.Palette.Surface))
						},
						func() {
							richtext.Editor(notesDoc, richtext.EditorOptions{
								Label:       "详情项目备注",
								Placeholder: "记录项目目标、背景说明与里程碑（支持 Markdown 即时渲染，自动保存）…",
								FontSize:    14,
								OnChange: func() {
									md := notesDoc.Text().Markdown()
									notesRawSig.Set(md)
									saveNotesQuiet(md)
								},
							}).Style(
								s.Width(s.Fill),
								s.Height(notesH),
								s.Background(s.Palette.Surface),
							)
						},
					)
				})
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
