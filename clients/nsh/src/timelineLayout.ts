import type {
  CachedSubEvent,
  CalendarRangeResult,
  CalendarViewMode,
  EventOccurrence,
  Task,
  TimeBlockWithTask,
} from "./types";

export const TIMELINE_HOUR_HEIGHT = 56;
export const TIMELINE_SNAP_MINUTES = 15;
export const TIMELINE_MIN_DURATION_MINUTES = 15;

export type TimelineBlockKind = "event" | "time_block" | "sub_event";

export interface TimelineBlock {
  key: string;
  kind: TimelineBlockKind;
  dayDate: string;
  startMin: number;
  endMin: number;
  actualStartAt: string;
  actualEndAt: string;
  title: string;
  eventOcc?: EventOccurrence;
  timeBlock?: TimeBlockWithTask;
  subEvent?: CachedSubEvent;
}

export interface PositionedBlock {
  block: TimelineBlock;
  lane: number;
  laneCount: number;
  top: number;
  height: number;
  leftPct: number;
  widthPct: number;
}

export interface DayTimelineData {
  dayDate: string;
  weekdayIndex: number; // 0=Sun..6=Sat (UTC)
  isToday: boolean;
  allDayEvents: EventOccurrence[];
  allDaySubEvents: CachedSubEvent[];
  dueTasks: Task[];
  timedBlocks: PositionedBlock[];
}

export interface MonthCellData {
  dayDate: string;
  dayOfMonth: number;
  inCurrentMonth: boolean;
  isToday: boolean;
  events: EventOccurrence[];
  timeBlocks: TimeBlockWithTask[];
  dueTasks: Task[];
  subEvents: CachedSubEvent[];
}

export type DueTaskVisualState = "upcoming" | "overdue" | "resolved";
export type TimeBlockVisualState = "upcoming" | "elapsed_unresolved" | "done";

const WEEKDAY_ZH = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"] as const;

export function weekdayZh(utcWeekday: number): string {
  return WEEKDAY_ZH[utcWeekday % 7] ?? "周日";
}

function pad2(n: number): string {
  return n < 10 ? `0${n}` : `${n}`;
}

export function formatYmdUtc(d: Date): string {
  return `${d.getUTCFullYear()}-${pad2(d.getUTCMonth() + 1)}-${pad2(d.getUTCDate())}`;
}

export function parseYmdUtc(ymd: string): Date {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(ymd.trim());
  if (!m) return new Date(Date.UTC(2026, 0, 1));
  return new Date(Date.UTC(parseInt(m[1], 10), parseInt(m[2], 10) - 1, parseInt(m[3], 10)));
}

export function addDaysYmd(ymd: string, deltaDays: number): string {
  const d = parseYmdUtc(ymd);
  d.setUTCDate(d.getUTCDate() + deltaDays);
  return formatYmdUtc(d);
}

export function startOfWeekMondayYmd(ymd: string): string {
  const d = parseYmdUtc(ymd);
  const offset = (d.getUTCDay() + 6) % 7;
  d.setUTCDate(d.getUTCDate() - offset);
  return formatYmdUtc(d);
}

export function stepMonthYmd(focusYmd: string, deltaMonths: number): string {
  const d = parseYmdUtc(focusYmd);
  const target = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + deltaMonths, 1));
  return formatYmdUtc(target);
}

export function monthGridDaysYmd(focusYmd: string): {
  days: string[];
  gridStartYmd: string;
  gridEndYmd: string;
} {
  const focus = parseYmdUtc(focusYmd);
  const firstOfMonth = new Date(Date.UTC(focus.getUTCFullYear(), focus.getUTCMonth(), 1));
  const gridStartYmd = startOfWeekMondayYmd(formatYmdUtc(firstOfMonth));
  const lastOfMonth = new Date(Date.UTC(focus.getUTCFullYear(), focus.getUTCMonth() + 1, 0));
  const gridEndYmd = addDaysYmd(startOfWeekMondayYmd(formatYmdUtc(lastOfMonth)), 7);

  const days: string[] = [];
  let cur = gridStartYmd;
  while (cur < gridEndYmd) {
    days.push(cur);
    cur = addDaysYmd(cur, 1);
  }
  return { days, gridStartYmd, gridEndYmd };
}

export function calendarQueryBoundsIso(
  mode: CalendarViewMode,
  focusYmd: string,
): { startIso: string; endIso: string; days: string[] } {
  if (mode === "month") {
    const { days, gridStartYmd, gridEndYmd } = monthGridDaysYmd(focusYmd);
    return {
      startIso: `${gridStartYmd}T00:00:00Z`,
      endIso: `${gridEndYmd}T00:00:00Z`,
      days,
    };
  }
  const ws = startOfWeekMondayYmd(focusYmd);
  const end = addDaysYmd(ws, 7);
  const days: string[] = [];
  for (let i = 0; i < 7; i++) {
    days.push(addDaysYmd(ws, i));
  }
  return {
    startIso: `${ws}T00:00:00Z`,
    endIso: `${end}T00:00:00Z`,
    days,
  };
}

