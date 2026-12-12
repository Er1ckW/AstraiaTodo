import { cleanup, computed, Scroll, signal, Text, View } from "nsh";
import {
  Button,
  Input,
  RichEditor,
  createRichEditor,
  markdown as richMarkdownPlugin,
  starterKit,
} from "nsh/base";
import type { AppStore } from "../store";
import { parseQuickEntry, hasMetadata } from "../nlp";
import { isTaskResolved } from "../taskGraph";
import {
  formatTimeWindowUtc,
  isEventSliceElapsed,
  isSubEventSliceElapsed,
} from "../timelineLayout";
import { JEWEL, usePalette } from "../theme";
import { isSequentialSubtasks, priorityLabel, type Task } from "../types";
import {
  Pill,
  SmallActionButton,
  ThemedCheckbox,
  ThemedSelect,
  ThemedSwitch,
} from "./ui";

function InlineNotesEditor(props: { task: Task; store: AppStore }) {
  const mode = signal<"rich" | "raw">("rich");
  const draft = signal(props.task.notes);
  const savedLabel = signal("");

  const editor = createRichEditor({
    content: props.task.notes || "",
    format: "markdown",
    plugins: [starterKit(), richMarkdownPlugin()],
  });
  const unsub = editor.on("update", () => {
    const md = editor.getMarkdown();
    draft.set(md);
    savedLabel.set("");
  });
  cleanup(() => {
    unsub();
    editor.dispose();
  });

  function saveNotes(val: string) {
    if (props.store.updateTaskFields(props.task.id, { notes: val })) {
      savedLabel.set("已保存备注");
    }
  }

  return (
    <View class="flex-col gap-1.5">
      <View class="flex-row items-center justify-between gap-2">
        <Text class="text-[11px] font-semibold text-muted-foreground">
          Markdown 备注
        </Text>
        <View class="flex-row items-center gap-1.5">
          <If when={savedLabel().length > 0}>
            <Text class="text-[11px] text-primary">{savedLabel()}</Text>
          </If>
          <Button
            testID={`btn-toggle-notes-mode-${props.task.id}`}
            class="px-2 py-0.5 rounded border border-border bg-card"
            onPress={() => {
              if (mode() === "rich") {
                draft.set(editor.getMarkdown());
                mode.set("raw");
              } else {
                editor.setContent(draft(), "markdown");
                mode.set("rich");
              }
            }}
          >
            <Text class="text-[11px] text-foreground">
              {mode() === "rich" ? "源码" : "即时渲染"}
            </Text>
          </Button>
          <SmallActionButton
            testID={`btn-save-notes-${props.task.id}`}
            label="保存备注"
            variant="primary"
            onPress={() => {
              const val = mode() === "rich" ? editor.getMarkdown() : draft();
              saveNotes(val);
            }}
          />
        </View>
      </View>

      <If
        when={mode() === "rich"}
        else={
          <Input
            testID={`input-notes-raw-${props.task.id}`}
            multiline
            class="min-h-[84px] px-2.5 py-2 rounded-md border border-border bg-background text-xs text-foreground"
            placeholder="编写 Markdown 备注（支持 - [ ] 任务清单与代码块）…"
            value={draft()}
            onChange={(e) => {
              draft.set(e.value);
              savedLabel.set("");
            }}
          />
        }
      >
        <View class="min-h-[84px] rounded-md border border-border bg-background p-2">
          <RichEditor
            testID={`rich-editor-${props.task.id}`}
            editor={editor}
            placeholder="编写 Markdown 备注…"
            autoCorrect
            class="min-h-[68px]"
          />
        </View>
      </If>
    </View>
  );
}

