package main

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
	"astraia-todo/pkg/protocol"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
)

// InspectorTargetKind identifies the entity type currently displayed in the unified Inspector Drawer.
type InspectorTargetKind int

const (
	TargetNone InspectorTargetKind = iota
	TargetProject
	TargetTask
	TargetEvent
	TargetSubscription
	TargetSubEvent
)

// InspectorEntry is a single frame on the Inspector Drawer navigation stack.
type InspectorEntry struct {
	Kind InspectorTargetKind
	ID   string
}

// App holds the AstraiaTodo local-first engine, optional syncer, and reactive MyGo UI state.
type App struct {
	eng         *engine.Engine
	configPath  string
	cfg         ClientConfig
	dek         []byte
	syncer      *engine.Syncer
	httpClient  *http.Client
	nowFn       func() time.Time
	inlineAsync bool
	argonParams *protocol.Argon2Params

	// Layout & Navigation
	sidebarWidth  *ui.Signal[float32]
	calDockWidth  *ui.Signal[float32]
	inspectorW    *ui.Signal[float32]
	navID         *ui.Signal[string]
	prevNavID     string
	settingsTab   *ui.Signal[int] // 0=Appearance, 1=Sync, 2=ICS, 3=Conflicts, 4=WorkdayProfiles
	showInspector     *ui.Signal[bool]
	inspectorFullPage *ui.Signal[bool]
	showCalDock       *ui.Signal[bool]
	themeMode         *ui.Signal[int] // 0=system, 1=light, 2=dark
	defaultCalMode    *ui.Signal[int]

	// Selection & Filtering
	inspectorStack             *ui.Signal[[]InspectorEntry]
	inspectorRevealedProps     map[string]map[string]bool
	inspectorExpandedRichProps map[string]map[string]bool
	inspectorPropsRev          *ui.Signal[int]
	hiddenCalIDs               map[string]bool
	hiddenCalRev               *ui.Signal[int]
	selectedListID             *ui.Signal[string]
	selectedTaskID             *ui.Signal[string]
	selectedEventID            *ui.Signal[string]
	selectedSubID              *ui.Signal[string]
	focusRootTaskID            *ui.Signal[string]
	matchedViewTaskIDs        *ui.Signal[map[string]bool]
	parentCompletePrompts     *ui.Signal[map[string]bool]
	pendingParentComplete   *ui.Signal[*engine.Task]
	suppressAutoOpenTaskID  string
	lastSyncedInspectorTask string
	searchQuery               *ui.Signal[string]
	weekStart         *ui.Signal[time.Time]
	calViewMode       *ui.Signal[int] // 0=Month, 1=Week, 2=Day
	calFocusDate      *ui.Signal[time.Time]
	calScrollState    *ui.ScrollState
	calDragPreview    *ui.Signal[*timelinePreview]
	showSuggestions   *ui.Signal[bool]
	suggestionsFilter *ui.Signal[int] // 0=All, 1=Overdue, 2=NoDate, 3=Upcoming
	quickTitle        *ui.Signal[string]
	quickDueDate      *ui.Signal[string]
	quickPriority     *ui.Signal[string]
	quickAddFocusEl   *ui.Element

	// Draft Event & List Dialog State
	draftNewListKind *ui.Signal[string]
	draftEventCalID  *ui.Signal[string]
	draftEventDate   *ui.Signal[string]
	draftEventStart  *ui.Signal[string]
	draftEventEnd    *ui.Signal[string]
	draftEventAllDay *ui.Signal[bool]

	// Calendar layer visibility
	showEvents     *ui.Signal[bool]
	showTimeBlocks *ui.Signal[bool]
	showDueTasks   *ui.Signal[bool]
	showSubEvents  *ui.Signal[bool]

	// Reactive Engine Projections
	lists                   *ui.Signal[[]engine.List]
	tags                    *ui.Signal[[]engine.Tag]
	tasks                   *ui.Signal[[]engine.Task]
	activePoolTasks         *ui.Signal[[]engine.Task]
	taskGraph               *ui.Signal[*TaskGraph]
	expandedTasks           *ui.Set[string]
	selectedList            *ui.Signal[*engine.List]
	selectedTask            *ui.Signal[*engine.Task]
	selectedTaskParent      *ui.Signal[*engine.Task]
	selectedEvent           *ui.Signal[*engine.Event]
	selectedSub             *ui.Signal[*engine.CalendarSubscription]
	selectedSubEvent        *ui.Signal[*engine.CachedSubEvent]
	soloSubEvents           *ui.Signal[[]engine.CachedSubEvent]
	subtasks                *ui.Signal[[]engine.Task]
	selectedTaskPrereqs     *ui.Signal[[]PrereqEntry]
	selectedTaskDependents  *ui.Signal[[]PrereqEntry]
	selectedTaskBlockers    *ui.Signal[[]engine.Task]
	selectedTaskTags        *ui.Signal[[]engine.Tag]
	selectedTaskBlocks      *ui.Signal[[]engine.TimeBlock]
	selectedTaskAttachments *ui.Signal[[]engine.Attachment]
	calendarData            *ui.Signal[*engine.CalendarRangeResult]
	todayCalData            *ui.Signal[*engine.CalendarRangeResult]
	todaySuggestions        *ui.Signal[*engine.TodaySuggestions]
	subscriptions           *ui.Signal[[]engine.CalendarSubscription]
	workdayProfiles         *ui.Signal[[]engine.WorkdayProfile]
	conflicts               *ui.Signal[[]engine.ConflictCopy]

	// Badges & Sync Indicators
	todayCount             *ui.Signal[int]
	inboxCount             *ui.Signal[int]
	suggestionCount        *ui.Signal[int]
	overdueSuggestionCount *ui.Signal[int]
	conflictCount          *ui.Signal[int]
	pendingCount           *ui.Signal[int]
	lastPulledSeq          *ui.Signal[int64]
	syncStatus             *ui.Signal[string]
	syncing                *ui.Signal[bool]
	lastSyncSummary        *ui.Signal[string]
	vaultUnlocked          *ui.Signal[bool]
	hasKeyBundle           *ui.Signal[bool]
	generatedRecoveryKey   *ui.Signal[string]

	// Dialog Open States
	paletteState      *command.State
	showNewListModal  *ui.Signal[bool]
	showNewTagModal   *ui.Signal[bool]
	showNewEventModal     *ui.Signal[bool]
	showNewSubModal         *ui.Signal[bool]
	showDeleteConfirm       *ui.Signal[bool]
	showDeleteListConfirm   *ui.Signal[bool]
	showParentCompleteModal *ui.Signal[bool]

	// Mobile Adaptive UI State
	mobileTab           *ui.Signal[int] // 0=today, 1=inbox, 2=calendar, 3=all, 4=settings
	mobileDrawerOpen    *ui.Signal[bool]
	mobileInspectorOpen *ui.Signal[bool]
	mobilePoolSheetOpen *ui.Signal[bool]
}

const compactBreakpointWidth float32 = 760

func isCompactViewport(c *ui.Context) bool {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return true
	}
	if c == nil {
		return false
	}
	w := c.Size().Get().Width
	return w > 0 && w < compactBreakpointWidth
}

func isCompactViewportPeek(c *ui.Context) bool {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return true
	}
	if c == nil {
		return false
	}
	w := c.Size().Peek().Width
	return w > 0 && w < compactBreakpointWidth
}

func themeModeFromString(v string) int {
	switch v {
	case "light":
		return 1
	case "dark":
		return 2
	default:
		return 0
	}
}

func themeStringFromMode(mode int) string {
	switch mode {
	case 1:
		return "light"
	case 2:
		return "dark"
	default:
		return "system"
	}
}