export function isDayPast(dayDate: string, todayDate: string): boolean {
  return dayDate !== "" && todayDate !== "" && dayDate < todayDate;
}

export function isIntervalElapsed(
  endStr: string,
  isAllDay: boolean,
  nowUtcMs: number,
  todayUtcYmd: string,
): boolean {
  if (!endStr) return false;
  if (isAllDay) {
    return endStr <= todayUtcYmd;
  }
  const t = Date.parse(endStr);
  if (Number.isNaN(t)) return false;
  return t <= nowUtcMs;
}

export function isEventSliceElapsed(
  occ: EventOccurrence,
  dayDate: string,
  nowUtcMs: number,
  todayUtcYmd: string,
): boolean {
  if (occ.status === "canceled") return true;
  if (isDayPast(dayDate, todayUtcYmd)) return true;
  return isIntervalElapsed(occ.end_at, occ.is_all_day, nowUtcMs, todayUtcYmd);
}

export function isSubEventSliceElapsed(
  sev: CachedSubEvent,
  dayDate: string,
  nowUtcMs: number,
  todayUtcYmd: string,
): boolean {
  if (isDayPast(dayDate, todayUtcYmd)) return true;
  return isIntervalElapsed(sev.end_at, sev.is_all_day, nowUtcMs, todayUtcYmd);
}

export function dueTaskVisualState(t: Task, todayDate: string): DueTaskVisualState {
  if (t.status === "done" || t.status === "canceled") return "resolved";
  if (t.due_date && todayDate && t.due_date < todayDate) return "overdue";
  return "upcoming";
}

export function timeBlockVisualState(
  tbw: TimeBlockWithTask,
  dayDate: string,
  nowUtcMs: number,
  todayUtcYmd: string,
): TimeBlockVisualState {
  if (tbw.task_done) return "done";
  if (
    isDayPast(dayDate, todayUtcYmd) ||
    isIntervalElapsed(tbw.time_block.end_at, false, nowUtcMs, todayUtcYmd)
  ) {
    return "elapsed_unresolved";
  }
  return "upcoming";
}

export function minutesToY(mins: number, hourH = TIMELINE_HOUR_HEIGHT): number {
  const h = hourH > 0 ? hourH : TIMELINE_HOUR_HEIGHT;
  return (mins / 60) * h;
}

export function yToSnappedMinutes(
  y: number,
  hourH = TIMELINE_HOUR_HEIGHT,
  snapMins = TIMELINE_SNAP_MINUTES,
): number {
  const h = hourH > 0 ? hourH : TIMELINE_HOUR_HEIGHT;
  const s = snapMins > 0 ? snapMins : TIMELINE_SNAP_MINUTES;
  const raw = (y / h) * 60;
  const snapped = Math.round(raw / s) * s;
  return Math.max(0, Math.min(1440, snapped));
}

export function formatMinutesHHMM(mins: number): string {
  if (mins <= 0) return "00:00";
  if (mins >= 1440) return "24:00";
  return `${pad2(Math.floor(mins / 60))}:${pad2(mins % 60)}`;
}

export function formatTimeWindowUtc(startAt: string, endAt: string, isAllDay: boolean): string {
  if (isAllDay) return "全天";
  const st = Date.parse(startAt);
  const en = Date.parse(endAt);
  if (Number.isNaN(st) || Number.isNaN(en)) return startAt;
  const ds = new Date(st);
  const de = new Date(en);
  return `${pad2(ds.getUTCHours())}:${pad2(ds.getUTCMinutes())}–${pad2(de.getUTCHours())}:${pad2(de.getUTCMinutes())}`;
}

export function dayMinutesToRFC3339(dayDate: string, mins: number): string {
  const d = parseYmdUtc(dayDate);
  const ts = new Date(d.getTime() + mins * 60_000);
  return ts.toISOString().replace(/\.\d{3}Z$/, "Z");
}

export function parseTimedDaySpan(
  startStr: string,
  endStr: string,
  dayStartMs: number,
  dayEndMs: number,
): { startMin: number; endMin: number } | null {
  const st = Date.parse(startStr);
  let en = Date.parse(endStr);
  if (Number.isNaN(st) || Number.isNaN(en)) return null;
  if (st >= dayEndMs) return null;
  if (en > st) {
    if (en <= dayStartMs) return null;
  } else {
    if (st < dayStartMs) return null;
    en = st + TIMELINE_MIN_DURATION_MINUTES * 60_000;
  }
  const clippedStart = Math.max(st, dayStartMs);
  const clippedEnd = Math.min(en, dayEndMs);
  let startMin = Math.round((clippedStart - dayStartMs) / 60_000);
  let endMin = Math.round((clippedEnd - dayStartMs) / 60_000);
  startMin = Math.max(0, Math.min(1440 - TIMELINE_MIN_DURATION_MINUTES, startMin));
  const minEnd = Math.min(1440, startMin + TIMELINE_MIN_DURATION_MINUTES);
  endMin = Math.max(minEnd, Math.min(1440, endMin));
  return { startMin, endMin };
}

