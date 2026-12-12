import { PanResponder, Scroll, signal, Text, View } from "nsh";
import type { Bounds, Point, ScrollRef, ViewRef } from "nsh";
import { Button } from "nsh/base";
import type { AppStore } from "../store";
import {
  addDaysYmd,
  buildDayTimelineData,
  buildMonthGridData,
  calendarQueryBoundsIso,
  dueTaskVisualState,
  formatMinutesHHMM,
  formatTimeWindowUtc,
  isDayPast,
  isEventSliceElapsed,
  isSubEventSliceElapsed,
  minutesToY,
  stepMonthYmd,
  TIMELINE_HOUR_HEIGHT,
  TIMELINE_MIN_DURATION_MINUTES,
  TIMELINE_SNAP_MINUTES,
  timeBlockVisualState,
  weekdayZh,
  yToSnappedMinutes,
  type TimelineBlock,
} from "../timelineLayout";
import { JEWEL, usePalette } from "../theme";
import { isTaskResolved } from "../taskGraph";
import type { Task } from "../types";
import { Pill, SmallActionButton, ThemedCheckbox, ThemedSwitch } from "./ui";

const DAY_HOURS = Array.from({ length: 24 }, (_, i) => i);
const MONTH_WEEK_HEADERS = ["周一", "周二", "周三", "周四", "周五", "周六", "周日"];

interface ColumnRect {
  dayDate: string;
  x: number;
  y: number;
  width: number;
  height: number;
}

interface DragPreview {
  kind: "schedule" | "move" | "resize";
  title: string;
  taskId?: string;
  block?: TimelineBlock;
  dayDate: string;
  startMin: number;
  endMin: number;
}

function clamp(v: number, lo: number, hi: number): number {
  return Math.max(lo, Math.min(hi, v));
}

function snapDelta(dy: number): number {
  const raw = (dy / TIMELINE_HOUR_HEIGHT) * 60;
  return Math.round(raw / TIMELINE_SNAP_MINUTES) * TIMELINE_SNAP_MINUTES;
}

