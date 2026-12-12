import { isSequentialSubtasks, type Task, type TaskDependency } from "./types";

export interface PrereqEntry {
  task: Task;
  isSequential: boolean;
  resolved: boolean;
}

export function isTaskResolved(t: Task): boolean {
  return t.deleted || (t.status !== "todo" && t.status !== "doing");
}

function sortTasksStable(items: Task[]): void {
  items.sort((a, b) => {
    if (a.sort_key < b.sort_key) return -1;
    if (a.sort_key > b.sort_key) return 1;
    return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
  });
}

export class TaskGraph {
  readonly byId = new Map<string, Task>();
  readonly childrenByParent = new Map<string, Task[]>();
  readonly explicitPrereqs = new Map<string, Task[]>();
  readonly explicitDependents = new Map<string, Task[]>();
  readonly depEdgeSet = new Set<string>();

  static build(allTasks: readonly Task[], allDeps: readonly TaskDependency[]): TaskGraph {
    const g = new TaskGraph();
    for (const t of allTasks) {
      if (t.deleted || t.is_template) continue;
      g.byId.set(t.id, t);
    }

    for (const t of g.byId.values()) {
      const pid = t.parent_id;
      if (pid && g.byId.has(pid)) {
        let list = g.childrenByParent.get(pid);
        if (!list) {
          list = [];
          g.childrenByParent.set(pid, list);
        }
        list.push(t);
      }
    }
    for (const children of g.childrenByParent.values()) {
      sortTasksStable(children);
    }

    for (const d of allDeps) {
      if (d.deleted) continue;
      const task = g.byId.get(d.task_id);
      const dep = g.byId.get(d.depends_on_id);
      if (!task || !dep) continue;
      const edgeKey = `${d.task_id}:${d.depends_on_id}`;
      if (g.depEdgeSet.has(edgeKey)) continue;
      g.depEdgeSet.add(edgeKey);

      let prereqs = g.explicitPrereqs.get(d.task_id);
      if (!prereqs) {
        prereqs = [];
        g.explicitPrereqs.set(d.task_id, prereqs);
      }
      prereqs.push(dep);

      let deps = g.explicitDependents.get(d.depends_on_id);
      if (!deps) {
        deps = [];
        g.explicitDependents.set(d.depends_on_id, deps);
      }
      deps.push(task);
    }

    for (const list of g.explicitPrereqs.values()) sortTasksStable(list);
    for (const list of g.explicitDependents.values()) sortTasksStable(list);
    return g;
  }

  children(parentId: string): Task[] {
    return this.childrenByParent.get(parentId) ?? [];
  }

  parent(taskId: string): Task | null {
    const t = this.byId.get(taskId);
    if (!t || !t.parent_id) return null;
    return this.byId.get(t.parent_id) ?? null;
  }

  ancestorIds(taskId: string): string[] {
    const out: string[] = [];
    const seen = new Set<string>([taskId]);
    let cur = taskId;
    while (true) {
      const t = this.byId.get(cur);
      const pid = t?.parent_id ?? "";
      if (!t || !pid || seen.has(pid) || !this.byId.has(pid)) break;
      seen.add(pid);
      out.push(pid);
      cur = pid;
    }
    return out;
  }

  subtreeIds(rootId: string): Set<string> {
    const set = new Set<string>([rootId]);
    const queue = [rootId];
    while (queue.length > 0) {
      const cur = queue.shift()!;
      for (const ch of this.children(cur)) {
        if (set.has(ch.id)) continue;
        set.add(ch.id);
        queue.push(ch.id);
      }
    }
    return set;
  }

  subtaskStats(taskId: string): { done: number; total: number } {
    let done = 0;
    let total = 0;
    const seen = new Set<string>([taskId]);
    const queue = [taskId];
    while (queue.length > 0) {
      const cur = queue.shift()!;
      for (const ch of this.children(cur)) {
        if (seen.has(ch.id)) continue;
        seen.add(ch.id);
        total++;
        if (isTaskResolved(ch)) done++;
        queue.push(ch.id);
      }
    }
    return { done, total };
  }

  sequentialPredecessor(taskId: string): Task | null {
    const p = this.parent(taskId);
    if (!p || !isSequentialSubtasks(p)) return null;
    const siblings = this.children(p.id);
    const idx = siblings.findIndex((s) => s.id === taskId);
    return idx > 0 ? siblings[idx - 1] : null;
  }

  sequentialSuccessor(taskId: string): Task | null {
    const p = this.parent(taskId);
    if (!p || !isSequentialSubtasks(p)) return null;
    const siblings = this.children(p.id);
    const idx = siblings.findIndex((s) => s.id === taskId);
    return idx >= 0 && idx + 1 < siblings.length ? siblings[idx + 1] : null;
  }

  directPrereqEntries(taskId: string): PrereqEntry[] {
    const out: PrereqEntry[] = [];
    const seen = new Set<string>();
    for (const dep of this.explicitPrereqs.get(taskId) ?? []) {
      seen.add(dep.id);
      out.push({ task: dep, isSequential: false, resolved: isTaskResolved(dep) });
    }
    const prev = this.sequentialPredecessor(taskId);
    if (prev && !seen.has(prev.id)) {
      out.push({ task: prev, isSequential: true, resolved: isTaskResolved(prev) });
    }
    return out;
  }