// NewApp constructs the reactive desktop controller around eng and cfg.
func NewApp(eng *engine.Engine, configPath string, cfg ClientConfig, nowFn func() time.Time) *App {
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now() }
	}
	now := nowFn()
	focusDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	monday := startOfWeekMonday(focusDay)
	calScroll := ui.NewScrollState()
	calScroll.ScrollTo(0, 7*timelineHourHeight+timelineHourHeight/2)
	defCalMode := calViewModeFromString(cfg.DefaultCalView)

	status := "本地离线"
	if cfg.ServerURL != "" {
		status = "待解锁/同步"
	}

	hiddenMap := make(map[string]bool, len(cfg.HiddenCalendarIDs))
	for _, cid := range cfg.HiddenCalendarIDs {
		if cid != "" {
			hiddenMap[cid] = true
		}
	}

	app := &App{
		eng:        eng,
		configPath: configPath,
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 20 * time.Second},
		nowFn:      nowFn,

		sidebarWidth:      ui.NewSignal[float32](230),
		calDockWidth:      ui.NewSignal[float32](196),
		inspectorW:        ui.NewSignal[float32](380),
		navID:             ui.NewSignal("today"),
		prevNavID:         "today",
		settingsTab:       ui.NewSignal(0),
		showInspector:     ui.NewSignal(cfg.ShowInspectorDefault()),
		inspectorFullPage: ui.NewSignal(false),
		showCalDock:       ui.NewSignal(true),
		themeMode:         ui.NewSignal(themeModeFromString(cfg.Theme)),
		defaultCalMode:    ui.NewSignal(defCalMode),

		inspectorStack:             ui.NewSignalFunc[[]InspectorEntry](nil, nil),
		inspectorRevealedProps:     make(map[string]map[string]bool),
		inspectorExpandedRichProps: make(map[string]map[string]bool),
		inspectorPropsRev:          ui.NewSignal(0),
		hiddenCalIDs:               hiddenMap,
		hiddenCalRev:               ui.NewSignal(0),
		selectedListID:             ui.NewSignal(""),
		selectedTaskID:        ui.NewSignal(""),
		selectedEventID:       ui.NewSignal(""),
		selectedSubID:         ui.NewSignal(""),
		focusRootTaskID:       ui.NewSignal(""),
		matchedViewTaskIDs:    ui.NewSignalFunc[map[string]bool](nil, nil),
		parentCompletePrompts: ui.NewSignalFunc[map[string]bool](nil, nil),
		pendingParentComplete: ui.NewSignalFunc[*engine.Task](nil, nil),
		searchQuery:           ui.NewSignal(""),
		weekStart:         ui.NewSignal(monday),
		calViewMode:       ui.NewSignal(defCalMode),
		calFocusDate:      ui.NewSignal(focusDay),
		calScrollState:    calScroll,
		calDragPreview:    ui.NewSignalFunc[*timelinePreview](nil, nil),
		showSuggestions:   ui.NewSignal(false),
		suggestionsFilter: ui.NewSignal(0),
		quickTitle:        ui.NewSignal(""),
		quickDueDate:      ui.NewSignal(""),
		quickPriority:     ui.NewSignal("无"),
		draftNewListKind:  ui.NewSignal("task_list"),
		draftEventCalID:   ui.NewSignal(""),
		draftEventDate:    ui.NewSignal(focusDay.Format("2006-01-02")),
		draftEventStart:   ui.NewSignal("18:00"),
		draftEventEnd:     ui.NewSignal("20:00"),
		draftEventAllDay:  ui.NewSignal(false),

		showEvents:     ui.NewSignal(true),
		showTimeBlocks: ui.NewSignal(true),
		showDueTasks:   ui.NewSignal(true),
		showSubEvents:  ui.NewSignal(true),

		lists:                   ui.NewSignalFunc[[]engine.List](nil, nil),
		tags:                    ui.NewSignalFunc[[]engine.Tag](nil, nil),
		tasks:                   ui.NewSignalFunc[[]engine.Task](nil, nil),
		activePoolTasks:         ui.NewSignalFunc[[]engine.Task](nil, nil),
		taskGraph:               ui.NewSignalFunc[*TaskGraph](BuildTaskGraph(nil, nil), nil),
		expandedTasks:           ui.NewSet[string](),
		selectedList:            ui.NewSignalFunc[*engine.List](nil, nil),
		selectedTask:            ui.NewSignalFunc[*engine.Task](nil, nil),
		selectedTaskParent:      ui.NewSignalFunc[*engine.Task](nil, nil),
		selectedEvent:           ui.NewSignalFunc[*engine.Event](nil, nil),
		selectedSub:             ui.NewSignalFunc[*engine.CalendarSubscription](nil, nil),
		selectedSubEvent:        ui.NewSignalFunc[*engine.CachedSubEvent](nil, nil),
		soloSubEvents:           ui.NewSignalFunc[[]engine.CachedSubEvent](nil, nil),
		subtasks:                ui.NewSignalFunc[[]engine.Task](nil, nil),
		selectedTaskPrereqs:     ui.NewSignalFunc[[]PrereqEntry](nil, nil),
		selectedTaskDependents:  ui.NewSignalFunc[[]PrereqEntry](nil, nil),
		selectedTaskBlockers:    ui.NewSignalFunc[[]engine.Task](nil, nil),
		selectedTaskTags:        ui.NewSignalFunc[[]engine.Tag](nil, nil),
		selectedTaskBlocks:      ui.NewSignalFunc[[]engine.TimeBlock](nil, nil),
		selectedTaskAttachments: ui.NewSignalFunc[[]engine.Attachment](nil, nil),
		calendarData:            ui.NewSignalFunc[*engine.CalendarRangeResult](&engine.CalendarRangeResult{}, nil),
		todayCalData:            ui.NewSignalFunc[*engine.CalendarRangeResult](&engine.CalendarRangeResult{}, nil),
		todaySuggestions:        ui.NewSignalFunc[*engine.TodaySuggestions](&engine.TodaySuggestions{}, nil),
		subscriptions:           ui.NewSignalFunc[[]engine.CalendarSubscription](nil, nil),
		workdayProfiles:         ui.NewSignalFunc[[]engine.WorkdayProfile](nil, nil),
		conflicts:               ui.NewSignalFunc[[]engine.ConflictCopy](nil, nil),

		todayCount:             ui.NewSignal(0),
		inboxCount:             ui.NewSignal(0),
		suggestionCount:        ui.NewSignal(0),
		overdueSuggestionCount: ui.NewSignal(0),
		conflictCount:          ui.NewSignal(0),
		pendingCount:           ui.NewSignal(0),
		lastPulledSeq:          ui.NewSignal[int64](0),
		syncStatus:             ui.NewSignal(status),
		syncing:                ui.NewSignal(false),
		lastSyncSummary:        ui.NewSignal("尚未同步"),
		vaultUnlocked:          ui.NewSignal(false),
		hasKeyBundle:           ui.NewSignal(cfg.KeyBundle != nil),
		generatedRecoveryKey:   ui.NewSignal(""),

		showNewListModal: ui.NewSignal(false),
		paletteState: func() *command.State {
			st := command.NewState()
			st.Label = "命令面板"
			st.Placeholder = "搜索任务、跳转视图或执行命令… (⌘K)"
			st.EmptyText = "未找到匹配的命令或任务"
			st.Width = 580
			st.Height = 340
			return st
		}(),
		showNewTagModal:       ui.NewSignal(false),
		showNewEventModal:     ui.NewSignal(false),
		showNewSubModal:         ui.NewSignal(false),
		showDeleteConfirm:       ui.NewSignal(false),
		showDeleteListConfirm:   ui.NewSignal(false),
		showParentCompleteModal: ui.NewSignal(false),

		mobileTab:           ui.NewSignal(0),
		mobileDrawerOpen:    ui.NewSignal(false),
		mobileInspectorOpen: ui.NewSignal(false),
		mobilePoolSheetOpen: ui.NewSignal(false),
	}
	app.RefreshAll()
	return app
}

func startOfWeekMonday(t time.Time) time.Time {
	loc := t.Location()
	y, m, d := t.Date()
	base := time.Date(y, m, d, 0, 0, 0, 0, loc)
	offset := (int(base.Weekday()) + 6) % 7 // Monday = 0
	return base.AddDate(0, 0, -offset)
}

func (a *App) todayStr() string {
	return a.nowFn().Format("2006-01-02")
}

// setCalendarFocusDate updates calFocusDate and keeps weekStart aligned to its Monday.
func (a *App) setCalendarFocusDate(d time.Time) {
	day := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, d.Location())
	a.calFocusDate.Set(day)
	a.weekStart.Set(startOfWeekMonday(day))
	a.RefreshAll()
}

func isCalendarNav(nav string) bool {
	return nav == "calendar" || strings.HasPrefix(nav, "cal:") || strings.HasPrefix(nav, "sub:")
}

func isReadOnlySubNav(nav string) bool {
	return strings.HasPrefix(nav, "sub:")
}

func (a *App) subByID(id string) (engine.CalendarSubscription, bool) {
	if id == "" {
		return engine.CalendarSubscription{}, false
	}
	for _, sub := range a.subscriptions.Peek() {
		if sub.ID == id {
			return sub, true
		}
	}
	return engine.CalendarSubscription{}, false
}

func subEventKey(sev engine.CachedSubEvent) string {
	return sev.SubscriptionID + "|" + sev.UID + "|" + sev.RecurrenceID + "|" + sev.StartAt
}

// IsCalendarHidden reports whether a self-created calendar is toggled off in the unified calendar overlay.
func (a *App) IsCalendarHidden(calID string) bool {
	if calID == "" || a.hiddenCalIDs == nil {
		return false
	}
	return a.hiddenCalIDs[calID]
}

