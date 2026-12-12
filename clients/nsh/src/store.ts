import { computed, setColorScheme, signal } from "nsh";
import type { Accessor, Signal } from "nsh";
import { AstraiaClient } from "astraia-nsh-native";
import { formatUtcYMD, parseQuickEntry } from "./nlp";
import { TaskGraph } from "./taskGraph";
import {
  addDaysYmd,
  calendarQueryBoundsIso,
  dayMinutesToRFC3339,
  formatMinutesHHMM,
  parseYmdUtc,
  startOfWeekMondayYmd,
  type TimelineBlock,
} from "./timelineLayout";
import {
  listKindLabel,
  type CalendarRangeResult,
  type CalendarSubscription,
  type CalendarViewMode,
  type ClientConfig,
  type CompleteTaskResult,
  type EnrichedConflict,
  type Event,
  type EventOccurrence,
  type List,
  type OccurrencePreview,
  type RecurrencePolicy,
  type SyncOutcome,
  type Tag,
  type Task,
  type TaskDependency,
  type TaskDetail,
  type ThemePreference,
  type TodaySuggestions,
  type VaultOutcome,
  type WorkdayPreviewDay,
  type WorkdayProfile,
  type WorkspaceSnapshot,
} from "./types";

export interface ToastNotice {
  id: number;
  message: string;
  actionLabel?: string;
  onAction?: () => void;
}

export type SuggestionsFilter = "all" | "overdue" | "no_date" | "upcoming";

function parseJson<T>(raw: string): T {
  return JSON.parse(raw) as T;
}

function emptyCalRange(): CalendarRangeResult {
  return { events: [], time_blocks: [], due_tasks: [], subscription_events: [] };
}

function applyThemePreference(pref: ThemePreference) {
  if (pref === "light") setColorScheme("light");
  else if (pref === "dark") setColorScheme("dark");
  else setColorScheme("system");
}

export interface AppStore {
  readonly client: AstraiaClient;

  // Navigation & layout state
  readonly navId: Signal<string>;
  readonly settingsTab: Signal<number>;
  readonly calViewMode: Signal<CalendarViewMode>;
  readonly calFocusDate: Signal<string>;
  readonly showInspector: Signal<boolean>;
  readonly themePreference: Signal<ThemePreference>;
  readonly searchQuery: Signal<string>;

  // Selection & inline expansion
  readonly selectedTaskId: Signal<string | null>;
  readonly selectedEventId: Signal<string | null>;
  readonly selectedTaskDetail: Signal<TaskDetail | null>;
  readonly selectedEvent: Signal<Event | null>;
  readonly expandedTaskIds: Signal<string[]>;
  readonly showSuggestions: Signal<boolean>;
  readonly suggestionsFilter: Signal<SuggestionsFilter>;

  // Calendar layers
  readonly showEvents: Signal<boolean>;
  readonly showTimeBlocks: Signal<boolean>;
  readonly showDueTasks: Signal<boolean>;
  readonly showSubEvents: Signal<boolean>;

  // Snapshots from Rust SQLite
  readonly lists: Signal<List[]>;
  readonly tags: Signal<Tag[]>;
  readonly allTasks: Signal<Task[]>;
  readonly allDeps: Signal<TaskDependency[]>;
  readonly viewTasks: Signal<Task[]>;
  readonly todayTasks: Signal<Task[]>;
  readonly inboxTasks: Signal<Task[]>;
  readonly activePoolTasks: Signal<Task[]>;
  readonly todaySuggestions: Signal<TodaySuggestions>;
  readonly todayCalendar: Signal<CalendarRangeResult>;
  readonly calendarRange: Signal<CalendarRangeResult>;
  readonly subscriptions: Signal<CalendarSubscription[]>;
  readonly workdayProfiles: Signal<WorkdayProfile[]>;
  readonly conflicts: Signal<EnrichedConflict[]>;
  readonly pendingCount: Signal<number>;
  readonly lastPulledSeq: Signal<number>;
  readonly clientId: Signal<string>;
  readonly vaultUnlocked: Signal<boolean>;
  readonly hasKeyBundle: Signal<boolean>;
  readonly dbPath: Signal<string>;
  readonly config: Signal<ClientConfig>;

  // Sync & async status
  readonly syncing: Signal<boolean>;
  readonly syncStatusOverride: Signal<string | null>;
  readonly lastSyncSummary: Signal<string>;
  readonly generatedRecoveryKey: Signal<string>;

  // Modals / sheets / toasts
  readonly paletteOpen: Signal<boolean>;
  readonly newListOpen: Signal<boolean>;
  readonly newTagOpen: Signal<boolean>;
  readonly newEventOpen: Signal<boolean>;
  readonly deleteConfirmOpen: Signal<boolean>;
  readonly mobileDrawerOpen: Signal<boolean>;
  readonly mobileInspectorOpen: Signal<boolean>;
  readonly mobileDockOpen: Signal<boolean>;
  readonly draftEventDate: Signal<string>;
  readonly draftEventStart: Signal<string>;
  readonly draftEventEnd: Signal<string>;
  readonly draftEventAllDay: Signal<boolean>;
  readonly toasts: Signal<ToastNotice[]>;

  // Derived accessors
  readonly taskGraph: Accessor<TaskGraph>;
  readonly topLevelTasks: Accessor<Task[]>;
  readonly todayCount: Accessor<number>;
  readonly inboxCount: Accessor<number>;
  readonly suggestionCount: Accessor<number>;
  readonly overdueSuggestionCount: Accessor<number>;
  readonly conflictCount: Accessor<number>;
  readonly weekStartDate: Accessor<string>;
  readonly syncStatus: Accessor<string>;
  readonly currentNavTitle: Accessor<string>;

  // Actions
  nowDate(): Date;
  todayStr(): string;
  showToast(message: string, actionLabel?: string, onAction?: () => void): void;
  dismissToast(id: number): void;
  refreshAll(): void;
  refreshSelection(): void;
  navigate(nav: string): void;
  openSettings(tab?: number): void;
  closeSettings(): void;
  toggleInspector(): void;
  setTheme(pref: ThemePreference): void;
  setCalViewMode(mode: CalendarViewMode, persistDefault?: boolean): void;
  setCalFocusDate(ymd: string): void;
  selectTask(taskId: string | null, openSheetIfMobile?: boolean): void;
  selectEvent(eventId: string | null, openSheetIfMobile?: boolean): void;
  toggleTaskExpanded(taskId: string): void;
  expandTask(taskId: string): void;
  focusTask(taskId: string): void;
  openNewEventModal(date?: string, startHHMM?: string, endHHMM?: string, allDay?: boolean): void;

