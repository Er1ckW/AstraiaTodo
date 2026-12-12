package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	settingsHeaderStyle = s.Of(
		s.Padding(12, 24),
		s.Gap(10),
		s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	)
	settingsCardStyle = s.Of(
		thingsCardStyle,
		s.Width(s.Fill),
		s.Padding(18),
		s.Gap(12),
	)
)

func (a *App) settingsView() {
	c := ui.Current()
	compact := isCompactViewportPeek(c)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		if !compact {
			// Unified TitleBar drag area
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

			// Settings Top Bar
			ui.Row().DragWindow().Style(settingsHeaderStyle).Children(func() {
				ui.Button("← 返回").OnClick(func() {
					a.CloseSettings()
				})
				ui.Icon(iconSettings).Style(s.Width(20), s.Height(20), s.TextColor(thingsBlue))
				ui.Column().Style(s.Gap(1)).Children(func() {
					ui.Text("设置").Style(s.FontSize(18), s.FontWeight(s.Bold))
					ui.Text("外观、服务端同步、ICS 订阅、冲突处理及个性化工作日历 (⌘,)").Style(mutedSmallStyle)
				})
				ui.Spacer()
				ui.Text(a.syncStatus).Style(thingsPillStyle, s.TextColor(s.Palette.Accent))
			})
		} else {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(8, 14),
				s.Gap(8),
				s.Align(s.Center),
				s.Justify(s.SpaceBetween),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(func() {
				ui.Text("外观、同步、订阅、冲突与工作日历").Style(mutedSmallStyle)
				ui.Text(a.syncStatus).Style(thingsPillStyle, s.TextColor(s.Palette.Accent))
			})
		}

		// Unified Settings Category Tabs
		if compact {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Wrap(true),
				s.Padding(8, 12),
				s.Gap(6),
				s.Align(s.Center),
				s.Background(s.Palette.Surface),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
				s.NoShrink(true),
			).Children(func() {
				tabTitles := []string{"外观与偏好", "服务器与同步", "ICS 订阅", "冲突副本", "工作日历"}
				for i, title := range tabTitles {
					idx := i
					on := func() bool { return a.settingsTab.Get() == idx }
					ui.Button(title).
						OnClick(func() { a.settingsTab.Set(idx) }).
						Style(
							s.Padding(5, 10),
							s.Radius(14),
							s.FontSize(12),
							s.When(on, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
						)
				}
				ui.Show(func() bool { return a.conflictCount.Get() > 0 }, func() {
					ui.Button(func() string {
						return fmt.Sprintf("待处理冲突 (%d)", a.conflictCount.Get())
					}).OnClick(func() {
						a.settingsTab.Set(3)
					}).Style(s.Padding(4, 8), s.FontSize(11), s.TextColor(s.Palette.Warning))
				})
			})
		} else {
			ui.Row().Style(
				s.Padding(10, 24),
				s.Gap(10),
				s.Align(s.Center),
				s.Background(s.Palette.Surface),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Segmented(a.settingsTab, "外观与偏好", "服务器与同步", "ICS 订阅", "冲突副本", "工作日历").Label("设置分类")
				ui.Show(func() bool { return a.conflictCount.Get() > 0 }, func() {
					ui.Button(func() string {
						return fmt.Sprintf("待处理冲突 (%d)", a.conflictCount.Get())
					}).OnClick(func() {
						a.settingsTab.Set(3)
					}).Style(s.Padding(3, 8), s.FontSize(11), s.TextColor(s.Palette.Warning))
				})
			})
		}

		// Scrollable Tab Content Area
		contentPad := s.Padding(22, 28)
		if compact {
			contentPad = s.Padding(14, 14)
		}
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), contentPad, s.Gap(16)).Children(func() {
				ui.Show(func() bool { return a.settingsTab.Get() == 0 }, func() {
					a.settingsAppearanceTab(c)
				})
				ui.Show(func() bool { return a.settingsTab.Get() == 1 }, func() {
					a.settingsSyncTab(c)
				})
				ui.Show(func() bool { return a.settingsTab.Get() == 2 }, func() {
					a.settingsSubscriptionsTab(c)
				})
				ui.Show(func() bool { return a.settingsTab.Get() == 3 }, func() {
					a.settingsConflictsTab(c)
				})
				ui.Show(func() bool { return a.settingsTab.Get() == 4 }, func() {
					a.settingsWorkdayTab(c)
				})
			})
		})
	})
}