// ToggleCalendarVisibility toggles a self-created calendar's visibility in the unified calendar view.
func (a *App) ToggleCalendarVisibility(calID string) {
	if calID == "" {
		return
	}
	if a.hiddenCalIDs == nil {
		a.hiddenCalIDs = make(map[string]bool)
	}
	if a.hiddenCalIDs[calID] {
		delete(a.hiddenCalIDs, calID)
	} else {
		a.hiddenCalIDs[calID] = true
	}
	var ids []string
	for id, hidden := range a.hiddenCalIDs {
		if hidden {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	a.cfg.HiddenCalendarIDs = ids
	_ = SaveConfig(a.configPath, a.cfg)
	a.hiddenCalRev.Update(func(v int) int { return v + 1 })
}

// SetSubscriptionEnabled toggles whether an external ICS subscription overlays in the unified calendar view.
func (a *App) SetSubscriptionEnabled(c *ui.Context, subID string, enabled bool) {
	if subID == "" {
		return
	}
	if err := a.eng.UpdateEntityFields(protocol.EntityCalendarSubscription, subID, map[string]any{"enabled": enabled}); err != nil {
		if c != nil {
			c.Toast("切换订阅显示失败: " + err.Error())
		}
		return
	}
	a.RefreshAll()
}

func (a *App) listByID(id string) (engine.List, bool) {
	if id == "" {
		return engine.List{}, false
	}
	for _, l := range a.lists.Peek() {
		if l.ID == id {
			return l, true
		}
	}
	return engine.List{}, false
}

// openNewEventModal pre-fills the Event dialog fields and opens it.
func (a *App) openNewEventModal(date, startHHMM, endHHMM string, allDay bool) {
	if date == "" {
		date = a.calFocusDate.Peek().Format("2006-01-02")
	}
	if startHHMM == "" {
		startHHMM = "18:00"
	}
	if endHHMM == "" {
		endHHMM = "20:00"
	}
	calID := ""
	if nav := a.navID.Peek(); strings.HasPrefix(nav, "cal:") {
		calID = strings.TrimPrefix(nav, "cal:")
	}
	a.draftEventCalID.Set(calID)
	a.draftEventDate.Set(date)
	a.draftEventStart.Set(startHHMM)
	a.draftEventEnd.Set(endHHMM)
	a.draftEventAllDay.Set(allDay)
	a.showNewEventModal.Set(true)
}

// OpenSettings switches the main workspace to the dedicated Settings view on tab.
func (a *App) OpenSettings(tab int) {
	a.inspectorFullPage.Set(false)
	if cur := a.navID.Peek(); cur != "" && cur != "settings" {
		a.prevNavID = cur
	}
	if tab >= 0 && tab <= 4 {
		a.settingsTab.Set(tab)
	}
	a.navID.Set("settings")
}

// CloseSettings returns from Settings back to the previously viewed section.
func (a *App) CloseSettings() {
	target := a.prevNavID
	if target == "" || target == "settings" {
		target = "today"
	}
	a.navID.Set(target)
	a.RefreshAll()
}

// applyThemeMode updates c's active theme and optionally persists cfg.Theme.
func (a *App) applyThemeMode(c *ui.Context, mode int, persist bool) {
	if c != nil {
		switch mode {
		case 1:
			c.SetTheme(ThingsLightTheme())
		case 2:
			c.SetTheme(ThingsDarkTheme())
		default:
			c.SetThemes(ThingsLightTheme(), ThingsDarkTheme())
		}
	}
	if persist {
		a.cfg.Theme = themeStringFromMode(mode)
		_ = SaveConfig(a.configPath, a.cfg)
	}
}

// setShowInspector updates inspector visibility and persists it into ClientConfig.
func (a *App) setShowInspector(on bool) {
	a.showInspector.Set(on)
	v := on
	a.cfg.ShowInspector = &v
	_ = SaveConfig(a.configPath, a.cfg)
}

// ToggleInspector flips visibility of the right detail inspector pane.
func (a *App) ToggleInspector() {
	a.setShowInspector(!a.showInspector.Peek())
}

// ToggleInspectorFullPage toggles the Notion-style Full Page view for the Inspector.
func (a *App) ToggleInspectorFullPage() {
	next := !a.inspectorFullPage.Peek()
	if next && !a.showInspector.Peek() {
		a.setShowInspector(true)
	}
	a.inspectorFullPage.Set(next)
}

func (a *App) bumpInspectorPropsRev() {
	a.inspectorPropsRev.Set(a.inspectorPropsRev.Peek() + 1)
}

// RevealInspectorProperty temporarily reveals a built-in property row on entityKey even if unset.
func (a *App) RevealInspectorProperty(entityKey, propKey string) {
	if entityKey == "" || propKey == "" {
		return
	}
	if a.inspectorRevealedProps == nil {
		a.inspectorRevealedProps = make(map[string]map[string]bool)
	}
	set := a.inspectorRevealedProps[entityKey]
	if set == nil {
		set = make(map[string]bool)
		a.inspectorRevealedProps[entityKey] = set
	}
	if !set[propKey] {
		set[propKey] = true
		a.bumpInspectorPropsRev()
	}
}

// HideInspectorProperty clears the temporary reveal flag for a built-in property row on entityKey.
func (a *App) HideInspectorProperty(entityKey, propKey string) {
	if a.inspectorRevealedProps == nil {
		return
	}
	if set := a.inspectorRevealedProps[entityKey]; set != nil && set[propKey] {
		delete(set, propKey)
		a.bumpInspectorPropsRev()
	}
}

// IsInspectorPropertyRevealed reports whether propKey was explicitly revealed on entityKey.
func (a *App) IsInspectorPropertyRevealed(entityKey, propKey string) bool {
	if a.inspectorRevealedProps == nil {
		return false
	}
	return a.inspectorRevealedProps[entityKey][propKey]
}

// SetInspectorRichExpanded persists whether an inline rich property editor (deps/recurrence/timeblocks) is expanded.
func (a *App) SetInspectorRichExpanded(entityKey, propKey string, open bool) {
	if entityKey == "" || propKey == "" {
		return
	}
	if a.inspectorExpandedRichProps == nil {
		a.inspectorExpandedRichProps = make(map[string]map[string]bool)
	}
	set := a.inspectorExpandedRichProps[entityKey]
	if open {
		if set == nil {
			set = make(map[string]bool)
			a.inspectorExpandedRichProps[entityKey] = set
		}
		if !set[propKey] {
			set[propKey] = true
			a.bumpInspectorPropsRev()
		}
		return
	}
	if set != nil && set[propKey] {
		delete(set, propKey)
		a.bumpInspectorPropsRev()
	}
}

// IsInspectorRichExpanded reports whether an inline rich property editor is currently expanded.
func (a *App) IsInspectorRichExpanded(entityKey, propKey string) bool {
	if a.inspectorExpandedRichProps == nil {
		return false
	}
	return a.inspectorExpandedRichProps[entityKey][propKey]
}

// SetCalendarViewMode switches between Month/Week/Day calendar views and refreshes the viewport range.
func (a *App) SetCalendarViewMode(mode int) {
	a.calViewMode.Set(mode)
	a.RefreshAll()
}

// inspectorReveal opens the right inspector drawer (desktop split pane or mobile sheet).
func (a *App) inspectorReveal(c *ui.Context) {
	if isCompactViewportPeek(c) {
		a.mobileInspectorOpen.Set(true)
	} else if !a.showInspector.Peek() {
		a.showInspector.Set(true)
	}
}

// syncInspectorTop mirrors the top frame of inspectorStack into the active selection signals.
func (a *App) syncInspectorTop() {
	stack := a.inspectorStack.Peek()
	if len(stack) == 0 {
		a.lastSyncedInspectorTask = ""
		a.selectedListID.Set("")
		a.selectedTaskID.Set("")
		a.selectedEventID.Set("")
		a.selectedSubID.Set("")
		a.selectedSubEvent.Set(nil)
	} else {
		top := stack[len(stack)-1]
		switch top.Kind {
		case TargetProject:
			a.lastSyncedInspectorTask = ""
			a.selectedListID.Set(top.ID)
			a.selectedTaskID.Set("")
			a.selectedEventID.Set("")
			a.selectedSubID.Set("")
			a.selectedSubEvent.Set(nil)
		case TargetTask:
			a.lastSyncedInspectorTask = top.ID
			a.selectedListID.Set("")
			a.selectedTaskID.Set(top.ID)
			a.selectedEventID.Set("")
			a.selectedSubID.Set("")
			a.selectedSubEvent.Set(nil)
		case TargetEvent:
			a.lastSyncedInspectorTask = ""
			a.selectedListID.Set("")
			a.selectedTaskID.Set("")
			a.selectedEventID.Set(top.ID)
			a.selectedSubID.Set("")
			a.selectedSubEvent.Set(nil)
		case TargetSubscription:
			a.lastSyncedInspectorTask = ""
			a.selectedListID.Set("")
			a.selectedTaskID.Set("")
			a.selectedEventID.Set("")
			a.selectedSubID.Set(top.ID)
			a.selectedSubEvent.Set(nil)
		case TargetSubEvent:
			a.lastSyncedInspectorTask = ""
			a.selectedListID.Set("")
			a.selectedTaskID.Set("")
			a.selectedEventID.Set("")
			a.selectedSubID.Set("")
		default:
			a.lastSyncedInspectorTask = ""
			a.selectedListID.Set("")
			a.selectedTaskID.Set("")
			a.selectedEventID.Set("")
			a.selectedSubID.Set("")
			a.selectedSubEvent.Set(nil)
		}
	}
	a.RefreshSelection()
}

// buildTaskInspectorStack constructs the natural breadcrumb trail [Project?, Ancestors..., Task].
func (a *App) buildTaskInspectorStack(taskID string) []InspectorEntry {
	if taskID == "" {
		return nil
	}
	graph := a.taskGraph.Peek()
	var chain []engine.Task
	var rootListID string
	if graph != nil {
		chain = graph.AncestorChain(taskID)
		if t, ok := graph.ByID[taskID]; ok {
			if len(chain) > 0 && chain[0].ListID != nil && *chain[0].ListID != "" {
				rootListID = *chain[0].ListID
			} else if t.ListID != nil && *t.ListID != "" {
				rootListID = *t.ListID
			}
		}
	}
	if rootListID == "" {
		if t, err := a.eng.GetTask(taskID); err == nil && !t.Deleted && t.ListID != nil && *t.ListID != "" {
			rootListID = *t.ListID
		}
	}
	stack := make([]InspectorEntry, 0, len(chain)+2)
	if rootListID != "" {
		stack = append(stack, InspectorEntry{Kind: TargetProject, ID: rootListID})
	}
	for _, anc := range chain {
		stack = append(stack, InspectorEntry{Kind: TargetTask, ID: anc.ID})
	}
	stack = append(stack, InspectorEntry{Kind: TargetTask, ID: taskID})
	return stack
}

// OpenProjectInspector opens the unified Inspector Drawer on a Project (List) summary & metadata form.
func (a *App) OpenProjectInspector(c *ui.Context, listID string) {
	if listID == "" {
		a.CloseInspectorDrawer(c)
		return
	}
	a.inspectorStack.Set([]InspectorEntry{{Kind: TargetProject, ID: listID}})
	a.syncInspectorTop()
	a.inspectorReveal(c)
}

// OpenTaskInspector opens the unified Inspector Drawer on taskID with its full Project/Parent breadcrumb stack.
func (a *App) OpenTaskInspector(c *ui.Context, taskID string) {
	if taskID == "" {
		a.CloseInspectorDrawer(c)
		return
	}
	a.inspectorStack.Set(a.buildTaskInspectorStack(taskID))
	a.syncInspectorTop()
	a.inspectorReveal(c)
}

// PushInspectorTask pushes a subtask (or task) onto the current Inspector Drawer navigation stack
// so users can drill down inside the drawer and backtrack via breadcrumbs.
func (a *App) PushInspectorTask(c *ui.Context, taskID string) {
	if taskID == "" {
		return
	}
	cur := a.inspectorStack.Peek()
	for i, entry := range cur {
		if entry.Kind == TargetTask && entry.ID == taskID {
			a.PopInspectorTo(c, i)
			return
		}
	}
	if len(cur) == 0 {
		a.OpenTaskInspector(c, taskID)
		return
	}
	next := make([]InspectorEntry, len(cur)+1)
	copy(next, cur)
	next[len(cur)] = InspectorEntry{Kind: TargetTask, ID: taskID}
	a.inspectorStack.Set(next)
	a.syncInspectorTop()
	a.inspectorReveal(c)
}

// PopInspectorTo truncates the Inspector Drawer navigation stack back to index idx.
func (a *App) PopInspectorTo(c *ui.Context, idx int) {
	cur := a.inspectorStack.Peek()
	if idx < 0 || idx >= len(cur) {
		return
	}
	next := make([]InspectorEntry, idx+1)
	copy(next, cur[:idx+1])
	a.inspectorStack.Set(next)
	a.syncInspectorTop()
	a.inspectorReveal(c)
}

// PopInspectorBack pops one level in the Inspector Drawer stack or closes the drawer if at root.
func (a *App) PopInspectorBack(c *ui.Context) {
	cur := a.inspectorStack.Peek()
	if len(cur) > 1 {
		a.PopInspectorTo(c, len(cur)-2)
		return
	}
	a.CloseInspectorDrawer(c)
}

// OpenEventInspector opens the unified Inspector Drawer for a Calendar Event.
func (a *App) OpenEventInspector(c *ui.Context, eventID string) {
	if eventID == "" {
		a.CloseInspectorDrawer(c)
		return
	}
	a.inspectorStack.Set([]InspectorEntry{{Kind: TargetEvent, ID: eventID}})
	a.syncInspectorTop()
	a.inspectorReveal(c)
}

// OpenSubscriptionInspector opens the unified Inspector Drawer on a read-only external ICS subscription.
func (a *App) OpenSubscriptionInspector(c *ui.Context, subID string) {
	if subID == "" {
		a.CloseInspectorDrawer(c)
		return
	}
	a.inspectorStack.Set([]InspectorEntry{{Kind: TargetSubscription, ID: subID}})
	a.syncInspectorTop()
	a.inspectorReveal(c)
}

// OpenSubEventInspector opens the unified Inspector Drawer on a read-only subscribed event with its parent subscription breadcrumb.
func (a *App) OpenSubEventInspector(c *ui.Context, sev engine.CachedSubEvent) {
	cp := sev
	a.selectedSubEvent.Set(&cp)
	a.inspectorStack.Set([]InspectorEntry{
		{Kind: TargetSubscription, ID: sev.SubscriptionID},
		{Kind: TargetSubEvent, ID: subEventKey(sev)},
	})
	a.syncInspectorTop()
	a.inspectorReveal(c)
}

// CloseInspectorDrawer clears the active inspector selection/stack and collapses the drawer.
func (a *App) CloseInspectorDrawer(c *ui.Context) {
	a.inspectorFullPage.Set(false)
	a.inspectorRevealedProps = make(map[string]map[string]bool)
	a.inspectorExpandedRichProps = make(map[string]map[string]bool)
	a.bumpInspectorPropsRev()
	a.inspectorStack.Set(nil)
	a.syncInspectorTop()
	a.mobileInspectorOpen.Set(false)
	if a.showInspector.Peek() {
		a.showInspector.Set(false)
	}
}

// SelectTaskAndReveal selects taskID for the unified Inspector Drawer and opens it.
func (a *App) SelectTaskAndReveal(c *ui.Context, taskID string) {
	a.OpenTaskInspector(c, taskID)
}

// SelectEventAndReveal selects eventID for the unified Inspector Drawer and opens it.
func (a *App) SelectEventAndReveal(c *ui.Context, eventID string) {
	a.OpenEventInspector(c, eventID)
}

// NavigateMobileTab switches the active workspace view to match mobile bottom tab index idx.
func (a *App) NavigateMobileTab(c *ui.Context, idx int) {
	switch idx {
	case 0:
		a.navID.Set("today")
		a.RefreshAll()
	case 1:
		a.navID.Set("inbox")
		a.RefreshAll()
	case 2:
		if isCompactViewportPeek(c) && a.calViewMode.Peek() == calModeWeek {
			a.calViewMode.Set(calModeDay)
		}
		a.navID.Set("calendar")
		a.RefreshAll()
	case 3:
		a.navID.Set("all")
		a.RefreshAll()
	case 4:
		a.OpenSettings(0)
	}
}

func (a *App) syncMobileTabFromNav(nav string) {
	target := -1
	switch {
	case nav == "today":
		target = 0
	case nav == "inbox":
		target = 1
	case isCalendarNav(nav):
		target = 2
	case nav == "all":
		target = 3
	case nav == "settings":
		target = 4
	}
	if a.mobileTab.Peek() != target {
		a.mobileTab.Set(target)
	}
}

// AddTaskToTodayWithToast schedules task t into My Day (preserving existing due_date).
func (a *App) AddTaskToTodayWithToast(c *ui.Context, t engine.Task) {
	if err := a.eng.AddTaskToToday(t.ID, a.todayStr()); err != nil {
		if c != nil {
			c.Toast("加入今日失败: " + err.Error())
		}
		return
	}
	a.RefreshAll()
	if c != nil {
		c.Toast("已将「" + t.Title + "」添加到今天")
	}
}

// RemoveTaskFromTodayWithToast clears start_date from task t while preserving due_date.
func (a *App) RemoveTaskFromTodayWithToast(c *ui.Context, t engine.Task) {
	if err := a.eng.RemoveTaskFromToday(t.ID); err != nil {
		if c != nil {
			c.Toast("移出今日失败: " + err.Error())
		}
		return
	}
	a.RefreshAll()
	if c != nil {
		c.Toast("已将「" + t.Title + "」移出今日")
	}
}

// RefreshAll reloads all UI signals from SQLite cleanly without holding tracked reads.
func (a *App) RefreshAll() {
	today := a.todayStr()

	lists, _ := a.eng.ListLists()
	a.lists.Set(lists)

	tags, _ := a.eng.ListTags()
	a.tags.Set(tags)

	allTasks, _ := a.eng.GetAllNonDeletedTasks()
	allDeps, _ := a.eng.GetAllTaskDependencies()
	tagMap, _ := a.eng.GetAllTaskTagMap()
	graph := BuildTaskGraph(allTasks, allDeps).WithTaskTags(tagMap)
	a.taskGraph.Set(graph)

	todayTasks, _ := a.eng.GetMyDayTasks(today)
	filteredToday := graph.FilterTopLevelForView("today", "", todayTasks)
	a.todayCount.Set(len(filteredToday))

	sugg, err := a.eng.GetTodaySuggestions(today)
	if err != nil || sugg == nil {
		sugg = &engine.TodaySuggestions{}
	}
	a.todaySuggestions.Set(sugg)
	a.overdueSuggestionCount.Set(len(sugg.Overdue))
	a.suggestionCount.Set(len(sugg.Overdue) + len(sugg.NoDate) + len(sugg.Upcoming))

	inboxTasks, _ := a.eng.GetInboxTasks()
	filteredInbox := graph.FilterTopLevelForView("inbox", "", inboxTasks)
	activeInbox := 0
	for _, t := range filteredInbox {
		if t.Status == "todo" || t.Status == "doing" {
			activeInbox++
		}
	}
	a.inboxCount.Set(activeInbox)

	activePool, _ := a.eng.GetAllActiveTasks()
	a.activePoolTasks.Set(activePool)

	// Load current task list matching searchQuery or navID
	q := strings.TrimSpace(a.searchQuery.Peek())
	nav := a.navID.Peek()
	var viewTasks []engine.Task
	if q != "" {
		viewTasks, _ = a.eng.SearchTasks(q)
	} else {
		switch {
		case nav == "today":
			viewTasks = todayTasks
		case nav == "inbox":
			viewTasks = inboxTasks
		case nav == "all":
			viewTasks = activePool
		case nav == "completed":
			viewTasks, _ = a.eng.GetCompletedTasks(200)
		case strings.HasPrefix(nav, "list:"):
			viewTasks, _ = a.eng.GetTasksByList(strings.TrimPrefix(nav, "list:"))
		case strings.HasPrefix(nav, "tag:"):
			viewTasks, _ = a.eng.GetTasksByTag(strings.TrimPrefix(nav, "tag:"))
		default:
			viewTasks = activePool
		}
	}
	matched := make(map[string]bool, len(viewTasks))
	for _, vt := range viewTasks {
		matched[vt.ID] = true
	}
	a.matchedViewTaskIDs.Set(matched)

	focusRoot := a.focusRootTaskID.Peek()
	if focusRoot != "" {
		if _, exists := graph.ByID[focusRoot]; exists {
			a.tasks.Set(graph.Children(focusRoot))
		} else {
			a.focusRootTaskID.Set("")
			a.tasks.Set(graph.FilterTopLevelForView(nav, q, viewTasks))
		}
	} else {
		a.tasks.Set(graph.FilterTopLevelForView(nav, q, viewTasks))
	}

	// Today view independent Events banner range [today, today+1d)
	now := a.nowFn()
	todayStartUTC := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	todayCal, err := a.eng.GetCalendarRange(todayStartUTC, todayStartUTC.AddDate(0, 0, 1))
	if err != nil || todayCal == nil {
		todayCal = &engine.CalendarRangeResult{}
	}
	a.todayCalData.Set(todayCal)

	// Calendar range for current mode & focus date (Month grid or Week/Day bounds)
	calStart, calEnd := CalendarQueryBounds(a.calViewMode.Peek(), a.calFocusDate.Peek())
	calRange, err := a.eng.GetCalendarRange(calStart, calEnd)
	if err != nil || calRange == nil {
		calRange = &engine.CalendarRangeResult{}
	}
	a.calendarData.Set(calRange)

	if strings.HasPrefix(nav, "sub:") {
		solo, _ := a.eng.GetSubscriptionEventsInRange(strings.TrimPrefix(nav, "sub:"), calStart, calEnd)
		a.soloSubEvents.Set(solo)
	} else {
		a.soloSubEvents.Set(nil)
	}

	subs, _ := a.eng.ListCalendarSubscriptions()
	a.subscriptions.Set(subs)

	a.RefreshSelection()

	profiles, _ := a.eng.ListWorkdayProfiles()
	a.workdayProfiles.Set(profiles)

	conflicts, _ := a.eng.GetAllUnresolvedConflicts()
	a.conflicts.Set(conflicts)
	a.conflictCount.Set(len(conflicts))

	pending, _ := a.eng.PendingDeltaCount()
	a.pendingCount.Set(pending)

	seq, _ := a.eng.LastPulledSeq()
	a.lastPulledSeq.Set(seq)
}

// RefreshSelection reloads only the currently selected Project/Task/Event inspector signals.
func (a *App) RefreshSelection() {
	graph := a.taskGraph.Peek()

	selListID := a.selectedListID.Peek()
	if selListID != "" {
		if l, err := a.eng.GetList(selListID); err == nil && !l.Deleted {
			a.selectedList.Set(&l)
		} else {
			a.selectedList.Set(nil)
		}
	} else {
		a.selectedList.Set(nil)
	}

	selTaskID := a.selectedTaskID.Peek()
	if selTaskID != "" {
		if t, err := a.eng.GetTask(selTaskID); err == nil && !t.Deleted {
			a.selectedTask.Set(&t)
			if p, ok := graph.Parent(t.ID); ok {
				a.selectedTaskParent.Set(p)
			} else {
				a.selectedTaskParent.Set(nil)
			}
			subs, _ := a.eng.GetSubtasks(t.ID)
			a.subtasks.Set(subs)
			a.selectedTaskPrereqs.Set(graph.DirectPrereqEntries(t.ID))
			a.selectedTaskDependents.Set(graph.DirectDependents(t.ID))
			a.selectedTaskBlockers.Set(graph.EffectiveBlockers(t.ID))
			tTags, _ := a.eng.GetTagsForTask(t.ID)
			a.selectedTaskTags.Set(tTags)
			tBlocks, _ := a.eng.GetTimeBlocksForTask(t.ID)
			a.selectedTaskBlocks.Set(tBlocks)
			tAtts, _ := a.eng.GetAttachmentsForTask(t.ID)
			a.selectedTaskAttachments.Set(tAtts)
		} else {
			a.selectedTask.Set(nil)
			a.selectedTaskParent.Set(nil)
			a.subtasks.Set(nil)
			a.selectedTaskPrereqs.Set(nil)
			a.selectedTaskDependents.Set(nil)
			a.selectedTaskBlockers.Set(nil)
			a.selectedTaskTags.Set(nil)
			a.selectedTaskBlocks.Set(nil)
			a.selectedTaskAttachments.Set(nil)
		}
	} else {
		a.selectedTask.Set(nil)
		a.selectedTaskParent.Set(nil)
		a.subtasks.Set(nil)
		a.selectedTaskPrereqs.Set(nil)
		a.selectedTaskDependents.Set(nil)
		a.selectedTaskBlockers.Set(nil)
		a.selectedTaskTags.Set(nil)
		a.selectedTaskBlocks.Set(nil)
		a.selectedTaskAttachments.Set(nil)
	}

	selEvID := a.selectedEventID.Peek()
	if selEvID != "" {
		if ev, err := a.eng.GetEvent(selEvID); err == nil && !ev.Deleted {
			a.selectedEvent.Set(&ev)
		} else {
			a.selectedEvent.Set(nil)
		}
	} else {
		a.selectedEvent.Set(nil)
	}

	selSubID := a.selectedSubID.Peek()
	if selSubID != "" {
		if sub, err := a.eng.GetCalendarSubscription(selSubID); err == nil && !sub.Deleted {
			a.selectedSub.Set(&sub)
		} else {
			a.selectedSub.Set(nil)
		}
	} else {
		a.selectedSub.Set(nil)
	}

	if sev := a.selectedSubEvent.Peek(); sev != nil {
		if sub, err := a.eng.GetCalendarSubscription(sev.SubscriptionID); err != nil || sub.Deleted {
			a.selectedSubEvent.Set(nil)
		}
	}
}

func (a *App) runAsync(c *ui.Context, work func() func()) {
	if a.inlineAsync || c == nil {
		apply := work()
		if apply != nil {
			apply()
		}
		return
	}
	go func() {
		apply := work()
		if apply != nil {
			c.Post(apply)
		}
	}()
}

// SaveServerSettings persists server URL and token and reinitializes syncer if unlocked.
func (a *App) SaveServerSettings(serverURL, authToken string) error {
	a.cfg.ServerURL = strings.TrimSpace(serverURL)
	a.cfg.AuthToken = strings.TrimSpace(authToken)
	if err := SaveConfig(a.configPath, a.cfg); err != nil {
		return err
	}
	if len(a.dek) == protocol.DEKSize && a.cfg.ServerURL != "" {
		s, err := engine.NewSyncer(a.eng, a.cfg.ServerURL, a.cfg.AuthToken, a.dek, a.cfg.KeyID, a.httpClient)
		if err != nil {
			return err
		}
		a.syncer = s
		a.syncStatus.Set("已解锁待同步")
	} else if a.cfg.ServerURL == "" {
		a.syncer = nil
		a.syncStatus.Set("本地离线")
	}
	return nil
}

func (a *App) finishVaultUnlock(dek []byte, bundle protocol.KeyBundle) error {
	a.dek = dek
	a.cfg.KeyBundle = &bundle
	a.cfg.KeyID = bundle.KeyID
	if err := SaveConfig(a.configPath, a.cfg); err != nil {
		return err
	}
	a.hasKeyBundle.Set(true)
	a.vaultUnlocked.Set(true)
	if a.cfg.ServerURL != "" {
		s, err := engine.NewSyncer(a.eng, a.cfg.ServerURL, a.cfg.AuthToken, dek, bundle.KeyID, a.httpClient)
		if err != nil {
			return err
		}
		a.syncer = s
		a.syncStatus.Set("已解锁待同步")
	} else {
		a.syncStatus.Set("加密库已解锁（离线）")
	}
	return nil
}

// CreateVault creates a new dual-layer KeyBundle, stores it locally, and uploads it if server is configured.
func (a *App) CreateVault(c *ui.Context, masterPassword string, onDone func(recoveryKey string, err error)) {
	if strings.TrimSpace(masterPassword) == "" {
		if onDone != nil {
			onDone("", fmt.Errorf("主密码不能为空"))
		}
		return
	}
	serverURL := a.cfg.ServerURL
	authToken := a.cfg.AuthToken
	keyID := a.cfg.KeyID
	params := a.argonParams

	a.syncing.Set(true)
	a.runAsync(c, func() func() {
		dek, recKey, bundle, err := protocol.CreateVault(masterPassword, keyID, params)
		if err == nil && serverURL != "" {
			if s, sErr := engine.NewSyncer(a.eng, serverURL, authToken, dek, bundle.KeyID, a.httpClient); sErr == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				err = s.UploadKeyBundle(ctx, bundle)
				cancel()
			} else {
				err = sErr
			}
		}
		return func() {
			a.syncing.Set(false)
			if err == nil {
				err = a.finishVaultUnlock(dek, bundle)
				if err == nil {
					a.generatedRecoveryKey.Set(recKey)
				}
			}
			if onDone != nil {
				onDone(recKey, err)
			}
		}
	})
}

// UnlockVault unlocks the KeyBundle (fetching from server first if missing locally) via password or recovery key.
func (a *App) UnlockVault(c *ui.Context, secret string, byRecovery bool, onDone func(err error)) {
	bundlePtr := a.cfg.KeyBundle
	serverURL := a.cfg.ServerURL
	authToken := a.cfg.AuthToken

	a.syncing.Set(true)
	a.runAsync(c, func() func() {
		var bundle protocol.KeyBundle
		var err error
		if bundlePtr != nil {
			bundle = *bundlePtr
		} else if serverURL != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			bundle, err = engine.FetchKeyBundle(ctx, serverURL, authToken, a.httpClient)
			cancel()
		} else {
			err = fmt.Errorf("本地和服务端均未找到 KeyBundle，请先创建加密库")
		}

		var dek []byte
		if err == nil {
			if byRecovery {
				dek, err = protocol.UnlockWithRecoveryKey(bundle, secret)
			} else {
				dek, err = protocol.UnlockWithPassword(bundle, secret)
			}
		}
		return func() {
			a.syncing.Set(false)
			if err == nil {
				err = a.finishVaultUnlock(dek, bundle)
			}
			if onDone != nil {
				onDone(err)
			}
		}
	})
}

