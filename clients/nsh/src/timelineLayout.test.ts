import { expect, test } from "nsh/test";
import {
  assignOverlapLanes,
  buildDayTimelineData,
  calendarQueryBoundsIso,
  dayMinutesToRFC3339,
  dueTaskVisualState,
  isEventSliceElapsed,
  monthGridDaysYmd,
  stepMonthYmd,
  TIMELINE_HOUR_HEIGHT,
  timeBlockVisualState,
  yToSnappedMinutes,
} from "./timelineLayout";

test("timeline snapping, overlap lane packing, month grid, and past visual states", () => {
  expect(yToSnappedMinutes(-20)).toBe(0);
  expect(yToSnappedMinutes(6)).toBe(0);
  expect(yToSnappedMinutes(8)).toBe(15);
  expect(yToSnappedMinutes(28)).toBe(30);
  expect(yToSnappedMinutes(TIMELINE_HOUR_HEIGHT * 24)).toBe(1440);
  expect(dayMinutesToRFC3339("2026-12-14", 630)).toBe("2026-12-14T10:30:00Z");
  expect(dayMinutesToRFC3339("2026-12-14", 1440)).toBe("2026-12-15T00:00:00Z");

  const lanes = assignOverlapLanes([
    { key: "a", kind: "event", dayDate: "2026-12-14", startMin: 540, endMin: 630, actualStartAt: "", actualEndAt: "", title: "A" },
    { key: "b", kind: "time_block", dayDate: "2026-12-14", startMin: 570, endMin: 660, actualStartAt: "", actualEndAt: "", title: "B" },
    { key: "c", kind: "event", dayDate: "2026-12-14", startMin: 600, endMin: 645, actualStartAt: "", actualEndAt: "", title: "C" },
    { key: "d", kind: "time_block", dayDate: "2026-12-14", startMin: 630, endMin: 690, actualStartAt: "", actualEndAt: "", title: "D" },
    { key: "e", kind: "event", dayDate: "2026-12-14", startMin: 840, endMin: 900, actualStartAt: "", actualEndAt: "", title: "E" },
  ]);
  const byKey = new Map(lanes.map((p) => [p.block.key, p]));
  expect(byKey.get("a")!.laneCount).toBe(3);
  expect(byKey.get("d")!.lane).toBe(0);
  expect(byKey.get("e")!.laneCount).toBe(1);
  expect(byKey.get("e")!.widthPct).toBe(100);

  expect(stepMonthYmd("2026-01-31", 1)).toBe("2026-02-01");
  const decGrid = monthGridDaysYmd("2026-12-14");
  expect(decGrid.gridStartYmd).toBe("2026-11-30");
  expect(decGrid.gridEndYmd).toBe("2027-01-04");
  expect(calendarQueryBoundsIso("week", "2026-12-14").days).toHaveLength(7);

  const built = buildDayTimelineData(
    ["2026-12-14", "2026-12-15"],
    "2026-12-14",
    {
      events: [
        { event_id: "ev1", title: "All Day", notes: "", is_all_day: true, start_at: "2026-12-14", end_at: "2026-12-15", status: "confirmed" },
        { event_id: "ev2", title: "Sync", notes: "", is_all_day: false, start_at: "2026-12-14T09:00:00Z", end_at: "2026-12-14T10:00:00Z", status: "confirmed" },
      ],
      time_blocks: [
        { time_block: { id: "tb1", task_id: "t1", start_at: "2026-12-14T09:30:00Z", end_at: "2026-12-14T10:30:00Z", deleted: false }, task_title: "Work", task_done: false },
      ],
      due_tasks: [
        { id: "t1", title: "Docs", notes: "", status: "todo", priority: 1, sort_key: "a0", due_date: "2026-12-14", is_template: false, deleted: false },
      ],
      subscription_events: [
        { subscription_id: "s1", uid: "u1", recurrence_id: "", title: "Holiday", notes: "", is_all_day: true, start_at: "2026-12-15", end_at: "2026-12-16", fetched_at: "" },
      ],
    },
    true,
    true,
    true,
    true,
  );
  expect(built[0].allDayEvents).toHaveLength(1);
  expect(built[0].timedBlocks).toHaveLength(2);
  expect(built[1].allDaySubEvents).toHaveLength(1);

  const nowMs = Date.parse("2026-12-14T11:00:00Z");
  expect(
    isEventSliceElapsed(
      { event_id: "ev2", title: "Sync", notes: "", is_all_day: false, start_at: "2026-12-14T09:00:00Z", end_at: "2026-12-14T10:00:00Z", status: "confirmed" },
      "2026-12-14",
      nowMs,
      "2026-12-14",
    ),
  ).toBe(true);
  expect(
    timeBlockVisualState(built[0].timedBlocks[1].block.timeBlock!, "2026-12-14", nowMs, "2026-12-14"),
  ).toBe("elapsed_unresolved");
  expect(
    dueTaskVisualState(
      { id: "t_past", title: "Old", notes: "", status: "todo", priority: 0, sort_key: "a0", due_date: "2026-12-10", is_template: false, deleted: false },
      "2026-12-14",
    ),
  ).toBe("overdue");
});