func (a *App) settingsAppearanceTab(_ *ui.Context) {
	firstDefCal := true
	ui.Watch(a.defaultCalMode.Get, func(mode, _ int) {
		if firstDefCal {
			firstDefCal = false
			return
		}
		targetStr := calViewStringFromMode(mode)
		if a.cfg.DefaultCalView != targetStr {
			a.cfg.DefaultCalView = targetStr
			_ = SaveConfig(a.configPath, a.cfg)
		}
		a.calViewMode.Set(mode)
	})

	ui.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(settingsCardStyle).Children(func() {
			ui.Text("外观与配色").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text("采用 Things 3 风格留白与宝石色调强调色，支持自动匹配系统深浅色").Style(mutedSmallStyle)
			ui.Form(func() {
				ui.Field("外观模式", func() {
					ui.Segmented(a.themeMode, "跟随系统", "浅色", "深色").Label("外观主题")
				})
			})
		})

		ui.Column().Style(settingsCardStyle).Children(func() {
			ui.Text("工作区与日历布局").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Form(func() {
				ui.Field("右侧详情栏", func() {
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Switch(a.showInspector, "默认显示右侧详情栏")
						ui.Text("快捷键 ⌘\\").Style(mutedSmallStyle)
					})
				})
				ui.Field("日历默认视图", func() {
					ui.Segmented(a.defaultCalMode, "月视图", "周视图", "日视图").Label("默认日历视图")
				})
			})
		})

		ui.Column().Style(settingsCardStyle).Children(func() {
			ui.Text("本地存储与节点状态").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Column().Style(s.Gap(4)).Children(func() {
				dbPath := a.cfg.DBPath
				if dbPath == "" {
					dbPath = "(内存数据库)"
				}
				ui.Text("数据库路径: " + dbPath).Selectable().Style(mutedSmallStyle)
				ui.Text(func() string {
					return fmt.Sprintf("本地节点 ID: %s · 游标 #%d · 待推送 %d 条",
						a.eng.ClientID(), a.lastPulledSeq.Get(), a.pendingCount.Get())
				}).Style(mutedSmallStyle)
			})
		})
	})
}

func (a *App) settingsSyncTab(c *ui.Context) {
	serverURLSig := ui.NewSignal(a.cfg.ServerURL)
	tokenSig := ui.NewSignal(a.cfg.AuthToken)
	passwordSig := ui.NewSignal("")
	recoverySig := ui.NewSignal("")

	ui.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(settingsCardStyle).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("同步服务端连接").Style(s.FontSize(15), s.FontWeight(s.Bold))
				ui.Text("自托管零知识哑同步服务，所有内容与附件均在本地加密后再上传").Style(mutedSmallStyle)
			})
			ui.Form(func() {
				ui.Field("同步服务端地址", func() {
					ui.TextInput(serverURLSig).Placeholder("http://127.0.0.1:8080").Label("服务端地址").Style(s.Width(s.Fill))
				})
				ui.Field("同步令牌", func() {
					ui.TextInput(tokenSig).Password(true).Placeholder("预共享密钥 Token").Label("Bearer Token").Style(s.Width(s.Fill))
				})
			})
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Button("保存服务端配置").OnClick(func() {
					if err := a.SaveServerSettings(serverURLSig.Peek(), tokenSig.Peek()); err != nil {
						c.Toast("保存配置失败: " + err.Error())
						return
					}
					c.Toast("服务端配置已保存")
				})
				ui.Text(a.syncStatus).Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
			})
		})

		ui.Column().Style(settingsCardStyle).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("端到端加密库 (E2EE)").Style(s.FontSize(15), s.FontWeight(s.Bold))
				ui.Text("双层密钥包：Argon2id + XChaCha20-Poly1305 保护主数据密钥与恢复密钥").Style(mutedSmallStyle)
			})
			ui.TextInput(passwordSig).Password(true).Placeholder("输入主密码…").Label("主密码").Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.PrimaryButton("创建新加密库").Disabled(a.syncing).OnClick(func() {
					_ = a.SaveServerSettings(serverURLSig.Peek(), tokenSig.Peek())
					a.CreateVault(c, passwordSig.Peek(), func(recKey string, err error) {
						if err != nil {
							c.Toast("创建加密库失败: " + err.Error())
							return
						}
						passwordSig.Set("")
						c.Toast("加密库已创建并解锁，请妥善保存恢复密钥")
					})
				})
				ui.Button("主密码解锁").Disabled(a.syncing).OnClick(func() {
					_ = a.SaveServerSettings(serverURLSig.Peek(), tokenSig.Peek())
					a.UnlockVault(c, passwordSig.Peek(), false, func(err error) {
						if err != nil {
							c.Toast("解锁失败: " + err.Error())
							return
						}
						passwordSig.Set("")
						c.Toast("加密库已解锁")
					})
				})
			})

			ui.Show(func() bool { return a.generatedRecoveryKey.Get() != "" }, func() {
				ui.Column().Style(s.Padding(10), s.Radius(6), s.Background(s.Palette.SurfaceHover), s.Gap(4)).Children(func() {
					ui.Text("新生成恢复密钥（请离线备份）：").Style(s.FontSize(11), s.FontWeight(s.Semibold))
					ui.Text(a.generatedRecoveryKey).Selectable().Style(s.FontSize(11))
				})
			})

			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.TextInput(recoverySig).Placeholder("XXXX-XXXX-... 恢复密钥").Label("恢复密钥").Style(s.Grow(1))
				ui.Button("恢复密钥解锁").Disabled(a.syncing).OnClick(func() {
					_ = a.SaveServerSettings(serverURLSig.Peek(), tokenSig.Peek())
					a.UnlockVault(c, recoverySig.Peek(), true, func(err error) {
						if err != nil {
							c.Toast("恢复密钥解锁失败: " + err.Error())
							return
						}
						recoverySig.Set("")
						c.Toast("已通过恢复密钥解锁")
					})
				})
			})
		})

		ui.Column().Style(settingsCardStyle).Children(func() {
			ui.Text("增量同步与快照").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text(func() string {
				return fmt.Sprintf("本地节点: %s · 游标 #%d · 待推送 %d 条",
					a.eng.ClientID(), a.lastPulledSeq.Get(), a.pendingCount.Get())
			}).Style(mutedSmallStyle)
			ui.Text(a.lastSyncSummary).Style(mutedSmallStyle)

			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.PrimaryButton("立即同步").Disabled(a.syncing).OnClick(func() {
					a.RunSync(c, func(stats engine.SyncStats, err error) {
						if err != nil {
							c.Toast("同步失败: " + err.Error())
						} else {
							c.Toast(fmt.Sprintf("同步成功（拉取 %d，推送 %d）", stats.PulledChanges, stats.PushedChanges))
						}
					})
				})
				ui.Button("上传加密快照").Disabled(a.syncing).OnClick(func() {
					a.UploadSnapshot(c, func(seq int64, err error) {
						if err != nil {
							c.Toast("上传快照失败: " + err.Error())
						} else {
							c.Toast(fmt.Sprintf("已上传快照 (base_seq=%d)", seq))
						}
					})
				})
			})
		})
	})
}