// RunSync triggers Pull-Apply-Push synchronization in the background and refreshes UI state.
func (a *App) RunSync(c *ui.Context, onDone func(stats engine.SyncStats, err error)) {
	if a.syncer == nil {
		if onDone != nil {
			onDone(engine.SyncStats{}, fmt.Errorf("请先配置服务端地址并解锁加密库"))
		}
		return
	}
	syncer := a.syncer
	a.syncing.Set(true)
	a.syncStatus.Set("同步中...")

	a.runAsync(c, func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		stats, err := syncer.SyncOnce(ctx)
		cancel()
		return func() {
			a.syncing.Set(false)
			if err != nil {
				if engine.IsClockDriftError(err) {
					a.syncStatus.Set("时钟漂移警告 (422)")
				} else {
					a.syncStatus.Set("同步失败")
				}
				a.lastSyncSummary.Set(err.Error())
			} else {
				a.syncStatus.Set("已同步")
				a.lastSyncSummary.Set(fmt.Sprintf("拉取 %d 条 · 推送 %d 条 · %s",
					stats.PulledChanges, stats.PushedChanges, a.nowFn().Format("15:04:05")))
				a.RefreshAll()
			}
			if onDone != nil {
				onDone(stats, err)
			}
		}
	})
}

// UploadSnapshot exports and uploads an encrypted full snapshot to the server.
func (a *App) UploadSnapshot(c *ui.Context, onDone func(baseSeq int64, err error)) {
	if a.syncer == nil {
		if onDone != nil {
			onDone(0, fmt.Errorf("请先配置服务端地址并解锁加密库"))
		}
		return
	}
	syncer := a.syncer
	a.syncing.Set(true)
	a.runAsync(c, func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		seq, err := syncer.UploadSnapshot(ctx)
		cancel()
		return func() {
			a.syncing.Set(false)
			if onDone != nil {
				onDone(seq, err)
			}
		}
	})
}

