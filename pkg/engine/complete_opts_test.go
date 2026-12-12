package engine

import (
	"path/filepath"
	"testing"
	"time"

	"astraia-todo/pkg/protocol"
)

func TestCompleteTaskWithOptionsAndListExtHelpers(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "engine_opts.db")
	eng, err := Open(dbPath, Options{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer eng.Close()

	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	// 1. UpdateListFields & List.Notes / List.DueDate helpers
	lst, err := eng.CreateList(List{Title: "路线图", Kind: "hybrid"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	if err := eng.UpdateListFields(lst.ID, map[string]any{
		protocol.ExtPrefix + ExtKeyListNotes:   "核心季度目标",
		protocol.ExtPrefix + ExtKeyListDueDate: "2026-12-31",
	}); err != nil {
		t.Fatalf("UpdateListFields: %v", err)
	}
	gotList, err := eng.GetList(lst.ID)
	if err != nil {
		t.Fatalf("GetList: %v", err)
	}
	if gotList.Notes() != "核心季度目标" || gotList.DueDate() != "2026-12-31" {
		t.Fatalf("unexpected list ext helpers: notes=%q due=%q", gotList.Notes(), gotList.DueDate())
	}

	// 2. CompleteTaskWithOptions(CascadeSubtasks: false) leaves subtasks unresolved
	p1, _ := eng.CreateTask(Task{Title: "Parent Only"})
	p1ID := p1.ID
	c1, _ := eng.CreateTask(Task{Title: "Child Stays Todo", ParentID: &p1ID})
	if _, err := eng.CompleteTaskWithOptions(p1.ID, now, CompleteTaskOptions{CascadeSubtasks: false}); err != nil {
		t.Fatalf("CompleteTaskWithOptions non-cascade: %v", err)
	}
	gotP1, _ := eng.GetTask(p1.ID)
	gotC1, _ := eng.GetTask(c1.ID)
	if gotP1.Status != "done" || gotC1.Status != "todo" {
		t.Fatalf("expected parent=done child=todo, got parent=%s child=%s", gotP1.Status, gotC1.Status)
	}

	// 3. CompleteTaskWithOptions(CascadeSubtasks: true) cascades to descendants
	p2, _ := eng.CreateTask(Task{Title: "Parent Cascade"})
	p2ID := p2.ID
	c2, _ := eng.CreateTask(Task{Title: "Child Cascaded", ParentID: &p2ID})
	if _, err := eng.CompleteTaskWithOptions(p2.ID, now, CompleteTaskOptions{CascadeSubtasks: true}); err != nil {
		t.Fatalf("CompleteTaskWithOptions cascade: %v", err)
	}
	gotP2, _ := eng.GetTask(p2.ID)
	gotC2, _ := eng.GetTask(c2.ID)
	if gotP2.Status != "done" || gotC2.Status != "done" {
		t.Fatalf("expected both done, got parent=%s child=%s", gotP2.Status, gotC2.Status)
	}

	// 4. GetAllTaskTagMap returns tags mapped by task ID
	tg, _ := eng.CreateTag(Tag{Name: "核心"})
	if _, err := eng.AddTaskTag(c1.ID, tg.ID); err != nil {
		t.Fatalf("AddTaskTag: %v", err)
	}
	tagMap, err := eng.GetAllTaskTagMap()
	if err != nil {
		t.Fatalf("GetAllTaskTagMap: %v", err)
	}
	if len(tagMap[c1.ID]) != 1 || tagMap[c1.ID][0].Name != "核心" {
		t.Fatalf("unexpected tagMap for c1: %+v", tagMap[c1.ID])
	}
}