func (a *App) settingsSubscriptionsTab(c *ui.Context) {
	subTitle := ui.NewSignal("")
	subURL := ui.NewSignal("")

	ui.Column().Style(settingsCardStyle).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("外部 ICS 日历订阅").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text("仅订阅配置走 HLC 同步；解析后的公共赛程/节假日仅存本地缓存表，零同步流量").Style(mutedSmallStyle)
		})

		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.TextInput(subTitle).Placeholder("订阅名称").Label("订阅名称").Style(s.Width(160))
			ui.TextInput(subURL).Placeholder("https:// 或 webcal:// .ics 地址").Label("订阅地址").Style(s.Grow(1))
			ui.PrimaryButton("添加").OnClick(func() {
				t := strings.TrimSpace(subTitle.Peek())
				u := strings.TrimSpace(subURL.Peek())
				if t == "" || u == "" {
					c.Toast("请填写订阅名称与 URL")
					return
				}
				created, err := a.eng.CreateCalendarSubscription(engine.CalendarSubscription{
					Title:   t,
					URL:     u,
					Enabled: true,
				})
				if err != nil {
					c.Toast("添加订阅失败: " + err.Error())
					return
				}
				subTitle.Set("")
				subURL.Set("")
				a.RefreshAll()
				a.RefreshSingleSubscription(c, created.ID, func(err error) {
					if err != nil {
						c.Toast("已添加订阅「" + created.Title + "」，但拉取失败: " + err.Error())
					} else {
						c.Toast("已添加并刷新订阅「" + created.Title + "」")
					}
				})
			})
		})

		ui.Show(
			func() bool { return len(a.subscriptions.Get()) == 0 },
			func() {
				ui.Text("暂无 ICS 外部订阅，可在上方添加或加载示例赛程。").Style(s.Padding(10, 0), s.TextColor(s.Palette.TextMuted))
			},
			func() {
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.For(a.subscriptions, func(sub engine.CalendarSubscription) string { return sub.ID }, func(sub engine.CalendarSubscription) {
						enabledSig := ui.NewSignal(sub.Enabled)
						firstSub := true
						ui.Watch(enabledSig.Get, func(on, _ bool) {
							if firstSub {
								firstSub = false
								return
							}
							_ = a.eng.UpdateEntityFields(protocol.EntityCalendarSubscription, sub.ID, map[string]any{"enabled": on})
							a.RefreshAll()
						})
						ui.Row().Style(s.Padding(8, 10), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Switch(enabledSig, "")
							ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
								ui.Text(sub.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold))
								ui.Text(sub.URL).Style(mutedSmallStyle)
							})
							ui.Button("删除").OnClick(func() {
								_ = a.eng.DeleteEntity(protocol.EntityCalendarSubscription, sub.ID)
								a.RefreshAll()
							})
						})
					})
				})
			},
		)

		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Button("加载示例 F1 & NBA 赛程缓存").OnClick(func() {
				if err := a.SeedSampleICSSubscription(); err != nil {
					c.Toast("加载示例失败: " + err.Error())
					return
				}
				c.Toast("已加载本周 F1 & NBA 示例赛程至本地缓存")
			})
			ui.Button("立即刷新全部订阅").OnClick(func() {
				a.RefreshSubscriptions(c, func(n int, err error) {
					if err != nil {
						c.Toast("刷新失败: " + err.Error())
					} else {
						c.Toast(fmt.Sprintf("已刷新 %d 个订阅", n))
					}
				})
			})
		})
	})
}