// RefreshSubscriptions fetches all enabled external ICS subscriptions into local-only cache.
func (a *App) RefreshSubscriptions(c *ui.Context, onDone func(refreshed int, err error)) {
	subs := a.subscriptions.Peek()
	client := a.httpClient
	a.runAsync(c, func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		count := 0
		var lastErr error
		for _, sub := range subs {
			if !sub.Enabled || sub.Deleted {
				continue
			}
			if err := a.eng.RefreshSubscription(ctx, sub.ID, client); err != nil {
				lastErr = err
			} else {
				count++
			}
		}
		return func() {
			a.RefreshAll()
			if onDone != nil {
				onDone(count, lastErr)
			}
		}
	})
}

// RefreshSingleSubscription fetches one external ICS subscription into local-only cache asynchronously.
func (a *App) RefreshSingleSubscription(c *ui.Context, subID string, onDone func(err error)) {
	if subID == "" {
		return
	}
	client := a.httpClient
	a.runAsync(c, func() func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := a.eng.RefreshSubscription(ctx, subID, client)
		return func() {
			a.RefreshAll()
			if onDone != nil {
				onDone(err)
			}
		}
	})
}

// SeedSampleICSSubscription loads sample F1 & NBA public schedule events into subscription_events_cache
// so users can verify external read-only calendar rendering offline without network dependencies.
func (a *App) SeedSampleICSSubscription() error {
	sub, err := a.eng.CreateCalendarSubscription(engine.CalendarSubscription{
		Title:   "F1 & NBA 公共赛程示例",
		URL:     "https://example.com/public-sports.ics",
		Enabled: true,
	})
	if err != nil {
		return err
	}
	ws := a.weekStart.Peek()
	d1 := ws.AddDate(0, 0, 2)
	d2 := ws.AddDate(0, 0, 5)
	sample := fmt.Sprintf(
		"BEGIN:VCALENDAR\r\nVERSION:2.0\r\n"+
			"BEGIN:VEVENT\r\nUID:nba-sample-1\r\nDTSTART:%sT113000Z\r\nDTEND:%sT140000Z\r\nSUMMARY:NBA 焦点战：湖人 vs 勇士\r\nLOCATION:Crypto.com Arena\r\nEND:VEVENT\r\n"+
			"BEGIN:VEVENT\r\nUID:f1-sample-1\r\nDTSTART:%sT190000Z\r\nDTEND:%sT210000Z\r\nSUMMARY:F1 大奖赛正赛\r\nLOCATION:Yas Marina\r\nEND:VEVENT\r\n"+
			"END:VCALENDAR\r\n",
		d1.Format("20060102"), d1.Format("20060102"),
		d2.Format("20060102"), d2.Format("20060102"),
	)
	parsed, err := engine.ParseICS(strings.NewReader(sample), sub.ID, ws.AddDate(0, 0, -1), ws.AddDate(0, 0, 8), a.nowFn())
	if err != nil {
		return err
	}
	if err := a.eng.ReplaceSubscriptionCache(sub.ID, parsed); err != nil {
		return err
	}
	a.RefreshAll()
	return nil
}