export function assignOverlapLanes(
  blocks: readonly TimelineBlock[],
  hourH = TIMELINE_HOUR_HEIGHT,
): PositionedBlock[] {
  if (blocks.length === 0) return [];
  const hUnit = hourH > 0 ? hourH : TIMELINE_HOUR_HEIGHT;
  const sorted = [...blocks].sort((a, b) => {
    if (a.startMin !== b.startMin) return a.startMin - b.startMin;
    if (a.endMin !== b.endMin) return b.endMin - a.endMin;
    return a.key < b.key ? -1 : a.key > b.key ? 1 : 0;
  });

  const out: PositionedBlock[] = [];
  let i = 0;
  while (i < sorted.length) {
    const clusterStart = i;
    let clusterMaxEnd = sorted[i].endMin;
    let j = i + 1;
    while (j < sorted.length && sorted[j].startMin < clusterMaxEnd) {
      if (sorted[j].endMin > clusterMaxEnd) {
        clusterMaxEnd = sorted[j].endMin;
      }
      j++;
    }

    const cluster = sorted.slice(clusterStart, j);
    const laneEnds: number[] = [];
    const clusterPos: PositionedBlock[] = cluster.map((b) => {
      let lane = -1;
      for (let l = 0; l < laneEnds.length; l++) {
        if (laneEnds[l] <= b.startMin) {
          lane = l;
          laneEnds[l] = b.endMin;
          break;
        }
      }
      if (lane === -1) {
        lane = laneEnds.length;
        laneEnds.push(b.endMin);
      }
      const height = Math.max(22, minutesToY(b.endMin - b.startMin, hUnit));
      return {
        block: b,
        lane,
        laneCount: 1,
        top: minutesToY(b.startMin, hUnit),
        height,
        leftPct: 0,
        widthPct: 100,
      };
    });

    const laneCount = Math.max(1, laneEnds.length);
    const wPct = 100 / laneCount;
    for (const pos of clusterPos) {
      pos.laneCount = laneCount;
      pos.leftPct = pos.lane * wPct;
      pos.widthPct = wPct;
    }
    out.push(...clusterPos);
    i = j;
  }
  return out;
}

export function buildDayTimelineData(
  dayDates: readonly string[],
  todayDate: string,
  cal: CalendarRangeResult,
  showEv: boolean,
  showTB: boolean,
  showDue: boolean,
  showSub: boolean,
  hourH = TIMELINE_HOUR_HEIGHT,
): DayTimelineData[] {
  return dayDates.map((dayDate) => {
    const d = parseYmdUtc(dayDate);
    const dayStartMs = d.getTime();
    const dayEndMs = dayStartMs + 86_400_000;
    const item: DayTimelineData = {
      dayDate,
      weekdayIndex: d.getUTCDay(),
      isToday: dayDate === todayDate,
      allDayEvents: [],
      allDaySubEvents: [],
      dueTasks: [],
      timedBlocks: [],
    };
    const timed: TimelineBlock[] = [];

    if (showEv) {
      for (const occ of cal.events) {
        if (occ.is_all_day) {
          if (occ.start_at <= dayDate && occ.end_at > dayDate) {
            item.allDayEvents.push(occ);
          }
          continue;
        }
        const span = parseTimedDaySpan(occ.start_at, occ.end_at, dayStartMs, dayEndMs);
        if (!span) continue;
        timed.push({
          key: `ev:${occ.event_id}:${occ.original_start_at ?? ""}:${dayDate}`,
          kind: "event",
          dayDate,
          startMin: span.startMin,
          endMin: span.endMin,
          actualStartAt: occ.start_at,
          actualEndAt: occ.end_at,
          title: occ.title,
          eventOcc: occ,
        });
      }
    }

    if (showTB) {
      for (const tbw of cal.time_blocks) {
        const span = parseTimedDaySpan(
          tbw.time_block.start_at,
          tbw.time_block.end_at,
          dayStartMs,
          dayEndMs,
        );
        if (!span) continue;
        timed.push({
          key: `tb:${tbw.time_block.id}:${dayDate}`,
          kind: "time_block",
          dayDate,
          startMin: span.startMin,
          endMin: span.endMin,
          actualStartAt: tbw.time_block.start_at,
          actualEndAt: tbw.time_block.end_at,
          title: tbw.task_title || "(关联任务)",
          timeBlock: tbw,
        });
      }
    }

    if (showSub) {
      for (const sev of cal.subscription_events) {
        if (sev.is_all_day) {
          if (sev.start_at <= dayDate && sev.end_at > dayDate) {
            item.allDaySubEvents.push(sev);
          }
          continue;
        }
        const span = parseTimedDaySpan(sev.start_at, sev.end_at, dayStartMs, dayEndMs);
        if (!span) continue;
        timed.push({
          key: `sub:${sev.subscription_id}:${sev.uid}:${sev.recurrence_id}:${dayDate}`,
          kind: "sub_event",
          dayDate,
          startMin: span.startMin,
          endMin: span.endMin,
          actualStartAt: sev.start_at,
          actualEndAt: sev.end_at,
          title: sev.title,
          subEvent: sev,
        });
      }
    }

    if (showDue) {
      for (const dt of cal.due_tasks) {
        if (dt.due_date === dayDate) {
          item.dueTasks.push(dt);
        }
      }
    }

    item.timedBlocks = assignOverlapLanes(timed, hourH);
    return item;
  });
}