func (a *App) settingsConflictsTab(c *ui.Context) {
	ui.Column().Style(settingsCardStyle).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("备注冲突副本处理").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text("当双端离线并发编辑同一任务的长文本备注时，落败方原文会本地保留在此处").Style(mutedSmallStyle)
		})

		ui.Show(
			func() bool { return len(a.conflicts.Get()) == 0 },
			func() {
				ui.Text("当前没有待处理的冲突副本。").Style(s.Padding(12, 0), s.TextColor(s.Palette.TextMuted))
			},
			func() {
				ui.Column().Style(s.Gap(10)).Children(func() {
					ui.For(a.conflicts, func(cc engine.ConflictCopy) string { return cc.ID }, func(cc engine.ConflictCopy) {
						curTask, err := a.eng.GetTask(cc.EntityID)
						curTitle := cc.EntityID
						curNotes := ""
						if err == nil {
							curTitle = curTask.Title
							curNotes = curTask.Notes
						}
						ui.Column().Style(s.Padding(12), s.Gap(8), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Text("任务: "+curTitle).Style(s.FontSize(13), s.FontWeight(s.Semibold))
							ui.Text("当前胜出版本:").Style(mutedSmallStyle)
							ui.Text(curNotes).Style(s.FontSize(12), s.Padding(6), s.Background(s.Palette.Surface), s.Radius(4))
							ui.Text("落败冲突副本 ("+cc.LosingHLC+"):").Style(mutedSmallStyle)
							ui.Text(cc.LosingValue).Style(s.FontSize(12), s.Padding(6), s.Background(s.Palette.Surface), s.Radius(4))

							ui.Row().Style(s.Gap(8)).Children(func() {
								ui.Button("保留当前版本").OnClick(func() {
									_ = a.eng.ResolveConflict(cc.ID)
									a.RefreshAll()
								})
								ui.Button("采用冲突副本").OnClick(func() {
									_ = a.eng.UpdateTaskFields(cc.EntityID, map[string]any{"notes": cc.LosingValue})
									_ = a.eng.ResolveConflict(cc.ID)
									a.RefreshAll()
									c.Toast("已恢复为冲突副本内容")
								})
								ui.PrimaryButton("追加合并两者").OnClick(func() {
									merged := curNotes + "\n\n---\n[冲突副本]\n" + cc.LosingValue
									_ = a.eng.UpdateTaskFields(cc.EntityID, map[string]any{"notes": merged})
									_ = a.eng.ResolveConflict(cc.ID)
									a.RefreshAll()
									c.Toast("已合并两个版本")
								})
							})
						})
					})
				})
			},
		)
	})
}

var chineseWeekdaysShort = [7]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