// FocusTask selects taskID, expands its ancestor chain in the middle pane so it is visible,
// and ensures the current view contains the task (switching to "all" if needed).
func (a *App) FocusTask(taskID string) {
	if taskID == "" {
		return
	}
	graph := a.taskGraph.Peek()
	ancestors := graph.AncestorIDs(taskID)
	for _, ancID := range ancestors {
		a.expandedTasks.Add(ancID)
	}
	rootID := taskID
	if len(ancestors) > 0 {
		rootID = ancestors[len(ancestors)-1]
	}

	nav := a.navID.Peek()
	visibleInCurrent := false
	if !isCalendarNav(nav) && nav != "settings" {
		for _, vt := range a.tasks.Peek() {
			if vt.ID == taskID || vt.ID == rootID {
				visibleInCurrent = true
				break
			}
		}
	}
	if !visibleInCurrent {
		a.searchQuery.Set("")
		if t, ok := graph.ByID[taskID]; ok && (t.Status == "done" || t.Status == "canceled") {
			a.navID.Set("completed")
		} else {
			a.navID.Set("all")
		}
	}

	a.inspectorStack.Set(a.buildTaskInspectorStack(taskID))
	a.syncInspectorTop()
	a.showInspector.Set(true)
	a.RefreshAll()
}

// FocusSubtaskRoot drills the middle pane into taskID as the temporary root view (Rule 4).
func (a *App) FocusSubtaskRoot(taskID string) {
	if taskID == "" {
		return
	}
	a.focusRootTaskID.Set(taskID)
	a.RefreshAll()
}

// ExitFocusSubtaskRoot restores the middle pane back to the current navigation view.
func (a *App) ExitFocusSubtaskRoot() {
	if a.focusRootTaskID.Peek() == "" {
		return
	}
	a.focusRootTaskID.Set("")
	a.RefreshAll()
}

// PromoteSubtaskToTopLevel detaches a subtask from its parent (parent_id = nil) and optionally
// moves it to targetListID (if non-nil), appending its sort_key at top level (Rule 5).
func (a *App) PromoteSubtaskToTopLevel(c *ui.Context, t engine.Task, targetListID *string) {
	fields := map[string]any{
		"parent_id": nil,
		"sort_key":  a.nextAppendTaskSortKey(),
	}
	if targetListID != nil {
		if *targetListID == "" {
			fields["list_id"] = nil
		} else {
			fields["list_id"] = *targetListID
		}
	}
	if err := a.eng.UpdateTaskFields(t.ID, fields); err != nil {
		if c != nil {
			c.Toast("升级为独立任务失败: " + err.Error())
		}
		return
	}
	a.RefreshAll()
	if a.showInspector.Peek() && a.selectedTaskID.Peek() == t.ID {
		a.inspectorStack.Set(a.buildTaskInspectorStack(t.ID))
		a.syncInspectorTop()
	}
	if c != nil {
		c.Toast("已将「" + t.Title + "」升级为独立任务")
	}
}

// AddSubtask creates a full-featured child Task under parentID, auto-expands parentID,
// and refreshes projections.
func (a *App) AddSubtask(c *ui.Context, parentID, title string) (engine.Task, error) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return engine.Task{}, fmt.Errorf("子任务标题不能为空")
	}
	pid := parentID
	var listID *string
	if g := a.taskGraph.Peek(); g != nil {
		if p, ok := g.ByID[parentID]; ok && p.ListID != nil && *p.ListID != "" {
			lid := *p.ListID
			listID = &lid
		}
	}
	created, err := a.eng.CreateTask(engine.Task{
		Title:    trimmed,
		ParentID: &pid,
		ListID:   listID,
	})
	if err != nil {
		if c != nil {
			c.Toast("添加子任务失败: " + err.Error())
		}
		return engine.Task{}, err
	}
	a.expandedTasks.Add(parentID)
	a.dismissParentCompletePrompt(parentID)
	a.RefreshAll()
	return created, nil
}

func (a *App) showParentCompletePrompt(parentID string) {
	if parentID == "" {
		return
	}
	cur := a.parentCompletePrompts.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	next[parentID] = true
	a.parentCompletePrompts.Set(next)
}

func (a *App) dismissParentCompletePrompt(parentID string) {
	cur := a.parentCompletePrompts.Peek()
	if !cur[parentID] {
		return
	}
	next := make(map[string]bool, len(cur))
	for k, v := range cur {
		if k != parentID {
			next[k] = v
		}
	}
	a.parentCompletePrompts.Set(next)
}

