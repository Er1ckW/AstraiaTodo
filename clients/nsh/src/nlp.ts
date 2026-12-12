export interface ParsedQuickEntry {
  cleanTitle: string;
  dueDate: string; // YYYY-MM-DD
  dueTime: string; // HH:mm
  priority: number; // 0..3
  tags: string[];
  rrule: string;
  rruleMode: string; // "SCHEDULE" | "COMPLETION" | ""
  isEvent: boolean;
}

export function hasMetadata(p: ParsedQuickEntry): boolean {
  return (
    p.dueDate !== "" ||
    p.dueTime !== "" ||
    p.priority > 0 ||
    p.tags.length > 0 ||
    p.rrule !== "" ||
    p.isEvent
  );
}

const RE_EVENT_PREFIX = /^\s*(?:日程\s*[:：]|event\s*:)/i;
const RE_TAG = /#([A-Za-z0-9_\-\u4e00-\u9fff]+)/g;
const RE_PRIO3 = /(?:^|\s)(?:!高|!紧急|!p3|!3|!!!)(?=\s|$)/gi;
const RE_PRIO2 = /(?:^|\s)(?:!中|!p2|!2|!!)(?=\s|$)/gi;
const RE_PRIO1 = /(?:^|\s)(?:!低|!p1|!1)(?=\s|$)/gi;
const RE_REC_COMPLETION = /完成后/g;
const RE_REC_DAILY = /(?:每天|每日|\bevery\s+day\b|\bdaily\b)/gi;
const RE_REC_WEEKLY_DAY = /每周([一二三四五六日天])/;
const RE_REC_WEEKLY = /(?:每周|\bweekly\b)/gi;
const RE_REC_MONTHLY = /(?:每月|\bmonthly\b)/gi;
const RE_ISO_DATE = /\b(20\d{2}-\d{2}-\d{2})\b/;
const RE_CN_MONTH_DAY = /(\d{1,2})月(\d{1,2})[日号]/;
const RE_NEXT_WEEK_CN = /下周([一二三四五六日天])/;
const RE_THIS_WEEK_CN = /(?:本周|周)([一二三四五六日天])/;
const RE_NEXT_WEEK_EN = /\bnext\s+(mon(?:day)?|tue(?:sday)?|wed(?:nesday)?|thu(?:rsday)?|fri(?:day)?|sat(?:urday)?|sun(?:day)?)\b/i;
const RE_REL_DAY = /(?:大后天|后天|明天|明日|今天|今日|\btomorrow\b|\btoday\b)/i;
const RE_CN_TIME = /(上午|早上|早|中午|下午|晚上|晚)?\s*(\d{1,2})点(?:(半)|(\d{1,2})分?)?/;
const RE_24_TIME = /\b([01]?\d|2[0-3]):([0-5]\d)\b/;
const RE_12_TIME = /\b(1[0-2]|[1-9])(?::([0-5]\d))?\s*(am|pm)\b/i;
const RE_SPACES = /\s+/g;

function pad2(n: number): string {
  return n < 10 ? `0${n}` : `${n}`;
}

export function formatUtcYMD(d: Date): string {
  return `${d.getUTCFullYear()}-${pad2(d.getUTCMonth() + 1)}-${pad2(d.getUTCDate())}`;
}

function addUtcDays(base: Date, days: number): Date {
  return new Date(Date.UTC(base.getUTCFullYear(), base.getUTCMonth(), base.getUTCDate() + days));
}

function cnWeekdayToJs(ch: string): [number, string] {
  switch (ch) {
    case "一":
      return [1, "MO"];
    case "二":
      return [2, "TU"];
    case "三":
      return [3, "WE"];
    case "四":
      return [4, "TH"];
    case "五":
      return [5, "FR"];
    case "六":
      return [6, "SA"];
    default:
      return [0, "SU"];
  }
}

function enWeekdayToJs(tok: string): number {
  switch (tok.slice(0, 3).toLowerCase()) {
    case "mon":
      return 1;
    case "tue":
      return 2;
    case "wed":
      return 3;
    case "thu":
      return 4;
    case "fri":
      return 5;
    case "sat":
      return 6;
    default:
      return 0;
  }
}

function nextWeekdayOnOrAfter(nowUtcDay: Date, targetWd: number): Date {
  const offset = (targetWd - nowUtcDay.getUTCDay() + 7) % 7;
  return addUtcDays(nowUtcDay, offset);
}