function InlineExpandedCard(props: {
  task: Task;
  depth: number;
  store: AppStore;
  isCompact?: boolean;
}) {
  const newSubTitle = signal("");
  const pal = () => usePalette();
  const graph = () => props.store.taskGraph();
  const children = () => graph().children(props.task.id);
  const stats = () => graph().subtaskStats(props.task.id);

  function handleAddSubtask() {
    const t = newSubTitle().trim();
    if (!t) return;
    if (props.store.addSubtask(props.task.id, t)) {
      newSubTitle.set("");
    }
  }

  return (
    <View
      testID={`expanded-card-${props.task.id}`}
      class="mt-2 p-3 rounded-lg border border-border flex-col gap-3"
      style={{ backgroundColor: pal().expandCardBg }}
    >
      <InlineNotesEditor task={props.task} store={props.store} />

      <View class="flex-col gap-2">
        <View class="flex-row items-center justify-between gap-2 flex-wrap">
          <View class="flex-row items-center gap-2">
            <Text class="text-[11px] font-semibold text-muted-foreground">
              子任务
            </Text>
            <If when={stats().total > 0}>
              <Pill
                text={`${stats().done}/${stats().total}`}
                bg={pal().pillBg}
                color={JEWEL.blue}
              />
            </If>
          </View>
          <ThemedSwitch
            testID={`switch-seq-${props.task.id}`}
            checked={isSequentialSubtasks(props.task)}
            label="按顺序执行"
            onChange={(on) => props.store.setTaskSequential(props.task.id, on)}
          />
        </View>

        <Each of={children()} key={(ch) => ch.id}>
          {(ch, idx) => {
            const chDone = () => isTaskResolved(ch());
            const chBlockers = () => graph().effectiveBlockers(ch().id);
            const chExpanded = () =>
              props.store.expandedTaskIds().includes(ch().id);
            const chSubCount = () => graph().subtaskStats(ch().id).total;
            return (
              <View class="flex-col pl-2 border-l border-border">
                <View class="flex-row items-center justify-between gap-2 py-1">
                  <View class="flex-row items-center gap-2 flex-1">
                    <If
                      when={!chDone() && chBlockers().length > 0}
                      else={
                        <ThemedCheckbox
                          testID={`subtask-toggle-${ch().id}`}
                          checked={chDone()}
                          accessibilityLabel={`切换子任务 ${ch().title}`}
                          onChange={(checked) =>
                            props.store.completeOrToggleTask(ch(), checked)
                          }
                        />
                      }
                    >
                      <Button
                        testID={`subtask-locked-${ch().id}`}
                        accessibilityLabel={`锁定子任务 ${ch().title}`}
                        class="w-4 h-4 rounded items-center justify-center border border-destructive"
                        style={{ backgroundColor: pal().blockedPillBg }}
                        onPress={() => props.store.completeOrToggleTask(ch(), true)}
                      >
                        <Text class="text-[10px]" style={{ color: pal().danger }}>
                          🔒
                        </Text>
                      </Button>
                    </If>

                    <Button
                      testID={`subtask-select-${ch().id}`}
                      class="flex-1 items-start"
                      onPress={() =>
                        props.store.selectTask(ch().id, props.isCompact)
                      }
                    >
                      <Text
                        class={
                          chDone()
                            ? "text-xs text-muted-foreground line-through"
                            : "text-xs text-foreground font-medium"
                        }
                      >
                        {ch().title}
                      </Text>
                    </Button>
                  </View>

                  <View class="flex-row items-center gap-1">
                    <If when={!chDone() && chBlockers().length > 0}>
                      <Pill
                        text={`等待: ${chBlockers()[0].title}`}
                        bg={pal().blockedPillBg}
                        color={pal().danger}
                      />
                    </If>
                    <If when={chSubCount() > 0 || ch().notes.length > 0}>
                      <Button
                        class="px-1.5 py-0.5 rounded hover:bg-muted"
                        onPress={() => props.store.toggleTaskExpanded(ch().id)}
                      >
                        <Text class="text-[11px] text-muted-foreground">
                          {chExpanded() ? "▾" : "▸"}
                        </Text>
                      </Button>
                    </If>
                    <Button
                      testID={`subtask-up-${ch().id}`}
                      disabled={idx() === 0}
                      class="px-1.5 py-0.5 rounded border border-border bg-card disabled:opacity-30"
                      onPress={() =>
                        props.store.moveSubtaskSibling(props.task.id, ch().id, -1)
                      }
                    >
                      <Text class="text-[10px] text-foreground">↑</Text>
                    </Button>
                    <Button
                      testID={`subtask-down-${ch().id}`}
                      disabled={idx() === children().length - 1}
                      class="px-1.5 py-0.5 rounded border border-border bg-card disabled:opacity-30"
                      onPress={() =>
                        props.store.moveSubtaskSibling(props.task.id, ch().id, 1)
                      }
                    >
                      <Text class="text-[10px] text-foreground">↓</Text>
                    </Button>
                  </View>
                </View>

                <If when={chExpanded() && props.depth < 4}>
                  <InlineExpandedCard
                    task={ch()}
                    depth={props.depth + 1}
                    store={props.store}
                    isCompact={props.isCompact}
                  />
                </If>
              </View>
            );
          }}
        </Each>

        <View class="flex-row items-center gap-2 pt-1">
          <Input
            testID={`input-new-subtask-${props.task.id}`}
            class="flex-1 px-2.5 py-1 rounded-md border border-border bg-background text-xs text-foreground"
            placeholder="添加子任务…"
            value={newSubTitle()}
            onChange={(e) => newSubTitle.set(e.value)}
            onSubmit={handleAddSubtask}
          />
          <SmallActionButton
            testID={`btn-add-subtask-${props.task.id}`}
            label="+ 添加"
            onPress={handleAddSubtask}
          />
        </View>
      </View>
    </View>
  );
}