// IndentSelectedTask handles Tab (Rule 5): indents the selected task to become a child
// of its immediate preceding sibling, preserving Fractional Indexing order.
func (a *App) IndentSelectedTask(c *ui.Context) bool {
	selID := a.selectedTaskID.Peek()
	if selID == "" {
		return false
	}
	graph := a.taskGraph.Peek()
	if graph == nil {
		return false
	}
	cur, ok := graph.ByID[selID]
	if !ok {
		return false
	}

	var siblings []engine.Task
	if cur.ParentID != nil && *cur.ParentID != "" {
		siblings = graph.Children(*cur.ParentID)
	} else {
		siblings = a.tasks.Peek()
	}

	idx := -1
	for i := range siblings {
		if siblings[i].ID == selID {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return false
	}
	prevSib := siblings[idx-1]
	if prevSib.ID == cur.ID || graph.SubtreeIDs(cur.ID)[prevSib.ID] {
		return false
	}

	lastKey := ""
	for _, ch := range graph.Children(prevSib.ID) {
		if ch.SortKey > lastKey {
			lastKey = ch.SortKey
		}
	}
	newKey, err := protocol.KeyBetween(lastKey, "")
	if err != nil {
		newKey = protocol.InitialKey()
	}

	fields := map[string]any{
		"parent_id": prevSib.ID,
		"sort_key":  newKey,
	}
	if prevSib.ListID != nil && *prevSib.ListID != "" && (cur.ListID == nil || *cur.ListID == "") {
		fields["list_id"] = *prevSib.ListID
	}
	if err := a.eng.UpdateTaskFields(cur.ID, fields); err != nil {
		if c != nil {
			c.Toast("缩进子任务失败: " + err.Error())
		}
		return false
	}
	a.expandedTasks.Add(prevSib.ID)
	a.dismissParentCompletePrompt(prevSib.ID)
	a.RefreshAll()
	if a.showInspector.Peek() && a.selectedTaskID.Peek() == cur.ID {
		a.inspectorStack.Set(a.buildTaskInspectorStack(cur.ID))
		a.syncInspectorTop()
	}
	if c != nil {
		c.Toast("已将「" + cur.Title + "」缩进至「" + prevSib.Title + "」下")
	}
	return true
}

// OutdentSelectedTask handles Shift+Tab (Rule 5): promotes the selected task one level up
// (attaching it to its grandparent, or to top level if its parent is a root task).
func (a *App) OutdentSelectedTask(c *ui.Context) bool {
	selID := a.selectedTaskID.Peek()
	if selID == "" {
		return false
	}
	graph := a.taskGraph.Peek()
	if graph == nil {
		return false
	}
	cur, ok := graph.ByID[selID]
	if !ok || cur.ParentID == nil || *cur.ParentID == "" {
		return false
	}

	var newParentVal any
	var newSortKey string
	if oldParent, hasParent := graph.ByID[*cur.ParentID]; hasParent && oldParent.ParentID != nil && *oldParent.ParentID != "" {
		gpID := *oldParent.ParentID
		newParentVal = gpID
		gpChildren := graph.Children(gpID)
		var prevKey, nextKey string
		for i, ch := range gpChildren {
			if ch.ID == oldParent.ID {
				prevKey = ch.SortKey
				if i+1 < len(gpChildren) {
					nextKey = gpChildren[i+1].SortKey
				}
				break
			}
		}
		if k, err := protocol.KeyBetween(prevKey, nextKey); err == nil {
			newSortKey = k
		} else {
			newSortKey = a.nextAppendTaskSortKey()
		}
	} else {
		newParentVal = nil
		newSortKey = a.nextAppendTaskSortKey()
	}

	if err := a.eng.UpdateTaskFields(cur.ID, map[string]any{
		"parent_id": newParentVal,
		"sort_key":  newSortKey,
	}); err != nil {
		if c != nil {
			c.Toast("提升层级失败: " + err.Error())
		}
		return false
	}
	a.RefreshAll()
	if a.showInspector.Peek() && a.selectedTaskID.Peek() == cur.ID {
		a.inspectorStack.Set(a.buildTaskInspectorStack(cur.ID))
		a.syncInspectorTop()
	}
	if c != nil {
		if newParentVal == nil {
			c.Toast("已将「" + cur.Title + "」提升为独立顶级任务")
		} else {
			c.Toast("已提升「" + cur.Title + "」层级")
		}
	}
	return true
}

// DropTaskOnSidebarTarget handles Rule 5 drag-and-drop onto left sidebar smart views or lists,
// clearing parent_id (promoting subtasks to standalone top-level tasks) and applying destination metadata.
func (a *App) DropTaskOnSidebarTarget(c *ui.Context, dropped engine.Task, navTarget string) {
	fields := map[string]any{
		"parent_id": nil,
		"sort_key":  a.nextAppendTaskSortKey(),
	}
	destLabel := ""
	switch {
	case navTarget == "inbox":
		fields["list_id"] = nil
		destLabel = "收件箱"
	case navTarget == "today":
		fields["start_date"] = a.todayStr()
		destLabel = "今日"
	case navTarget == "all":
		destLabel = "全部待办"
	case strings.HasPrefix(navTarget, "list:"):
		lid := strings.TrimPrefix(navTarget, "list:")
		fields["list_id"] = lid
		destLabel = "所选清单"
		for _, l := range a.lists.Peek() {
			if l.ID == lid {
				destLabel = l.Title
				break
			}
		}
	default:
		return
	}
	if err := a.eng.UpdateTaskFields(dropped.ID, fields); err != nil {
		if c != nil {
			c.Toast("移动任务失败: " + err.Error())
		}
		return
	}
	a.RefreshAll()
	if a.showInspector.Peek() && a.selectedTaskID.Peek() == dropped.ID {
		a.inspectorStack.Set(a.buildTaskInspectorStack(dropped.ID))
		a.syncInspectorTop()
	}
	if c != nil {
		if dropped.ParentID != nil && *dropped.ParentID != "" {
			c.Toast("已将「" + dropped.Title + "」升级为独立任务并移至「" + destLabel + "」")
		} else {
			c.Toast("已将「" + dropped.Title + "」移至「" + destLabel + "」")
		}
	}
}

// MoveSubtaskSibling moves childID up (delta < 0) or down (delta > 0) among its direct
// siblings and persists Fractional Indexing sort_keys.
func (a *App) MoveSubtaskSibling(c *ui.Context, parentID, childID string, delta int) {
	graph := a.taskGraph.Peek()
	siblings := append([]engine.Task(nil), graph.Children(parentID)...)
	if len(siblings) < 2 {
		return
	}
	idx := -1
	for i := range siblings {
		if siblings[i].ID == childID {
			idx = i
			break
		}
	}
	target := idx + delta
	if idx < 0 || target < 0 || target >= len(siblings) {
		return
	}
	siblings[idx], siblings[target] = siblings[target], siblings[idx]

	var prevKey, nextKey string
	if target > 0 {
		prevKey = siblings[target-1].SortKey
	}
	if target+1 < len(siblings) {
		nextKey = siblings[target+1].SortKey
	}
	if (prevKey == "" || nextKey == "" || prevKey < nextKey) {
		if k, err := protocol.KeyBetween(prevKey, nextKey); err == nil {
			if err := a.eng.UpdateTaskFields(childID, map[string]any{"sort_key": k}); err != nil {
				if c != nil {
					c.Toast("调整顺序失败: " + err.Error())
				}
				return
			}
			a.RefreshAll()
			return
		}
	}
	keys, err := protocol.KeysBetween("", "", len(siblings))
	if err != nil {
		if c != nil {
			c.Toast("调整顺序失败: " + err.Error())
		}
		return
	}
	for i, sib := range siblings {
		if err := a.eng.UpdateTaskFields(sib.ID, map[string]any{"sort_key": keys[i]}); err != nil {
			if c != nil {
				c.Toast("调整顺序失败: " + err.Error())
			}
			return
		}
	}
	a.RefreshAll()
}

// completeTaskExecuted performs the actual completion mutation, enforces hard dependency locks,
// clears stale prompts, and surfaces Rule 3 gentle prompt when the last subtask of an active parent finishes.
func (a *App) completeTaskExecuted(c *ui.Context, t engine.Task, cascade bool) bool {
	nextTask, err := a.eng.CompleteTaskWithOptions(t.ID, a.nowFn(), engine.CompleteTaskOptions{
		CascadeSubtasks: cascade,
	})
	if err != nil {
		if be, ok := engine.AsBlockedError(err); ok {
			a.RefreshAll()
			if c != nil {
				if len(be.Blockers) > 0 {
					firstBlockerID := be.Blockers[0].ID
					c.ToastAction(be.Error(), "前往前置", func() {
						a.FocusTask(firstBlockerID)
					})
				} else {
					c.Toast(be.Error())
				}
			}
			return false
		}
		if c != nil {
			c.Toast("完成任务失败: " + err.Error())
		}
		a.RefreshAll()
		return false
	}
	a.dismissParentCompletePrompt(t.ID)
	a.RefreshAll()

	// Rule 3: When finishing the last unresolved subtask of an active parent, NEVER auto-complete
	// the parent silently; instead surface a gentle dismissible prompt bar on the parent.
	if t.ParentID != nil && *t.ParentID != "" {
		if g := a.taskGraph.Peek(); g != nil {
			if parent, ok := g.ByID[*t.ParentID]; ok && parent.Status != "done" && parent.Status != "canceled" {
				if g.UnfinishedDescendantCount(parent.ID) == 0 {
					a.showParentCompletePrompt(parent.ID)
				}
			}
		}
	}

	if c != nil {
		if nextTask != nil && nextTask.DueDate != nil {
			c.Toast(fmt.Sprintf("已完成「%s」，已生成下期任务 (%s)", t.Title, *nextTask.DueDate))
		} else {
			c.Toast("已完成「" + t.Title + "」")
		}
	}
	return true
}

// CompleteOrToggleTask toggles completion on task t with Rule 3 gentle parent-child semantics:
// - Checking a parent with unresolved subtasks opens a confirmation modal instead of silently cascading.
// - Completing the last subtask of an active parent shows a gentle inline prompt instead of auto-completing the parent.
func (a *App) CompleteOrToggleTask(c *ui.Context, t engine.Task, done bool) bool {
	if done {
		if g := a.taskGraph.Peek(); g != nil && g.UnfinishedDescendantCount(t.ID) > 0 {
			cp := t
			a.pendingParentComplete.Set(&cp)
			a.showParentCompleteModal.Set(true)
			return false
		}
		return a.completeTaskExecuted(c, t, false)
	}
	if err := a.eng.UpdateTaskFields(t.ID, map[string]any{
		"status":       "todo",
		"completed_at": nil,
	}); err != nil {
		if c != nil {
			c.Toast("更新失败: " + err.Error())
		}
		return false
	}
	if t.ParentID != nil && *t.ParentID != "" {
		a.dismissParentCompletePrompt(*t.ParentID)
	}
	a.RefreshAll()
	return true
}

// DeleteEntityWithUndo soft-deletes an entity and displays an Undo toast that triggers RestoreEntity.
func (a *App) DeleteEntityWithUndo(c *ui.Context, entityType, entityID, toastLabel string) {
	if err := a.eng.DeleteEntity(entityType, entityID); err != nil {
		if c != nil {
			c.Toast("删除失败: " + err.Error())
		}
		return
	}
	// Prune deleted entity from inspectorStack (popping back to parent if any, or closing drawer).
	if stack := a.inspectorStack.Peek(); len(stack) > 0 {
		var targetKind InspectorTargetKind
		switch entityType {
		case protocol.EntityList:
			targetKind = TargetProject
		case protocol.EntityTask:
			targetKind = TargetTask
		case protocol.EntityEvent:
			targetKind = TargetEvent
		case protocol.EntityCalendarSubscription:
			targetKind = TargetSubscription
		}
		if targetKind != TargetNone {
			cutIdx := -1
			for i, entry := range stack {
				if entry.Kind == targetKind && entry.ID == entityID {
					cutIdx = i
					break
				}
			}
			if cutIdx >= 0 {
				if cutIdx == 0 {
					a.CloseInspectorDrawer(c)
				} else {
					a.PopInspectorTo(c, cutIdx-1)
				}
			}
		}
	}
	if entityType == protocol.EntityTask && a.focusRootTaskID.Peek() == entityID {
		a.focusRootTaskID.Set("")
	}
	if entityType == protocol.EntityTask && a.selectedTaskID.Peek() == entityID {
		a.selectedTaskID.Set("")
		a.mobileInspectorOpen.Set(false)
	}
	if entityType == protocol.EntityEvent && a.selectedEventID.Peek() == entityID {
		a.selectedEventID.Set("")
		a.mobileInspectorOpen.Set(false)
	}
	if entityType == protocol.EntityList && a.selectedListID.Peek() == entityID {
		a.selectedListID.Set("")
		a.mobileInspectorOpen.Set(false)
	}
	if entityType == protocol.EntityCalendarSubscription {
		if a.selectedSubID.Peek() == entityID {
			a.selectedSubID.Set("")
			a.mobileInspectorOpen.Set(false)
		}
		if sev := a.selectedSubEvent.Peek(); sev != nil && sev.SubscriptionID == entityID {
			a.selectedSubEvent.Set(nil)
			a.mobileInspectorOpen.Set(false)
		}
	}
	if entityType == protocol.EntityList && a.navID.Peek() == "list:"+entityID {
		a.navID.Set("today")
	}
	if entityType == protocol.EntityList && a.navID.Peek() == "cal:"+entityID {
		a.navID.Set("calendar")
	}
	if entityType == protocol.EntityCalendarSubscription && a.navID.Peek() == "sub:"+entityID {
		a.navID.Set("calendar")
	}
	if entityType == protocol.EntityTag && a.navID.Peek() == "tag:"+entityID {
		a.navID.Set("today")
	}
	a.RefreshAll()
	if c != nil {
		c.ToastAction("已删除「"+toastLabel+"」", "撤销", func() {
			if err := a.eng.RestoreEntity(entityType, entityID); err != nil {
				c.Toast("撤销失败: " + err.Error())
				return
			}
			if entityType == protocol.EntityTask {
				a.selectedTaskID.Set(entityID)
			}
			a.RefreshAll()
		})
	}
}

// ReorderVisibleTasks applies ui.List drag-reorder moves and persists Fractional Indexing sort_keys.
func (a *App) ReorderVisibleTasks(c *ui.Context, rows []int, to int) {
	items := a.tasks.Peek()
	if len(rows) == 0 || len(items) == 0 {
		return
	}
	reordered := ui.MoveItems(items, rows, to)

	// Locate moved block in reordered slice.
	movedSet := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r >= 0 && r < len(items) {
			movedSet[items[r].ID] = true
		}
	}
	firstMoved, lastMoved := -1, -1
	for i, t := range reordered {
		if movedSet[t.ID] {
			if firstMoved == -1 {
				firstMoved = i
			}
			lastMoved = i
		}
	}
	if firstMoved < 0 {
		return
	}

	var prevKey, nextKey string
	if firstMoved > 0 {
		prevKey = reordered[firstMoved-1].SortKey
	}
	if lastMoved+1 < len(reordered) {
		nextKey = reordered[lastMoved+1].SortKey
	}

	if (prevKey == "" && nextKey == "") || (prevKey == "" && nextKey != "") || (prevKey != "" && nextKey == "") || prevKey < nextKey {
		keys, err := protocol.KeysBetween(prevKey, nextKey, lastMoved-firstMoved+1)
		if err == nil {
			for i := firstMoved; i <= lastMoved; i++ {
				if err := a.eng.UpdateTaskFields(reordered[i].ID, map[string]any{"sort_key": keys[i-firstMoved]}); err != nil {
					if c != nil {
						c.Toast("排序保存失败: " + err.Error())
					}
					return
				}
			}
			a.RefreshAll()
			return
		}
	}

	// Fallback if adjacent static items previously shared identical sort_keys: normalize all visible keys.
	keys, err := protocol.KeysBetween("", "", len(reordered))
	if err != nil {
		if c != nil {
			c.Toast("排序保存失败: " + err.Error())
		}
		return
	}
	for i, t := range reordered {
		if err := a.eng.UpdateTaskFields(t.ID, map[string]any{"sort_key": keys[i]}); err != nil {
			if c != nil {
				c.Toast("排序保存失败: " + err.Error())
			}
			return
		}
	}
	a.RefreshAll()
}