func splitKeywordsCSV(raw string) []string {
	raw = strings.ReplaceAll(raw, "，", ",")
	parts := strings.Split(raw, ",")
	var out []string
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func summarizeWorkdayProfile(p engine.WorkdayProfile) string {
	var parts []string
	if p.Mode == "shift_cycle" {
		parts = append(parts, fmt.Sprintf("排班周期 %s（基准 %s）", p.ShiftPattern, p.ShiftAnchorDate))
	} else {
		var days []string
		for _, wd := range p.WeeklyWorkdays {
			if wd >= 0 && wd <= 6 {
				days = append(days, chineseWeekdaysShort[wd])
			}
		}
		if len(days) == 0 {
			days = []string{"未选工作日"}
		}
		parts = append(parts, "每周: "+strings.Join(days, "、"))
	}
	if len(p.ICSRules) > 0 {
		parts = append(parts, fmt.Sprintf("关联 %d 个 ICS 订阅", len(p.ICSRules)))
	}
	if len(p.ExtraHolidays) > 0 || len(p.ExtraWorkdays) > 0 {
		parts = append(parts, fmt.Sprintf("手动覆写 %d 休 / %d 班", len(p.ExtraHolidays), len(p.ExtraWorkdays)))
	}
	return strings.Join(parts, " · ")
}

func icsRoleLabel(role string) string {
	switch role {
	case "keyword":
		return "按关键词区分休与班"
	case "holiday":
		return "全部视为休假日"
	case "workday":
		return "全部视为补班工作日"
	default:
		return "不关联"
	}
}

func icsRoleFromLabel(lbl string) string {
	switch lbl {
	case "按关键词区分休与班":
		return "keyword"
	case "全部视为休假日":
		return "holiday"
	case "全部视为补班工作日":
		return "workday"
	default:
		return ""
	}
}

func (a *App) settingsWorkdayTab(c *ui.Context) {
	editID := ui.NewSignal("")
	nameSig := ui.NewSignal("")
	modeSig := ui.NewSignal(0) // 0=weekly, 1=shift_cycle
	var weekdaySigs [7]*ui.Signal[bool]
	for i := 0; i < 7; i++ {
		weekdaySigs[i] = ui.NewSignal(i >= 1 && i <= 5)
	}
	shiftAnchorSig := ui.NewSignal(a.todayStr())
	shiftPatternSig := ui.NewSignal("WWWWOO")
	isDefaultSig := ui.NewSignal(false)
	icsRulesSig := ui.NewSignalFunc[[]engine.WorkdayICSRule](nil, nil)
	extraHolidaysSig := ui.NewSignalFunc[[]string](nil, nil)
	extraWorkdaysSig := ui.NewSignalFunc[[]string](nil, nil)
	newHolidayDate := ui.NewSignal("")
	newWorkdayDate := ui.NewSignal("")
	formRev := ui.NewSignal(0)

	bumpRev := func() { formRev.Set(formRev.Peek() + 1) }

	loadProfileIntoForm := func(p engine.WorkdayProfile) {
		editID.Set(p.ID)
		nameSig.Set(p.Name)
		if p.Mode == "shift_cycle" {
			modeSig.Set(1)
		} else {
			modeSig.Set(0)
		}
		for i := 0; i < 7; i++ {
			weekdaySigs[i].Set(slices.Contains(p.WeeklyWorkdays, i))
		}
		if p.ShiftAnchorDate != "" {
			shiftAnchorSig.Set(p.ShiftAnchorDate)
		} else {
			shiftAnchorSig.Set(a.todayStr())
		}
		if p.ShiftPattern != "" {
			shiftPatternSig.Set(p.ShiftPattern)
		} else {
			shiftPatternSig.Set("WWWWOO")
		}
		isDefaultSig.Set(p.IsDefault)
		icsRulesSig.Set(slices.Clone(p.ICSRules))
		extraHolidaysSig.Set(slices.Clone(p.ExtraHolidays))
		extraWorkdaysSig.Set(slices.Clone(p.ExtraWorkdays))
		bumpRev()
	}

	resetForm := func() {
		editID.Set("")
		nameSig.Set("")
		modeSig.Set(0)
		for i := 0; i < 7; i++ {
			weekdaySigs[i].Set(i >= 1 && i <= 5)
		}
		shiftAnchorSig.Set(a.todayStr())
		shiftPatternSig.Set("WWWWOO")
		isDefaultSig.Set(len(a.workdayProfiles.Peek()) == 0)
		icsRulesSig.Set(nil)
		extraHolidaysSig.Set(nil)
		extraWorkdaysSig.Set(nil)
		bumpRev()
	}

	buildDraftProfile := func() engine.WorkdayProfile {
		var wds []int
		for i := 0; i < 7; i++ {
			if weekdaySigs[i].Peek() {
				wds = append(wds, i)
			}
		}
		mode := "weekly"
		if modeSig.Peek() == 1 {
			mode = "shift_cycle"
		}
		return engine.WorkdayProfile{
			ID:              editID.Peek(),
			Name:            strings.TrimSpace(nameSig.Peek()),
			Mode:            mode,
			WeeklyWorkdays:  wds,
			ShiftAnchorDate: strings.TrimSpace(shiftAnchorSig.Peek()),
			ShiftPattern:    strings.TrimSpace(shiftPatternSig.Peek()),
			ICSRules:        slices.Clone(icsRulesSig.Peek()),
			ExtraHolidays:   slices.Clone(extraHolidaysSig.Peek()),
			ExtraWorkdays:   slices.Clone(extraWorkdaysSig.Peek()),
			IsDefault:       isDefaultSig.Peek(),
		}
	}

	findICSRule := func(subID string) (engine.WorkdayICSRule, bool) {
		for _, r := range icsRulesSig.Peek() {
			if r.SubscriptionID == subID {
				return r, true
			}
		}
		return engine.WorkdayICSRule{}, false
	}

	upsertICSRule := func(rule engine.WorkdayICSRule) {
		cur := slices.Clone(icsRulesSig.Peek())
		out := make([]engine.WorkdayICSRule, 0, len(cur)+1)
		replaced := false
		for _, r := range cur {
			if r.SubscriptionID == rule.SubscriptionID {
				if rule.Role != "" {
					out = append(out, rule)
				}
				replaced = true
			} else {
				out = append(out, r)
			}
		}
		if !replaced && rule.Role != "" {
			out = append(out, rule)
		}
		icsRulesSig.Set(out)
		bumpRev()
	}

	ui.Column().Style(s.Gap(14), s.Width(s.Fill)).Children(func() {
		// Card 1: Existing Workday Profiles
		ui.Column().Style(settingsCardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text("个性化工作日历方案").Style(s.FontSize(15), s.FontWeight(s.Bold))
					ui.Text("零硬编码，支持任意国家/地区周休日、轮班排班周期、外部 ICS 节假日与调休订阅，以及个人休假/加班覆写；方案自动多端同步").Style(mutedSmallStyle)
				})
				ui.Button("+ 新建方案").OnClick(resetForm)
			})

			ui.Show(
				func() bool { return len(a.workdayProfiles.Get()) == 0 },
				func() {
					ui.Text("尚未创建自定义方案，系统当前默认使用「周一至周五」作为常规工作日。可在下方创建并绑定你的节假日 ICS 订阅。").
						Style(s.Padding(6, 0), s.TextColor(s.Palette.TextMuted), s.FontSize(12))
				},
				func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.For(a.workdayProfiles, func(p engine.WorkdayProfile) string { return p.ID }, func(p engine.WorkdayProfile) {
							pCopy := p
							ui.Row().Style(
								s.Width(s.Fill),
								s.Padding(10, 12),
								s.Radius(8),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
								s.Background(s.Palette.Background),
								s.Align(s.Center),
								s.Wrap(true),
								s.Gap(8),
							).Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(180), s.Gap(2)).Children(func() {
									ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
										ui.Text(pCopy.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold))
										if pCopy.IsDefault {
											ui.Text("默认").Style(thingsPillStyle, s.TextColor(thingsBlue))
										}
									})
									ui.Text(summarizeWorkdayProfile(pCopy)).Style(mutedSmallStyle)
								})
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									if !pCopy.IsDefault {
										ui.Button("设为默认").
											Label("设为默认工作日历: " + pCopy.Name).
											OnClick(func() {
												upd := pCopy
												upd.IsDefault = true
												if err := a.eng.UpdateWorkdayProfile(upd); err != nil {
													c.Toast("设置默认失败: " + err.Error())
													return
												}
												a.RefreshAll()
												c.Toast("已将「" + pCopy.Name + "」设为默认工作日历")
											}).Style(s.Padding(3, 8), s.FontSize(11))
									}
									ui.Button("编辑").
										Label("编辑工作日历: " + pCopy.Name).
										OnClick(func() { loadProfileIntoForm(pCopy) }).
										Style(s.Padding(3, 8), s.FontSize(11))
									ui.Button("删除").
										Label("删除工作日历: " + pCopy.Name).
										OnClick(func() {
											if err := a.eng.DeleteWorkdayProfile(pCopy.ID); err != nil {
												c.Toast("删除失败: " + err.Error())
												return
											}
											if editID.Peek() == pCopy.ID {
												resetForm()
											}
											a.RefreshAll()
											c.Toast("已删除工作日历「" + pCopy.Name + "」")
										}).Style(s.Padding(3, 8), s.FontSize(11), s.TextColor(s.Palette.Danger))
								})
							})
						})
					})
				},
			)
		})

		// Card 2: Profile Editor + Live 14-day Preview
		ui.Column().Style(settingsCardStyle).Children(func() {
			ui.Text(func() string {
				if editID.Get() == "" {
					return "新建工作日历方案"
				}
				return "编辑工作日历方案"
			}).Style(s.FontSize(15), s.FontWeight(s.Bold))

			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				// Name & Mode
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.TextInput(nameSig).
						Placeholder("方案名称（如：中国法定节假日、中东周日-周四、做四休二）").
						Label("工作日历名称").
						Style(s.Grow(1), s.MinWidth(220))
					ui.Segmented(modeSig, "常规每周", "周期排班").Label("工作日历模式")
				})

				// Weekly mode config
				ui.Show(func() bool { return modeSig.Get() == 0 }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Text("选择常规工作日").Style(mutedSmallStyle)
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
							for i := 0; i < 7; i++ {
								idx := i
								wdSig := weekdaySigs[idx]
								ui.Button(chineseWeekdaysShort[idx]).
									Label("工作日开关: " + chineseWeekdaysShort[idx]).
									OnClick(func() {
										wdSig.Set(!wdSig.Peek())
										bumpRev()
									}).
									Style(
										s.Padding(5, 10),
										s.Radius(6),
										s.FontSize(12),
										s.When(wdSig, s.Of(s.Background(thingsRowSelectedBg), s.TextColor(thingsBlue), s.FontWeight(s.Semibold))),
									)
							}
						})
						ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
							ui.Button("周一至周五").OnClick(func() {
								for i := 0; i < 7; i++ {
									weekdaySigs[i].Set(i >= 1 && i <= 5)
								}
								bumpRev()
							}).Style(s.Padding(2, 8), s.FontSize(11))
							ui.Button("周日至周四").OnClick(func() {
								for i := 0; i < 7; i++ {
									weekdaySigs[i].Set(i >= 0 && i <= 4)
								}
								bumpRev()
							}).Style(s.Padding(2, 8), s.FontSize(11))
							ui.Button("周一至周六").OnClick(func() {
								for i := 0; i < 7; i++ {
									weekdaySigs[i].Set(i >= 1 && i <= 6)
								}
								bumpRev()
							}).Style(s.Padding(2, 8), s.FontSize(11))
						})
					})
				})

				// Shift Cycle mode config
				ui.Show(func() bool { return modeSig.Get() == 1 }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Text("周期排班（W = 上班日，O = 休息日，按基准日起循环计算）").Style(mutedSmallStyle)
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8)).Children(func() {
							ui.TextInput(shiftAnchorSig).
								Placeholder("基准日期 YYYY-MM-DD").
								Label("排班基准日").
								Style(s.Width(160))
							ui.TextInput(shiftPatternSig).
								Placeholder("如 WWWWOO（做4休2）").
								Label("排班循环序列").
								Style(s.Grow(1), s.MinWidth(180))
						})
						ui.Row().Style(s.Wrap(true), s.Gap(6)).Children(func() {
							ui.Button("做4休2 (WWWWOO)").OnClick(func() {
								shiftPatternSig.Set("WWWWOO")
								bumpRev()
							}).Style(s.Padding(2, 8), s.FontSize(11))
							ui.Button("做3休1 (WWWO)").OnClick(func() {
								shiftPatternSig.Set("WWWO")
								bumpRev()
							}).Style(s.Padding(2, 8), s.FontSize(11))
							ui.Button("大小周 (14天循环)").OnClick(func() {
								shiftPatternSig.Set("WWWWWOOWWWWWWO")
								bumpRev()
							}).Style(s.Padding(2, 8), s.FontSize(11))
						})
					})
				})

				ui.Divider()

				// ICS Subscriptions binding
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("绑定外部 ICS 节假日 / 调休订阅（仅读本地缓存，零额外同步流量）").Style(s.FontSize(12), s.FontWeight(s.Semibold))
					ui.DynamicOn(func() string {
						return fmt.Sprintf("%d|%d", len(a.subscriptions.Get()), formRev.Get())
					}, func(_ string) {
						subs := a.subscriptions.Peek()
						if len(subs) == 0 {
							ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Text("当前无外部 ICS 订阅。添加任意国家/地区节假日 ICS 订阅后，可在此绑定为休假日或调休补班日。").Style(mutedSmallStyle)
								ui.Button("前往 ICS 订阅").OnClick(func() { a.settingsTab.Set(2) }).Style(s.Padding(2, 8), s.FontSize(11))
							})
							return
						}
						ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
							for _, sub := range subs {
								subCopy := sub
								existing, has := findICSRule(subCopy.ID)
								roleSig := ui.NewSignal(icsRoleLabel(existing.Role))
								workKwDefault := "班,补班,调休上班"
								holKwDefault := "休,假,Holiday"
								if has {
									if len(existing.WorkdayKeywords) > 0 {
										workKwDefault = strings.Join(existing.WorkdayKeywords, ",")
									}
									if len(existing.HolidayKeywords) > 0 {
										holKwDefault = strings.Join(existing.HolidayKeywords, ",")
									}
								}
								workKwSig := ui.NewSignal(workKwDefault)
								holKwSig := ui.NewSignal(holKwDefault)

								firstRole := true
								ui.Watch(roleSig.Get, func(lbl, _ string) {
									if firstRole {
										firstRole = false
										return
									}
									r := icsRoleFromLabel(lbl)
									upsertICSRule(engine.WorkdayICSRule{
										SubscriptionID:  subCopy.ID,
										Role:            r,
										WorkdayKeywords: splitKeywordsCSV(workKwSig.Peek()),
										HolidayKeywords: splitKeywordsCSV(holKwSig.Peek()),
									})
								})

								ui.Column().Style(
									s.Width(s.Fill),
									s.Padding(8, 10),
									s.Gap(6),
									s.Radius(6),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Border),
									s.Background(s.Palette.Background),
								).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
										ui.Text(subCopy.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold))
										ui.Select(roleSig, []string{"不关联", "按关键词区分休与班", "全部视为休假日", "全部视为补班工作日"}).
											Label("ICS 规则角色: " + subCopy.Title).
											Style(s.Width(176))
									})
									ui.Show(func() bool { return roleSig.Get() == "按关键词区分休与班" }, func() {
										applyKeywords := func() {
											upsertICSRule(engine.WorkdayICSRule{
												SubscriptionID:  subCopy.ID,
												Role:            "keyword",
												WorkdayKeywords: splitKeywordsCSV(workKwSig.Peek()),
												HolidayKeywords: splitKeywordsCSV(holKwSig.Peek()),
											})
										}
										ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
											ui.TextInput(workKwSig).Placeholder("补班关键词（优先匹配）").OnSubmit(applyKeywords).Label("补班关键词: " + subCopy.Title).Style(s.Grow(1), s.MinWidth(140))
											ui.TextInput(holKwSig).Placeholder("休假关键词").OnSubmit(applyKeywords).Label("休假关键词: " + subCopy.Title).Style(s.Grow(1), s.MinWidth(140))
											ui.Button("应用关键词").OnClick(applyKeywords).Style(s.Padding(3, 8), s.FontSize(11))
										})
									})
								})
							}
						})
					})
				})

				ui.Divider()

				// Manual Extra Holidays & Extra Workdays
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(240), s.Gap(6)).Children(func() {
						ui.Text("额外休假日（个人年假 / 公司假）").Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Row().Style(s.Gap(6)).Children(func() {
							ui.TextInput(newHolidayDate).Placeholder("YYYY-MM-DD").Label("新增个人休假日").Style(s.Grow(1), s.MinWidth(0))
							ui.Button("+ 休假").OnClick(func() {
								d := strings.TrimSpace(newHolidayDate.Peek())
								if _, err := time.Parse("2006-01-02", d); err != nil {
									c.Toast("日期格式应为 YYYY-MM-DD")
									return
								}
								cur := slices.Clone(extraHolidaysSig.Peek())
								if !slices.Contains(cur, d) {
									cur = append(cur, d)
									extraHolidaysSig.Set(cur)
									bumpRev()
								}
								newHolidayDate.Set("")
							}).Style(s.Padding(4, 8), s.FontSize(11))
						})
						ui.DynamicOn(func() int { return formRev.Get() }, func(_ int) {
							items := extraHolidaysSig.Peek()
							if len(items) == 0 {
								return
							}
							ui.Row().Style(s.Wrap(true), s.Gap(4)).Children(func() {
								for _, d := range items {
									dc := d
									ui.Button(dc + " ×").OnClick(func() {
										cur := slices.DeleteFunc(slices.Clone(extraHolidaysSig.Peek()), func(x string) bool { return x == dc })
										extraHolidaysSig.Set(cur)
										bumpRev()
									}).Style(s.Padding(2, 6), s.FontSize(11), s.TextColor(s.Palette.Danger))
								}
							})
						})
					})

					ui.Column().Style(s.Grow(1), s.MinWidth(240), s.Gap(6)).Children(func() {
						ui.Text("额外工作日（调休补班 / 加班）").Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Row().Style(s.Gap(6)).Children(func() {
							ui.TextInput(newWorkdayDate).Placeholder("YYYY-MM-DD").Label("新增个人工作日").Style(s.Grow(1), s.MinWidth(0))
							ui.Button("+ 工作日").OnClick(func() {
								d := strings.TrimSpace(newWorkdayDate.Peek())
								if _, err := time.Parse("2006-01-02", d); err != nil {
									c.Toast("日期格式应为 YYYY-MM-DD")
									return
								}
								cur := slices.Clone(extraWorkdaysSig.Peek())
								if !slices.Contains(cur, d) {
									cur = append(cur, d)
									extraWorkdaysSig.Set(cur)
									bumpRev()
								}
								newWorkdayDate.Set("")
							}).Style(s.Padding(4, 8), s.FontSize(11))
						})
						ui.DynamicOn(func() int { return formRev.Get() }, func(_ int) {
							items := extraWorkdaysSig.Peek()
							if len(items) == 0 {
								return
							}
							ui.Row().Style(s.Wrap(true), s.Gap(4)).Children(func() {
								for _, d := range items {
									dc := d
									ui.Button(dc + " ×").OnClick(func() {
										cur := slices.DeleteFunc(slices.Clone(extraWorkdaysSig.Peek()), func(x string) bool { return x == dc })
										extraWorkdaysSig.Set(cur)
										bumpRev()
									}).Style(s.Padding(2, 6), s.FontSize(11), s.TextColor(thingsBlue))
								}
							})
						})
					})
				})

				ui.Divider()

				// Live 14-day classification preview strip
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("未来 14 天判定预览").Style(s.FontSize(12), s.FontWeight(s.Semibold))
					ui.DynamicOn(func() string {
						return fmt.Sprintf("%d|%s|%s|%d", modeSig.Get(), shiftAnchorSig.Get(), shiftPatternSig.Get(), formRev.Get())
					}, func(_ string) {
						draft := buildDraftProfile()
						now := a.nowFn()
						startUTC := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
						var subEvents []engine.CachedSubEvent
						if calRes, err := a.eng.GetCalendarRange(startUTC, startUTC.AddDate(0, 0, 15)); err == nil && calRes != nil {
							subEvents = calRes.SubscriptionEvents
						}
						cal := engine.BuildWorkdayCalendar(draft, subEvents)
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
							for i := 0; i < 14; i++ {
								d := startUTC.AddDate(0, 0, i)
								isWork, reason := cal.Classify(d)
								bg := thingsPillBg
								fg := thingsBlue
								badge := "班"
								if !isWork {
									bg = thingsWarnPillBg
									fg = s.Palette.Warning
									badge = "休"
								}
								ui.Column().
									Tooltip(d.Format("2006-01-02") + " · " + reason).
									Style(
										s.Padding(4, 7),
										s.Radius(6),
										s.Background(bg),
										s.Align(s.Center),
										s.MinWidth(62),
									).Children(func() {
									ui.Text(d.Format("01-02") + " " + chineseWeekdaysShort[int(d.Weekday())]).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
									ui.Text(badge + " · " + reason).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(fg))
								})
							}
						})
					})
				})

				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Checkbox(isDefaultSig, "设为默认工作日历")
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Button("重置").OnClick(resetForm)
						ui.PrimaryButton("保存工作日历方案").
							Label("保存工作日历方案").
							OnClick(func() {
								draft := buildDraftProfile()
								if draft.Name == "" {
									c.Toast("请填写工作日历名称")
									return
								}
								if draft.Mode == "shift_cycle" {
									if _, err := time.Parse("2006-01-02", draft.ShiftAnchorDate); err != nil {
										c.Toast("排班基准日格式应为 YYYY-MM-DD")
										return
									}
									if strings.TrimSpace(draft.ShiftPattern) == "" {
										c.Toast("请填写排班循环序列（如 WWWWOO）")
										return
									}
								}
								if draft.ID == "" {
									created, err := a.eng.CreateWorkdayProfile(draft)
									if err != nil {
										c.Toast("创建工作日历失败: " + err.Error())
										return
									}
									editID.Set(created.ID)
									c.Toast("已创建工作日历「" + created.Name + "」")
								} else {
									if err := a.eng.UpdateWorkdayProfile(draft); err != nil {
										c.Toast("保存工作日历失败: " + err.Error())
										return
									}
									c.Toast("已更新工作日历「" + draft.Name + "」")
								}
								a.RefreshAll()
							})
					})
				})
			})
		})
	})
}