function nextCalendarWeekDay(nowUtcDay: Date, targetWd: number): Date {
  const curOffsetFromMon = (nowUtcDay.getUTCDay() + 6) % 7;
  const curMon = addUtcDays(nowUtcDay, -curOffsetFromMon);
  const targetOffsetFromMon = (targetWd + 6) % 7;
  return addUtcDays(curMon, 7 + targetOffsetFromMon);
}

/** Extracts structured metadata from natural-language task/event quick-entry text (mirrors Go `clients/desktop/nlp.go`). */
export function parseQuickEntry(raw: string, nowUtc: Date): ParsedQuickEntry {
  const out: ParsedQuickEntry = {
    cleanTitle: "",
    dueDate: "",
    dueTime: "",
    priority: 0,
    tags: [],
    rrule: "",
    rruleMode: "",
    isEvent: false,
  };

  let work = raw.trim();
  if (!work) return out;

  const todayUtc = new Date(
    Date.UTC(nowUtc.getUTCFullYear(), nowUtc.getUTCMonth(), nowUtc.getUTCDate()),
  );

  // 1. Event prefix
  if (RE_EVENT_PREFIX.test(work)) {
    out.isEvent = true;
    work = work.replace(RE_EVENT_PREFIX, " ");
  }

  // 2. Tags (#tag)
  const seenTags = new Set<string>();
  work = work.replace(RE_TAG, (_m, tag: string) => {
    if (tag && !seenTags.has(tag)) {
      seenTags.add(tag);
      out.tags.push(tag);
    }
    return " ";
  });

  // 3. Priority
  if (RE_PRIO3.test(work)) {
    out.priority = 3;
    work = work.replace(RE_PRIO3, " ");
  }
  if (RE_PRIO2.test(work)) {
    if (out.priority === 0) out.priority = 2;
    work = work.replace(RE_PRIO2, " ");
  }
  if (RE_PRIO1.test(work)) {
    if (out.priority === 0) out.priority = 1;
    work = work.replace(RE_PRIO1, " ");
  }

  // 4. Recurrence rules (before weekday date extraction)
  if (RE_REC_COMPLETION.test(work)) {
    out.rruleMode = "COMPLETION";
    work = work.replace(RE_REC_COMPLETION, " ");
  }
  const wdMatch = RE_REC_WEEKLY_DAY.exec(work);
  if (wdMatch) {
    const [wd, byDay] = cnWeekdayToJs(wdMatch[1]);
    out.rrule = `FREQ=WEEKLY;INTERVAL=1;BYDAY=${byDay}`;
    out.dueDate = formatUtcYMD(nextWeekdayOnOrAfter(todayUtc, wd));
    work = work.replace(RE_REC_WEEKLY_DAY, " ");
  } else if (RE_REC_DAILY.test(work)) {
    out.rrule = "FREQ=DAILY;INTERVAL=1";
    work = work.replace(RE_REC_DAILY, " ");
  } else if (RE_REC_WEEKLY.test(work)) {
    out.rrule = "FREQ=WEEKLY;INTERVAL=1";
    work = work.replace(RE_REC_WEEKLY, " ");
  } else if (RE_REC_MONTHLY.test(work)) {
    out.rrule = "FREQ=MONTHLY;INTERVAL=1";
    work = work.replace(RE_REC_MONTHLY, " ");
  }
  if (out.rrule && !out.rruleMode) {
    out.rruleMode = "SCHEDULE";
  }
  if (out.rrule && !out.dueDate) {
    out.dueDate = formatUtcYMD(todayUtc);
  }

  // 5. Explicit & relative dates
  const isoM = RE_ISO_DATE.exec(work);
  const cnMdM = !isoM ? RE_CN_MONTH_DAY.exec(work) : null;
  const nwCnM = !isoM && !cnMdM ? RE_NEXT_WEEK_CN.exec(work) : null;
  const nwEnM = !isoM && !cnMdM && !nwCnM ? RE_NEXT_WEEK_EN.exec(work) : null;
  const twCnM = !isoM && !cnMdM && !nwCnM && !nwEnM ? RE_THIS_WEEK_CN.exec(work) : null;
  const relM = !isoM && !cnMdM && !nwCnM && !nwEnM && !twCnM ? RE_REL_DAY.exec(work) : null;

  if (isoM) {
    out.dueDate = isoM[1];
    work = work.replace(RE_ISO_DATE, " ");
  } else if (cnMdM) {
    const mon = parseInt(cnMdM[1], 10);
    const day = parseInt(cnMdM[2], 10);
    if (mon >= 1 && mon <= 12 && day >= 1 && day <= 31) {
      let cand = new Date(Date.UTC(todayUtc.getUTCFullYear(), mon - 1, day));
      if (cand.getTime() < todayUtc.getTime()) {
        cand = new Date(Date.UTC(todayUtc.getUTCFullYear() + 1, mon - 1, day));
      }
      out.dueDate = formatUtcYMD(cand);
      work = work.replace(RE_CN_MONTH_DAY, " ");
    }
  } else if (nwCnM) {
    const [wd] = cnWeekdayToJs(nwCnM[1]);
    out.dueDate = formatUtcYMD(nextCalendarWeekDay(todayUtc, wd));
    work = work.replace(RE_NEXT_WEEK_CN, " ");
  } else if (nwEnM) {
    const wd = enWeekdayToJs(nwEnM[1]);
    out.dueDate = formatUtcYMD(nextCalendarWeekDay(todayUtc, wd));
    work = work.replace(RE_NEXT_WEEK_EN, " ");
  } else if (twCnM) {
    const [wd] = cnWeekdayToJs(twCnM[1]);
    out.dueDate = formatUtcYMD(nextWeekdayOnOrAfter(todayUtc, wd));
    work = work.replace(RE_THIS_WEEK_CN, " ");
  } else if (relM) {
    const low = relM[0].toLowerCase();
    if (low === "今天" || low === "今日" || low === "today") {
      out.dueDate = formatUtcYMD(todayUtc);
    } else if (low === "明天" || low === "明日" || low === "tomorrow") {
      out.dueDate = formatUtcYMD(addUtcDays(todayUtc, 1));
    } else if (low === "后天") {
      out.dueDate = formatUtcYMD(addUtcDays(todayUtc, 2));
    } else if (low === "大后天") {
      out.dueDate = formatUtcYMD(addUtcDays(todayUtc, 3));
    }
    work = work.replace(RE_REL_DAY, " ");
  }

  // 6. Times (24h, 12h am/pm, or Chinese 点/分)
  const m24 = RE_24_TIME.exec(work);
  const m12 = !m24 ? RE_12_TIME.exec(work) : null;
  const mCn = !m24 && !m12 ? RE_CN_TIME.exec(work) : null;

  if (m24) {
    out.dueTime = `${pad2(parseInt(m24[1], 10))}:${pad2(parseInt(m24[2], 10))}`;
    work = work.replace(RE_24_TIME, " ");
  } else if (m12) {
    let hr = parseInt(m12[1], 10);
    const mn = m12[2] ? parseInt(m12[2], 10) : 0;
    const ampm = m12[3].toLowerCase();
    if (ampm === "pm" && hr < 12) hr += 12;
    else if (ampm === "am" && hr === 12) hr = 0;
    out.dueTime = `${pad2(hr)}:${pad2(mn)}`;
    work = work.replace(RE_12_TIME, " ");
  } else if (mCn) {
    let hr = parseInt(mCn[2], 10);
    let mn = 0;
    if (mCn[3] === "半") mn = 30;
    else if (mCn[4]) mn = parseInt(mCn[4], 10);
    const period = mCn[1] ?? "";
    if ((period === "下午" || period === "晚上" || period === "晚") && hr < 12) {
      hr += 12;
    } else if ((period === "上午" || period === "早上" || period === "早") && hr === 12) {
      hr = 0;
    } else if (period === "中午" && hr >= 1 && hr <= 10) {
      hr += 12;
    }
    if (hr >= 0 && hr <= 23 && mn >= 0 && mn <= 59) {
      out.dueTime = `${pad2(hr)}:${pad2(mn)}`;
      work = work.replace(RE_CN_TIME, " ");
    }
  }

  if (out.dueTime && !out.dueDate) {
    out.dueDate = formatUtcYMD(todayUtc);
  }

  work = work.replace(RE_SPACES, " ").trim();
  if (!work) {
    work = raw.trim();
  }
  out.cleanTitle = work;
  return out;
}