  directDependents(taskId: string): PrereqEntry[] {
    const out: PrereqEntry[] = [];
    const seen = new Set<string>();
    for (const dep of this.explicitDependents.get(taskId) ?? []) {
      seen.add(dep.id);
      out.push({ task: dep, isSequential: false, resolved: isTaskResolved(dep) });
    }
    const next = this.sequentialSuccessor(taskId);
    if (next && !seen.has(next.id)) {
      out.push({ task: next, isSequential: true, resolved: isTaskResolved(next) });
    }
    return out;
  }

  private directBlockersExcluding(taskId: string, exclude: Set<string>): Task[] {
    const out: Task[] = [];
    const seen = new Set<string>();
    for (const dep of this.explicitPrereqs.get(taskId) ?? []) {
      if (exclude.has(dep.id) || seen.has(dep.id) || isTaskResolved(dep)) continue;
      seen.add(dep.id);
      out.push(dep);
    }
    const parent = this.parent(taskId);
    if (parent && isSequentialSubtasks(parent)) {
      let prevUnresolved: Task | null = null;
      for (const sib of this.children(parent.id)) {
        if (sib.id === taskId) {
          if (
            prevUnresolved &&
            !exclude.has(prevUnresolved.id) &&
            !seen.has(prevUnresolved.id)
          ) {
            seen.add(prevUnresolved.id);
            out.push(prevUnresolved);
          }
          break;
        }
        if (!isTaskResolved(sib)) {
          prevUnresolved = sib;
        }
      }
    }
    return out;
  }

  effectiveBlockers(taskId: string): Task[] {
    const t = this.byId.get(taskId);
    if (!t || isTaskResolved(t)) return [];
    const subtree = this.subtreeIds(taskId);
    const out: Task[] = [];
    const seen = new Set<string>();
    const add = (list: Task[]) => {
      for (const b of list) {
        if (seen.has(b.id)) continue;
        seen.add(b.id);
        out.push(b);
      }
    };
    add(this.directBlockersExcluding(taskId, subtree));
    const queue = [taskId];
    const visited = new Set<string>([taskId]);
    while (queue.length > 0) {
      const cur = queue.shift()!;
      for (const ch of this.children(cur)) {
        if (visited.has(ch.id)) continue;
        visited.add(ch.id);
        if (!isTaskResolved(ch)) {
          add(this.directBlockersExcluding(ch.id, subtree));
        }
        queue.push(ch.id);
      }
    }
    return out;
  }

  private isAncestorOrDescendant(a: string, b: string): boolean {
    return this.ancestorIds(a).includes(b) || this.ancestorIds(b).includes(a);
  }

  private wouldCreateCycle(taskId: string, dependsOnId: string): boolean {
    if (taskId === dependsOnId) return true;
    const visited = new Set<string>();
    const queue = [dependsOnId];
    while (queue.length > 0) {
      const cur = queue.shift()!;
      if (cur === taskId) return true;
      if (visited.has(cur)) continue;
      visited.add(cur);
      for (const dep of this.explicitPrereqs.get(cur) ?? []) {
        if (!visited.has(dep.id)) queue.push(dep.id);
      }
      const prev = this.sequentialPredecessor(cur);
      if (prev && !visited.has(prev.id)) queue.push(prev.id);
    }
    return false;
  }

  eligiblePrerequisites(taskId: string): Task[] {
    if (!this.byId.has(taskId)) return [];
    const out: Task[] = [];
    for (const cand of this.byId.values()) {
      if (cand.id === taskId) continue;
      if (this.depEdgeSet.has(`${taskId}:${cand.id}`)) continue;
      if (this.isAncestorOrDescendant(taskId, cand.id)) continue;
      if (this.wouldCreateCycle(taskId, cand.id)) continue;
      out.push(cand);
    }
    out.sort((a, b) => {
      const ra = isTaskResolved(a);
      const rb = isTaskResolved(b);
      if (ra !== rb) return ra ? 1 : -1;
      if (a.title !== b.title) return a.title < b.title ? -1 : 1;
      return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
    });
    return out;
  }

  filterTopLevelForView(nav: string, searchQuery: string, viewTasks: readonly Task[]): Task[] {
    if (viewTasks.length === 0) return [];
    const inView = new Set<string>(viewTasks.map((t) => t.id));
    const isContextualView =
      searchQuery.trim() !== "" || nav === "today" || nav.startsWith("tag:");

    const out: Task[] = [];
    for (const t of viewTasks) {
      if (!t.parent_id) {
        out.push(t);
        continue;
      }
      const parent = this.byId.get(t.parent_id);
      if (!parent) {
        out.push(t);
        continue;
      }
      if (isContextualView) {
        const ancestorInView = this.ancestorIds(t.id).some((id) => inView.has(id));
        if (!ancestorInView) out.push(t);
        continue;
      }
      if (nav === "completed" && !isTaskResolved(parent)) {
        out.push(t);
      }
    }
    return out;
  }
}