  createFromQuickEntry(
    rawTitle: string,
    explicitPrio: number,
    explicitDue: string,
  ): { ok: boolean; isEvent: boolean; id?: string; error?: string };
  completeOrToggleTask(task: Task, done: boolean): boolean;
  updateTaskFields(taskId: string, fields: Record<string, unknown>, toastMsg?: string): boolean;
  updateEntityFields(
    entityType: string,
    entityId: string,
    fields: Record<string, unknown>,
  ): boolean;
  deleteEntityWithUndo(entityType: string, entityId: string, label: string): void;
  addSubtask(parentId: string, title: string): Task | null;
  moveSubtaskSibling(parentId: string, childId: string, delta: number): void;
  moveTopLevelTask(taskId: string, delta: number): void;
  reorderTopLevelTasks(orderedIds: string[]): void;
  addTaskToToday(task: Task): void;
  removeTaskFromToday(task: Task): void;
  setTaskSequential(taskId: string, sequential: boolean): void;
  addTaskDependency(taskId: string, dependsOnId: string): boolean;
  removeTaskDependency(taskId: string, dependsOnId: string): void;
  addTaskTag(taskId: string, tagId: string): void;
  removeTaskTag(taskId: string, tagId: string): void;
  convertToRecurring(
    task: Task,
    rrule: string,
    mode: string,
    policy: RecurrencePolicy | null,
    firstDueDate: string,
  ): boolean;
  updateRecurringSeriesRule(
    taskId: string,
    rrule: string,
    mode: string,
    policy: RecurrencePolicy | null,
  ): boolean;
  clearRecurringSeries(taskId: string): boolean;
  previewTaskRecurrence(
    rrule: string,
    mode: string,
    policy: RecurrencePolicy | null,
    startDate: string,
    count?: number,
  ): OccurrencePreview[];

  createList(title: string, kind: string): List | null;
  createTag(name: string): Tag | null;
  createEvent(ev: Partial<Event>): Event | null;
  excludeOccurrenceWithUndo(seriesId: string, originalStartAt: string, title: string): void;
  openOccurrenceAsException(occ: EventOccurrence): void;
  scheduleTimeBlock(taskId: string, dayDate: string, startMin: number, endMin: number): boolean;
  commitBlockTimeUpdate(
    blk: TimelineBlock,
    targetDate: string,
    newStartMin: number,
    newEndMin: number,
  ): void;

  saveServerSettings(serverUrl: string, authToken: string): boolean;
  createVaultAsync(password: string): Promise<VaultOutcome | null>;
  unlockVaultAsync(secret: string, byRecovery: boolean): Promise<VaultOutcome | null>;
  syncNowAsync(): Promise<SyncOutcome | null>;
  uploadSnapshotAsync(): Promise<void>;
  createSubscriptionAsync(title: string, url: string): Promise<void>;
  refreshAllSubscriptionsAsync(): Promise<void>;
  seedSampleIcs(): void;

  resolveConflict(
    conflictId: string,
    strategy: "keep_current" | "use_losing" | "append_merge",
  ): void;
  seedSampleConflictForTest(taskId?: string): void;
  saveWorkdayProfile(profile: WorkdayProfile): WorkdayProfile | null;
  deleteWorkdayProfile(id: string): void;
  previewWorkdayCalendar(draft: WorkdayProfile, startDate: string, days: number): WorkdayPreviewDay[];
}

