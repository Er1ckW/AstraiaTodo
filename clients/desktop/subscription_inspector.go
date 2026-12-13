package main

import (
	"fmt"
	"strings"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) subscriptionInspector(c *ui.Context, sub engine.CalendarSubscription, fullPage bool) {
	subCol := notionCalPurple
	curHex := ""
	if sub.Color != nil && strings.TrimSpace(*sub.Color) != "" {
		curHex = strings.TrimSpace(*sub.Color)
		subCol = s.Hex(curHex)
	}

	enabledSig := ui.NewSignal(sub.Enabled)
	firstEnabled := true
	ui.Watch(enabledSig.Get, func(on, _ bool) {
		if firstEnabled {
			firstEnabled = false
			return
		}
		a.SetSubscriptionEnabled(c, sub.ID, on)
	})

	interval := sub.SyncIntervalMinutes
	if interval <= 0 {
		interval = 720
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
			ui.Column().Style(pageStyle).Children(func() {
				// Header: Subscription icon + read-only title + 只读 badge
				ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Icon(iconRss).Style(s.Width(18), s.Height(18), s.TextColor(subCol), s.NoShrink(true))
					ui.Text(sub.Title).Style(s.Grow(1), s.MinWidth(0), s.FontSize(18), s.FontWeight(s.Bold))
					ui.Text("只读").Style(thingsPillStyle, s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				})

				// Read-only notice card & quick actions
				ui.Column().Style(
					s.Width(s.Fill),
					s.Padding(10, 12),
					s.Gap(8),
					s.Radius(8),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Icon(iconLock).Style(s.Width(13), s.Height(13), s.TextColor(subCol), s.NoShrink(true))
						ui.Text("外部 ICS 只读订阅").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(subCol))
					})
					ui.Text("此日历的日程来自外部 ICS 订阅源，日程内容严格只读不可修改，仅缓存在本地数据库").Style(mutedSmallStyle)
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6)).Children(func() {
						ui.Button("立即刷新订阅").OnClick(func() {
							a.RefreshSingleSubscription(c, sub.ID, func(err error) {
								if err != nil {
									c.Toast("刷新订阅失败: " + err.Error())
								} else {
									c.Toast("已刷新订阅「" + sub.Title + "」")
								}
							})
						}).Style(s.FontSize(11), s.Padding(4, 9))
						ui.Button("前往设置管理 / 退订").OnClick(func() {
							a.OpenSettings(2)
						}).Style(s.FontSize(11), s.Padding(4, 9))
					})
				})

				// Lightweight customizable display controls
				ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(10), s.Padding(4, 0)).Children(func() {
					inspectorField("在总日历中显示", func() {
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
							ui.Text("开启后将在「日程与时间块」与今日日程中叠加显示").Style(mutedSmallStyle)
							ui.Switch(enabledSig, "").Label("详情订阅显隐开关")
						})
					})

					inspectorField("本地主题色", func() {
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
							for _, hex := range calendarColorSwatches {
								h := hex
								selected := strings.EqualFold(curHex, h) || (curHex == "" && strings.EqualFold(h, "#7C5CFA"))
								attrs := []s.Attr{
									s.Width(20),
									s.Height(20),
									s.Radius(10),
									s.Padding(0),
									s.Background(s.Hex(h)),
									s.BorderWidth(2),
									s.BorderColor(s.Palette.Background),
								}
								if selected {
									attrs = append(attrs, s.BorderColor(s.Palette.Text))
								}
								ui.Button("").
									Label("订阅配色 " + h).
									OnClick(func() {
										if err := a.eng.UpdateEntityFields(protocol.EntityCalendarSubscription, sub.ID, map[string]any{"color": h}); err != nil {
											c.Toast("更新配色失败: " + err.Error())
											return
										}
										a.RefreshAll()
									}).
									Style(attrs...)
							}
						})
					})

					inspectorField("同步频率", func() {
						ui.Text(fmt.Sprintf("每 %d 分钟自动拉取更新", interval)).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
					})

					inspectorField("订阅源地址（只读）", func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(sub.URL).Style(
								s.Grow(1),
								s.MinWidth(0),
								s.FontSize(11.5),
								s.TextColor(s.Palette.TextMuted),
								s.Padding(6, 8),
								s.Radius(6),
								s.Background(s.Palette.Surface),
							)
							ui.Button("复制链接").OnClick(func() {
								c.Clipboard().SetText(sub.URL)
								c.Toast("已复制订阅源链接")
							}).Style(s.FontSize(11), s.Padding(4, 8), s.NoShrink(true))
						})
					})
				})
			})
		})
	})
}

