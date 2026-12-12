import { Scroll, signal, Text, View } from "nsh";
import { Button, Input } from "nsh/base";
import type { AppStore } from "../store";
import { isTaskResolved } from "../taskGraph";
import { JEWEL, usePalette } from "../theme";
import {
  EXT_KEY_RECURRENCE,
  EXT_KEY_SEQUENTIAL_SUBTASKS,
  getRecurrencePolicy,
  isSequentialSubtasks,
  type Event,
  type OccurrencePreview,
  type RecurrencePolicy,
  type TaskDetail,
} from "../types";
import {
  Divider,
  Pill,
  SectionHeader,
  SmallActionButton,
  ThemedSelect,
  ThemedSwitch,
} from "./ui";

const WEEK_CODES = ["MO", "TU", "WE", "TH", "FR", "SA", "SU"] as const;
const WEEK_LABELS = ["一", "二", "三", "四", "五", "六", "日"] as const;

function holidayPolicyToLabel(p: string): string {
  switch (p) {
    case "skip_offday":
      return "跳过非工作日";
    case "next_workday":
      return "遇休顺延至下一工作日";
    case "prev_workday":
      return "遇休提前至上一工作日";
    case "only_offday":
      return "仅非工作日触发";
    default:
      return "忽略节假日";
  }
}

function nthWeekdaySuffix(dateStr: string, fallbackToday: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(dateStr) ?? /^(\d{4})-(\d{2})-(\d{2})/.exec(fallbackToday);
  const d = m
    ? new Date(Date.UTC(parseInt(m[1], 10), parseInt(m[2], 10) - 1, parseInt(m[3], 10)))
    : new Date();
  const nth = Math.floor((d.getUTCDate() - 1) / 7) + 1;
  const wdMap = ["SU", "MO", "TU", "WE", "TH", "FR", "SA"];
  return `${nth}${wdMap[d.getUTCDay()] ?? "MO"}`;
}

