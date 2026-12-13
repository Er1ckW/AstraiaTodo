package main

import (
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"astraia-todo/pkg/engine"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) middlePaneView() {
	ui.Show(
		func() bool { return isCalendarNav(a.navID.Get()) },
		func() { a.calendarView() },
		func() { a.tasksView() },
	)
}

func (a *App) desktopShellView(c *ui.Context) {
	ui.Split(
		a.sidebarWidth,
		func() { a.sidebarPane() },
		func() {
			ui.Show(
				func() bool { return a.navID.Get() == "settings" },
				func() { a.settingsView() },
				func() {
					ui.Show(
						func() bool { return a.showInspector.Get() && a.inspectorFullPage.Get() },
						func() { a.inspectorPane() },
						func() {
							ui.Show(
								a.showInspector,
								func() {
									ui.Split(
										a.inspectorW,
										func() { a.middlePaneView() },
										func() { a.inspectorPane() },
									).Second().Reset(380).Limits(ui.SplitLimits{FirstMin: 380, SecondMin: 260}).Style(s.Width(s.Fill), s.Height(s.Fill))
								},
								func() {
									a.middlePaneView()
								},
							)
						},
					)
				},
			)
		},
	).Reset(230).Limits(ui.SplitLimits{FirstMin: 180, SecondMin: 680}).Style(s.Width(s.Fill), s.Height(s.Fill))
}