export function CalendarView(props: { store: AppStore; isCompact?: boolean }) {
  const store = props.store;
  const pal = () => usePalette();

  const preview = signal<DragPreview | null>(null);
  const statusHint = signal(
    "从左侧拖拽任务到任意整刻创建 Time-Block，拖动卡片移动或底部手柄缩放时长。",
  );

  let scrollRef: ScrollRef | null = null;
  let initialScrolled = false;
  const columnRefs = new Map<string, ViewRef>();
  const columnRects = new Map<string, ColumnRect>();

  function activeTimelineDays(): string[] {
    const mode = store.calViewMode();
    if (mode === "day") return [store.calFocusDate()];
    return calendarQueryBoundsIso("week", store.calFocusDate()).days;
  }

  function refreshColumnMeasurements() {
    for (const dayDate of activeTimelineDays()) {
      const ref = columnRefs.get(dayDate);
      if (!ref) continue;
      ref.measure().then((m: { bounds: Bounds; pagePosition: Point } | null) => {
        if (!m) return;
        columnRects.set(dayDate, {
          dayDate,
          x: m.pagePosition.x,
          y: m.pagePosition.y,
          width: m.bounds.size.width,
          height: m.bounds.size.height,
        });
      });
    }
  }

  function findDayAtX(pageX: number): ColumnRect | null {
    for (const dayDate of activeTimelineDays()) {
      const rect = columnRects.get(dayDate);
      if (!rect) continue;
      if (pageX >= rect.x && pageX <= rect.x + rect.width) {
        return rect;
      }
    }
    return null;
  }

  function pageYToSnappedMin(rect: ColumnRect, pageY: number, durationMin: number): number {
    const relY = pageY - rect.y;
    const snapped = yToSnappedMinutes(relY);
    return clamp(snapped, 0, 1440 - durationMin);
  }

  function makePoolDragResponder(getTask: () => Task) {
    const durationMin = 60;
    let activeTask = getTask();
    let latest: DragPreview | null = null;

    return PanResponder.create({
      onStartShouldSetPanResponderCapture: () => {
        refreshColumnMeasurements();
        return false;
      },
      onStartShouldSetPanResponder: () => false,
      onMoveShouldSetPanResponderCapture: (_e, gs) =>
        Math.abs(gs.dx) + Math.abs(gs.dy) >= 3,
      onMoveShouldSetPanResponder: (_e, gs) =>
        Math.abs(gs.dx) + Math.abs(gs.dy) >= 3,
      onPanResponderGrant: () => {
        activeTask = getTask();
        latest = null;
        refreshColumnMeasurements();
        statusHint.set(`正在拖拽「${activeTask.title}」… 松手创建 1 小时 Time-Block`);
      },
      onPanResponderMove: (_e, gs) => {
        const col = findDayAtX(gs.moveX);
        if (!col) {
          latest = null;
          preview.set(null);
          return;
        }
        const startMin = pageYToSnappedMin(col, gs.moveY, durationMin);
        const endMin = startMin + durationMin;
        latest = {
          kind: "schedule",
          title: activeTask.title,
          taskId: activeTask.id,
          dayDate: col.dayDate,
          startMin,
          endMin,
        };
        preview.set(latest);
      },
      onPanResponderRelease: (_e, gs) => {
        const col = findDayAtX(gs.moveX);
        let commit = latest;
        if (col) {
          const startMin = pageYToSnappedMin(col, gs.moveY, durationMin);
          commit = {
            kind: "schedule",
            title: activeTask.title,
            taskId: activeTask.id,
            dayDate: col.dayDate,
            startMin,
            endMin: startMin + durationMin,
          };
        }
        preview.set(null);
        if (commit?.taskId) {
          store.scheduleTimeBlock(
            commit.taskId,
            commit.dayDate,
            commit.startMin,
            commit.endMin,
          );
          statusHint.set(
            `已排期「${commit.title}」至 ${commit.dayDate} ${formatMinutesHHMM(commit.startMin)}–${formatMinutesHHMM(commit.endMin)}`,
          );
        } else {
          statusHint.set(`已取消拖拽「${activeTask.title}」`);
        }
      },
      onPanResponderTerminate: () => {
        latest = null;
        preview.set(null);
      },
    });
  }

  function makeBlockMoveResponder(getBlk: () => TimelineBlock) {
    let activeBlk = getBlk();
    let durationMin = Math.max(
      TIMELINE_MIN_DURATION_MINUTES,
      activeBlk.endMin - activeBlk.startMin,
    );
    let latest: DragPreview | null = null;
    let moved = false;

    return PanResponder.create({
      onStartShouldSetPanResponderCapture: () => {
        refreshColumnMeasurements();
        return false;
      },
      onStartShouldSetPanResponder: () => false,
      onMoveShouldSetPanResponderCapture: (_e, gs) =>
        Math.abs(gs.dx) + Math.abs(gs.dy) >= 4,
      onMoveShouldSetPanResponder: (_e, gs) =>
        Math.abs(gs.dx) + Math.abs(gs.dy) >= 4,
      onPanResponderGrant: () => {
        activeBlk = getBlk();
        durationMin = Math.max(
          TIMELINE_MIN_DURATION_MINUTES,
          activeBlk.endMin - activeBlk.startMin,
        );
        latest = null;
        moved = false;
        refreshColumnMeasurements();
      },
      onPanResponderMove: (_e, gs) => {
        if (Math.abs(gs.dx) + Math.abs(gs.dy) >= 4) moved = true;
        const hovered = findDayAtX(gs.moveX);
        const targetDay = hovered ? hovered.dayDate : activeBlk.dayDate;
        const deltaMin = snapDelta(gs.dy);
        const startMin = clamp(activeBlk.startMin + deltaMin, 0, 1440 - durationMin);
        const endMin = startMin + durationMin;
        latest = {
          kind: "move",
          title: activeBlk.title,
          block: activeBlk,
          dayDate: targetDay,
          startMin,
          endMin,
        };
        preview.set(latest);
      },
      onPanResponderRelease: (_e, gs) => {
        const hovered = findDayAtX(gs.moveX);
        const targetDay = hovered ? hovered.dayDate : activeBlk.dayDate;
        const deltaMin = snapDelta(gs.dy);
        const startMin = clamp(activeBlk.startMin + deltaMin, 0, 1440 - durationMin);
        const endMin = startMin + durationMin;
        preview.set(null);

        if (!moved && Math.abs(gs.dx) < 4 && Math.abs(gs.dy) < 4) {
          if (activeBlk.kind === "time_block" && activeBlk.timeBlock) {
            store.selectTask(activeBlk.timeBlock.time_block.task_id, props.isCompact);
          } else if (activeBlk.kind === "event" && activeBlk.eventOcc) {
            store.selectEvent(activeBlk.eventOcc.event_id, props.isCompact);
          }
          return;
        }

        if (targetDay !== activeBlk.dayDate || startMin !== activeBlk.startMin) {
          store.commitBlockTimeUpdate(activeBlk, targetDay, startMin, endMin);
        } else if (
          latest &&
          (latest.dayDate !== activeBlk.dayDate || latest.startMin !== activeBlk.startMin)
        ) {
          store.commitBlockTimeUpdate(
            activeBlk,
            latest.dayDate,
            latest.startMin,
            latest.endMin,
          );
        }
      },
      onPanResponderTerminate: () => {
        latest = null;
        preview.set(null);
      },
    });
  }

  function makeResizeResponder(getBlk: () => TimelineBlock) {
    let activeBlk = getBlk();
    let latest: DragPreview | null = null;

    return PanResponder.create({
      onStartShouldSetPanResponderCapture: () => {
        refreshColumnMeasurements();
        return false;
      },
      onStartShouldSetPanResponder: () => false,
      onMoveShouldSetPanResponderCapture: (_e, gs) =>
        Math.abs(gs.dx) + Math.abs(gs.dy) >= 4,
      onMoveShouldSetPanResponder: (_e, gs) =>
        Math.abs(gs.dx) + Math.abs(gs.dy) >= 4,
      onPanResponderGrant: () => {
        activeBlk = getBlk();
        latest = null;
      },
      onPanResponderMove: (_e, gs) => {
        const deltaMin = snapDelta(gs.dy);
        const endMin = clamp(
          activeBlk.endMin + deltaMin,
          activeBlk.startMin + TIMELINE_MIN_DURATION_MINUTES,
          1440,
        );
        latest = {
          kind: "resize",
          title: activeBlk.title,
          block: activeBlk,
          dayDate: activeBlk.dayDate,
          startMin: activeBlk.startMin,
          endMin,
        };
        preview.set(latest);
      },
      onPanResponderRelease: (_e, gs) => {
        const deltaMin = snapDelta(gs.dy);
        const endMin = clamp(
          activeBlk.endMin + deltaMin,
          activeBlk.startMin + TIMELINE_MIN_DURATION_MINUTES,
          1440,
        );
        preview.set(null);
        if (endMin !== activeBlk.endMin) {
          store.commitBlockTimeUpdate(
            activeBlk,
            activeBlk.dayDate,
            activeBlk.startMin,
            endMin,
          );
        } else if (latest && latest.endMin !== activeBlk.endMin) {
          store.commitBlockTimeUpdate(
            activeBlk,
            activeBlk.dayDate,
            activeBlk.startMin,
            latest.endMin,
          );
        }
      },
      onPanResponderTerminate: () => {
        latest = null;
        preview.set(null);
      },
    });
  }

  function stepPeriod(dir: -1 | 1) {
    const mode = store.calViewMode();
    const cur = store.calFocusDate();
    if (mode === "month") {
      store.setCalFocusDate(stepMonthYmd(cur, dir));
    } else if (mode === "day") {
      store.setCalFocusDate(addDaysYmd(cur, dir));
    } else {
      store.setCalFocusDate(addDaysYmd(cur, dir * 7));
    }
  }

  function periodLabel(): string {
    const mode = store.calViewMode();
    const d = store.calFocusDate();
    if (mode === "month") return `${d.slice(0, 4)}年${d.slice(5, 7)}月`;
    if (mode === "day") {
      const cols = buildDayTimelineData(
        [d],
        store.todayStr(),
        store.calendarRange(),
        false,
        false,
        false,
        false,
      );
      return `${d} · ${weekdayZh(cols[0].weekdayIndex)}`;
    }
    const ws = store.weekStartDate();
    const we = addDaysYmd(ws, 6);
    return `${ws} ~ ${we.slice(5)}`;
  }

  function timelineDaysData() {
    return buildDayTimelineData(
      activeTimelineDays(),
      store.todayStr(),
      store.calendarRange(),
      store.showEvents(),
      store.showTimeBlocks(),
      store.showDueTasks(),
      store.showSubEvents(),
    );
  }

  function monthCellsData() {
    return buildMonthGridData(
      store.calFocusDate(),
      store.todayStr(),
      store.calendarRange(),
      store.showEvents(),
      store.showTimeBlocks(),
      store.showDueTasks(),
      store.showSubEvents(),
    );
  }

  function renderDock() {
    return (
      <View
        testID="calendar-task-dock"
        class="w-[215px] border-r border-border bg-muted/20 flex-col"
      >
        <View class="p-3 border-b border-border flex-col gap-0.5">
          <Text class="text-xs font-semibold text-foreground">待排期任务池</Text>
          <Text class="text-[11px] text-muted-foreground">
            拖拽任务至时间轴或点 + 排期
          </Text>
        </View>
        <Scroll class="flex-1" contentClass="p-2 flex-col gap-1.5">
          <Each of={store.activePoolTasks()} key={(t) => t.id}>
            {(task, idx) => (
              <View
                testID={`cal-pool-task-${idx()}`}
                class="p-2 rounded-lg border border-border bg-card flex-col gap-1.5"
                {...makePoolDragResponder(() => task()).panHandlers}
              >
                <View class="flex-row items-center justify-between gap-1">
                  <Button
                    class="flex-1 items-start"
                    onPress={() => store.selectTask(task().id, props.isCompact)}
                  >
                    <Text class="text-xs font-medium text-foreground">
                      {task().title}
                    </Text>
                  </Button>
                  <Button
                    testID={`btn-pool-schedule-${idx()}`}
                    class="px-1.5 py-0.5 rounded border border-border bg-background"
                    onPress={() =>
                      store.scheduleTimeBlock(
                        task().id,
                        store.calFocusDate(),
                        14 * 60,
                        15 * 60,
                      )
                    }
                  >
                    <Text class="text-[10px] text-foreground">+ 排期</Text>
                  </Button>
                </View>
                <If when={Boolean(task().due_date)}>
                  <Text class="text-[10px] text-muted-foreground">
                    {`截止 ${task().due_date}`}
                  </Text>
                </If>
              </View>
            )}
          </Each>
        </Scroll>
      </View>
    );
  }

  function renderMonthGrid() {
    const today = store.todayStr();
    const nowMs = store.nowDate().getTime();
    return (
      <View testID="calendar-month-grid" class="flex-1 flex-col bg-background">
        {/* Mon..Sun Header */}
        <View class="flex-row border-b border-border bg-muted/20">
          {MONTH_WEEK_HEADERS.map((wd) => (
            <View class="flex-1 py-2 items-center border-r border-border">
              <Text class="text-xs font-semibold text-muted-foreground">{wd}</Text>
            </View>
          ))}
        </View>

        <Scroll class="flex-1" contentClass="flex-col">
          <View class="flex-row flex-wrap">
            <Each of={monthCellsData()} key={(c) => c.dayDate}>
              {(cell) => {
                const isPast = () => isDayPast(cell().dayDate, today);
                const chipCount = () =>
                  cell().events.length +
                  cell().timeBlocks.length +
                  cell().dueTasks.length +
                  cell().subEvents.length;
                return (
                  <View
                    testID={`month-cell-${cell().dayDate}`}
                    class="border-r border-b border-border p-1.5 flex-col gap-1"
                    style={{
                      width: "14.285%",
                      minHeight: 112,
                      backgroundColor: cell().isToday
                        ? pal().todayColBg
                        : isPast()
                          ? pal().pastColBg
                          : undefined,
                      opacity: cell().inCurrentMonth ? 1 : 0.55,
                    }}
                  >
                    <View class="flex-row items-center justify-between">
                      <Button
                        testID={`month-day-btn-${cell().dayDate}`}
                        onPress={() => {
                          store.calFocusDate.set(cell().dayDate);
                          store.setCalViewMode("day");
                        }}
                      >
                        <Text
                          class="text-xs font-semibold"
                          style={{
                            color: cell().isToday ? JEWEL.coral : undefined,
                          }}
                        >
                          {`${cell().dayOfMonth}`}
                        </Text>
                      </Button>
                      <Button
                        testID={`month-add-${cell().dayDate}`}
                        class="px-1 rounded hover:bg-muted"
                        onPress={() =>
                          store.openNewEventModal(
                            cell().dayDate,
                            "09:00",
                            "10:00",
                            false,
                          )
                        }
                      >
                        <Text class="text-[11px] text-muted-foreground">+</Text>
                      </Button>
                    </View>

                    {/* Up to 4 items summary */}
                    <Each of={cell().events.slice(0, 2)} key={(e) => `${e.event_id}:${e.start_at}`}>
                      {(occ) => {
                        const elapsed = () =>
                          isEventSliceElapsed(occ(), cell().dayDate, nowMs, today);
                        return (
                          <Button
                            class="px-1.5 py-0.5 rounded border-l-2 items-start"
                            style={{
                              borderColor: JEWEL.coral,
                              backgroundColor: elapsed()
                                ? pal().eventPastBg
                                : pal().eventCardBg,
                              opacity: elapsed() ? 0.65 : 1,
                            }}
                            onPress={() =>
                              store.selectEvent(occ().event_id, props.isCompact)
                            }
                          >
                            <Text class="text-[10px] text-foreground">
                              {occ().title}
                            </Text>
                          </Button>
                        );
                      }}
                    </Each>
                    <Each of={cell().timeBlocks.slice(0, 1)} key={(tb) => tb.time_block.id}>
                      {(tbw) => (
                        <Button
                          class="px-1.5 py-0.5 rounded border-l-2 items-start"
                          style={{
                            borderColor: JEWEL.green,
                            backgroundColor: pal().timeBlockCardBg,
                          }}
                          onPress={() =>
                            store.selectTask(
                              tbw().time_block.task_id,
                              props.isCompact,
                            )
                          }
                        >
                          <Text class="text-[10px] text-foreground">
                            {tbw().task_title || "时间块"}
                          </Text>
                        </Button>
                      )}
                    </Each>
                    <Each of={cell().dueTasks.slice(0, 1)} key={(dt) => dt.id}>
                      {(dt) => {
                        const st = () => dueTaskVisualState(dt(), today);
                        return (
                          <Button
                            class="px-1.5 py-0.5 rounded border items-start"
                            style={{
                              borderColor:
                                st() === "overdue" ? pal().danger : pal().warning,
                              backgroundColor:
                                st() === "overdue"
                                  ? pal().dueOverdueBg
                                  : st() === "resolved"
                                    ? pal().dueResolvedBg
                                    : pal().dueActiveBg,
                            }}
                            onPress={() =>
                              store.selectTask(dt().id, props.isCompact)
                            }
                          >
                            <Text class="text-[10px] text-foreground">
                              {`${st() === "overdue" ? "逾期 · " : "截止 · "}${dt().title}`}
                            </Text>
                          </Button>
                        );
                      }}
                    </Each>
                    <Each of={cell().subEvents.slice(0, 1)} key={(s) => `${s.subscription_id}:${s.uid}`}>
                      {(sev) => (
                        <View
                          class="px-1.5 py-0.5 rounded border border-dashed"
                          style={{
                            borderColor: pal().subAccent,
                            backgroundColor: pal().subEventCardBg,
                          }}
                        >
                          <Text class="text-[10px] text-foreground">
                            {`${sev().title} (ICS)`}
                          </Text>
                        </View>
                      )}
                    </Each>

                    <If when={chipCount() > 4}>
                      <Text class="text-[10px] text-muted-foreground">
                        {`+ 还有 ${chipCount() - 4} 项`}
                      </Text>
                    </If>
                  </View>
                );
              }}
            </Each>
          </View>
        </Scroll>
      </View>
    );
  }

  function renderTimelineGrid() {
    const today = store.todayStr();
    const nowDate = store.nowDate();
    const nowMs = nowDate.getTime();
    const nowMin = nowDate.getUTCHours() * 60 + nowDate.getUTCMinutes();
    const gridHeight = 24 * TIMELINE_HOUR_HEIGHT;

    return (
      <View class="flex-1 flex-col bg-background">
        {/* Day Header Bar */}
        <View class="flex-row border-b border-border bg-muted/20">
          <View class="w-[54px] py-2 items-center border-r border-border">
            <Text class="text-[10px] text-muted-foreground">UTC</Text>
          </View>
          <Each of={timelineDaysData()} key={(d) => d.dayDate}>
            {(day) => (
              <Button
                testID={`timeline-day-header-${day().dayDate}`}
                class="flex-1 py-2 items-center border-r border-border"
                style={day().isToday ? { backgroundColor: pal().todayColBg } : undefined}
                onPress={() => {
                  if (store.calViewMode() === "week") {
                    store.calFocusDate.set(day().dayDate);
                    store.setCalViewMode("day");
                  }
                }}
              >
                <Text
                  class="text-xs font-semibold"
                  style={{ color: day().isToday ? JEWEL.coral : undefined }}
                >
                  {`${weekdayZh(day().weekdayIndex)} ${day().dayDate.slice(5)}`}
                </Text>
              </Button>
            )}
          </Each>
        </View>

        {/* Sticky All-Day & Due Tasks Row */}
        <View class="flex-row border-b border-border bg-card max-h-32">
          <View class="w-[54px] py-1.5 items-center justify-center border-r border-border">
            <Text class="text-[10px] text-muted-foreground">全天/截止</Text>
          </View>
          <Each of={timelineDaysData()} key={(d) => d.dayDate}>
            {(day) => (
              <View class="flex-1 p-1 border-r border-border flex-col gap-1">
                <Each of={day().allDayEvents} key={(e) => e.event_id}>
                  {(occ) => {
                    const elapsed = () =>
                      isEventSliceElapsed(occ(), day().dayDate, nowMs, today);
                    return (
                      <Button
                        class="px-1.5 py-0.5 rounded border-l-2 items-start"
                        style={{
                          borderColor: JEWEL.coral,
                          backgroundColor: elapsed()
                            ? pal().eventPastBg
                            : pal().eventCardBg,
                          opacity: elapsed() ? 0.65 : 1,
                        }}
                        onPress={() =>
                          store.selectEvent(occ().event_id, props.isCompact)
                        }
                      >
                        <Text class="text-[10px] text-foreground">
                          {`全天 · ${occ().title}`}
                        </Text>
                      </Button>
                    );
                  }}
                </Each>
                <Each of={day().allDaySubEvents} key={(s) => `${s.subscription_id}:${s.uid}`}>
                  {(sev) => {
                    const elapsed = () =>
                      isSubEventSliceElapsed(sev(), day().dayDate, nowMs, today);
                    return (
                      <View
                        class="px-1.5 py-0.5 rounded border border-dashed"
                        style={{
                          borderColor: pal().subAccent,
                          backgroundColor: elapsed()
                            ? pal().subPastBg
                            : pal().subEventCardBg,
                          opacity: elapsed() ? 0.65 : 1,
                        }}
                      >
                        <Text class="text-[10px] text-foreground">
                          {`${sev().title} (ICS)`}
                        </Text>
                      </View>
                    );
                  }}
                </Each>
                <Each of={day().dueTasks} key={(dt) => dt.id}>
                  {(dt) => {
                    const st = () => dueTaskVisualState(dt(), today);
                    return (
                      <View
                        class="px-1.5 py-0.5 rounded border flex-row items-center justify-between gap-1"
                        style={{
                          borderColor:
                            st() === "overdue" ? pal().danger : pal().warning,
                          backgroundColor:
                            st() === "overdue"
                              ? pal().dueOverdueBg
                              : st() === "resolved"
                                ? pal().dueResolvedBg
                                : pal().dueActiveBg,
                        }}
                      >
                        <ThemedCheckbox
                          checked={isTaskResolved(dt())}
                          onChange={(checked) =>
                            store.completeOrToggleTask(dt(), checked)
                          }
                        />
                        <Button
                          class="flex-1 items-start"
                          onPress={() =>
                            store.selectTask(dt().id, props.isCompact)
                          }
                        >
                          <Text class="text-[10px] text-foreground">
                            {`${st() === "overdue" ? "逾期 · " : ""}${dt().title}`}
                          </Text>
                        </Button>
                      </View>
                    );
                  }}
                </Each>
              </View>
            )}
          </Each>
        </View>

        {/* Scrollable 24h Grid */}
        <Scroll
          ref={(r) => {
            scrollRef = r;
            if (!initialScrolled) {
              initialScrolled = true;
              r.scrollTo({ y: 8 * TIMELINE_HOUR_HEIGHT, animated: false });
              setTimeout(() => refreshColumnMeasurements(), 0);
            }
          }}
          class="flex-1"
          onScrollEnd={() => refreshColumnMeasurements()}
        >
          <View class="flex-row" style={{ height: gridHeight }}>
            {/* Hour Ruler */}
            <View
              class="w-[54px] border-r border-border bg-muted/10 relative"
              style={{ height: gridHeight }}
            >
              {DAY_HOURS.map((h) => (
                <View
                  style={{
                    position: "absolute",
                    top: h * TIMELINE_HOUR_HEIGHT,
                    left: 4,
                    right: 4,
                  }}
                >
                  <Text class="text-[10px] text-muted-foreground">
                    {`${h < 10 ? "0" : ""}${h}:00`}
                  </Text>
                </View>
              ))}
            </View>

            {/* Day Columns */}
            <View class="flex-1 flex-row relative" style={{ height: gridHeight }}>
              <Each of={timelineDaysData()} key={(d) => d.dayDate}>
                {(day) => {
                  const isPastDay = () => isDayPast(day().dayDate, today);
                  return (
                    <View
                      testID={`day-col-${day().dayDate}`}
                      ref={(el) => {
                        columnRefs.set(day().dayDate, el);
                        refreshColumnMeasurements();
                      }}
                      onLayout={() => refreshColumnMeasurements()}
                      class="flex-1 border-r border-border relative"
                      style={{
                        height: gridHeight,
                        backgroundColor: day().isToday
                          ? pal().todayColBg
                          : isPastDay()
                            ? pal().pastColBg
                            : undefined,
                      }}
                    >
                      {/* Past time wash on Today */}
                      <If when={day().isToday && nowMin > 0}>
                        <View
                          style={{
                            position: "absolute",
                            top: 0,
                            left: 0,
                            right: 0,
                            height: minutesToY(nowMin),
                            backgroundColor: pal().pastTimeWash,
                          }}
                        />
                        <View
                          style={{
                            position: "absolute",
                            top: minutesToY(nowMin),
                            left: 0,
                            right: 0,
                            height: 2,
                            backgroundColor: JEWEL.coral,
                          }}
                        />
                      </If>

                      {/* Hour gridlines + quick-create button on click */}
                      {DAY_HOURS.map((h) => (
                        <Button
                          testID={`slot-${day().dayDate}-${h}`}
                          accessibilityLabel={`在 ${day().dayDate} ${h}:00 创建日程`}
                          onPress={() =>
                            store.openNewEventModal(
                              day().dayDate,
                              formatMinutesHHMM(h * 60),
                              formatMinutesHHMM(Math.min(1440, (h + 1) * 60)),
                              false,
                            )
                          }
                          style={{
                            position: "absolute",
                            top: h * TIMELINE_HOUR_HEIGHT,
                            left: 0,
                            right: 0,
                            height: TIMELINE_HOUR_HEIGHT,
                            borderTopWidth: 1,
                            borderColor: pal().hourLine,
                          }}
                        />
                      ))}

                      {/* Drag preview */}
                      <If when={preview()?.dayDate === day().dayDate}>
                        {() => {
                          const p = preview()!;
                          return (
                            <View
                              testID="timeline-drag-preview"
                              style={{
                                position: "absolute",
                                left: 2,
                                right: 2,
                                top: minutesToY(p.startMin),
                                height: Math.max(
                                  22,
                                  minutesToY(p.endMin - p.startMin),
                                ),
                                backgroundColor: pal().dragPreviewBg,
                                borderColor: JEWEL.blue,
                                borderWidth: 1,
                                borderStyle: "dashed",
                                borderRadius: 6,
                                padding: 4,
                              }}
                            >
                              <Text class="text-[11px] font-semibold text-primary">
                                {`${p.title} (${formatMinutesHHMM(p.startMin)}–${formatMinutesHHMM(p.endMin)})`}
                              </Text>
                            </View>
                          );
                        }}
                      </If>

                      {/* Positioned timed blocks */}
                      <Each of={day().timedBlocks} key={(pb) => pb.block.key}>
                        {(pb) => {
                          const b = () => pb().block;
                          const tbId = () => b().timeBlock?.time_block.id ?? "";
                          const evId = () => b().eventOcc?.event_id ?? "";
                          const isSub = () => b().kind === "sub_event";
                          const isTB = () => b().kind === "time_block";
                          const isEv = () => b().kind === "event";
                          const elapsed = () => {
                            if (isEv() && b().eventOcc) {
                              return isEventSliceElapsed(
                                b().eventOcc!,
                                day().dayDate,
                                nowMs,
                                today,
                              );
                            }
                            if (isSub() && b().subEvent) {
                              return isSubEventSliceElapsed(
                                b().subEvent!,
                                day().dayDate,
                                nowMs,
                                today,
                              );
                            }
                            return false;
                          };
                          const tbState = () =>
                            isTB() && b().timeBlock
                              ? timeBlockVisualState(
                                  b().timeBlock!,
                                  day().dayDate,
                                  nowMs,
                                  today,
                                )
                              : "upcoming";

                          const cardBg = () => {
                            if (isTB()) {
                              return tbState() === "done"
                                ? pal().timeBlockPastBg
                                : pal().timeBlockCardBg;
                            }
                            if (isEv()) {
                              return elapsed()
                                ? pal().eventPastBg
                                : pal().eventCardBg;
                            }
                            return elapsed()
                              ? pal().subPastBg
                              : pal().subEventCardBg;
                          };
                          const accentColor = () => {
                            if (isTB()) return JEWEL.green;
                            if (isEv()) return JEWEL.coral;
                            return pal().subAccent;
                          };

                          return (
                            <View
                              testID={
                                isTB()
                                  ? `timeline-block-${tbId()}`
                                  : isEv()
                                    ? `timeline-event-${evId()}`
                                    : undefined
                              }
                              style={{
                                position: "absolute",
                                top: pb().top,
                                height: pb().height,
                                left: `${pb().leftPct}%`,
                                width: `${pb().widthPct}%`,
                                paddingHorizontal: 2,
                                paddingVertical: 1,
                              }}
                            >
                              <View
                                class="flex-1 rounded-md overflow-hidden flex-col justify-between"
                                style={{
                                  backgroundColor: cardBg(),
                                  borderLeftWidth: isSub() ? 1 : 3,
                                  borderWidth: isSub() ? 1 : undefined,
                                  borderStyle: isSub() ? "dashed" : undefined,
                                  borderColor: accentColor(),
                                  opacity: elapsed() ? 0.72 : 1,
                                }}
                              >
                                <View
                                  testID={
                                    isTB()
                                      ? `timeblock-body-${tbId()}`
                                      : isEv()
                                        ? `event-body-${evId()}`
                                        : undefined
                                  }
                                  accessibilityLabel={
                                    isTB()
                                      ? `时间块 ${b().title}`
                                      : isEv()
                                        ? `日程 ${b().title}`
                                        : `订阅 ${b().title}`
                                  }
                                  class="flex-1 p-1.5 flex-col gap-0.5"
                                  onPress={
                                    isSub()
                                      ? undefined
                                      : () => {
                                          const cur = b();
                                          if (cur.kind === "time_block" && cur.timeBlock) {
                                            store.selectTask(
                                              cur.timeBlock.time_block.task_id,
                                              props.isCompact,
                                            );
                                          } else if (cur.kind === "event" && cur.eventOcc) {
                                            store.selectEvent(
                                              cur.eventOcc.event_id,
                                              props.isCompact,
                                            );
                                          }
                                        }
                                  }
                                  {...(isSub()
                                    ? {}
                                    : makeBlockMoveResponder(() => b()).panHandlers)}
                                >
                                  <View class="flex-row items-center justify-between gap-1">
                                    <Text
                                      class={
                                        tbState() === "done"
                                          ? "text-[11px] font-semibold text-muted-foreground line-through"
                                          : "text-[11px] font-semibold text-foreground"
                                      }
                                    >
                                      {b().title}
                                    </Text>
                                    <If when={tbState() === "elapsed_unresolved"}>
                                      <Pill
                                        text="未完成"
                                        bg={pal().warnPillBg}
                                        color={pal().warning}
                                      />
                                    </If>
                                  </View>
                                  <Text class="text-[10px] text-muted-foreground">
                                    {`${day().dayDate} ${formatMinutesHHMM(b().startMin)}-${formatMinutesHHMM(b().endMin)}`}
                                  </Text>
                                </View>

                                <If when={!isSub()}>
                                  <View
                                    testID={
                                      isTB()
                                        ? `timeblock-resize-${tbId()}`
                                        : isEv()
                                          ? `event-resize-${evId()}`
                                          : undefined
                                    }
                                    accessibilityLabel={`缩放 ${b().title}`}
                                    class="h-2.5 items-center justify-center bg-black/5"
                                    {...makeResizeResponder(() => b()).panHandlers}
                                  >
                                    <View class="w-6 h-0.5 rounded-full bg-muted-foreground/40" />
                                  </View>
                                </If>
                              </View>
                            </View>
                          );
                        }}
                      </Each>
                    </View>
                  );
                }}
              </Each>
            </View>
          </View>
        </Scroll>
      </View>
    );
  }

  return (
    <View testID="calendar-view" class="flex-1 flex-col bg-background">
      {/* Toolbar */}
      <View class="px-4 py-2.5 border-b border-border flex-row items-center justify-between gap-2 flex-wrap">
        <View class="flex-row items-center gap-2 flex-wrap">
          <Text class="text-lg font-bold text-foreground">日程与时间块</Text>
          <View class="flex-row items-center gap-1 rounded-md border border-border bg-muted/30 p-0.5">
            {(
              [
                ["month", "月视图"],
                ["week", "周视图"],
                ["day", "日视图"],
              ] as const
            ).map(([m, label]) => (
              <Button
                testID={`btn-cal-mode-${m}`}
                class="px-2 py-1 rounded"
                style={
                  store.calViewMode() === m
                    ? { backgroundColor: pal().selectedRowBg }
                    : undefined
                }
                onPress={() => store.setCalViewMode(m)}
              >
                <Text class="text-xs font-medium text-foreground">{label}</Text>
              </Button>
            ))}
          </View>

          <SmallActionButton
            testID="btn-cal-prev"
            label="◀"
            onPress={() => stepPeriod(-1)}
          />
          <SmallActionButton
            testID="btn-cal-today"
            label="今天"
            onPress={() => {
              store.setCalFocusDate(store.todayStr());
              scrollRef?.scrollTo({ y: 8 * TIMELINE_HOUR_HEIGHT, animated: false });
            }}
          />
          <SmallActionButton
            testID="btn-cal-next"
            label="▶"
            onPress={() => stepPeriod(1)}
          />
          <Text testID="cal-period-label" class="text-xs text-muted-foreground">
            {periodLabel()}
          </Text>
        </View>

        <View class="flex-row items-center gap-2 flex-wrap">
          <SmallActionButton
            testID="btn-cal-refresh-subs"
            label="刷新订阅"
            onPress={() => void store.refreshAllSubscriptionsAsync()}
          />
          <SmallActionButton
            testID="btn-cal-new-event"
            label="+ 新建日程"
            variant="primary"
            onPress={() =>
              store.openNewEventModal(store.calFocusDate(), "18:00", "20:00", false)
            }
          />
          <If when={!props.isCompact}>
            <SmallActionButton
              label={store.showInspector() ? "隐藏详情" : "显示详情"}
              onPress={() => store.toggleInspector()}
            />
          </If>
        </View>
      </View>

      {/* Layer Toggles */}
      <View class="px-4 py-2 border-b border-border bg-muted/20 flex-row items-center gap-4 flex-wrap">
        <ThemedSwitch
          testID="toggle-layer-events"
          checked={store.showEvents()}
          label="个人日程 Event"
          onChange={(on) => store.showEvents.set(on)}
        />
        <ThemedSwitch
          testID="toggle-layer-timeblocks"
          checked={store.showTimeBlocks()}
          label="时间块 Time-Block"
          onChange={(on) => store.showTimeBlocks.set(on)}
        />
        <ThemedSwitch
          testID="toggle-layer-duetasks"
          checked={store.showDueTasks()}
          label="截止待办 Due"
          onChange={(on) => store.showDueTasks.set(on)}
        />
        <ThemedSwitch
          testID="toggle-layer-subevents"
          checked={store.showSubEvents()}
          label="外部订阅 ICS"
          onChange={(on) => store.showSubEvents.set(on)}
        />
        <Text class="text-[11px] text-muted-foreground">{statusHint()}</Text>
      </View>

      {/* Main Split: Dock + Grid */}
      <View class="flex-1 flex-row">
        <If when={!props.isCompact || store.mobileDockOpen()}>
          {renderDock()}
        </If>

        <If when={store.calViewMode() === "month"} else={renderTimelineGrid()}>
          {renderMonthGrid()}
        </If>
      </View>
    </View>
  );
}