func (a *App) subEventInspector(c *ui.Context, sev engine.CachedSubEvent, fullPage bool) {
	sub, hasSub := a.subByID(sev.SubscriptionID)
	subTitle := "外部 ICS 订阅"
	subCol := notionCalPurple
	if hasSub {
		subTitle = sub.Title
		if sub.Color != nil && strings.TrimSpace(*sub.Color) != "" {
			subCol = s.Hex(strings.TrimSpace(*sub.Color))
		}
	}

	winText := formatTimeWindow(sev.StartAt, sev.EndAt, sev.IsAllDay)
	if !sev.IsAllDay {
		winText = sev.StartAt + "  ~  " + sev.EndAt
	} else {
		winText = "全天 (" + sev.StartAt + ")"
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
			ui.Column().Style(pageStyle).Children(func() {
				// Header: Lock icon + non-editable Title
				ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Icon(iconLock).Style(s.Width(17), s.Height(17), s.TextColor(subCol), s.NoShrink(true))
					ui.Text(sev.Title).Label("详情只读日程标题").Style(s.Grow(1), s.MinWidth(0), s.FontSize(18), s.FontWeight(s.Bold))
				})

				// Read-only notice banner
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					s.Radius(8),
					s.Background(s.Palette.Surface),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
					s.Gap(6),
					s.Align(s.Center),
				).Children(func() {
					ui.Icon(iconLock).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Text("只读订阅日程 · 外部来源，无法编辑、拖拽或删除").Style(mutedSmallStyle)
				})

				// Read-only details
				ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(10)).Children(func() {
					inspectorField("时间", func() {
						ui.Text(winText).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
					})

					inspectorField("所属订阅", func() {
						ui.Row().Style(s.Width(s.Fill)).Children(func() {
							ui.Button("").
								Label("跳转所属订阅: "+subTitle).
								OnClick(func() { a.OpenSubscriptionInspector(c, sev.SubscriptionID) }).
								Style(s.Padding(4, 10), s.Radius(12), s.Background(thingsPillBg), s.BorderWidth(0)).
								Children(func() {
									ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
										ui.Icon(iconRss).Style(s.Width(12), s.Height(12), s.TextColor(subCol))
										ui.Text(subTitle).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
									})
								})
						})
					})

					if sev.Location != nil && strings.TrimSpace(*sev.Location) != "" {
						inspectorField("地点", func() {
							ui.Text(strings.TrimSpace(*sev.Location)).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
						})
					}

					if sev.URL != nil && strings.TrimSpace(*sev.URL) != "" {
						rawURL := strings.TrimSpace(*sev.URL)
						inspectorField("链接", func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
								ui.Text(rawURL).Style(
									s.Grow(1),
									s.MinWidth(0),
									s.FontSize(11.5),
									s.TextColor(thingsBlue),
								)
								ui.Button("复制链接").OnClick(func() {
									c.Clipboard().SetText(rawURL)
									c.Toast("已复制日程链接")
								}).Style(s.FontSize(11), s.Padding(4, 8), s.NoShrink(true))
							})
						})
					}

					if strings.TrimSpace(sev.Notes) != "" {
						inspectorField("日程备注（只读）", func() {
							ui.Box().Style(
								s.Width(s.Fill),
								s.Padding(10),
								s.Radius(8),
								s.Background(s.Palette.Surface),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
							).Children(func() {
								ui.Text(strings.TrimSpace(sev.Notes)).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
							})
						})
					}

					inspectorField("最近抓取时间", func() {
						ui.Text(sev.FetchedAt).Style(mutedSmallStyle)
					})
				})
			})
		})
	})
}