export function TasksView(props: { store: AppStore; isCompact?: boolean }) {
  const store = props.store;
  const pal = () => usePalette();

  const quickTitle = signal("");
  const quickPrio = signal("0");
  const quickDue = signal("");
  const imeComposing = signal(false);
  const imePreview = signal("");

  const parsedPreview = computed(() =>
    parseQuickEntry(quickTitle(), store.nowDate()),
  );

  function submitQuickEntry() {
    const raw = quickTitle().trim();
    if (!raw) return;
    const res = store.createFromQuickEntry(
      raw,
      parseInt(quickPrio(), 10) || 0,
      quickDue().trim(),
    );
    if (res.ok) {
      quickTitle.set("");
      quickPrio.set("0");
      quickDue.set("");
    }
  }

  function todaySuggestionItems(): Task[] {
    const s = store.todaySuggestions();
    const f = store.suggestionsFilter();
    if (f === "overdue") return s.overdue;
    if (f === "no_date") return s.no_date;
    if (f === "upcoming") return s.upcoming;
    return [...s.overdue, ...s.no_date, ...s.upcoming];
  }

  return (
    <View class="flex-1 flex-col bg-background">
      {/* Top Bar */}
      <View class="px-5 py-3 border-b border-border flex-row items-center justify-between gap-2 flex-wrap">
        <View class="flex-row items-center gap-2">
          <Text testID="tasks-nav-title" class="text-xl font-bold text-foreground">
            {store.currentNavTitle()}
          </Text>
          <If when={store.topLevelTasks().length > 0}>
            <Text class="text-sm text-muted-foreground">
              {`${store.topLevelTasks().length}`}
            </Text>
          </If>
          <If when={imeComposing()}>
            <Text testID="ime-composing-badge" class="text-xs text-primary">
              {`IME: ${imePreview()}`}
            </Text>
          </If>
        </View>

        <View class="flex-row items-center gap-2 flex-wrap">
          <Input
            testID="input-search-tasks"
            class="w-44 px-2.5 py-1 rounded-md border border-border bg-card text-xs text-foreground"
            placeholder="搜索当前或全部任务…"
            value={store.searchQuery()}
            onChange={(e) => {
              store.searchQuery.set(e.value);
              store.refreshAll();
            }}
          />
          <If when={store.navId() === "today"}>
            <Button
              testID="btn-toggle-suggestions"
              class="px-2.5 py-1 rounded-md border border-border bg-card flex-row items-center gap-1.5"
              style={
                store.showSuggestions()
                  ? { backgroundColor: pal().selectedRowBg }
                  : undefined
              }
              onPress={() => store.showSuggestions.update((v) => !v)}
            >
              <Text class="text-xs font-medium text-foreground">规划建议</Text>
              <If when={store.suggestionCount() > 0}>
                <Pill
                  testID="badge-suggestion-count"
                  text={`${store.suggestionCount()}`}
                  bg={pal().pillBg}
                  color={JEWEL.gold}
                />
              </If>
            </Button>
          </If>
          <If when={store.vaultUnlocked()}>
            <SmallActionButton
              testID="btn-tasks-sync"
              label="立即同步"
              disabled={store.syncing()}
              onPress={() => void store.syncNowAsync()}
            />
          </If>
          <If when={!props.isCompact}>
            <SmallActionButton
              testID="btn-toggle-inspector"
              label={store.showInspector() ? "隐藏详情" : "显示详情"}
              onPress={() => store.toggleInspector()}
            />
          </If>
        </View>
      </View>

      <Scroll class="flex-1" contentClass="p-4 flex-col gap-3">
        {/* Today Events Banner */}
        <If
          when={
            store.navId() === "today" &&
            store.searchQuery().trim() === "" &&
            (store.todayCalendar().events.length > 0 ||
              store.todayCalendar().subscription_events.length > 0)
          }
        >
          <View
            testID="today-events-banner"
            class="p-3 rounded-xl border border-border bg-card flex-col gap-2"
          >
            <View class="flex-row items-center justify-between gap-2">
              <Text class="text-xs font-semibold text-foreground">
                {`今日日程 (${
                  store.todayCalendar().events.length +
                  store.todayCalendar().subscription_events.length
                })`}
              </Text>
              <View class="flex-row items-center gap-1.5">
                <SmallActionButton
                  label="+ 新建日程"
                  onPress={() =>
                    store.openNewEventModal(store.todayStr(), "18:00", "20:00", false)
                  }
                />
                <SmallActionButton
                  label="前往日历"
                  onPress={() => {
                    store.calFocusDate.set(store.todayStr());
                    store.navId.set("calendar");
                    store.setCalViewMode("day");
                  }}
                />
              </View>
            </View>
            <View class="flex-row flex-wrap gap-2">
              <Each of={store.todayCalendar().events} key={(e) => `${e.event_id}:${e.start_at}`}>
                {(occ) => {
                  const elapsed = () =>
                    isEventSliceElapsed(
                      occ(),
                      store.todayStr(),
                      store.nowDate().getTime(),
                      store.todayStr(),
                    );
                  return (
                    <Button
                      class="px-2.5 py-1 rounded-md border-l-2"
                      style={{
                        borderColor: JEWEL.coral,
                        backgroundColor: elapsed()
                          ? pal().eventPastBg
                          : pal().eventCardBg,
                        opacity: elapsed() ? 0.72 : 1,
                      }}
                      onPress={() =>
                        store.selectEvent(occ().event_id, props.isCompact)
                      }
                    >
                      <Text class="text-xs text-foreground">
                        {`${formatTimeWindowUtc(
                          occ().start_at,
                          occ().end_at,
                          occ().is_all_day,
                        )} · ${occ().title}`}
                      </Text>
                    </Button>
                  );
                }}
              </Each>
              <Each
                of={store.todayCalendar().subscription_events}
                key={(s) => `${s.subscription_id}:${s.uid}`}
              >
                {(sev) => {
                  const elapsed = () =>
                    isSubEventSliceElapsed(
                      sev(),
                      store.todayStr(),
                      store.nowDate().getTime(),
                      store.todayStr(),
                    );
                  return (
                    <View
                      class="px-2.5 py-1 rounded-md border border-dashed"
                      style={{
                        borderColor: pal().subAccent,
                        backgroundColor: elapsed()
                          ? pal().subPastBg
                          : pal().subEventCardBg,
                        opacity: elapsed() ? 0.72 : 1,
                      }}
                    >
                      <Text class="text-xs text-foreground">
                        {`${formatTimeWindowUtc(
                          sev().start_at,
                          sev().end_at,
                          sev().is_all_day,
                        )} · ${sev().title} (ICS)`}
                      </Text>
                    </View>
                  );
                }}
              </Each>
            </View>
          </View>
        </If>

        {/* Elevated Quick-Add NLP Card */}
        <If when={store.navId() !== "completed"}>
          <View
            testID="quick-add-card"
            class="p-3 rounded-xl border border-border bg-card flex-col gap-2"
          >
            <View class="flex-row items-center gap-2 flex-wrap">
              <Input
                testID="input-quick-add"
                class="flex-1 min-w-[200px] px-3 py-1.5 rounded-md border border-border bg-background text-sm text-foreground"
                placeholder="新待办（支持：明天 14:30 提交周报 !高 #工作 / 每周一 同步例会）…"
                value={quickTitle()}
                onChange={(e) => quickTitle.set(e.value)}
                onSubmit={submitQuickEntry}
                onCompositionChange={(e) => {
                  imeComposing.set(e.composing);
                  imePreview.set(e.text);
                }}
              />
              <ThemedSelect
                testID="select-quick-priority"
                value={quickPrio()}
                items={[
                  { value: "0", title: "优先级: 无" },
                  { value: "1", title: "P1 低" },
                  { value: "2", title: "P2 中" },
                  { value: "3", title: "P3 高" },
                ]}
                onChange={(v) => quickPrio.set(v ?? "0")}
              />
              <Input
                testID="input-quick-due"
                class="w-28 px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                placeholder="截止 YYYY-MM-DD"
                value={quickDue()}
                onChange={(e) => quickDue.set(e.value)}
              />
              <SmallActionButton
                testID="btn-quick-add-submit"
                label="添加"
                variant="primary"
                onPress={submitQuickEntry}
              />
            </View>

            <If when={hasMetadata(parsedPreview())}>
              <View
                testID="nlp-preview-strip"
                class="flex-row flex-wrap items-center gap-1.5"
              >
                <Text class="text-[11px] text-muted-foreground">智能识别:</Text>
                <If when={parsedPreview().isEvent}>
                  <Pill
                    text="日程 Event"
                    bg={pal().eventCardBg}
                    color={JEWEL.coral}
                  />
                </If>
                <If when={parsedPreview().dueDate !== ""}>
                  <Pill
                    text={`日期 ${parsedPreview().dueDate}${
                      parsedPreview().dueTime ? ` ${parsedPreview().dueTime}` : ""
                    }`}
                    bg={pal().pillBg}
                    color={JEWEL.blue}
                  />
                </If>
                <If when={parsedPreview().priority > 0}>
                  <Pill
                    text={`P${parsedPreview().priority} ${priorityLabel(
                      parsedPreview().priority,
                    )}`}
                    bg={pal().warnPillBg}
                    color={pal().warning}
                  />
                </If>
                <If when={parsedPreview().rrule !== ""}>
                  <Pill
                    text={`重复 ${parsedPreview().rrule}`}
                    bg={pal().pillBg}
                    color={JEWEL.blue}
                  />
                </If>
                <Each of={parsedPreview().tags} key={(tg) => tg}>
                  {(tg) => (
                    <Pill
                      text={`#${tg()}`}
                      bg={pal().tagPillBg}
                      color={JEWEL.green}
                    />
                  )}
                </Each>
              </View>
            </If>
          </View>
        </If>

        {/* My Day Suggestions Drawer */}
        <If
          when={
            store.navId() === "today" &&
            store.searchQuery().trim() === "" &&
            store.showSuggestions()
          }
        >
          <View
            testID="today-suggestions-drawer"
            class="p-3 rounded-xl border border-border bg-card flex-col gap-2.5"
          >
            <View class="flex-row items-center justify-between gap-2 flex-wrap">
              <View class="flex-row items-center gap-1.5">
                {(
                  [
                    ["all", "全部"],
                    ["overdue", "已逾期"],
                    ["no_date", "无日期"],
                    ["upcoming", "未来"],
                  ] as const
                ).map(([k, lbl]) => (
                  <Button
                    testID={`btn-sugg-filter-${k}`}
                    class="px-2.5 py-1 rounded-md border border-border"
                    style={
                      store.suggestionsFilter() === k
                        ? { backgroundColor: pal().selectedRowBg }
                        : undefined
                    }
                    onPress={() => store.suggestionsFilter.set(k)}
                  >
                    <Text class="text-xs text-foreground">{lbl}</Text>
                  </Button>
                ))}
              </View>

              <If when={store.overdueSuggestionCount() > 0}>
                <SmallActionButton
                  testID="btn-add-all-overdue-today"
                  label="全部逾期加入今天"
                  variant="primary"
                  onPress={() => {
                    for (const t of store.todaySuggestions().overdue) {
                      store.addTaskToToday(t);
                    }
                  }}
                />
              </If>
            </View>

            <If
              when={todaySuggestionItems().length > 0}
              else={
                <Text class="text-xs text-muted-foreground py-2">
                  当前分类没有待规划的建议任务。
                </Text>
              }
            >
              <View class="flex-col gap-1.5">
                <Each of={todaySuggestionItems()} key={(t) => t.id}>
                  {(sugg) => (
                    <View class="px-2.5 py-1.5 rounded-md border border-border bg-background flex-row items-center justify-between gap-2">
                      <Button
                        class="flex-1 items-start"
                        onPress={() =>
                          store.selectTask(sugg().id, props.isCompact)
                        }
                      >
                        <Text class="text-xs font-medium text-foreground">
                          {sugg().title}
                        </Text>
                        <Text class="text-[11px] text-muted-foreground">
                          {sugg().due_date ? `截止 ${sugg().due_date}` : "无截止日期"}
                        </Text>
                      </Button>
                      <SmallActionButton
                        testID={`btn-sugg-add-${sugg().id}`}
                        label="+ 加入今天"
                        onPress={() => store.addTaskToToday(sugg())}
                      />
                    </View>
                  )}
                </Each>
              </View>
            </If>
          </View>
        </If>

        {/* Task List */}
        <If
          when={store.topLevelTasks().length > 0}
          else={
            <View
              testID="tasks-empty-state"
              class="p-10 rounded-xl border border-border bg-card items-center gap-2"
            >
              <Text class="text-sm font-medium text-muted-foreground">
                当前视图暂无任务
              </Text>
              <Text class="text-xs text-muted-foreground">
                在上方直接输入自然语言创建待办，或按 ⌘K 唤起全局命令面板
              </Text>
            </View>
          }
        >
          <View class="flex-col gap-2">
            <Each of={store.topLevelTasks()} key={(t) => t.id}>
              {(task, idx) => {
                const graph = () => store.taskGraph();
                const isDone = () => isTaskResolved(task());
                const blockers = () => graph().effectiveBlockers(task().id);
                const stats = () => graph().subtaskStats(task().id);
                const parent = () => graph().parent(task().id);
                const isSelected = () => store.selectedTaskId() === task().id;
                const isExpanded = () =>
                  store.expandedTaskIds().includes(task().id);
                const isOverdue = () =>
                  !isDone() &&
                  Boolean(task().due_date) &&
                  (task().due_date ?? "") < store.todayStr();
                const isInToday = () => task().start_date === store.todayStr();

                return (
                  <View
                    testID={`task-row-${idx()}`}
                    class="p-3 rounded-xl border bg-card flex-col"
                    style={{
                      borderColor: isSelected() ? JEWEL.blue : undefined,
                      backgroundColor: isSelected()
                        ? pal().selectedRowBg
                        : undefined,
                    }}
                  >
                    <View class="flex-row items-center justify-between gap-2 flex-wrap">
                      <View class="flex-row items-center gap-2 flex-1">
                        <Button
                          testID={`task-expand-${task().id}`}
                          class="px-1.5 py-0.5 rounded hover:bg-muted"
                          accessibilityLabel={`展开 ${task().title}`}
                          onPress={() => store.toggleTaskExpanded(task().id)}
                        >
                          <Text class="text-xs text-muted-foreground">
                            {isExpanded() ? "▾" : "▸"}
                          </Text>
                        </Button>

                        <If
                          when={!isDone() && blockers().length > 0}
                          else={
                            <ThemedCheckbox
                              testID={`task-toggle-${task().id}`}
                              checked={isDone()}
                              accessibilityLabel={`完成 ${task().title}`}
                              onChange={(checked) =>
                                store.completeOrToggleTask(task(), checked)
                              }
                            />
                          }
                        >
                          <Button
                            testID={`task-locked-${task().id}`}
                            accessibilityLabel={`锁定任务 ${task().title}`}
                            class="w-4 h-4 rounded items-center justify-center border border-destructive"
                            style={{ backgroundColor: pal().blockedPillBg }}
                            onPress={() =>
                              store.completeOrToggleTask(task(), true)
                            }
                          >
                            <Text
                              class="text-[10px]"
                              style={{ color: pal().danger }}
                            >
                              🔒
                            </Text>
                          </Button>
                        </If>

                        <Button
                          testID={`task-select-${task().id}`}
                          accessibilityLabel={`选中任务 ${task().title}`}
                          class="flex-1 items-start"
                          onPress={() =>
                            store.selectTask(task().id, props.isCompact)
                          }
                        >
                          <Text
                            class={
                              isDone()
                                ? "text-sm text-muted-foreground line-through"
                                : "text-sm font-medium text-foreground"
                            }
                          >
                            {task().title}
                          </Text>
                        </Button>
                      </View>

                      {/* Badges & inline actions */}
                      <View class="flex-row items-center gap-1.5 flex-wrap">
                        <If when={Boolean(parent())}>
                          <Pill
                            text={`↳ ${parent()!.title}`}
                            bg={pal().pillBg}
                            color={JEWEL.blue}
                            onPress={() => store.focusTask(parent()!.id)}
                          />
                        </If>
                        <If when={Boolean(task().series_id)}>
                          <Pill text="↻ 周期" bg={pal().pillBg} color={JEWEL.blue} />
                        </If>
                        <If when={stats().total > 0}>
                          <Pill
                            text={`${stats().done}/${stats().total}`}
                            bg={pal().pillBg}
                            color={JEWEL.blue}
                          />
                        </If>
                        <If when={isSequentialSubtasks(task())}>
                          <Pill
                            text="顺序"
                            bg={pal().warnPillBg}
                            color={pal().warning}
                          />
                        </If>
                        <If when={!isDone() && blockers().length > 0}>
                          <Pill
                            text={`等待: ${blockers()[0].title}${
                              blockers().length > 1
                                ? ` +${blockers().length - 1}`
                                : ""
                            }`}
                            bg={pal().blockedPillBg}
                            color={pal().danger}
                          />
                        </If>
                        <If when={task().notes.trim().length > 0}>
                          <Pill text="备注" bg={pal().pillBg} />
                        </If>
                        <If when={Boolean(task().due_date)}>
                          <Pill
                            text={`${
                              task().due_date === store.todayStr()
                                ? "今天"
                                : isOverdue()
                                  ? `已逾期 · ${task().due_date}`
                                  : `${task().due_date}`
                            }${task().due_time ? ` ${task().due_time}` : ""}`}
                            bg={
                              isOverdue()
                                ? pal().blockedPillBg
                                : pal().warnPillBg
                            }
                            color={
                              isOverdue()
                                ? pal().danger
                                : task().due_date === store.todayStr()
                                  ? JEWEL.gold
                                  : undefined
                            }
                          />
                        </If>
                        <If when={task().priority > 0}>
                          <Pill
                            text={`P${task().priority}`}
                            bg={pal().warnPillBg}
                            color={pal().warning}
                          />
                        </If>
                        <Button
                          testID={`btn-task-today-${task().id}`}
                          class="px-2 py-0.5 rounded border border-border bg-background"
                          onPress={() =>
                            isInToday()
                              ? store.removeTaskFromToday(task())
                              : store.addTaskToToday(task())
                          }
                        >
                          <Text class="text-[11px] text-foreground">
                            {isInToday() ? "移出今日" : "+ 今日"}
                          </Text>
                        </Button>
                        <Button
                          testID={`btn-task-up-${task().id}`}
                          accessibilityLabel={`上移 ${task().title}`}
                          disabled={idx() === 0}
                          class="px-1.5 py-0.5 rounded border border-border bg-background disabled:opacity-30"
                          onPress={() => store.moveTopLevelTask(task().id, -1)}
                        >
                          <Text class="text-[11px] text-foreground">↑</Text>
                        </Button>
                        <Button
                          testID={`btn-task-down-${task().id}`}
                          accessibilityLabel={`下移 ${task().title}`}
                          disabled={idx() === store.topLevelTasks().length - 1}
                          class="px-1.5 py-0.5 rounded border border-border bg-background disabled:opacity-30"
                          onPress={() => store.moveTopLevelTask(task().id, 1)}
                        >
                          <Text class="text-[11px] text-foreground">↓</Text>
                        </Button>
                        <Button
                          testID={`btn-task-delete-${task().id}`}
                          accessibilityLabel={`删除 ${task().title}`}
                          class="px-2 py-0.5 rounded border border-destructive/40 bg-destructive/10"
                          onPress={() =>
                            store.deleteEntityWithUndo(
                              "task",
                              task().id,
                              task().title,
                            )
                          }
                        >
                          <Text class="text-[11px] text-destructive">删除</Text>
                        </Button>
                      </View>
                    </View>

                    <If when={isExpanded()}>
                      <InlineExpandedCard
                        task={task()}
                        depth={0}
                        store={store}
                        isCompact={props.isCompact}
                      />
                    </If>
                  </View>
                );
              }}
            </Each>
          </View>
        </If>
      </Scroll>
    </View>
  );
}