function TaskInspectorBody(props: {
  detail: TaskDetail;
  store: AppStore;
  isCompact?: boolean;
}) {
  const t = props.detail.task;
  const store = props.store;
  const pal = () => usePalette();
  const graph = () => store.taskGraph();

  const titleDraft = signal(t.title);
  const dueDraft = signal(t.due_date ?? "");
  const dueTimeDraft = signal(t.due_time ?? "");
  const tbDateDraft = signal(store.todayStr());
  const tbStartDraft = signal("14:00");
  const tbEndDraft = signal("15:00");
  const depChoice = signal("");

  // Recurrence state derived from template or task
  const tmpl = props.detail.template_task ?? null;
  const initPol = (tmpl ? getRecurrencePolicy(tmpl) : null) ?? getRecurrencePolicy(t);
  const rawRule = (tmpl?.rrule ?? "").replace(/^RRULE:/i, "");
  let initCadence = "weekly";
  let initInterval = "1";
  let initMonthlySub = "date";
  const initDays = new Set<string>();
  for (const part of rawRule.split(";")) {
    const [kRaw, vRaw] = part.split("=", 2);
    if (!kRaw || !vRaw) continue;
    const k = kRaw.toUpperCase();
    const v = vRaw.toUpperCase();
    if (k === "FREQ") {
      if (v === "DAILY") initCadence = "daily";
      else if (v === "WEEKLY") initCadence = "weekly";
      else if (v === "MONTHLY") initCadence = "monthly";
      else if (v === "YEARLY") initCadence = "yearly";
    } else if (k === "INTERVAL") {
      initInterval = v;
    } else if (k === "BYDAY") {
      if (initCadence === "monthly") initMonthlySub = "nth_weekday";
      for (const tok of v.split(",")) initDays.add(tok);
    } else if (k === "BYMONTHDAY" && v === "-1") {
      initMonthlySub = "last_day";
    }
  }
  if (initPol?.monthly_special === "first_workday") initCadence = "first_workday";
  else if (initPol?.monthly_special === "last_workday") initCadence = "last_workday";
  else if (initCadence === "daily" && initPol?.holiday_policy === "skip_offday") initCadence = "workday";
  else if (initCadence === "daily" && initPol?.holiday_policy === "only_offday") initCadence = "offday";

  const recCadence = signal(initCadence);
  const recInterval = signal(initInterval);
  const recMode = signal(
    (tmpl?.rrule_mode ?? "SCHEDULE").toUpperCase() === "COMPLETION"
      ? "COMPLETION"
      : "SCHEDULE",
  );
  const recDays = signal<string[]>(initDays.size > 0 ? [...initDays] : ["MO"]);
  const recMonthlySub = signal(initMonthlySub);
  const recProfileId = signal(initPol?.profile_id ?? "");
  const recHolidayPol = signal(initPol?.holiday_policy ?? "");
  const recEndType = signal(initPol?.end_type ?? "never");
  const recEndCount = signal(
    initPol?.end_count && initPol.end_count > 0 ? `${initPol.end_count}` : "10",
  );
  const recEndUntil = signal(initPol?.end_until ?? "");
  const recPreviews = signal<OccurrencePreview[]>([]);

  function buildRecurrenceRule(): {
    rrule: string;
    mode: string;
    policy: RecurrencePolicy | null;
    startDate: string;
  } {
    const cad = recCadence();
    const interval = Math.max(1, parseInt(recInterval().trim(), 10) || 1);
    const mode = recMode();
    const startDate = dueDraft().trim() || store.todayStr();
    const pol: RecurrencePolicy = {
      profile_id: recProfileId() || undefined,
      end_type: recEndType() !== "never" ? recEndType() : undefined,
      end_count:
        recEndType() === "count"
          ? Math.max(1, parseInt(recEndCount().trim(), 10) || 1)
          : undefined,
      end_until: recEndType() === "until" ? recEndUntil().trim() || undefined : undefined,
    };

    let rrule = `FREQ=WEEKLY;INTERVAL=${interval}`;
    if (cad === "daily") {
      rrule = `FREQ=DAILY;INTERVAL=${interval}`;
      pol.holiday_policy = recHolidayPol() || undefined;
    } else if (cad === "workday") {
      rrule = `FREQ=DAILY;INTERVAL=${interval}`;
      pol.holiday_policy = "skip_offday";
    } else if (cad === "offday") {
      rrule = `FREQ=DAILY;INTERVAL=${interval}`;
      pol.holiday_policy = "only_offday";
    } else if (cad === "weekly") {
      const days = recDays();
      rrule = `FREQ=WEEKLY;INTERVAL=${interval}${
        days.length > 0 ? `;BYDAY=${days.join(",")}` : ""
      }`;
      pol.holiday_policy = recHolidayPol() || undefined;
    } else if (cad === "monthly") {
      const sub = recMonthlySub();
      if (sub === "last_day") {
        rrule = `FREQ=MONTHLY;INTERVAL=${interval};BYMONTHDAY=-1`;
      } else if (sub === "nth_weekday") {
        rrule = `FREQ=MONTHLY;INTERVAL=${interval};BYDAY=${nthWeekdaySuffix(
          startDate,
          store.todayStr(),
        )}`;
      } else {
        rrule = `FREQ=MONTHLY;INTERVAL=${interval}`;
      }
      pol.holiday_policy = recHolidayPol() || undefined;
    } else if (cad === "first_workday") {
      rrule = `FREQ=MONTHLY;INTERVAL=${interval}`;
      pol.monthly_special = "first_workday";
    } else if (cad === "last_workday") {
      rrule = `FREQ=MONTHLY;INTERVAL=${interval}`;
      pol.monthly_special = "last_workday";
    } else if (cad === "yearly") {
      rrule = `FREQ=YEARLY;INTERVAL=${interval}`;
      pol.holiday_policy = recHolidayPol() || undefined;
    }

    const hasPolicy =
      Boolean(pol.profile_id) ||
      Boolean(pol.holiday_policy) ||
      Boolean(pol.monthly_special) ||
      Boolean(pol.end_type);

    return {
      rrule,
      mode,
      policy: hasPolicy ? pol : null,
      startDate,
    };
  }

  function refreshRecurrencePreview() {
    const built = buildRecurrenceRule();
    recPreviews.set(
      store.previewTaskRecurrence(
        built.rrule,
        built.mode,
        built.policy,
        built.startDate,
        5,
      ),
    );
  }

  refreshRecurrencePreview();

  function saveBasics() {
    const trimmed = titleDraft().trim();
    if (!trimmed) {
      store.showToast("任务标题不能为空");
      return;
    }
    store.updateTaskFields(
      t.id,
      {
        title: trimmed,
        due_date: dueDraft().trim() || null,
        due_time: dueTimeDraft().trim() || null,
      },
      "已保存任务修改",
    );
  }

  const parent = () => graph().parent(t.id);
  const blockers = () => graph().effectiveBlockers(t.id);
  const prereqs = () => graph().directPrereqEntries(t.id);
  const dependents = () => graph().directDependents(t.id);
  const eligible = () => graph().eligiblePrerequisites(t.id);
  const isDone = isTaskResolved(t);
  const isRecurring = Boolean(t.series_id);
  const extraExtKeys = Object.entries(t.ext ?? {}).filter(
    ([k]) => k !== EXT_KEY_SEQUENTIAL_SUBTASKS && k !== EXT_KEY_RECURRENCE,
  );

  return (
    <Scroll class="flex-1" contentClass="p-3.5 flex-col gap-3">
      <View class="flex-row items-center justify-between gap-2">
        <Text class="text-sm font-bold text-foreground">
          {parent() ? "子任务属性" : "任务属性"}
        </Text>
        <View class="flex-row items-center gap-1.5">
          <SmallActionButton
            testID="btn-inspector-save-task"
            label="保存"
            variant="primary"
            onPress={saveBasics}
          />
          <SmallActionButton
            testID="btn-inspector-delete-task"
            label="删除"
            variant="danger"
            onPress={() => store.deleteConfirmOpen.set(true)}
          />
        </View>
      </View>

      {/* Parent Breadcrumb */}
      <If when={Boolean(parent())}>
        <View
          class="p-2 rounded-lg flex-col gap-1"
          style={{ backgroundColor: pal().pillBg }}
        >
          <Text class="text-[11px] text-muted-foreground">所属父任务</Text>
          <Button
            testID="btn-inspector-parent"
            class="items-start"
            onPress={() => store.focusTask(parent()!.id)}
          >
            <Text class="text-xs font-medium text-primary">
              {`↑ ${parent()!.title}`}
            </Text>
          </Button>
        </View>
      </If>

      {/* Hard-Blocked Banner */}
      <If when={!isDone && blockers().length > 0}>
        <View
          testID="inspector-blocked-banner"
          class="p-2.5 rounded-lg border flex-col gap-1.5"
          style={{
            backgroundColor: pal().blockedPillBg,
            borderColor: pal().danger,
          }}
        >
          <Text class="text-xs font-semibold" style={{ color: pal().danger }}>
            🔒 当前已锁定 · 需先完成前置任务
          </Text>
          <View class="flex-row flex-wrap gap-1.5">
            <Each of={blockers()} key={(b) => b.id}>
              {(b) => (
                <SmallActionButton
                  label={`前往: ${b().title}`}
                  onPress={() => store.focusTask(b().id)}
                />
              )}
            </Each>
          </View>
        </View>
      </If>

      {/* Core Properties */}
      <View class="flex-col gap-2">
        <Text class="text-[11px] font-medium text-muted-foreground">标题</Text>
        <Input
          testID="input-inspector-title"
          class="px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
          value={titleDraft()}
          onChange={(e) => titleDraft.set(e.value)}
          onSubmit={saveBasics}
        />

        <Text class="text-[11px] font-medium text-muted-foreground">状态</Text>
        <ThemedSelect
          testID="select-inspector-status"
          value={t.status}
          items={[
            { value: "todo", title: "待办" },
            { value: "doing", title: "进行中" },
            { value: "done", title: "已完成" },
            { value: "canceled", title: "已取消" },
          ]}
          onChange={(v) => {
            if (!v || v === t.status) return;
            if (v === "done") {
              store.completeOrToggleTask(t, true);
            } else {
              store.updateTaskFields(t.id, { status: v, completed_at: null });
            }
          }}
        />

        <Text class="text-[11px] font-medium text-muted-foreground">优先级</Text>
        <ThemedSelect
          testID="select-inspector-priority"
          value={`${t.priority}`}
          items={[
            { value: "0", title: "无" },
            { value: "1", title: "低" },
            { value: "2", title: "中" },
            { value: "3", title: "高" },
          ]}
          onChange={(v) => {
            if (v !== null) {
              store.updateTaskFields(t.id, { priority: parseInt(v, 10) || 0 });
            }
          }}
        />

        <Text class="text-[11px] font-medium text-muted-foreground">所属清单</Text>
        <ThemedSelect
          testID="select-inspector-list"
          value={t.list_id ?? ""}
          items={[
            { value: "", title: "收件箱" },
            ...store.lists().map((l) => ({ value: l.id, title: l.title })),
          ]}
          onChange={(v) =>
            store.updateTaskFields(t.id, { list_id: v ? v : null })
          }
        />

        <Text class="text-[11px] font-medium text-muted-foreground">截止日期</Text>
        <View class="flex-row items-center gap-1.5">
          <Input
            testID="input-inspector-due-date"
            class="flex-1 px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
            placeholder="YYYY-MM-DD"
            value={dueDraft()}
            onChange={(e) => dueDraft.set(e.value)}
            onSubmit={saveBasics}
          />
          <SmallActionButton
            label="今天"
            onPress={() => {
              dueDraft.set(store.todayStr());
              saveBasics();
            }}
          />
        </View>

        <Text class="text-[11px] font-medium text-muted-foreground">截止时刻</Text>
        <Input
          testID="input-inspector-due-time"
          class="px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
          placeholder="HH:mm"
          value={dueTimeDraft()}
          onChange={(e) => dueTimeDraft.set(e.value)}
          onSubmit={saveBasics}
        />

        <Text class="text-[11px] font-medium text-muted-foreground">今日计划</Text>
        <View class="flex-row items-center justify-between gap-2">
          <Text
            class="text-xs font-medium"
            style={{
              color: t.start_date === store.todayStr() ? JEWEL.gold : undefined,
            }}
          >
            {t.start_date === store.todayStr()
              ? `已加入今天 (${t.start_date})`
              : t.start_date
                ? `计划: ${t.start_date}`
                : "未加入今日"}
          </Text>
          <SmallActionButton
            testID="btn-inspector-today-toggle"
            label={t.start_date === store.todayStr() ? "移出今日" : "加入今日"}
            onPress={() =>
              t.start_date === store.todayStr()
                ? store.removeTaskFromToday(t)
                : store.addTaskToToday(t)
            }
          />
        </View>
      </View>

      <Divider />

      {/* Dependencies & Sequential Subtasks */}
      <View class="flex-col gap-2">
        <SectionHeader title="前置依赖与执行顺序" />
        <ThemedSwitch
          testID="switch-inspector-sequential"
          checked={isSequentialSubtasks(t)}
          label="子任务按顺序执行 (1→2→3)"
          onChange={(on) => store.setTaskSequential(t.id, on)}
        />

        <If
          when={prereqs().length > 0}
          else={
            <Text class="text-[11px] text-muted-foreground">
              暂无前置任务，可直接执行
            </Text>
          }
        >
          <Each of={prereqs()} key={(e) => `${e.task.id}:${e.isSequential}`}>
            {(entry) => (
              <View class="px-2 py-1.5 rounded-md border border-border bg-background flex-row items-center justify-between gap-2">
                <Button
                  class="flex-1 items-start"
                  onPress={() => store.focusTask(entry().task.id)}
                >
                  <Text class="text-xs text-foreground">
                    {`${entry().resolved ? "✓ " : "⏳ "}${entry().task.title}`}
                  </Text>
                </Button>
                <If
                  when={entry().isSequential}
                  else={
                    <SmallActionButton
                      label="移除"
                      onPress={() =>
                        store.removeTaskDependency(t.id, entry().task.id)
                      }
                    />
                  }
                >
                  <Pill
                    text="顺序前置"
                    bg={pal().warnPillBg}
                    color={pal().warning}
                  />
                </If>
              </View>
            )}
          </Each>
        </If>

        <If when={eligible().length > 0}>
          <View class="flex-col gap-1.5">
            <ThemedSelect
              testID="select-inspector-add-dep"
              value={depChoice()}
              placeholder="选择要添加的前置任务…"
              items={[
                { value: "", title: "选择要添加的前置任务…" },
                ...eligible().map((c) => ({ value: c.id, title: c.title })),
              ]}
              onChange={(v) => depChoice.set(v ?? "")}
            />
            <SmallActionButton
              testID="btn-inspector-add-dep"
              label="+ 添加前置任务"
              onPress={() => {
                const depId = depChoice();
                if (!depId) {
                  store.showToast("请先选择一个前置任务");
                  return;
                }
                if (store.addTaskDependency(t.id, depId)) {
                  depChoice.set("");
                }
              }}
            />
          </View>
        </If>

        <If when={dependents().length > 0}>
          <Text class="text-[11px] text-muted-foreground">等待此任务的后续任务</Text>
          <View class="flex-row flex-wrap gap-1.5">
            <Each of={dependents()} key={(d) => d.task.id}>
              {(dep) => (
                <SmallActionButton
                  label={`→ ${dep().task.title}${dep().isSequential ? " (顺序)" : ""}`}
                  onPress={() => store.focusTask(dep().task.id)}
                />
              )}
            </Each>
          </View>
        </If>
      </View>

      <Divider />

      {/* Recurrence Builder */}
      <View class="flex-col gap-2">
        <SectionHeader
          title={
            isRecurring
              ? `周期重复 · ${t.occurrence_key ?? ""}`
              : "周期重复"
          }
          right={
            <SmallActionButton
              label="管理工作日历"
              onPress={() => store.openSettings(4)}
            />
          }
        />

        <ThemedSelect
          testID="select-rec-cadence"
          value={recCadence()}
          items={[
            { value: "daily", title: "每天" },
            { value: "weekly", title: "每周" },
            { value: "monthly", title: "每月" },
            { value: "yearly", title: "每年" },
            { value: "workday", title: "每个工作日" },
            { value: "offday", title: "每个休息日" },
            { value: "first_workday", title: "每月首个工作日" },
            { value: "last_workday", title: "每月最后一个工作日" },
          ]}
          onChange={(v) => {
            if (v) {
              recCadence.set(v);
              refreshRecurrencePreview();
            }
          }}
        />

        <View class="flex-row items-center gap-1.5">
          <Text class="text-[11px] text-muted-foreground">每</Text>
          <Input
            testID="input-rec-interval"
            class="w-12 px-2 py-1 rounded border border-border bg-background text-xs text-foreground"
            value={recInterval()}
            onChange={(e) => {
              recInterval.set(e.value);
              refreshRecurrencePreview();
            }}
          />
          <ThemedSelect
            testID="select-rec-mode"
            class="flex-1"
            value={recMode()}
            items={[
              { value: "SCHEDULE", title: "按计划日期" },
              { value: "COMPLETION", title: "按完成日期" },
            ]}
            onChange={(v) => {
              if (v) {
                recMode.set(v);
                refreshRecurrencePreview();
              }
            }}
          />
        </View>

        <If when={recCadence() === "weekly"}>
          <View class="flex-row flex-wrap gap-1">
            {WEEK_CODES.map((code, idx) => {
              const active = () => recDays().includes(code);
              return (
                <Button
                  testID={`btn-rec-wd-${code}`}
                  class="px-2 py-1 rounded border border-border"
                  style={
                    active()
                      ? { backgroundColor: pal().selectedRowBg }
                      : undefined
                  }
                  onPress={() => {
                    recDays.update((prev) =>
                      prev.includes(code)
                        ? prev.filter((x) => x !== code)
                        : [...prev, code],
                    );
                    refreshRecurrencePreview();
                  }}
                >
                  <Text class="text-[11px] text-foreground">
                    {`周${WEEK_LABELS[idx]}`}
                  </Text>
                </Button>
              );
            })}
          </View>
        </If>

        <If when={recCadence() === "monthly"}>
          <ThemedSelect
            testID="select-rec-monthly-sub"
            value={recMonthlySub()}
            items={[
              { value: "date", title: "按日期" },
              { value: "last_day", title: "月末最后一天" },
              { value: "nth_weekday", title: "按星期第N周" },
            ]}
            onChange={(v) => {
              if (v) {
                recMonthlySub.set(v);
                refreshRecurrencePreview();
              }
            }}
          />
        </If>

        <ThemedSelect
          testID="select-rec-profile"
          value={recProfileId()}
          items={[
            { value: "", title: "默认工作日历" },
            ...store.workdayProfiles().map((p) => ({
              value: p.id,
              title: p.is_default ? `${p.name} (默认)` : p.name,
            })),
          ]}
          onChange={(v) => {
            recProfileId.set(v ?? "");
            refreshRecurrencePreview();
          }}
        />

        <If
          when={
            recCadence() !== "workday" &&
            recCadence() !== "offday" &&
            recCadence() !== "first_workday" &&
            recCadence() !== "last_workday"
          }
        >
          <ThemedSelect
            testID="select-rec-holiday-policy"
            value={recHolidayPol()}
            items={[
              { value: "", title: holidayPolicyToLabel("") },
              { value: "skip_offday", title: holidayPolicyToLabel("skip_offday") },
              { value: "next_workday", title: holidayPolicyToLabel("next_workday") },
              { value: "prev_workday", title: holidayPolicyToLabel("prev_workday") },
              { value: "only_offday", title: holidayPolicyToLabel("only_offday") },
            ]}
            onChange={(v) => {
              recHolidayPol.set(v ?? "");
              refreshRecurrencePreview();
            }}
          />
        </If>

        <View class="flex-row items-center gap-1.5">
          <ThemedSelect
            testID="select-rec-endtype"
            class="flex-1"
            value={recEndType()}
            items={[
              { value: "never", title: "永不结束" },
              { value: "count", title: "重复次数" },
              { value: "until", title: "截止日期" },
            ]}
            onChange={(v) => {
              if (v) {
                recEndType.set(v);
                refreshRecurrencePreview();
              }
            }}
          />
          <If when={recEndType() === "count"}>
            <Input
              class="w-16 px-2 py-1 rounded border border-border bg-background text-xs text-foreground"
              value={recEndCount()}
              onChange={(e) => {
                recEndCount.set(e.value);
                refreshRecurrencePreview();
              }}
            />
          </If>
          <If when={recEndType() === "until"}>
            <Input
              class="w-28 px-2 py-1 rounded border border-border bg-background text-xs text-foreground"
              placeholder="YYYY-MM-DD"
              value={recEndUntil()}
              onChange={(e) => {
                recEndUntil.set(e.value);
                refreshRecurrencePreview();
              }}
            />
          </If>
        </View>

        {/* Live Next-5 Occurrences Preview */}
        <If when={recPreviews().length > 0}>
          <View
            testID="rec-preview-list"
            class="p-2 rounded-md border border-border bg-background flex-col gap-1"
          >
            <Text class="text-[10px] font-semibold text-muted-foreground">
              未来 5 期触发预览
            </Text>
            <Each of={recPreviews()} key={(p, i) => `${p.date}:${i}`}>
              {(pv, idx) => (
                <Text class="text-[11px] text-foreground">
                  {`${idx() + 1}. ${pv().date}${pv().note ? ` (${pv().note})` : ""}`}
                </Text>
              )}
            </Each>
          </View>
        </If>

        <View class="flex-row items-center gap-2">
          <SmallActionButton
            testID="btn-rec-apply"
            label={isRecurring ? "更新重复规则" : "设为重复任务"}
            variant="primary"
            onPress={() => {
              const built = buildRecurrenceRule();
              if (isRecurring) {
                store.updateRecurringSeriesRule(
                  t.id,
                  built.rrule,
                  built.mode,
                  built.policy,
                );
              } else {
                store.convertToRecurring(
                  t,
                  built.rrule,
                  built.mode,
                  built.policy,
                  built.startDate,
                );
              }
            }}
          />
          <If when={isRecurring}>
            <SmallActionButton
              testID="btn-rec-clear"
              label="停止重复"
              variant="danger"
              onPress={() => store.clearRecurringSeries(t.id)}
            />
          </If>
        </View>
      </View>

      <Divider />

      {/* Tags */}
      <View class="flex-col gap-1.5">
        <SectionHeader title="标签" />
        <If
          when={store.tags().length > 0}
          else={
            <Text class="text-[11px] text-muted-foreground">
              暂无标签，可在左侧边栏新建标签
            </Text>
          }
        >
          <View class="flex-row flex-wrap gap-1.5">
            <Each of={store.tags()} key={(tg) => tg.id}>
              {(tg) => {
                const active = () =>
                  props.detail.tags.some((attached) => attached.id === tg().id);
                return (
                  <Button
                    testID={`btn-inspector-tag-${tg().id}`}
                    class="px-2 py-0.5 rounded-full border border-border"
                    style={
                      active()
                        ? {
                            backgroundColor: pal().tagPillBg,
                            borderColor: JEWEL.green,
                          }
                        : undefined
                    }
                    onPress={() =>
                      active()
                        ? store.removeTaskTag(t.id, tg().id)
                        : store.addTaskTag(t.id, tg().id)
                    }
                  >
                    <Text class="text-[11px] text-foreground">
                      {`#${tg().name}`}
                    </Text>
                  </Button>
                );
              }}
            </Each>
          </View>
        </If>
      </View>

      <Divider />

      {/* Time-Blocks linked to this Task */}
      <View class="flex-col gap-1.5">
        <SectionHeader title="关联时间块 (Time-Block)" />
        <Each of={props.detail.time_blocks} key={(tb) => tb.id}>
          {(tb) => (
            <View class="px-2 py-1 rounded-md border border-border bg-background flex-row items-center justify-between gap-2">
              <Text class="text-[11px] text-foreground">
                {`${tb().start_at.slice(0, 10)} ${tb().start_at.slice(11, 16)}–${tb().end_at.slice(11, 16)}`}
              </Text>
              <SmallActionButton
                label="移除"
                onPress={() =>
                  store.deleteEntityWithUndo("time_block", tb().id, "时间块")
                }
              />
            </View>
          )}
        </Each>
        <Input
          class="px-2 py-1 rounded border border-border bg-background text-xs text-foreground"
          placeholder="YYYY-MM-DD"
          value={tbDateDraft()}
          onChange={(e) => tbDateDraft.set(e.value)}
        />
        <View class="flex-row items-center gap-1.5">
          <Input
            class="flex-1 px-2 py-1 rounded border border-border bg-background text-xs text-foreground"
            value={tbStartDraft()}
            onChange={(e) => tbStartDraft.set(e.value)}
          />
          <Text class="text-xs text-muted-foreground">–</Text>
          <Input
            class="flex-1 px-2 py-1 rounded border border-border bg-background text-xs text-foreground"
            value={tbEndDraft()}
            onChange={(e) => tbEndDraft.set(e.value)}
          />
          <SmallActionButton
            testID="btn-inspector-add-tb"
            label="排期"
            onPress={() => {
              const d = tbDateDraft().trim();
              const s = tbStartDraft().trim();
              const e = tbEndDraft().trim();
              if (!d || !s || !e) return;
              const [sh, sm] = s.split(":").map((n) => parseInt(n, 10));
              const [eh, em] = e.split(":").map((n) => parseInt(n, 10));
              store.scheduleTimeBlock(t.id, d, sh * 60 + sm, eh * 60 + em);
            }}
          />
        </View>
      </View>

      {/* Attachments & Third-party ext.* */}
      <If when={props.detail.attachments.length > 0}>
        <Divider />
        <SectionHeader title="附件" />
        <Each of={props.detail.attachments} key={(a) => a.id}>
          {(att) => (
            <Text class="text-[11px] text-muted-foreground">
              {`${att().file_name} (${att().size_bytes} B)`}
            </Text>
          )}
        </Each>
      </If>

      <If when={extraExtKeys.length > 0}>
        <Divider />
        <SectionHeader title="扩展字段 (ext.* 原样透传)" />
        {extraExtKeys.map(([k, v]) => (
          <Text class="text-[11px] text-muted-foreground">
            {`${k} = ${JSON.stringify(v)}`}
          </Text>
        ))}
      </If>
    </Scroll>
  );
}