// EnsureTagByName returns an existing tag matching name (case-insensitively) or creates a new one.
func (a *App) EnsureTagByName(name string) (engine.Tag, error) {
	trimmed := strings.TrimSpace(name)
	for _, tg := range a.tags.Peek() {
		if strings.EqualFold(tg.Name, trimmed) {
			return tg, nil
		}
	}
	return a.eng.CreateTag(engine.Tag{Name: trimmed})
}

// CreateFromQuickEntry creates a Task, Recurring Task, or Event from raw quick-entry input
// merged with optional explicit priority/dueDate overrides from the Quick-Add UI controls.
func (a *App) CreateFromQuickEntry(c *ui.Context, rawTitle string, explicitPrio int, explicitDue string) (createdID string, isEvent bool, err error) {
	parsed := ParseQuickEntry(rawTitle, a.nowFn())
	title := parsed.CleanTitle
	if title == "" {
		return "", false, fmt.Errorf("标题不能为空")
	}

	prio := parsed.Priority
	if explicitPrio > 0 {
		prio = explicitPrio
	}
	due := parsed.DueDate
	if explicitDue != "" {
		due = explicitDue
	}

	nav := a.navID.Peek()
	var listID *string
	if strings.HasPrefix(nav, "list:") {
		lid := strings.TrimPrefix(nav, "list:")
		listID = &lid
	}
	var focusParentID *string
	if fr := a.focusRootTaskID.Peek(); fr != "" {
		fp := fr
		focusParentID = &fp
		if g := a.taskGraph.Peek(); g != nil {
			if ft, ok := g.ByID[fr]; ok && ft.ListID != nil && *ft.ListID != "" {
				lid := *ft.ListID
				listID = &lid
			}
		}
	}

	// Event mode ("日程: ...")
	if parsed.IsEvent {
		if due == "" {
			due = a.todayStr()
		}
		ev := engine.Event{
			Title:      title,
			CalendarID: listID,
			Status:     "confirmed",
		}
		if parsed.DueTime != "" {
			ev.StartAt = due + "T" + parsed.DueTime + ":00Z"
			st, parseErr := time.Parse(time.RFC3339, ev.StartAt)
			if parseErr == nil {
				ev.EndAt = st.Add(time.Hour).UTC().Format(time.RFC3339)
			} else {
				ev.EndAt = due + "T23:59:00Z"
			}
		} else {
			ev.IsAllDay = true
			ev.StartAt = due
			if pd, pErr := time.Parse("2006-01-02", due); pErr == nil {
				ev.EndAt = pd.AddDate(0, 0, 1).Format("2006-01-02")
			} else {
				ev.EndAt = due
			}
		}
		if parsed.RRule != "" {
			rr := parsed.RRule
			ev.RRule = &rr
		}
		created, err := a.eng.CreateEvent(ev)
		if err != nil {
			return "", true, err
		}
		a.selectedTaskID.Set("")
		a.selectedEventID.Set(created.ID)
		a.RefreshAll()
		if c != nil {
			c.Toast("已创建日程「" + created.Title + "」")
		}
		return created.ID, true, nil
	}

	if due == "" && nav == "today" {
		due = a.todayStr()
	}

	var dueTimePtr *string
	if parsed.DueTime != "" {
		dt := parsed.DueTime
		dueTimePtr = &dt
	}

	var taskID string
	if parsed.RRule != "" {
		rr := parsed.RRule
		rm := parsed.RRuleMode
		if rm == "" {
			rm = "SCHEDULE"
		}
		if due == "" {
			due = a.todayStr()
		}
		_, inst, err := a.eng.CreateRecurringTask(engine.Task{
			ListID:    listID,
			ParentID:  focusParentID,
			Title:     title,
			Priority:  prio,
			SortKey:   a.nextAppendTaskSortKey(),
			DueTime:   dueTimePtr,
			RRule:     &rr,
			RRuleMode: &rm,
		}, due)
		if err != nil {
			return "", false, err
		}
		taskID = inst.ID
	} else {
		t := engine.Task{
			ListID:   listID,
			ParentID: focusParentID,
			Title:    title,
			Priority: prio,
			SortKey:  a.nextAppendTaskSortKey(),
			DueTime:  dueTimePtr,
		}
		if due != "" {
			d := due
			t.DueDate = &d
		}
		created, err := a.eng.CreateTask(t)
		if err != nil {
			return "", false, err
		}
		taskID = created.ID
	}

	// Attach current nav tag if inside tag view + any NLP parsed #tags
	if strings.HasPrefix(nav, "tag:") {
		_, _ = a.eng.AddTaskTag(taskID, strings.TrimPrefix(nav, "tag:"))
	}
	for _, tagName := range parsed.Tags {
		if tg, err := a.EnsureTagByName(tagName); err == nil {
			_, _ = a.eng.AddTaskTag(taskID, tg.ID)
		}
	}

	a.suppressAutoOpenTaskID = taskID
	a.selectedListID.Set("")
	a.selectedEventID.Set("")
	a.selectedSubID.Set("")
	a.selectedSubEvent.Set(nil)
	a.selectedTaskID.Set(taskID)
	a.RefreshAll()
	if a.showInspector.Peek() {
		a.inspectorStack.Set(a.buildTaskInspectorStack(taskID))
		a.syncInspectorTop()
	}
	if c != nil && parsed.RRule != "" {
		c.Toast("已创建重复任务「" + title + "」")
	}
	return taskID, false, nil
}
