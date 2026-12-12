package main

import (
	"encoding/json"
	"testing"

	"astraia-todo/pkg/engine"
)

func strPtrTest(s string) *string { return &s }

func TestTaskGraphBlockingEligibilityAndViewFolding(t *testing.T) {
	parent := engine.Task{
		ID:      "p1",
		Title:   "吃晚饭",
		Status:  "todo",
		SortKey: "a0",
		Ext:     map[string]json.RawMessage{engine.ExtKeySequentialSubtasks: json.RawMessage(`true`)},
	}
	c1 := engine.Task{ID: "c1", ParentID: strPtrTest("p1"), Title: "张嘴", Status: "todo", SortKey: "a0"}
	c2 := engine.Task{ID: "c2", ParentID: strPtrTest("p1"), Title: "吃饭", Status: "todo", SortKey: "a1"}
	other := engine.Task{ID: "o1", Title: "准备餐具", Status: "todo", SortKey: "a2"}
	otherParent := engine.Task{ID: "p2", Title: "年度计划", Status: "todo", SortKey: "a3"}
	todaySub := engine.Task{ID: "c_today", ParentID: strPtrTest("p2"), Title: "今天提交材料", Status: "todo", SortKey: "a0", DueDate: strPtrTest("2026-12-14")}

	all := []engine.Task{parent, c1, c2, other, otherParent, todaySub}
	deps := []engine.TaskDependency{
		{ID: "c1:o1", TaskID: "c1", DependsOnID: "o1"},
	}

	g := BuildTaskGraph(all, deps)

	// Subtask stats
	done, total := g.SubtaskStats("p1")
	if done != 0 || total != 2 {
		t.Fatalf("expected 0/2 subtasks on p1, got %d/%d", done, total)
	}

	// Sequential + explicit blockers:
	// - c1 blocked by o1
	// - c2 blocked by c1 (sequential)
	// - p1 blocked by o1 (external blocker on unfinished child c1, while internal c1->c2 doesn't block p1)
	if b := g.EffectiveBlockers("c1"); len(b) != 1 || b[0].ID != "o1" {
		t.Fatalf("expected c1 blocked by o1, got %+v", b)
	}
	if b := g.EffectiveBlockers("c2"); len(b) != 1 || b[0].ID != "c1" {
		t.Fatalf("expected c2 blocked by c1, got %+v", b)
	}
	if b := g.EffectiveBlockers("p1"); len(b) != 1 || b[0].ID != "o1" {
		t.Fatalf("expected p1 blocked by external blocker o1, got %+v", b)
	}

	// EligiblePrerequisites for o1 must exclude self, c1/c2 (would create cycle via c1->o1 and c2->c1->o1)
	eligO1 := g.EligiblePrerequisites("o1")
	eligIDs := map[string]bool{}
	for _, cand := range eligO1 {
		eligIDs[cand.ID] = true
	}
	if eligIDs["o1"] || eligIDs["c1"] || eligIDs["c2"] {
		t.Fatalf("expected cycle-forming candidates excluded for o1, got %+v", eligO1)
	}
	if !eligIDs["p2"] {
		t.Fatalf("expected independent task p2 eligible for o1, got %+v", eligO1)
	}

	// EligiblePrerequisites for p1 must exclude descendants c1, c2
	eligP1 := g.EligiblePrerequisites("p1")
	for _, cand := range eligP1 {
		if cand.ID == "p1" || cand.ID == "c1" || cand.ID == "c2" {
			t.Fatalf("unexpected ancestor/descendant candidate %s in EligiblePrerequisites(p1)", cand.ID)
		}
	}

	// View folding:
	// - In "inbox"/"all", subtasks c1, c2, c_today are folded under their parents
	allFolded := g.FilterTopLevelForView("all", "", all)
	if len(allFolded) != 3 {
		t.Fatalf("expected 3 top-level roots in all view, got %d: %+v", len(allFolded), allFolded)
	}
	// - In "today", when p1 + c1 are both in Today, c1 folds under p1;
	//   when c_today is in Today while p2 is NOT in Today, c_today surfaces directly!
	todayView := []engine.Task{parent, c1, todaySub}
	todayFolded := g.FilterTopLevelForView("today", "", todayView)
	if len(todayFolded) != 2 || todayFolded[0].ID != "p1" || todayFolded[1].ID != "c_today" {
		t.Fatalf("expected [p1, c_today] in Today view, got %+v", todayFolded)
	}
}