function EventInspectorBody(props: { event: Event; store: AppStore }) {
  const ev = props.event;
  const store = props.store;
  const pal = () => usePalette();

  const titleDraft = signal(ev.title);
  const allDayDraft = signal(ev.is_all_day);
  const startDraft = signal(ev.start_at);
  const endDraft = signal(ev.end_at);
  const locDraft = signal(ev.location ?? "");
  const rruleDraft = signal(ev.rrule ?? "");
  const notesDraft = signal(ev.notes);

  function saveEvent() {
    const t = titleDraft().trim();
    if (!t) {
      store.showToast("日程标题不能为空");
      return;
    }
    if (
      store.updateEntityFields("event", ev.id, {
        title: t,
        is_all_day: allDayDraft(),
        start_at: startDraft().trim(),
        end_at: endDraft().trim(),
        location: locDraft().trim() || null,
        rrule: rruleDraft().trim() || null,
        notes: notesDraft(),
      })
    ) {
      store.showToast("已保存日程修改");
    }
  }

  return (
    <Scroll class="flex-1" contentClass="p-3.5 flex-col gap-3">
      <View class="flex-row items-center justify-between gap-2">
        <Text class="text-sm font-bold text-foreground">日程属性 (Event)</Text>
        <View class="flex-row items-center gap-1.5">
          <SmallActionButton
            testID="btn-inspector-save-event"
            label="保存"
            variant="primary"
            onPress={saveEvent}
          />
          <SmallActionButton
            testID="btn-inspector-delete-event"
            label="删除"
            variant="danger"
            onPress={() => store.deleteEntityWithUndo("event", ev.id, ev.title)}
          />
        </View>
      </View>

      <If when={Boolean(ev.series_id)}>
        <View
          class="p-2.5 rounded-lg flex-col gap-1.5"
          style={{ backgroundColor: pal().warnPillBg }}
        >
          <Text class="text-[11px] font-semibold" style={{ color: pal().warning }}>
            {`单期例外实例 · 原期次 ${ev.original_start_at ?? ""}`}
          </Text>
          <SmallActionButton
            label="查看所属周期系列"
            onPress={() => store.selectEvent(ev.series_id ?? null)}
          />
        </View>
      </If>

      <If when={Boolean(ev.rrule)}>
        <View
          class="p-2.5 rounded-lg flex-col gap-1.5"
          style={{ backgroundColor: pal().pillBg }}
        >
          <Text class="text-[11px] font-semibold text-primary">
            {`周期日程 · 已排除 ${(ev.exdates ?? []).length} 个期次`}
          </Text>
          <View class="flex-row flex-wrap gap-1.5">
            <SmallActionButton
              testID="btn-event-exclude-current"
              label="跳过当前期次"
              onPress={() =>
                store.excludeOccurrenceWithUndo(
                  ev.id,
                  ev.start_at,
                  ev.title,
                )
              }
            />
            <SmallActionButton
              testID="btn-event-create-exception"
              label="转为单期例外"
              onPress={() =>
                store.openOccurrenceAsException({
                  event_id: ev.id,
                  series_id: ev.id,
                  original_start_at: ev.start_at,
                  calendar_id: ev.calendar_id,
                  title: ev.title,
                  notes: ev.notes,
                  location: ev.location,
                  url: ev.url,
                  is_all_day: ev.is_all_day,
                  start_at: ev.start_at,
                  end_at: ev.end_at,
                  status: ev.status,
                  color: ev.color,
                })
              }
            />
            <If when={(ev.exdates ?? []).length > 0}>
              <SmallActionButton
                testID="btn-event-restore-exdates"
                label="恢复全部排除期次"
                onPress={() =>
                  store.updateEntityFields("event", ev.id, {
                    exdates_json: "[]",
                  })
                }
              />
            </If>
          </View>
        </View>
      </If>

      <View class="flex-col gap-2">
        <Text class="text-[11px] font-medium text-muted-foreground">标题</Text>
        <Input
          testID="input-event-title"
          class="px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
          value={titleDraft()}
          onChange={(e) => titleDraft.set(e.value)}
        />
        <ThemedSwitch
          checked={allDayDraft()}
          label="全天事件"
          onChange={(on) => allDayDraft.set(on)}
        />
        <Text class="text-[11px] font-medium text-muted-foreground">开始时间</Text>
        <Input
          class="px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
          value={startDraft()}
          onChange={(e) => startDraft.set(e.value)}
        />
        <Text class="text-[11px] font-medium text-muted-foreground">结束时间</Text>
        <Input
          class="px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
          value={endDraft()}
          onChange={(e) => endDraft.set(e.value)}
        />
        <Text class="text-[11px] font-medium text-muted-foreground">地点</Text>
        <Input
          class="px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
          value={locDraft()}
          onChange={(e) => locDraft.set(e.value)}
        />
        <Text class="text-[11px] font-medium text-muted-foreground">状态</Text>
        <ThemedSelect
          value={ev.status}
          items={[
            { value: "confirmed", title: "confirmed" },
            { value: "tentative", title: "tentative" },
            { value: "canceled", title: "canceled" },
          ]}
          onChange={(v) => {
            if (v) store.updateEntityFields("event", ev.id, { status: v });
          }}
        />
        <Text class="text-[11px] font-medium text-muted-foreground">重复规则</Text>
        <Input
          class="px-2.5 py-1.5 rounded-md border border-border bg-background text-xs text-foreground"
          value={rruleDraft()}
          onChange={(e) => rruleDraft.set(e.value)}
        />
        <Text class="text-[11px] font-medium text-muted-foreground">日程备注</Text>
        <Input
          multiline
          class="min-h-[84px] px-2.5 py-2 rounded-md border border-border bg-background text-xs text-foreground"
          value={notesDraft()}
          onChange={(e) => notesDraft.set(e.value)}
        />
      </View>
    </Scroll>
  );
}

