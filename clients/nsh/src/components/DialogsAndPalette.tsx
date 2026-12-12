import { signal, Text, View } from "nsh";
import { Button, Command, Dialog, Input } from "nsh/base";
import type { CommandItem } from "nsh/base";
import type { AppStore } from "../store";
import { dayMinutesToRFC3339, addDaysYmd } from "../timelineLayout";
import { listKindLabel } from "../types";
import { Divider, SmallActionButton, ThemedSelect, ThemedSwitch } from "./ui";

function parseHHMM(s: string): number | null {
  const m = /^(\d{1,2}):(\d{2})$/.exec(s.trim());
  if (!m) return null;
  const h = parseInt(m[1], 10);
  const mn = parseInt(m[2], 10);
  if (h === 24 && mn === 0) return 1440;
  if (h < 0 || h > 23 || mn < 0 || mn > 59) return null;
  return h * 60 + mn;
}

export function DialogsAndPalette(props: { store: AppStore; isCompact?: boolean }) {
  const store = props.store;

  // New List modal state
  const listTitle = signal("");
  const listKind = signal("hybrid");

  // New Tag modal state
  const tagName = signal("");

  // New Event modal state
  const eventTitle = signal("");
  const eventLoc = signal("");
  const eventRRule = signal("");

  function submitNewList() {
    const title = listTitle().trim();
    if (!title) return;
    if (store.createList(title, listKind())) {
      listTitle.set("");
      listKind.set("hybrid");
      store.newListOpen.set(false);
    }
  }

  function submitNewTag() {
    const name = tagName().trim();
    if (!name) return;
    if (store.createTag(name)) {
      tagName.set("");
      store.newTagOpen.set(false);
    }
  }

  function submitNewEvent() {
    const title = eventTitle().trim();
    const day = store.draftEventDate().trim();
    if (!title || !day) {
      store.showToast("请填写标题和日期");
      return;
    }
    const allDay = store.draftEventAllDay();
    let startAt = day;
    let endAt = addDaysYmd(day, 1);
    if (!allDay) {
      const sMin = parseHHMM(store.draftEventStart()) ?? 9 * 60;
      let eMin = parseHHMM(store.draftEventEnd()) ?? 10 * 60;
      if (eMin <= sMin) eMin = Math.min(sMin + 60, 1440);
      startAt = dayMinutesToRFC3339(day, sMin);
      endAt = dayMinutesToRFC3339(day, eMin);
    }
    const created = store.createEvent({
      title,
      is_all_day: allDay,
      start_at: startAt,
      end_at: endAt,
      location: eventLoc().trim() || null,
      rrule: eventRRule().trim() || null,
      status: "confirmed",
    });
    if (created) {
      eventTitle.set("");
      eventLoc.set("");
      eventRRule.set("");
      store.newEventOpen.set(false);
    }
  }

  function buildPaletteItems(): CommandItem[] {
    const items: CommandItem[] = [
      { id: "nav:today", label: "前往：今日", group: "智能视图", keywords: ["today", "jinri"] },
      { id: "nav:inbox", label: "前往：收件箱", group: "智能视图", keywords: ["inbox", "shoujianxiang"] },
      { id: "nav:calendar", label: "前往：日程与时间块", group: "日历规划", keywords: ["calendar", "event", "timeblock"] },
      { id: "view:month", label: "切换日程月视图", group: "日历规划", keywords: ["month", "yueshitu"] },
      { id: "view:week", label: "切换日程周视图", group: "日历规划", keywords: ["week", "zhoushitu"] },
      { id: "view:day", label: "切换日程日视图", group: "日历规划", keywords: ["day", "rishitu"] },
      { id: "nav:all", label: "前往：全部待办", group: "智能视图", keywords: ["all", "anytime"] },
      { id: "nav:completed", label: "前往：已完成", group: "日志簿", keywords: ["completed", "done"] },
      { id: "act:new_task", label: "新建待办任务", group: "快速动作", shortcut: "mod+n", keywords: ["new", "task"] },
      { id: "act:new_event", label: "新建日程 (Event)", group: "快速动作", keywords: ["event", "richeng"] },
      { id: "act:new_list", label: "新建清单 / 日历", group: "快速动作", keywords: ["list", "qingdan"] },
      { id: "act:new_tag", label: "新建标签", group: "快速动作", keywords: ["tag", "biaoqian"] },
      { id: "act:toggle_inspector", label: "显示 / 隐藏右侧详情栏", group: "窗口与工具", shortcut: "mod+\\", keywords: ["inspector"] },
      {
        id: "act:sync",
        label: "立即同步",
        group: "窗口与工具",
        shortcut: "mod+r",
        disabled: !store.vaultUnlocked(),
        keywords: ["sync", "tongbu"],
      },
      { id: "act:open_settings", label: "打开设置", group: "窗口与工具", shortcut: "mod+,", keywords: ["settings", "shezhi"] },
      { id: "act:open_sync", label: "同步与 E2EE 加密设置", group: "设置直达", keywords: ["vault", "e2ee", "sync"] },
      { id: "act:open_subs", label: "管理外部 ICS 订阅", group: "设置直达", keywords: ["ics", "subscription"] },
      {
        id: "act:open_conflicts",
        label: `查看备注冲突副本 (${store.conflictCount()})`,
        group: "设置直达",
        keywords: ["conflict", "diff", "chongtu"],
      },
      { id: "act:toggle_theme", label: "切换浅色 / 深色外观", group: "外观主题", keywords: ["theme", "dark", "light"] },
    ];

    for (const l of store.lists()) {
      items.push({
        id: `list:${l.id}`,
        label: `清单：${l.title} (${listKindLabel(l.kind)})`,
        group: "清单与日历",
        keywords: [l.title],
      });
    }
    for (const tg of store.tags()) {
      items.push({
        id: `tag:${tg.id}`,
        label: `标签：#${tg.name}`,
        group: "标签",
        keywords: [tg.name],
      });
    }
    for (const t of store.activePoolTasks()) {
      const suffix = [
        t.due_date ? `截止 ${t.due_date}` : "",
        t.priority > 0 ? `P${t.priority}` : "",
      ]
        .filter(Boolean)
        .join(" · ");
      items.push({
        id: `task:${t.id}`,
        label: suffix ? `${t.title} — ${suffix}` : t.title,
        group: "活跃待办任务",
        keywords: [t.title, t.notes],
      });
    }
    return items;
  }

  function runCommand(id: string) {
    store.paletteOpen.set(false);
    if (id.startsWith("nav:")) {
      store.navigate(id.slice(4));
    } else if (id === "view:month") {
      store.navId.set("calendar");
      store.setCalViewMode("month");
    } else if (id === "view:week") {
      store.navId.set("calendar");
      store.setCalViewMode("week");
    } else if (id === "view:day") {
      store.navId.set("calendar");
      store.setCalViewMode("day");
    } else if (id.startsWith("list:") || id.startsWith("tag:")) {
      store.navigate(id);
    } else if (id.startsWith("task:")) {
      const tid = id.slice(5);
      store.navigate("all");
      store.selectTask(tid);
    } else if (id === "act:new_task") {
      if (store.navId() === "calendar" || store.navId() === "completed") {
        store.navigate("today");
      }
    } else if (id === "act:new_event") {
      store.openNewEventModal(store.calFocusDate(), "18:00", "20:00", false);
    } else if (id === "act:new_list") {
      store.newListOpen.set(true);
    } else if (id === "act:new_tag") {
      store.newTagOpen.set(true);
    } else if (id === "act:toggle_inspector") {
      store.toggleInspector();
    } else if (id === "act:sync") {
      void store.syncNowAsync();
    } else if (id === "act:open_settings") {
      store.openSettings(0);
    } else if (id === "act:open_sync") {
      store.openSettings(1);
    } else if (id === "act:open_subs") {
      store.openSettings(2);
    } else if (id === "act:open_conflicts") {
      store.openSettings(3);
    } else if (id === "act:toggle_theme") {
      store.setTheme(store.themePreference() === "dark" ? "light" : "dark");
    }
  }

  return (
    <>
      {/* New List Dialog */}
      <Dialog
        testID="dialog-new-list"
        open={store.newListOpen()}
        onOpenChange={(e) => store.newListOpen.set(e.open)}
        backdropClass="bg-black/40"
        class="w-[360px] rounded-xl border border-border bg-card p-4 flex-col gap-3 shadow-lg"
      >
        <Text class="text-base font-bold text-foreground">新建清单 / 日历</Text>
        <View class="flex-col gap-2">
          <Text class="text-xs text-muted-foreground">名称</Text>
          <Input
            testID="input-new-list-title"
            class="px-3 py-1.5 rounded-md border border-border bg-background text-sm text-foreground"
            placeholder="例如：工作项目 / F1 观赛"
            value={listTitle()}
            autoFocus
            onChange={(e) => listTitle.set(e.value)}
            onSubmit={submitNewList}
          />
          <Text class="text-xs text-muted-foreground">类型</Text>
          <ThemedSelect
            testID="select-new-list-kind"
            value={listKind()}
            items={[
              { value: "hybrid", title: "通用 (hybrid)" },
              { value: "task_list", title: "清单 (task_list)" },
              { value: "calendar", title: "日历 (calendar)" },
            ]}
            onChange={(v) => listKind.set(v ?? "hybrid")}
          />
        </View>
        <View class="flex-row justify-end gap-2 pt-1">
          <SmallActionButton
            testID="btn-cancel-new-list"
            label="取消"
            onPress={() => store.newListOpen.set(false)}
          />
          <SmallActionButton
            testID="btn-confirm-new-list"
            label="创建"
            variant="primary"
            onPress={submitNewList}
          />
        </View>
      </Dialog>

      {/* New Tag Dialog */}
      <Dialog
        testID="dialog-new-tag"
        open={store.newTagOpen()}
        onOpenChange={(e) => store.newTagOpen.set(e.open)}
        backdropClass="bg-black/40"
        class="w-[320px] rounded-xl border border-border bg-card p-4 flex-col gap-3 shadow-lg"
      >
        <Text class="text-base font-bold text-foreground">新建标签</Text>
        <Input
          testID="input-new-tag-name"
          class="px-3 py-1.5 rounded-md border border-border bg-background text-sm text-foreground"
          placeholder="标签名称"
          value={tagName()}
          autoFocus
          onChange={(e) => tagName.set(e.value)}
          onSubmit={submitNewTag}
        />
        <View class="flex-row justify-end gap-2">
          <SmallActionButton
            testID="btn-cancel-new-tag"
            label="取消"
            onPress={() => store.newTagOpen.set(false)}
          />
          <SmallActionButton
            testID="btn-confirm-new-tag"
            label="创建标签"
            variant="primary"
            onPress={submitNewTag}
          />
        </View>
      </Dialog>

      {/* New Event Dialog */}
      <Dialog
        testID="dialog-new-event"
        open={store.newEventOpen()}
        onOpenChange={(e) => store.newEventOpen.set(e.open)}
        backdropClass="bg-black/40"
        class="w-[420px] rounded-xl border border-border bg-card p-4 flex-col gap-3 shadow-lg"
      >
        <View class="flex-col gap-0.5">
          <Text class="text-base font-bold text-foreground">新建日程 (Event)</Text>
          <Text class="text-[11px] text-muted-foreground">
            日程随时间流逝，不会触发逾期或要求勾选完成
          </Text>
        </View>
        <View class="flex-col gap-2.5">
          <Input
            testID="input-new-event-title"
            class="px-3 py-1.5 rounded-md border border-border bg-background text-sm text-foreground"
            placeholder="例如：F1 阿布扎比正赛 / 团队例会"
            value={eventTitle()}
            autoFocus
            onChange={(e) => eventTitle.set(e.value)}
            onSubmit={submitNewEvent}
          />
          <ThemedSwitch
            testID="switch-new-event-allday"
            checked={store.draftEventAllDay()}
            label="全天事件"
            onChange={(on) => store.draftEventAllDay.set(on)}
          />
          <View class="flex-row items-center gap-2">
            <Input
              testID="input-new-event-date"
              class="w-32 px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
              placeholder="YYYY-MM-DD"
              value={store.draftEventDate()}
              onChange={(e) => store.draftEventDate.set(e.value)}
            />
            <If when={!store.draftEventAllDay()}>
              <View class="flex-row items-center gap-1.5 flex-1">
                <Input
                  testID="input-new-event-start"
                  class="w-20 px-2 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                  placeholder="18:00"
                  value={store.draftEventStart()}
                  onChange={(e) => store.draftEventStart.set(e.value)}
                />
                <Text class="text-xs text-muted-foreground">—</Text>
                <Input
                  testID="input-new-event-end"
                  class="w-20 px-2 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
                  placeholder="20:00"
                  value={store.draftEventEnd()}
                  onChange={(e) => store.draftEventEnd.set(e.value)}
                />
              </View>
            </If>
          </View>
          <Input
            testID="input-new-event-location"
            class="px-3 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
            placeholder="地点（可选）"
            value={eventLoc()}
            onChange={(e) => eventLoc.set(e.value)}
          />
          <Input
            testID="input-new-event-rrule"
            class="px-3 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
            placeholder="重复规则（可选，如 FREQ=WEEKLY;BYDAY=FR）"
            value={eventRRule()}
            onChange={(e) => eventRRule.set(e.value)}
          />
        </View>
        <View class="flex-row justify-end gap-2 pt-1">
          <SmallActionButton
            testID="btn-cancel-new-event"
            label="取消"
            onPress={() => store.newEventOpen.set(false)}
          />
          <SmallActionButton
            testID="btn-confirm-new-event"
            label="创建日程"
            variant="primary"
            onPress={submitNewEvent}
          />
        </View>
      </Dialog>

      {/* Delete Confirmation Dialog */}
      <Dialog
        testID="dialog-delete-confirm"
        open={store.deleteConfirmOpen()}
        onOpenChange={(e) => store.deleteConfirmOpen.set(e.open)}
        role="alertdialog"
        backdropClass="bg-black/40"
        class="w-[340px] rounded-xl border border-border bg-card p-4 flex-col gap-3 shadow-lg"
      >
        <Text class="text-base font-bold text-foreground">确认删除该任务？</Text>
        <Text class="text-xs text-muted-foreground">
          将通过同步墓碑 (_deleted: true) 标记删除，可在提示栏点击撤销。
        </Text>
        <View class="flex-row justify-end gap-2 pt-1">
          <SmallActionButton
            testID="btn-cancel-delete-task"
            label="取消"
            onPress={() => store.deleteConfirmOpen.set(false)}
          />
          <SmallActionButton
            testID="btn-confirm-delete-task"
            label="删除"
            variant="danger"
            onPress={() => {
              const t = store.selectedTaskDetail()?.task;
              store.deleteConfirmOpen.set(false);
              if (t) store.deleteEntityWithUndo("task", t.id, t.title);
            }}
          />
        </View>
      </Dialog>

      {/* Command Palette */}
      <Dialog
        testID="dialog-command-palette"
        open={store.paletteOpen()}
        onOpenChange={(e) => store.paletteOpen.set(e.open)}
        backdropClass="bg-black/40"
        class="w-[540px] max-w-[92%] rounded-xl border border-border bg-card p-2 shadow-xl"
      >
        <Command
          testID="command-palette"
          items={buildPaletteItems()}
          placeholder="搜索任务、跳转视图或执行命令… (⌘K)"
          autoFocus
          searchBarClass="px-2 py-1.5 border-b border-border flex-row items-center"
          searchClass="flex-1 text-sm text-foreground"
          listClass="max-h-72 py-1"
          groupClass="px-2 py-1 text-[11px] font-semibold text-muted-foreground"
          itemClass="px-3 py-1.5 rounded-md text-xs text-foreground hover:bg-muted focus:bg-muted"
          empty={
            <View class="p-4 items-center">
              <Text class="text-xs text-muted-foreground">未找到匹配的命令或任务</Text>
            </View>
          }
          onCancel={() => store.paletteOpen.set(false)}
          onSelect={(e) => runCommand(e.id)}
        />
      </Dialog>

      {/* Toast Notification Stack */}
      <If when={store.toasts().length > 0}>
        <View
          testID="toast-stack"
          class="flex-col gap-2 w-[340px] max-w-[92%]"
          style={{
            position: "absolute",
            bottom: props.isCompact ? 76 : 16,
            right:
              props.isCompact ||
              !store.showInspector() ||
              store.navId() === "settings"
                ? 16
                : 336,
            zIndex: 50,
          }}
        >
          <Each of={store.toasts()} key={(t) => t.id}>
            {(toast, idx) => (
              <View
                testID={`toast-item-${idx()}`}
                class="px-3 py-2.5 rounded-lg border border-border bg-card shadow-lg flex-row items-center justify-between gap-2"
              >
                <Text class="text-xs text-foreground flex-1">{toast().message}</Text>
                <View class="flex-row items-center gap-1.5">
                  <If when={Boolean(toast().actionLabel && toast().onAction)}>
                    <Button
                      testID={`toast-action-${idx()}`}
                      class="px-2 py-1 rounded bg-primary"
                      onPress={() => {
                        const act = toast().onAction;
                        store.dismissToast(toast().id);
                        act?.();
                      }}
                    >
                      <Text class="text-[11px] font-medium text-primary-foreground">
                        {toast().actionLabel}
                      </Text>
                    </Button>
                  </If>
                  <Button
                    testID={`toast-close-${idx()}`}
                    class="px-1.5 py-0.5 rounded hover:bg-muted"
                    onPress={() => store.dismissToast(toast().id)}
                  >
                    <Text class="text-xs text-muted-foreground">×</Text>
                  </Button>
                </View>
              </View>
            )}
          </Each>
        </View>
      </If>
    </>
  );
}