// View is the root MyGo native UI view for AstraiaTodo, adapting between 3-pane desktop and compact mobile.
func (a *App) View() {
	c := ui.Current()
	c.SetThemes(ThingsLightTheme(), ThingsDarkTheme())

	firstTheme := true
	ui.Watch(a.themeMode.Get, func(mode, _ int) {
		if firstTheme {
			firstTheme = false
			a.applyThemeMode(c, mode, false)
			return
		}
		a.applyThemeMode(c, mode, true)
	})

	firstCalMode := true
	ui.Watch(a.calViewMode.Get, func(_, _ int) {
		if firstCalMode {
			firstCalMode = false
			return
		}
		a.RefreshAll()
	})

	firstInspector := true
	ui.Watch(a.showInspector.Get, func(on, _ bool) {
		if firstInspector {
			firstInspector = false
			return
		}
		if a.cfg.ShowInspector == nil || *a.cfg.ShowInspector != on {
			v := on
			a.cfg.ShowInspector = &v
			_ = SaveConfig(a.configPath, a.cfg)
		}
	})

	firstNavFullPage := true
	ui.Watch(a.navID.Get, func(_, _ string) {
		if firstNavFullPage {
			firstNavFullPage = false
			return
		}
		if a.inspectorFullPage.Peek() {
			a.inspectorFullPage.Set(false)
			a.focusRootTaskID.Set("")
			a.RefreshAll()
		}
	})

	// Global keyboard shortcuts
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
		if a.navID.Peek() == "settings" {
			a.CloseSettings()
		} else {
			a.OpenSettings(0)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyBackslash, func() {
		if isCompactViewportPeek(c) {
			if a.selectedListID.Peek() != "" || a.selectedTaskID.Peek() != "" || a.selectedEventID.Peek() != "" || a.selectedSubID.Peek() != "" || a.selectedSubEvent.Peek() != nil {
				a.mobileInspectorOpen.Set(!a.mobileInspectorOpen.Peek())
			}
			return
		}
		a.ToggleInspector()
	})
	ui.Shortcut(0, ui.KeyTab, func() {
		if c.FocusTakesText() ||
			isCalendarNav(a.navID.Peek()) ||
			a.navID.Peek() == "settings" ||
			a.paletteState.Open.Peek() ||
			a.showNewListModal.Peek() ||
			a.showNewTagModal.Peek() ||
			a.showNewEventModal.Peek() ||
			a.showNewSubModal.Peek() ||
			a.showDeleteConfirm.Peek() ||
			a.showDeleteListConfirm.Peek() ||
			a.showParentCompleteModal.Peek() {
			return
		}
		a.IndentSelectedTask(c)
	})
	ui.Shortcut(ui.Shift, ui.KeyTab, func() {
		if c.FocusTakesText() ||
			isCalendarNav(a.navID.Peek()) ||
			a.navID.Peek() == "settings" ||
			a.paletteState.Open.Peek() ||
			a.showNewListModal.Peek() ||
			a.showNewTagModal.Peek() ||
			a.showNewEventModal.Peek() ||
			a.showNewSubModal.Peek() ||
			a.showDeleteConfirm.Peek() ||
			a.showDeleteListConfirm.Peek() ||
			a.showParentCompleteModal.Peek() {
			return
		}
		a.OutdentSelectedTask(c)
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		// Do not swallow Esc while any modal dialog or command palette is open.
		if a.paletteState.Open.Peek() ||
			a.showNewListModal.Peek() ||
			a.showNewTagModal.Peek() ||
			a.showNewEventModal.Peek() ||
			a.showNewSubModal.Peek() ||
			a.showDeleteConfirm.Peek() ||
			a.showDeleteListConfirm.Peek() ||
			a.showParentCompleteModal.Peek() ||
			a.pendingParentComplete.Peek() != nil {
			return
		}
		if isCompactViewportPeek(c) {
			if a.mobileInspectorOpen.Peek() {
				a.CloseInspectorDrawer(c)
			}
			return
		}
		if a.inspectorFullPage.Peek() {
			a.inspectorFullPage.Set(false)
			return
		}
		if a.showInspector.Peek() {
			a.CloseInspectorDrawer(c)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyR, func() {
		if a.vaultUnlocked.Peek() {
			a.RunSync(c, func(stats engine.SyncStats, err error) {
				if err != nil {
					c.Toast("同步失败: " + err.Error())
				} else {
					c.Toast(fmt.Sprintf("已同步（拉取 %d，推送 %d）", stats.PulledChanges, stats.PushedChanges))
				}
			})
		} else {
			a.OpenSettings(1)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyN, func() {
		nav := a.navID.Peek()
		if isReadOnlySubNav(nav) {
			c.Toast("当前为只读订阅日历，无法直接新建日程")
			return
		}
		if isCalendarNav(nav) {
			a.openNewEventModal(a.calFocusDate.Peek().Format("2006-01-02"), "18:00", "20:00", false)
		} else if a.quickAddFocusEl != nil {
			a.quickAddFocusEl.Focus()
		}
	})

	compact := ui.NewMemo(func() bool { return isCompactViewport(c) })

	ui.Box().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
		s.When(func() bool { return c.Vibrancy().Get() }, s.Background(s.Transparent)),
	).Children(func() {
		ui.Show(
			compact,
			func() { a.mobileShellView(c) },
			func() { a.desktopShellView(c) },
		)

		a.renderDialogs()
		a.renderCommandPalette()
	})
}

func main() {
	defaultDir := DefaultDataDir()
	cfgFlag := flag.String("config", filepath.Join(defaultDir, "config.json"), "path to local client config JSON")
	dbFlag := flag.String("db", "", "override local SQLite database path")
	titleFlag := flag.String("title", "AstraiaTodo", "window title")
	flag.Parse()

	cfg, err := LoadConfig(*cfgFlag)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	if *dbFlag != "" {
		cfg.DBPath = *dbFlag
	}
	if err := SaveConfig(*cfgFlag, cfg); err != nil {
		log.Fatalf("save initial config: %v", err)
	}

	eng, err := engine.Open(cfg.DBPath, engine.Options{
		ActiveKeyID: cfg.KeyID,
	})
	if err != nil {
		log.Fatalf("open local engine: %v", err)
	}
	defer eng.Close()

	app := NewApp(eng, *cfgFlag, cfg, time.Now)

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:         *titleFlag,
			Width:         1280,
			Height:        820,
			MinWidth:      390,
			MinHeight:     560,
			TitleBarStyle: mygo.TitleBarHidden,
			Vibrancy:      mygo.VibrancyMica,
			StateKey:      "astraia-main",
			Content:       ui.View(app.View),
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
