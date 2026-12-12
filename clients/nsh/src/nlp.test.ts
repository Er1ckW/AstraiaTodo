import { expect, test } from "nsh/test";
import { parseQuickEntry } from "./nlp";

test("parseQuickEntry extracts Chinese & English dates, times, priorities, tags, recurrence, and event prefix", () => {
  const now = new Date(Date.UTC(2026, 11, 14, 9, 0, 0)); // Monday 2026-12-14 09:00 UTC

  const c1 = parseQuickEntry("明天 14:30 提交周报 !高 #工作 #汇报", now);
  expect(c1.cleanTitle).toBe("提交周报");
  expect(c1.dueDate).toBe("2026-12-15");
  expect(c1.dueTime).toBe("14:30");
  expect(c1.priority).toBe(3);
  expect(c1.tags).toEqual(["工作", "汇报"]);
  expect(c1.isEvent).toBe(false);

  const c2 = parseQuickEntry("Pay invoice tomorrow 3:30pm !2 #finance", now);
  expect(c2.cleanTitle).toBe("Pay invoice");
  expect(c2.dueDate).toBe("2026-12-15");
  expect(c2.dueTime).toBe("15:30");
  expect(c2.priority).toBe(2);
  expect(c2.tags).toEqual(["finance"]);

  const c3 = parseQuickEntry("下周五 晚上8点 看F1排位赛 !低", now);
  expect(c3.cleanTitle).toBe("看F1排位赛");
  expect(c3.dueDate).toBe("2026-12-25");
  expect(c3.dueTime).toBe("20:00");
  expect(c3.priority).toBe(1);

  const c4 = parseQuickEntry("每周三 10:00 同步架构进度", now);
  expect(c4.cleanTitle).toBe("同步架构进度");
  expect(c4.dueDate).toBe("2026-12-16");
  expect(c4.dueTime).toBe("10:00");
  expect(c4.rrule).toBe("FREQ=WEEKLY;INTERVAL=1;BYDAY=WE");
  expect(c4.rruleMode).toBe("SCHEDULE");

  const c5 = parseQuickEntry("每天 完成后 给绿植浇水", now);
  expect(c5.cleanTitle).toBe("给绿植浇水");
  expect(c5.dueDate).toBe("2026-12-14");
  expect(c5.rrule).toBe("FREQ=DAILY;INTERVAL=1");
  expect(c5.rruleMode).toBe("COMPLETION");

  const c6 = parseQuickEntry("日程: 12月20日 下午2点半 朋友聚餐", now);
  expect(c6.cleanTitle).toBe("朋友聚餐");
  expect(c6.dueDate).toBe("2026-12-20");
  expect(c6.dueTime).toBe("14:30");
  expect(c6.isEvent).toBe(true);
});
