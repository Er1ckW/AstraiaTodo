package main

import (
	"encoding/json"
	"testing"

	"astraia-todo/pkg/engine"
)

func strPtrTest(s string) *string { return &s }

func TestTaskGraphBlockingEligibilityAndViewFolding(t *testing.T) {
	listWork := "list-work"
	listLife := "list-life"

	parent := engine.Task{
		ID:      "p1",
		ListID:  &listWork,
		Title:   "吃晚饭",
		Status:  "todo",
		SortKey: "a0",
		Ext:     map[string]json.RawMessage{engine.ExtKeySequentialSubtasks: json.RawMessage(`true`)},
	}
	c1 := engine.Task{ID: "c1", ListID: &listWork, ParentID: strPtrTest("p1"), Title: "张嘴", Status: "todo", SortKey: "a0"}
	c2 := engine.Task{ID: "c2", ListID: &listWork, ParentID: strPtrTest("p1"), Title: "吃饭", Status: "todo", SortKey: "a1"}
	c3 := engine.Task{ID: "c3", ListID: &listWork, ParentID: strPtrTest("p1"), Title: "漱口", Status: "todo", SortKey: "a2"}
	other := engine.Task{ID: "o1", ListID: &listWork, Title: "准备餐具", Status: "todo", SortKey: "a2"}
	otherParent := engine.Task{ID: "p2", ListID: &listWork, Title: "年度计划", Status: "todo", SortKey: "a3"}
	lifeParent := engine.Task{ID: "p_life", ListID: &listLife, Title: "跑步", Status: "todo", SortKey: "a4"}
	todaySub := engine.Task{ID: "c_today", ListID: &listWork, ParentID: strPtrTest("p2"), Title: "今天提交材料", Status: "todo", SortKey: "a0", DueDate: strPtrTest("2026-12-14")}

	all := []engine.Task{parent, c1, c2, c3, other, otherParent, lifeParent, todaySub}
	deps := []engine.TaskDependency{
		// Valid same-list top-level dependency: p1 -> o1
		{ID: "p1:o1", TaskID: "p1", DependsOnID: "o1"},
		// Valid same-parent subtask dependency: c3 -> c1
		{ID: "c3:c1", TaskID: "c3", DependsOnID: "c1"},
		// Out-of-scope edge (e.g. concurrent sync): c1 -> o1 MUST be ignored by BuildTaskGraph
		{ID: "c1:o1", TaskID: "c1", DependsOnID: "o1"},
	}

	g := BuildTaskGraph(all, deps)

	// Subtask stats
	done, total := g.SubtaskStats("p1")
	if done != 0 || total != 3 {
		t.Fatalf("expected 0/3 subtasks on p1, got %d/%d", done, total)
	}

	// Sequential + in-scope explicit blockers:
	// - c1 has NO blocker (out-of-scope c1->o1 ignored)
	// - c2 blocked by c1 (sequential)
	// - p1 blocked by o1 (same-list top-level explicit prereq)
	if b := g.EffectiveBlockers("c1"); len(b) != 0 {
		t.Fatalf("expected out-of-scope edge c1->o1 ignored, got blockers %+v", b)
	}
	if b := g.EffectiveBlockers("c2"); len(b) != 1 || b[0].ID != "c1" {
		t.Fatalf("expected c2 blocked by c1, got %+v", b)
	}
	if b := g.EffectiveBlockers("p1"); len(b) != 1 || b[0].ID != "o1" {
		t.Fatalf("expected p1 blocked by same-list top-level o1, got %+v", b)
	}

	// Rule 2: EligiblePrerequisites for top-level o1 (in listWork) must ONLY include
	// same-list top-level tasks that don't form a cycle:
	// - p2 is eligible (same list, top-level, non-cyclic)
	// - p1 excluded (p1->o1 already exists, adding o1->p1 would form a cycle)
	// - p_life excluded (different list)
	// - c1, c2, c3, c_today excluded (subtasks)
	eligO1 := g.EligiblePrerequisites("o1")
	eligO1IDs := map[string]bool{}
	for _, cand := range eligO1 {
		eligO1IDs[cand.ID] = true
	}
	if len(eligO1) != 1 || !eligO1IDs["p2"] {
		t.Fatalf("expected EligiblePrerequisites(o1) = [p2], got %+v", eligO1)
	}

	// Rule 2: EligiblePrerequisites for top-level p1 (in listWork) excludes o1 (existing),
	// subtasks (c1/c2/c3/c_today), and cross-list p_life, leaving only p2.
	eligP1 := g.EligiblePrerequisites("p1")
	if len(eligP1) != 1 || eligP1[0].ID != "p2" {
		t.Fatalf("expected EligiblePrerequisites(p1) = [p2], got %+v", eligP1)
	}

	// Rule 1: EligiblePrerequisites for subtask c3 (under p1) must ONLY include siblings under p1
	// that aren't already explicit prereqs or cycle-forming: c1 is already explicit, c2 is eligible,
	// while p1, o1, p2, p_life, c_today must all be excluded.
	eligC3 := g.EligiblePrerequisites("c3")
	if len(eligC3) != 1 || eligC3[0].ID != "c2" {
		t.Fatalf("expected EligiblePrerequisites(c3) = [c2], got %+v", eligC3)
	}

	// View folding:
	// - In "inbox"/"all", subtasks c1, c2, c3, c_today are folded under their parents -> 4 roots
	allFolded := g.FilterTopLevelForView("all", "", all)
	if len(allFolded) != 4 {
		t.Fatalf("expected 4 top-level roots in all view, got %d: %+v", len(allFolded), allFolded)
	}
	// - In "today", when p1 + c1 are both in Today, c1 folds under p1;
	//   when c_today is in Today while p2 is NOT in Today, c_today surfaces directly!
	todayView := []engine.Task{parent, c1, todaySub}
	todayFolded := g.FilterTopLevelForView("today", "", todayView)
	if len(todayFolded) != 2 || todayFolded[0].ID != "p1" || todayFolded[1].ID != "c_today" {
		t.Fatalf("expected [p1, c_today] in Today view, got %+v", todayFolded)
	}
}
