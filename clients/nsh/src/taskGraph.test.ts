import { expect, test } from "nsh/test";
import { TaskGraph } from "./taskGraph";
import { EXT_KEY_SEQUENTIAL_SUBTASKS, type Task, type TaskDependency } from "./types";

function makeTask(partial: Partial<Task> & { id: string; title: string }): Task {
  return {
    id: partial.id,
    list_id: partial.list_id ?? null,
    parent_id: partial.parent_id ?? null,
    title: partial.title,
    notes: partial.notes ?? "",
    status: partial.status ?? "todo",
    priority: partial.priority ?? 0,
    sort_key: partial.sort_key ?? "a0",
    due_date: partial.due_date ?? null,
    is_template: false,
    ext: partial.ext ?? null,
    deleted: false,
  };
}

test("TaskGraph computes sequential + explicit blockers, eligibility, and view folding", () => {
  const parent = makeTask({
    id: "p1",
    title: "吃晚饭",
    sort_key: "a0",
    ext: { [EXT_KEY_SEQUENTIAL_SUBTASKS]: true },
  });
  const c1 = makeTask({ id: "c1", parent_id: "p1", title: "张嘴", sort_key: "a0" });
  const c2 = makeTask({ id: "c2", parent_id: "p1", title: "吃饭", sort_key: "a1" });
  const other = makeTask({ id: "o1", title: "准备餐具", sort_key: "a2" });
  const otherParent = makeTask({ id: "p2", title: "年度计划", sort_key: "a3" });
  const todaySub = makeTask({
    id: "c_today",
    parent_id: "p2",
    title: "今天提交材料",
    sort_key: "a0",
    due_date: "2026-12-14",
  });

  const all = [parent, c1, c2, other, otherParent, todaySub];
  const deps: TaskDependency[] = [
    { id: "c1:o1", task_id: "c1", depends_on_id: "o1", deleted: false },
  ];

  const g = TaskGraph.build(all, deps);

  expect(g.subtaskStats("p1")).toEqual({ done: 0, total: 2 });
  expect(g.effectiveBlockers("c1").map((t) => t.id)).toEqual(["o1"]);
  expect(g.effectiveBlockers("c2").map((t) => t.id)).toEqual(["c1"]);
  expect(g.effectiveBlockers("p1").map((t) => t.id)).toEqual(["o1"]);

  const eligO1 = new Set(g.eligiblePrerequisites("o1").map((t) => t.id));
  expect(eligO1.has("o1")).toBe(false);
  expect(eligO1.has("c1")).toBe(false);
  expect(eligO1.has("c2")).toBe(false);
  expect(eligO1.has("p2")).toBe(true);

  const eligP1 = new Set(g.eligiblePrerequisites("p1").map((t) => t.id));
  expect(eligP1.has("p1")).toBe(false);
  expect(eligP1.has("c1")).toBe(false);
  expect(eligP1.has("c2")).toBe(false);

  const allFolded = g.filterTopLevelForView("all", "", all);
  expect(allFolded).toHaveLength(3);

  const todayFolded = g.filterTopLevelForView("today", "", [parent, c1, todaySub]);
  expect(todayFolded.map((t) => t.id)).toEqual(["p1", "c_today"]);
});