export function InspectorPane(props: { store: AppStore; isCompact?: boolean }) {
  const store = props.store;

  return (
    <View
      testID="inspector-pane"
      class="flex-1 flex-col bg-muted/15 border-l border-border"
    >
      <View class="px-3.5 py-2.5 border-b border-border flex-row items-center justify-between">
        <Text class="text-xs font-semibold text-muted-foreground">属性面板</Text>
        <SmallActionButton
          label={props.isCompact ? "关闭" : "隐藏详情"}
          onPress={() =>
            props.isCompact
              ? store.mobileInspectorOpen.set(false)
              : store.toggleInspector()
          }
        />
      </View>

      <If
        when={store.selectedTaskDetail()}
        else={
          <If
            when={store.selectedEvent()}
            else={
              <View class="flex-1 items-center justify-center p-6 gap-2">
                <Text class="text-sm font-semibold text-muted-foreground">
                  未选中事项
                </Text>
                <Text class="text-xs text-muted-foreground text-center">
                  点击任意任务（含子任务）或日程以编辑属性、日期、依赖与时间块。
                </Text>
              </View>
            }
          >
            {(ev) => (
              <Each
                of={[ev()]}
                key={(item) =>
                  `${item.id}:${item.series_id ?? ""}:${(item.exdates ?? []).length}:${item.title}:${item.start_at}:${item.end_at}:${item.status}`
                }
              >
                {(cur) => <EventInspectorBody event={cur()} store={store} />}
              </Each>
            )}
          </If>
        }
      >
        {(detail) => (
          <Each
            of={[detail()]}
            key={(d) =>
              `${d.task.id}:${d.task.series_id ?? ""}:${d.task.status}:${d.task.start_date ?? ""}:${d.task.due_date ?? ""}:${d.task.priority}:${d.task.title}:${d.tags.length}:${d.time_blocks.length}`
            }
          >
            {(cur) => (
              <TaskInspectorBody
                detail={cur()}
                store={store}
                isCompact={props.isCompact}
              />
            )}
          </Each>
        )}
      </If>
    </View>
  );
}
