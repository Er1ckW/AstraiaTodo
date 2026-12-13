package main

import (
	"encoding/json"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pagePropOption struct {
	Key   string
	Label string
	Icon  *ui.SVG
	OnAdd func()
}

func isValidISODate(v string) bool {
	if len(v) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", v)
	return err == nil
}

func isValidHHMM(v string) bool {
	if len(v) != 5 {
		return false
	}
	_, err := time.Parse("15:04", v)
	return err == nil
}

// pagePropertyRow renders a single Notion-style horizontal property row:
// [Icon + Label] | [Editable Value] | [Optional × Clear Button].
func pagePropertyRow(icon *ui.SVG, label string, fullPage bool, body func(), onRemove func()) {
	labelW := float32(82)
	if fullPage {
		labelW = 116
	}
	ui.Row().Style(
		s.Width(s.Fill),
		s.MinWidth(0),
		s.Align(s.Center),
		s.Gap(6),
		s.Padding(4, 2),
		s.Radius(6),
	).Children(func() {
		ui.Row().Style(s.Width(labelW), s.NoShrink(true), s.Align(s.Center), s.Gap(6)).Children(func() {
			if icon != nil {
				ui.Icon(icon).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
			ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
		})
		ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			body()
		})
		if onRemove != nil {
			ui.Button("").
				Label("移除属性: "+label).
				Tooltip("清除并隐藏属性").
				OnClick(onRemove).
				Style(
					s.Padding(3, 5),
					s.Radius(4),
					s.Background(s.Transparent),
					s.BorderWidth(0),
					s.NoShrink(true),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
				).
				Children(func() {
					ui.Icon(iconClose).Style(s.Width(11), s.Height(11), s.TextColor(s.Palette.TextMuted))
				})
		}
	})
}

// pageAddPropertyControl renders the "+ 添加属性" ghost trigger and popover menu
// allowing users to reveal unshown built-in properties or create custom ext.prop.* properties.
func (a *App) pageAddPropertyControl(c *ui.Context, entityType, entityID string, options []pagePropOption, onCustomCreated func()) {
	popOpen := ui.NewSignal(false)
	newNameSig := ui.NewSignal("")

	createCustom := func() {
		raw := strings.TrimSpace(newNameSig.Peek())
		extKey, err := engine.CustomPropertyExtKey(raw)
		if err != nil {
			if c != nil {
				c.Toast("属性名无效: " + err.Error())
			}
			return
		}
		field := protocol.ExtPrefix + extKey
		var saveErr error
		if entityType == protocol.EntityTask {
			saveErr = a.eng.UpdateTaskFields(entityID, map[string]any{field: ""})
		} else {
			saveErr = a.eng.UpdateListFields(entityID, map[string]any{field: ""})
		}
		if saveErr != nil {
			if c != nil {
				c.Toast("新建属性失败: " + saveErr.Error())
			}
			return
		}
		popOpen.Set(false)
		newNameSig.Set("")
		if onCustomCreated != nil {
			onCustomCreated()
		}
	}

	addBtn := ui.Button("").
		Label("添加属性").
		OnClick(func() { popOpen.Set(!popOpen.Peek()) }).
		Style(
			s.Padding(4, 8),
			s.Radius(6),
			s.Background(s.Transparent),
			s.BorderWidth(0),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
		).
		Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(iconPlus).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted))
				ui.Text("添加属性").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
		})

	ui.Popover(addBtn, popOpen, func(panel ui.Element) {
		panel.Style(s.Width(248))
		ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(6)).Children(func() {
			if len(options) > 0 {
				ui.Text("内置属性").Style(fieldLabelStyle)
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					for _, opt := range options {
						o := opt
						ui.Button("").
							Label("添加内置属性: "+o.Label).
							OnClick(func() {
								popOpen.Set(false)
								if o.OnAdd != nil {
									o.OnAdd()
								}
							}).
							Style(
								s.Width(s.Fill),
								s.Padding(5, 8),
								s.Radius(6),
								s.Background(s.Transparent),
								s.BorderWidth(0),
								s.Justify(s.Start),
								s.Hover(s.Background(s.Palette.SurfaceHover)),
							).
							Children(func() {
								ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
									if o.Icon != nil {
										ui.Icon(o.Icon).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
									}
									ui.Text(o.Label).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
								})
							})
					}
				})
				ui.Divider()
			}
			ui.Text("新建自定义属性").Style(fieldLabelStyle)
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.TextInput(newNameSig).
					Placeholder("属性名，如：预计耗时").
					OnSubmit(createCustom).
					Label("新自定义属性名称").
					Style(s.Grow(1), s.MinWidth(0))
				ui.Button("创建").
					Label("确认新建自定义属性").
					OnClick(createCustom).
					Style(s.Padding(4, 10), s.FontSize(12))
			})
		})
	})
}

// renderCustomPropertyRows renders inline auto-saving editors for each custom ext.prop.* attribute.
func (a *App) renderCustomPropertyRows(c *ui.Context, entityType, entityID string, props []engine.CustomProperty, fullPage bool, onRefresh func()) {
	for _, prop := range props {
		p := prop
		field := protocol.ExtPrefix + p.Key
		valSig := ui.NewSignal(p.Value)
		lastSaved := p.Value
		lastRefreshed := p.Value

		saveQuiet := func() {
			v := valSig.Peek()
			if v == lastSaved {
				return
			}
			lastSaved = v
			if err := a.eng.UpdateEntityFields(entityType, entityID, map[string]any{field: v}); err != nil {
				if c != nil {
					c.Toast("保存自定义属性失败: " + err.Error())
				}
				return
			}
			if entityType == protocol.EntityTask {
				if g := a.taskGraph.Peek(); g != nil {
					if cur, ok := g.ByID[entityID]; ok {
						if cur.Ext == nil {
							cur.Ext = make(map[string]json.RawMessage)
						}
						if b, mErr := json.Marshal(v); mErr == nil {
							cur.Ext[p.Key] = b
						}
						g.ByID[entityID] = cur
					}
				}
			}
			if n, err := a.eng.PendingDeltaCount(); err == nil {
				a.pendingCount.Set(n)
			}
		}

		commitRefresh := func() {
			saveQuiet()
			if lastSaved != lastRefreshed {
				lastRefreshed = lastSaved
				if onRefresh != nil {
					onRefresh()
				}
			}
		}

		pagePropertyRow(iconSliders, p.Name, fullPage, func() {
			ui.TextInput(valSig).
				Placeholder("空").
				OnChange(saveQuiet).
				OnSubmit(commitRefresh).
				Label("自定义属性: "+p.Name).
				Style(s.Width(s.Fill), s.MinWidth(0)).
				OnFocusLeave(commitRefresh)
		}, func() {
			var err error
			if entityType == protocol.EntityTask {
				err = a.eng.UpdateTaskFields(entityID, map[string]any{field: nil})
			} else {
				err = a.eng.UpdateListFields(entityID, map[string]any{field: nil})
			}
			if err != nil {
				if c != nil {
					c.Toast("删除自定义属性失败: " + err.Error())
				}
				return
			}
			if onRefresh != nil {
				onRefresh()
			}
		})
	}
}