function dayOverlapsInterval(
  startStr: string,
  endStr: string,
  isAllDay: boolean,
  dayDate: string,
  dayStartMs: number,
  dayEndMs: number,
): boolean {
  if (isAllDay) {
    return startStr <= dayDate && endStr > dayDate;
  }
  const st = Date.parse(startStr);
  const en = Date.parse(endStr);
  if (Number.isNaN(st) || Number.isNaN(en)) {
    return startStr.startsWith(dayDate);
  }
  return st < dayEndMs && en > dayStartMs;
}

export function buildMonthGridData(
  focusYmd: string,
  todayDate: string,
  cal: CalendarRangeResult,
  showEv: boolean,
  showTB: boolean,
  showDue: boolean,
  showSub: boolean,
): MonthCellData[] {
  const focus = parseYmdUtc(focusYmd);
  const { days } = monthGridDaysYmd(focusYmd);
  return days.map((dayDate) => {
    const d = parseYmdUtc(dayDate);
    const dayStartMs = d.getTime();
    const dayEndMs = dayStartMs + 86_400_000;
    const cell: MonthCellData = {
      dayDate,
      dayOfMonth: d.getUTCDate(),
      inCurrentMonth:
        d.getUTCFullYear() === focus.getUTCFullYear() && d.getUTCMonth() === focus.getUTCMonth(),
      isToday: dayDate === todayDate,
      events: [],
      timeBlocks: [],
      dueTasks: [],
      subEvents: [],
    };

    if (showEv) {
      cell.events = cal.events
        .filter((occ) =>
          dayOverlapsInterval(occ.start_at, occ.end_at, occ.is_all_day, dayDate, dayStartMs, dayEndMs),
        )
        .sort((a, b) => {
          if (a.is_all_day !== b.is_all_day) return a.is_all_day ? -1 : 1;
          if (a.start_at !== b.start_at) return a.start_at < b.start_at ? -1 : 1;
          return a.event_id < b.event_id ? -1 : a.event_id > b.event_id ? 1 : 0;
        });
    }

    if (showTB) {
      cell.timeBlocks = cal.time_blocks
        .filter((tbw) =>
          dayOverlapsInterval(
            tbw.time_block.start_at,
            tbw.time_block.end_at,
            false,
            dayDate,
            dayStartMs,
            dayEndMs,
          ),
        )
        .sort((a, b) => {
          if (a.time_block.start_at !== b.time_block.start_at) {
            return a.time_block.start_at < b.time_block.start_at ? -1 : 1;
          }
          return a.time_block.id < b.time_block.id ? -1 : 1;
        });
    }

    if (showSub) {
      cell.subEvents = cal.subscription_events
        .filter((sev) =>
          dayOverlapsInterval(sev.start_at, sev.end_at, sev.is_all_day, dayDate, dayStartMs, dayEndMs),
        )
        .sort((a, b) => {
          if (a.is_all_day !== b.is_all_day) return a.is_all_day ? -1 : 1;
          if (a.start_at !== b.start_at) return a.start_at < b.start_at ? -1 : 1;
          return a.title < b.title ? -1 : a.title > b.title ? 1 : 0;
        });
    }

    if (showDue) {
      cell.dueTasks = cal.due_tasks
        .filter((dt) => dt.due_date === dayDate)
        .sort((a, b) => {
          if (a.priority !== b.priority) return b.priority - a.priority;
          if (a.sort_key !== b.sort_key) return a.sort_key < b.sort_key ? -1 : 1;
          return a.id < b.id ? -1 : 1;
        });
    }

    return cell;
  });
}