export function createAppStore(client: AstraiaClient, fixedNowIso = ""): AppStore {
  const initialConfig = parseJson<ClientConfig>(client.getConfigJson());
  const fixedNowMs = fixedNowIso ? Date.parse(fixedNowIso) : Number.NaN;

  function nowDate(): Date {
    return Number.isNaN(fixedNowMs) ? new Date() : new Date(fixedNowMs);
  }

  function todayStr(): string {
    return formatUtcYMD(nowDate());
  }

  const initToday = todayStr();
  const initCalMode: CalendarViewMode =
    initialConfig.default_cal_view === "month" || initialConfig.default_cal_view === "day"
      ? initialConfig.default_cal_view
      : "week";
  const initShowInspector = initialConfig.show_inspector ?? true;
  const initTheme: ThemePreference =
    initialConfig.theme === "light" || initialConfig.theme === "dark"
      ? initialConfig.theme
      : "system";

  applyThemePreference(initTheme);

  const navId = signal<string>("today");
  let prevNavId = "today";
  const settingsTab = signal<number>(0);
  const calViewMode = signal<CalendarViewMode>(initCalMode);
  const calFocusDate = signal<string>(initToday);
  const showInspector = signal<boolean>(initShowInspector);
  const themePreference = signal<ThemePreference>(initTheme);
  const searchQuery = signal<string>("");

  const selectedTaskId = signal<string | null>(null);
  const selectedEventId = signal<string | null>(null);
  const selectedTaskDetail = signal<TaskDetail | null>(null);
  const selectedEvent = signal<Event | null>(null);
  const expandedTaskIds = signal<string[]>([]);
  const showSuggestions = signal<boolean>(false);
  const suggestionsFilter = signal<SuggestionsFilter>("all");

  const showEvents = signal<boolean>(true);
  const showTimeBlocks = signal<boolean>(true);
  const showDueTasks = signal<boolean>(true);
  const showSubEvents = signal<boolean>(true);

  const lists = signal<List[]>([]);
  const tags = signal<Tag[]>([]);
  const allTasks = signal<Task[]>([]);
  const allDeps = signal<TaskDependency[]>([]);
  const viewTasks = signal<Task[]>([]);
  const todayTasks = signal<Task[]>([]);
  const inboxTasks = signal<Task[]>([]);
  const activePoolTasks = signal<Task[]>([]);
  const todaySuggestions = signal<TodaySuggestions>({ overdue: [], no_date: [], upcoming: [] });
  const todayCalendar = signal<CalendarRangeResult>(emptyCalRange());
  const calendarRange = signal<CalendarRangeResult>(emptyCalRange());
  const subscriptions = signal<CalendarSubscription[]>([]);
  const workdayProfiles = signal<WorkdayProfile[]>([]);
  const conflicts = signal<EnrichedConflict[]>([]);
  const pendingCount = signal<number>(0);
  const lastPulledSeq = signal<number>(0);
  const clientId = signal<string>("");
  const vaultUnlocked = signal<boolean>(false);
  const hasKeyBundle = signal<boolean>(Boolean(initialConfig.key_bundle));
  const dbPath = signal<string>(initialConfig.db_path);
  const config = signal<ClientConfig>(initialConfig);

  const syncing = signal<boolean>(false);
  const syncStatusOverride = signal<string | null>(null);
  const lastSyncSummary = signal<string>("尚未同步");
  const generatedRecoveryKey = signal<string>("");

  const paletteOpen = signal<boolean>(false);
  const newListOpen = signal<boolean>(false);
  const newTagOpen = signal<boolean>(false);
  const newEventOpen = signal<boolean>(false);
  const deleteConfirmOpen = signal<boolean>(false);
  const mobileDrawerOpen = signal<boolean>(false);
  const mobileInspectorOpen = signal<boolean>(false);
  const mobileDockOpen = signal<boolean>(true);

  const draftEventDate = signal<string>(initToday);
  const draftEventStart = signal<string>("18:00");
  const draftEventEnd = signal<string>("20:00");
  const draftEventAllDay = signal<boolean>(false);

  const toasts = signal<ToastNotice[]>([]);
  let toastSeq = 1;

  function showToast(message: string, actionLabel?: string, onAction?: () => void) {
    const id = toastSeq++;
    toasts.update((prev) => [{ id, message, actionLabel, onAction }, ...prev.slice(0, 3)]);
  }

  function dismissToast(id: number) {
    toasts.update((prev) => prev.filter((item) => item.id !== id));
  }

  const taskGraph = computed(() => TaskGraph.build(allTasks(), allDeps()));

  const topLevelTasks = computed(() =>
    taskGraph().filterTopLevelForView(navId(), searchQuery(), viewTasks()),
  );

  const todayCount = computed(
    () => taskGraph().filterTopLevelForView("today", "", todayTasks()).length,
  );

  const inboxCount = computed(
    () =>
      taskGraph()
        .filterTopLevelForView("inbox", "", inboxTasks())
        .filter((t) => t.status === "todo" || t.status === "doing").length,
  );

  const overdueSuggestionCount = computed(() => todaySuggestions().overdue.length);
  const suggestionCount = computed(() => {
    const s = todaySuggestions();
    return s.overdue.length + s.no_date.length + s.upcoming.length;
  });
  const conflictCount = computed(() => conflicts().length);
  const weekStartDate = computed(() => startOfWeekMondayYmd(calFocusDate()));

  const syncStatus = computed(() => {
    const ov = syncStatusOverride();
    if (ov) return ov;
    if (vaultUnlocked()) {
      return config().server_url ? "已解锁待同步" : "加密库已解锁（离线）";
    }
    return config().server_url ? "待解锁/同步" : "本地离线";
  });

  const currentNavTitle = computed(() => {
    const q = searchQuery().trim();
    if (q) return `搜索: ${q}`;
    const nav = navId();
    if (nav === "today") return "今日";
    if (nav === "inbox") return "收件箱";
    if (nav === "calendar") return "日程与时间块";
    if (nav === "all") return "全部待办";
    if (nav === "completed") return "已完成";
    if (nav === "settings") return "设置";
    if (nav.startsWith("list:")) {
      const id = nav.slice(5);
      return lists().find((l) => l.id === id)?.title ?? "清单";
    }
    if (nav.startsWith("tag:")) {
      const id = nav.slice(4);
      const tg = tags().find((item) => item.id === id);
      return tg ? `#${tg.name}` : "标签";
    }
    return "待办";
  });

  function refreshSelection() {
    const tid = selectedTaskId();
    if (tid) {
      try {
        const detail = parseJson<TaskDetail>(client.getTaskDetailJson(tid));
        if (!detail.task.deleted) {
          selectedTaskDetail.set(detail);
        } else {
          selectedTaskDetail.set(null);
        }
      } catch {
        selectedTaskDetail.set(null);
      }
    } else {
      selectedTaskDetail.set(null);
    }

    const eid = selectedEventId();
    if (eid) {
      try {
        const ev = parseJson<Event>(client.getEventJson(eid));
        selectedEvent.set(ev.deleted ? null : ev);
      } catch {
        selectedEvent.set(null);
      }
    } else {
      selectedEvent.set(null);
    }
  }

  function refreshAll() {
    const td = todayStr();
    const todayNext = addDaysYmd(td, 1);
    const bounds = calendarQueryBoundsIso(calViewMode(), calFocusDate());
    const snap = parseJson<WorkspaceSnapshot>(
      client.getWorkspaceSnapshotJson(
        JSON.stringify({
          today_date: td,
          cal_start_iso: bounds.startIso,
          cal_end_iso: bounds.endIso,
          today_start_iso: `${td}T00:00:00Z`,
          today_end_iso: `${todayNext}T00:00:00Z`,
          nav_id: navId(),
          search_query: searchQuery(),
        }),
      ),
    );

    lists.set(snap.lists);
    tags.set(snap.tags);
    allTasks.set(snap.all_tasks);
    allDeps.set(snap.all_deps);
    viewTasks.set(snap.view_tasks);
    todayTasks.set(snap.today_tasks);
    inboxTasks.set(snap.inbox_tasks);
    activePoolTasks.set(snap.active_pool_tasks);
    todaySuggestions.set(snap.today_suggestions);
    todayCalendar.set(snap.today_calendar);
    calendarRange.set(snap.calendar_range);
    subscriptions.set(snap.subscriptions);
    workdayProfiles.set(snap.workday_profiles);
    conflicts.set(snap.conflicts);
    pendingCount.set(snap.pending_count);
    lastPulledSeq.set(snap.last_pulled_seq);
    clientId.set(snap.client_id);
    vaultUnlocked.set(snap.vault_unlocked);
    hasKeyBundle.set(snap.has_key_bundle);
    dbPath.set(snap.db_path);
    config.set(snap.config);
    refreshSelection();
  }

  function navigate(nav: string) {
    if (nav !== "settings") {
      prevNavId = nav;
    }
    navId.set(nav);
    mobileDrawerOpen.set(false);
    refreshAll();
  }

  function openSettings(tab = 0) {
    const cur = navId();
    if (cur && cur !== "settings") {
      prevNavId = cur;
    }
    if (tab >= 0 && tab <= 4) {
      settingsTab.set(tab);
    }
    navId.set("settings");
    mobileDrawerOpen.set(false);
    refreshAll();
  }

  function closeSettings() {
    const target = prevNavId && prevNavId !== "settings" ? prevNavId : "today";
    navId.set(target);
    refreshAll();
  }

  function toggleInspector() {
    const next = !showInspector();
    showInspector.set(next);
    const updated = parseJson<ClientConfig>(
      client.updatePreferencesJson(JSON.stringify({ show_inspector: next })),
    );
    config.set(updated);
  }

  function setTheme(pref: ThemePreference) {
    themePreference.set(pref);
    applyThemePreference(pref);
    const updated = parseJson<ClientConfig>(
      client.updatePreferencesJson(JSON.stringify({ theme: pref })),
    );
    config.set(updated);
  }

  function setCalViewMode(mode: CalendarViewMode, persistDefault = false) {
    calViewMode.set(mode);
    if (persistDefault) {
      const updated = parseJson<ClientConfig>(
        client.updatePreferencesJson(JSON.stringify({ default_cal_view: mode })),
      );
      config.set(updated);
    }
    refreshAll();
  }

  function setCalFocusDate(ymd: string) {
    calFocusDate.set(ymd);
    refreshAll();
  }

  function selectTask(taskId: string | null, openSheetIfMobile = false) {
    selectedEventId.set(null);
    selectedTaskId.set(taskId);
    refreshSelection();
    if (taskId && openSheetIfMobile) {
      mobileInspectorOpen.set(true);
    }
  }

  function selectEvent(eventId: string | null, openSheetIfMobile = false) {
    selectedTaskId.set(null);
    selectedEventId.set(eventId);
    refreshSelection();
    if (eventId && openSheetIfMobile) {
      mobileInspectorOpen.set(true);
    }
  }

  function toggleTaskExpanded(taskId: string) {
    expandedTaskIds.update((prev) =>
      prev.includes(taskId) ? prev.filter((id) => id !== taskId) : [...prev, taskId],
    );
  }

  function expandTask(taskId: string) {
    expandedTaskIds.update((prev) => (prev.includes(taskId) ? prev : [...prev, taskId]));
  }

  function focusTask(taskId: string) {
    if (!taskId) return;
    const g = taskGraph();
    const ancestors = g.ancestorIds(taskId);
    if (ancestors.length > 0) {
      expandedTaskIds.update((prev) => {
        const next = new Set(prev);
        for (const a of ancestors) next.add(a);
        return [...next];
      });
    }
    const rootId = ancestors.length > 0 ? ancestors[ancestors.length - 1] : taskId;
    const curNav = navId();
    const visible =
      curNav !== "calendar" &&
      curNav !== "settings" &&
      topLevelTasks().some((t) => t.id === taskId || t.id === rootId);
    if (!visible) {
      searchQuery.set("");
      const target = g.byId.get(taskId);
      if (target && (target.status === "done" || target.status === "canceled")) {
        navId.set("completed");
      } else {
        navId.set("all");
      }
    }
    selectedEventId.set(null);
    selectedTaskId.set(taskId);
    refreshAll();
  }

  function openNewEventModal(
    date?: string,
    startHHMM = "18:00",
    endHHMM = "20:00",
    allDay = false,
  ) {
    draftEventDate.set(date || calFocusDate());
    draftEventStart.set(startHHMM || "18:00");
    draftEventEnd.set(endHHMM || "20:00");
    draftEventAllDay.set(allDay);
    newEventOpen.set(true);
  }

  function createFromQuickEntry(
    rawTitle: string,
    explicitPrio: number,
    explicitDue: string,
  ): { ok: boolean; isEvent: boolean; id?: string; error?: string } {
    const parsed = parseQuickEntry(rawTitle, nowDate());
    const title = parsed.cleanTitle.trim();
    if (!title) {
      return { ok: false, isEvent: false, error: "标题不能为空" };
    }
    const prio = explicitPrio > 0 ? explicitPrio : parsed.priority;
    let due = explicitDue.trim() || parsed.dueDate;
    const curNav = navId();
    const listId = curNav.startsWith("list:") ? curNav.slice(5) : null;

    if (parsed.isEvent) {
      if (!due) due = todayStr();
      let startAt = due;
      let endAt = addDaysYmd(due, 1);
      let isAllDay = true;
      if (parsed.dueTime) {
        isAllDay = false;
        const [hh, mm] = parsed.dueTime.split(":").map((n) => parseInt(n, 10));
        const stMin = hh * 60 + mm;
        startAt = dayMinutesToRFC3339(due, stMin);
        endAt = dayMinutesToRFC3339(due, Math.min(1440, stMin + 60));
      }
      try {
        const created = parseJson<Event>(
          client.createEventJson(
            JSON.stringify({
              id: "",
              calendar_id: listId,
              title,
              notes: "",
              is_all_day: isAllDay,
              start_at: startAt,
              end_at: endAt,
              status: "confirmed",
              rrule: parsed.rrule || null,
              exdates: [],
              deleted: false,
            }),
          ),
        );
        selectedTaskId.set(null);
        selectedEventId.set(created.id);
        refreshAll();
        showToast(`已创建日程「${created.title}」`);
        return { ok: true, isEvent: true, id: created.id };
      } catch (err) {
        const msg = String(err);
        showToast(`创建失败: ${msg}`);
        return { ok: false, isEvent: true, error: msg };
      }
    }

    if (!due && curNav === "today") {
      due = todayStr();
    }
    const tagIds = curNav.startsWith("tag:") ? [curNav.slice(4)] : [];
    try {
      const created = parseJson<Task>(
        client.createTaskJson(
          JSON.stringify({
            title,
            list_id: listId,
            priority: prio,
            due_date: due || null,
            due_time: parsed.dueTime || null,
            rrule: parsed.rrule || null,
            rrule_mode: parsed.rruleMode || null,
            tag_ids: tagIds,
            tag_names: parsed.tags,
          }),
        ),
      );
      selectedEventId.set(null);
      selectedTaskId.set(created.id);
      refreshAll();
      if (parsed.rrule) {
        showToast(`已创建重复任务「${title}」`);
      }
      return { ok: true, isEvent: false, id: created.id };
    } catch (err) {
      const msg = String(err);
      showToast(`创建失败: ${msg}`);
      return { ok: false, isEvent: false, error: msg };
    }
  }

  function completeOrToggleTask(task: Task, done: boolean): boolean {
    try {
      const res = parseJson<CompleteTaskResult>(client.completeTaskJson(task.id, done));
      if (!res.ok && res.blocked) {
        refreshAll();
        if (res.blockers.length > 0) {
          const firstId = res.blockers[0].id;
          showToast(res.message, "前往前置", () => focusTask(firstId));
        } else {
          showToast(res.message || "任务存在未完成的前置依赖");
        }
        return false;
      }
      refreshAll();
      if (done) {
        if (res.next_task?.due_date) {
          showToast(`已完成「${task.title}」，已生成下期任务 (${res.next_task.due_date})`);
        } else {
          showToast(`已完成「${task.title}」`);
        }
      }
      return true;
    } catch (err) {
      showToast(`完成任务失败: ${String(err)}`);
      refreshAll();
      return false;
    }
  }

  function updateTaskFields(
    taskId: string,
    fields: Record<string, unknown>,
    toastMsg?: string,
  ): boolean {
    try {
      client.updateTaskFieldsJson(taskId, JSON.stringify(fields));
      refreshAll();
      if (toastMsg) showToast(toastMsg);
      return true;
    } catch (err) {
      showToast(`保存失败: ${String(err)}`);
      return false;
    }
  }

  function updateEntityFields(
    entityType: string,
    entityId: string,
    fields: Record<string, unknown>,
  ): boolean {
    try {
      client.updateEntityFieldsJson(entityType, entityId, JSON.stringify(fields));
      refreshAll();
      return true;
    } catch (err) {
      showToast(`更新失败: ${String(err)}`);
      return false;
    }
  }

  function deleteEntityWithUndo(entityType: string, entityId: string, label: string) {
    try {
      client.deleteEntity(entityType, entityId);
      if (entityType === "task" && selectedTaskId() === entityId) {
        selectedTaskId.set(null);
        mobileInspectorOpen.set(false);
      }
      if (entityType === "event" && selectedEventId() === entityId) {
        selectedEventId.set(null);
        mobileInspectorOpen.set(false);
      }
      if (entityType === "list" && navId() === `list:${entityId}`) {
        navId.set("today");
      }
      if (entityType === "tag" && navId() === `tag:${entityId}`) {
        navId.set("today");
      }
      refreshAll();
      showToast(`已删除「${label}」`, "撤销", () => {
        try {
          client.restoreEntity(entityType, entityId);
          if (entityType === "task") selectedTaskId.set(entityId);
          if (entityType === "event") selectedEventId.set(entityId);
          refreshAll();
        } catch (err) {
          showToast(`撤销失败: ${String(err)}`);
        }
      });
    } catch (err) {
      showToast(`删除失败: ${String(err)}`);
    }
  }

  function addSubtask(parentId: string, title: string): Task | null {
    const trimmed = title.trim();
    if (!trimmed) return null;
    try {
      const created = parseJson<Task>(
        client.createTaskJson(JSON.stringify({ title: trimmed, parent_id: parentId })),
      );
      expandTask(parentId);
      refreshAll();
      return created;
    } catch (err) {
      showToast(`添加子任务失败: ${String(err)}`);
      return null;
    }
  }

  function moveSubtaskSibling(parentId: string, childId: string, delta: number) {
    const siblings = [...taskGraph().children(parentId)];
    const idx = siblings.findIndex((s) => s.id === childId);
    const target = idx + delta;
    if (idx < 0 || target < 0 || target >= siblings.length) return;
    [siblings[idx], siblings[target]] = [siblings[target], siblings[idx]];
    try {
      client.reorderTasksJson(JSON.stringify(siblings.map((s) => s.id)));
      refreshAll();
    } catch (err) {
      showToast(`调整顺序失败: ${String(err)}`);
    }
  }

  function moveTopLevelTask(taskId: string, delta: number) {
    const list = [...topLevelTasks()];
    const idx = list.findIndex((t) => t.id === taskId);
    const target = idx + delta;
    if (idx < 0 || target < 0 || target >= list.length) return;
    [list[idx], list[target]] = [list[target], list[idx]];
    reorderTopLevelTasks(list.map((t) => t.id));
  }

  function reorderTopLevelTasks(orderedIds: string[]) {
    try {
      client.reorderTasksJson(JSON.stringify(orderedIds));
      refreshAll();
    } catch (err) {
      showToast(`排序保存失败: ${String(err)}`);
    }
  }

  function addTaskToToday(task: Task) {
    try {
      client.addTaskToToday(task.id, todayStr());
      refreshAll();
      showToast(`已将「${task.title}」添加到今天`);
    } catch (err) {
      showToast(`加入今日失败: ${String(err)}`);
    }
  }

  function removeTaskFromToday(task: Task) {
    try {
      client.removeTaskFromToday(task.id);
      refreshAll();
      showToast(`已将「${task.title}」移出今日`);
    } catch (err) {
      showToast(`移出今日失败: ${String(err)}`);
    }
  }

  function setTaskSequential(taskId: string, sequential: boolean) {
    try {
      client.setTaskSequential(taskId, sequential);
      refreshAll();
    } catch (err) {
      showToast(`更新顺序模式失败: ${String(err)}`);
    }
  }

  function addTaskDependency(taskId: string, dependsOnId: string): boolean {
    try {
      client.addTaskDependency(taskId, dependsOnId);
      refreshAll();
      showToast("已添加前置依赖");
      return true;
    } catch (err) {
      showToast(`添加前置失败: ${String(err)}`);
      return false;
    }
  }

  function removeTaskDependency(taskId: string, dependsOnId: string) {
    try {
      client.removeTaskDependency(taskId, dependsOnId);
      refreshAll();
    } catch (err) {
      showToast(`移除前置失败: ${String(err)}`);
    }
  }

  function addTaskTag(taskId: string, tagId: string) {
    try {
      client.addTaskTag(taskId, tagId);
      refreshAll();
    } catch (err) {
      showToast(`添加标签失败: ${String(err)}`);
    }
  }

  function removeTaskTag(taskId: string, tagId: string) {
    try {
      client.removeTaskTag(taskId, tagId);
      refreshAll();
    } catch (err) {
      showToast(`移除标签失败: ${String(err)}`);
    }
  }

  function convertToRecurring(
    task: Task,
    rrule: string,
    mode: string,
    policy: RecurrencePolicy | null,
    firstDueDate: string,
  ): boolean {
    try {
      const wasExpanded = expandedTaskIds().includes(task.id);
      const inst = parseJson<Task>(
        client.convertTaskToRecurringJson(
          task.id,
          rrule,
          mode,
          policy ? JSON.stringify(policy) : "",
          firstDueDate,
        ),
      );
      if (wasExpanded) {
        expandedTaskIds.update((prev) =>
          prev.filter((id) => id !== task.id).concat(inst.id),
        );
      }
      selectedTaskId.set(inst.id);
      refreshAll();
      showToast(`已设为重复任务，首期 ${inst.due_date ?? firstDueDate}`);
      return true;
    } catch (err) {
      showToast(`设置重复失败: ${String(err)}`);
      return false;
    }
  }

  function updateRecurringSeriesRule(
    taskId: string,
    rrule: string,
    mode: string,
    policy: RecurrencePolicy | null,
  ): boolean {
    try {
      client.updateRecurringSeriesRuleJson(
        taskId,
        rrule,
        mode,
        policy ? JSON.stringify(policy) : "",
      );
      refreshAll();
      showToast("已更新重复规则与工作日策略");
      return true;
    } catch (err) {
      showToast(`更新重复规则失败: ${String(err)}`);
      return false;
    }
  }

  function clearRecurringSeries(taskId: string): boolean {
    try {
      client.clearRecurringSeries(taskId);
      refreshAll();
      showToast("已停止此任务的周期重复");
      return true;
    } catch (err) {
      showToast(`停止重复失败: ${String(err)}`);
      return false;
    }
  }

  function previewTaskRecurrence(
    rrule: string,
    mode: string,
    policy: RecurrencePolicy | null,
    startDate: string,
    count = 5,
  ): OccurrencePreview[] {
    try {
      return parseJson<OccurrencePreview[]>(
        client.previewTaskRecurrenceJson(
          rrule,
          mode,
          policy ? JSON.stringify(policy) : "",
          startDate,
          count,
        ),
      );
    } catch {
      return [];
    }
  }

  function createList(title: string, kind: string): List | null {
    try {
      const created = parseJson<List>(client.createListJson(title, kind));
      navId.set(`list:${created.id}`);
      refreshAll();
      showToast(`已创建${listKindLabel(created.kind)}「${created.title}」`);
      return created;
    } catch (err) {
      showToast(`创建清单失败: ${String(err)}`);
      return null;
    }
  }

  function createTag(name: string): Tag | null {
    try {
      const created = parseJson<Tag>(client.createTagJson(name));
      navId.set(`tag:${created.id}`);
      refreshAll();
      showToast(`已创建标签「#${created.name}」`);
      return created;
    } catch (err) {
      showToast(`创建标签失败: ${String(err)}`);
      return null;
    }
  }

  function createEvent(ev: Partial<Event>): Event | null {
    try {
      const full: Event = {
        id: "",
        calendar_id: ev.calendar_id ?? null,
        title: ev.title ?? "",
        notes: ev.notes ?? "",
        location: ev.location ?? null,
        url: ev.url ?? null,
        is_all_day: Boolean(ev.is_all_day),
        start_at: ev.start_at ?? "",
        end_at: ev.end_at ?? "",
        timezone: ev.timezone ?? null,
        status: ev.status ?? "confirmed",
        color: ev.color ?? null,
        rrule: ev.rrule ?? null,
        exdates: ev.exdates ?? [],
        series_id: ev.series_id ?? null,
        original_start_at: ev.original_start_at ?? null,
        ext: ev.ext ?? null,
        deleted: false,
      };
      const created = parseJson<Event>(client.createEventJson(JSON.stringify(full)));
      selectedTaskId.set(null);
      selectedEventId.set(created.id);
      refreshAll();
      showToast(`已创建日程「${created.title}」`);
      return created;
    } catch (err) {
      showToast(`创建日程失败: ${String(err)}`);
      return null;
    }
  }

  function excludeOccurrenceWithUndo(seriesId: string, originalStartAt: string, title: string) {
    if (!seriesId || !originalStartAt) return;
    try {
      client.excludeEventOccurrence(seriesId, originalStartAt);
      refreshAll();
      showToast(`已跳过期次「${title}」`, "撤销", () => {
        try {
          client.restoreEventOccurrence(seriesId, originalStartAt);
          refreshAll();
        } catch (err) {
          showToast(`撤销失败: ${String(err)}`);
        }
      });
    } catch (err) {
      showToast(`跳过期次失败: ${String(err)}`);
    }
  }

  function openOccurrenceAsException(occ: EventOccurrence) {
    if (!occ.series_id) return;
    if (occ.event_id !== occ.series_id) {
      selectEvent(occ.event_id);
      return;
    }
    try {
      const ex = parseJson<Event>(
        client.createOrUpdateEventExceptionJson(
          occ.series_id,
          occ.original_start_at ?? occ.start_at,
          JSON.stringify({
            id: "",
            calendar_id: occ.calendar_id ?? null,
            title: occ.title,
            notes: occ.notes,
            location: occ.location ?? null,
            url: occ.url ?? null,
            is_all_day: occ.is_all_day,
            start_at: occ.start_at,
            end_at: occ.end_at,
            status: occ.status,
            color: occ.color ?? null,
            exdates: [],
            deleted: false,
          }),
        ),
      );
      selectedTaskId.set(null);
      selectedEventId.set(ex.id);
      refreshAll();
      showToast("已生成单期例外，可在属性详情独立修改");
    } catch (err) {
      showToast(`创建单期例外失败: ${String(err)}`);
    }
  }

  function scheduleTimeBlock(
    taskId: string,
    dayDate: string,
    startMin: number,
    endMin: number,
  ): boolean {
    const s = Math.max(0, Math.min(1440 - 15, startMin));
    const e = Math.min(1440, Math.max(s + 15, endMin));
    try {
      client.createTimeBlockJson(
        taskId,
        dayMinutesToRFC3339(dayDate, s),
        dayMinutesToRFC3339(dayDate, e),
      );
      refreshAll();
      const tTitle = taskGraph().byId.get(taskId)?.title ?? "任务";
      showToast(
        `已为「${tTitle}」在 ${dayDate} 创建时间块 (${formatMinutesHHMM(s)}–${formatMinutesHHMM(e)})`,
      );
      return true;
    } catch (err) {
      showToast(`创建 Time-Block 失败: ${String(err)}`);
      return false;
    }
  }

  function commitBlockTimeUpdate(
    blk: TimelineBlock,
    targetDate: string,
    newStartMin: number,
    newEndMin: number,
  ) {
    const date = targetDate || blk.dayDate;
    const s = Math.max(0, Math.min(1440 - 15, newStartMin));
    const e = Math.min(1440, Math.max(s + 15, newEndMin));
    const newStartISO = dayMinutesToRFC3339(date, s);
    const newEndISO = dayMinutesToRFC3339(date, e);

    if (blk.kind === "time_block" && blk.timeBlock) {
      if (
        updateEntityFields("time_block", blk.timeBlock.time_block.id, {
          start_at: newStartISO,
          end_at: newEndISO,
        })
      ) {
        selectTask(blk.timeBlock.time_block.task_id);
        showToast(
          `已调整时间块「${blk.title}」至 ${date} ${formatMinutesHHMM(s)}–${formatMinutesHHMM(e)}`,
        );
      }
      return;
    }

    if (blk.kind === "event" && blk.eventOcc) {
      const occ = blk.eventOcc;
      if (occ.series_id) {
        try {
          const ex = parseJson<Event>(
            client.createOrUpdateEventExceptionJson(
              occ.series_id,
              occ.original_start_at ?? occ.start_at,
              JSON.stringify({
                id: "",
                calendar_id: occ.calendar_id ?? null,
                title: occ.title,
                notes: occ.notes,
                location: occ.location ?? null,
                url: occ.url ?? null,
                is_all_day: false,
                start_at: newStartISO,
                end_at: newEndISO,
                status: occ.status,
                color: occ.color ?? null,
                exdates: [],
                deleted: false,
              }),
            ),
          );
          selectEvent(ex.id);
          refreshAll();
          showToast(
            `已调整本期例外「${blk.title}」至 ${date} ${formatMinutesHHMM(s)}–${formatMinutesHHMM(e)}`,
          );
        } catch (err) {
          showToast(`更新单期例外失败: ${String(err)}`);
        }
      } else if (
        updateEntityFields("event", occ.event_id, {
          is_all_day: false,
          start_at: newStartISO,
          end_at: newEndISO,
        })
      ) {
        selectEvent(occ.event_id);
        showToast(
          `已调整日程「${blk.title}」至 ${date} ${formatMinutesHHMM(s)}–${formatMinutesHHMM(e)}`,
        );
      }
    }
  }

  function saveServerSettings(serverUrl: string, authToken: string): boolean {
    try {
      const res = parseJson<{ config: ClientConfig; sync_status: string }>(
        client.saveServerSettings(serverUrl, authToken),
      );
      config.set(res.config);
      syncStatusOverride.set(null);
      refreshAll();
      showToast("服务端配置已保存");
      return true;
    } catch (err) {
      showToast(`保存配置失败: ${String(err)}`);
      return false;
    }
  }

  async function createVaultAsync(password: string): Promise<VaultOutcome | null> {
    syncing.set(true);
    try {
      const out = parseJson<VaultOutcome>(await client.createVaultAsync(password));
      generatedRecoveryKey.set(out.recovery_key ?? "");
      syncStatusOverride.set(null);
      refreshAll();
      showToast("加密库已创建并解锁，请妥善保存恢复密钥");
      return out;
    } catch (err) {
      showToast(`创建加密库失败: ${String(err)}`);
      return null;
    } finally {
      syncing.set(false);
    }
  }

  async function unlockVaultAsync(secret: string, byRecovery: boolean): Promise<VaultOutcome | null> {
    syncing.set(true);
    try {
      const out = parseJson<VaultOutcome>(await client.unlockVaultAsync(secret, byRecovery));
      syncStatusOverride.set(null);
      refreshAll();
      showToast(byRecovery ? "已通过恢复密钥解锁" : "加密库已解锁");
      return out;
    } catch (err) {
      showToast(`解锁失败: ${String(err)}`);
      return null;
    } finally {
      syncing.set(false);
    }
  }

  async function syncNowAsync(): Promise<SyncOutcome | null> {
    syncing.set(true);
    syncStatusOverride.set("同步中...");
    try {
      const res = parseJson<SyncOutcome>(await client.syncOnceAsync());
      if (!res.ok) {
        syncStatusOverride.set(res.clock_drift ? "时钟漂移警告 (422)" : "同步失败");
        lastSyncSummary.set(res.message);
        showToast(`同步失败: ${res.message}`);
        return res;
      }
      syncStatusOverride.set("已同步");
      const n = nowDate();
      const pad = (x: number) => (x < 10 ? `0${x}` : `${x}`);
      const hms = `${pad(n.getUTCHours())}:${pad(n.getUTCMinutes())}:${pad(n.getUTCSeconds())}`;
      lastSyncSummary.set(`拉取 ${res.pulled_changes} 条 · 推送 ${res.pushed_changes} 条 · ${hms}`);
      refreshAll();
      showToast(`同步成功（拉取 ${res.pulled_changes}，推送 ${res.pushed_changes}）`);
      return res;
    } catch (err) {
      const msg = String(err);
      syncStatusOverride.set("同步失败");
      lastSyncSummary.set(msg);
      showToast(`同步失败: ${msg}`);
      return null;
    } finally {
      syncing.set(false);
    }
  }

  async function uploadSnapshotAsync() {
    syncing.set(true);
    try {
      const res = parseJson<{ base_seq: number }>(await client.uploadSnapshotAsync());
      showToast(`已上传快照 (base_seq=${res.base_seq})`);
      refreshAll();
    } catch (err) {
      showToast(`上传快照失败: ${String(err)}`);
    } finally {
      syncing.set(false);
    }
  }

  async function createSubscriptionAsync(title: string, url: string) {
    try {
      const sub = parseJson<{ id: string; title: string }>(
        client.createSubscriptionJson(title, url),
      );
      refreshAll();
      try {
        await client.refreshSubscriptionAsync(sub.id);
        refreshAll();
        showToast(`已添加并刷新订阅「${sub.title}」`);
      } catch (err) {
        showToast(`已添加订阅「${sub.title}」，但拉取失败: ${String(err)}`);
      }
    } catch (err) {
      showToast(`添加订阅失败: ${String(err)}`);
    }
  }

  async function refreshAllSubscriptionsAsync() {
    try {
      const res = parseJson<{ refreshed: number; error: string | null }>(
        await client.refreshAllSubscriptionsAsync(),
      );
      refreshAll();
      if (res.error) {
        showToast(`刷新订阅出错: ${res.error}`);
      } else {
        showToast(`已刷新 ${res.refreshed} 个外部订阅`);
      }
    } catch (err) {
      showToast(`刷新失败: ${String(err)}`);
    }
  }

  function seedSampleIcs() {
    try {
      client.seedSampleIcsJson(weekStartDate());
      refreshAll();
      showToast("已加载本周 F1 & NBA 示例赛程至本地缓存");
    } catch (err) {
      showToast(`加载示例失败: ${String(err)}`);
    }
  }

  function resolveConflict(
    conflictId: string,
    strategy: "keep_current" | "use_losing" | "append_merge",
  ) {
    try {
      client.resolveConflictJson(conflictId, strategy);
      refreshAll();
      if (strategy === "use_losing") showToast("已恢复为冲突副本内容");
      else if (strategy === "append_merge") showToast("已合并两个版本");
      else showToast("已保留当前胜出版本");
    } catch (err) {
      showToast(`处理冲突失败: ${String(err)}`);
    }
  }

  function seedSampleConflictForTest(taskId = "") {
    try {
      client.seedSampleConflictForTestJson(taskId);
      refreshAll();
    } catch (err) {
      showToast(`注入冲突失败: ${String(err)}`);
    }
  }

  function saveWorkdayProfile(profile: WorkdayProfile): WorkdayProfile | null {
    try {
      const saved = parseJson<WorkdayProfile>(
        client.saveWorkdayProfileJson(JSON.stringify(profile)),
      );
      refreshAll();
      showToast(`已保存工作日历「${saved.name}」`);
      return saved;
    } catch (err) {
      showToast(`保存工作日历失败: ${String(err)}`);
      return null;
    }
  }

  function deleteWorkdayProfile(id: string) {
    try {
      client.deleteWorkdayProfile(id);
      refreshAll();
    } catch (err) {
      showToast(`删除工作日历失败: ${String(err)}`);
    }
  }

  function previewWorkdayCalendar(
    draft: WorkdayProfile,
    startDate: string,
    days = 14,
  ): WorkdayPreviewDay[] {
    try {
      return parseJson<WorkdayPreviewDay[]>(
        client.previewWorkdayCalendarJson(JSON.stringify(draft), startDate, days),
      );
    } catch {
      return [];
    }
  }

  refreshAll();

  return {
    client,
    navId,
    settingsTab,
    calViewMode,
    calFocusDate,
    showInspector,
    themePreference,
    searchQuery,
    selectedTaskId,
    selectedEventId,
    selectedTaskDetail,
    selectedEvent,
    expandedTaskIds,
    showSuggestions,
    suggestionsFilter,
    showEvents,
    showTimeBlocks,
    showDueTasks,
    showSubEvents,
    lists,
    tags,
    allTasks,
    allDeps,
    viewTasks,
    todayTasks,
    inboxTasks,
    activePoolTasks,
    todaySuggestions,
    todayCalendar,
    calendarRange,
    subscriptions,
    workdayProfiles,
    conflicts,
    pendingCount,
    lastPulledSeq,
    clientId,
    vaultUnlocked,
    hasKeyBundle,
    dbPath,
    config,
    syncing,
    syncStatusOverride,
    lastSyncSummary,
    generatedRecoveryKey,
    paletteOpen,
    newListOpen,
    newTagOpen,
    newEventOpen,
    deleteConfirmOpen,
    mobileDrawerOpen,
    mobileInspectorOpen,
    mobileDockOpen,
    draftEventDate,
    draftEventStart,
    draftEventEnd,
    draftEventAllDay,
    toasts,
    taskGraph,
    topLevelTasks,
    todayCount,
    inboxCount,
    suggestionCount,
    overdueSuggestionCount,
    conflictCount,
    weekStartDate,
    syncStatus,
    currentNavTitle,
    nowDate,
    todayStr,
    showToast,
    dismissToast,
    refreshAll,
    refreshSelection,
    navigate,
    openSettings,
    closeSettings,
    toggleInspector,
    setTheme,
    setCalViewMode,
    setCalFocusDate,
    selectTask,
    selectEvent,
    toggleTaskExpanded,
    expandTask,
    focusTask,
    openNewEventModal,
    createFromQuickEntry,
    completeOrToggleTask,
    updateTaskFields,
    updateEntityFields,
    deleteEntityWithUndo,
    addSubtask,
    moveSubtaskSibling,
    moveTopLevelTask,
    reorderTopLevelTasks,
    addTaskToToday,
    removeTaskFromToday,
    setTaskSequential,
    addTaskDependency,
    removeTaskDependency,
    addTaskTag,
    removeTaskTag,
    convertToRecurring,
    updateRecurringSeriesRule,
    clearRecurringSeries,
    previewTaskRecurrence,
    createList,
    createTag,
    createEvent,
    excludeOccurrenceWithUndo,
    openOccurrenceAsException,
    scheduleTimeBlock,
    commitBlockTimeUpdate,
    saveServerSettings,
    createVaultAsync,
    unlockVaultAsync,
    syncNowAsync,
    uploadSnapshotAsync,
    createSubscriptionAsync,
    refreshAllSubscriptionsAsync,
    seedSampleIcs,
    resolveConflict,
    seedSampleConflictForTest,
    saveWorkdayProfile,
    deleteWorkdayProfile,
    previewWorkdayCalendar,
  };
}

// Keep unused import check happy if parseYmdUtc isn't directly called outside
export { parseYmdUtc };
