package main

import (
	"sort"
	"strings"

	"astraia-todo/pkg/engine"
)

// PrereqEntry describes a direct prerequisite of a task for UI display,
// distinguishing explicit DAG edges from parent-imposed sequential ordering.
type PrereqEntry struct {
	Task         engine.Task
	IsSequential bool
	Resolved     bool
}

// TaskGraph is an immutable in-memory projection of all non-deleted tasks and
// explicit task dependencies used for tree rendering, view folding, and lock badges.
type TaskGraph struct {
	ByID               map[string]engine.Task
	ChildrenByParent   map[string][]engine.Task
	ExplicitPrereqs    map[string][]engine.Task
	ExplicitDependents map[string][]engine.Task
	DepEdgeSet         map[string]bool
	TagsByTaskID       map[string][]engine.Tag
}

func isTaskResolved(t engine.Task) bool {
	return t.Deleted || (t.Status != "todo" && t.Status != "doing")
}

func sortTasksStable(items []engine.Task) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].SortKey != items[j].SortKey {
			return items[i].SortKey < items[j].SortKey
		}
		return items[i].ID < items[j].ID
	})
}

// BuildTaskGraph builds a TaskGraph from all non-deleted non-template tasks and dependencies.
func BuildTaskGraph(allTasks []engine.Task, allDeps []engine.TaskDependency) *TaskGraph {
	g := &TaskGraph{
		ByID:               make(map[string]engine.Task, len(allTasks)),
		ChildrenByParent:   make(map[string][]engine.Task),
		ExplicitPrereqs:    make(map[string][]engine.Task),
		ExplicitDependents: make(map[string][]engine.Task),
		DepEdgeSet:         make(map[string]bool, len(allDeps)),
	}
	for _, t := range allTasks {
		if t.Deleted || t.IsTemplate {
			continue
		}
		g.ByID[t.ID] = t
	}
	for _, t := range g.ByID {
		if t.ParentID != nil && *t.ParentID != "" {
			if _, ok := g.ByID[*t.ParentID]; ok {
				g.ChildrenByParent[*t.ParentID] = append(g.ChildrenByParent[*t.ParentID], t)
			}
		}
	}
	for pid := range g.ChildrenByParent {
		sortTasksStable(g.ChildrenByParent[pid])
	}

	for _, d := range allDeps {
		if d.Deleted {
			continue
		}
		task, okT := g.ByID[d.TaskID]
		dep, okD := g.ByID[d.DependsOnID]
		if !okT || !okD || !engine.TasksShareDependencyScope(task, dep) {
			continue
		}
		edgeKey := d.TaskID + ":" + d.DependsOnID
		if g.DepEdgeSet[edgeKey] {
			continue
		}
		g.DepEdgeSet[edgeKey] = true
		g.ExplicitPrereqs[d.TaskID] = append(g.ExplicitPrereqs[d.TaskID], dep)
		g.ExplicitDependents[d.DependsOnID] = append(g.ExplicitDependents[d.DependsOnID], task)
	}
	for id := range g.ExplicitPrereqs {
		sortTasksStable(g.ExplicitPrereqs[id])
	}
	for id := range g.ExplicitDependents {
		sortTasksStable(g.ExplicitDependents[id])
	}
	return g
}

// WithTaskTags attaches preloaded active task-to-tag associations to g.
func (g *TaskGraph) WithTaskTags(m map[string][]engine.Tag) *TaskGraph {
	if g == nil {
		return nil
	}
	g.TagsByTaskID = m
	return g
}

// Tags returns the active tags attached to taskID.
func (g *TaskGraph) Tags(taskID string) []engine.Tag {
	if g == nil || g.TagsByTaskID == nil {
		return nil
	}
	return g.TagsByTaskID[taskID]
}

// HasExtendedMetadata reports whether taskID has any extended fields set
// (due_date, non-empty notes, tags, or nested child subtasks).
func (g *TaskGraph) HasExtendedMetadata(taskID string) bool {
	if g == nil {
		return false
	}
	t, ok := g.ByID[taskID]
	if !ok {
		return false
	}
	if t.DueDate != nil && strings.TrimSpace(*t.DueDate) != "" {
		return true
	}
	if strings.TrimSpace(t.Notes) != "" {
		return true
	}
	if len(g.Tags(taskID)) > 0 {
		return true
	}
	if len(g.ChildrenByParent[taskID]) > 0 {
		return true
	}
	return false
}

// AncestorChain returns ancestors of taskID ordered from root-most down to immediate parent.
func (g *TaskGraph) AncestorChain(taskID string) []engine.Task {
	ids := g.AncestorIDs(taskID)
	if len(ids) == 0 {
		return nil
	}
	out := make([]engine.Task, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		if t, ok := g.ByID[ids[i]]; ok {
			out = append(out, t)
		}
	}
	return out
}

// UnfinishedDescendantCount returns the number of unresolved descendants under taskID.
func (g *TaskGraph) UnfinishedDescendantCount(taskID string) int {
	done, total := g.SubtaskStats(taskID)
	if total <= done {
		return 0
	}
	return total - done
}

// HasMatchedDescendant reports whether any non-deleted descendant of taskID is present in matched.
func (g *TaskGraph) HasMatchedDescendant(taskID string, matched map[string]bool) bool {
	if g == nil || len(matched) == 0 {
		return false
	}
	seen := map[string]bool{taskID: true}
	queue := []string{taskID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range g.ChildrenByParent[cur] {
			if seen[ch.ID] {
				continue
			}
			if matched[ch.ID] {
				return true
			}
			seen[ch.ID] = true
			queue = append(queue, ch.ID)
		}
	}
	return false
}

// MatchedBranchChildren returns direct children of parentID that are either in matched themselves
// or have a descendant in matched (for Rule 2 contextual smart folding).
func (g *TaskGraph) MatchedBranchChildren(parentID string, matched map[string]bool) []engine.Task {
	if g == nil || len(matched) == 0 {
		return nil
	}
	var out []engine.Task
	for _, ch := range g.ChildrenByParent[parentID] {
		if matched[ch.ID] || g.HasMatchedDescendant(ch.ID, matched) {
			out = append(out, ch)
		}
	}
	return out
}

// ListTaskStats returns (done, total) counts of non-deleted tasks belonging to listID
// (directly via list_id or indirectly via their root ancestor's list_id).
func (g *TaskGraph) ListTaskStats(listID string) (done, total int) {
	if g == nil || listID == "" {
		return 0, 0
	}
	for _, t := range g.ByID {
		belongs := t.ListID != nil && *t.ListID == listID
		if !belongs && t.ParentID != nil && *t.ParentID != "" {
			if chain := g.AncestorChain(t.ID); len(chain) > 0 && chain[0].ListID != nil && *chain[0].ListID == listID {
				belongs = true
			}
		}
		if belongs {
			total++
			if isTaskResolved(t) {
				done++
			}
		}
	}
	return done, total
}

// Children returns the direct non-deleted subtasks of parentID in sort_key order.
func (g *TaskGraph) Children(parentID string) []engine.Task {
	if g == nil {
		return nil
	}
	return g.ChildrenByParent[parentID]
}

// Parent returns the parent task of taskID if it exists and is non-deleted.
func (g *TaskGraph) Parent(taskID string) (*engine.Task, bool) {
	if g == nil {
		return nil, false
	}
	t, ok := g.ByID[taskID]
	if !ok || t.ParentID == nil || *t.ParentID == "" {
		return nil, false
	}
	p, ok := g.ByID[*t.ParentID]
	if !ok {
		return nil, false
	}
	cp := p
	return &cp, true
}

// AncestorIDs returns the ancestor IDs of taskID from immediate parent up to root.
func (g *TaskGraph) AncestorIDs(taskID string) []string {
	if g == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{taskID: true}
	cur := taskID
	for {
		t, ok := g.ByID[cur]
		if !ok || t.ParentID == nil || *t.ParentID == "" {
			break
		}
		pid := *t.ParentID
		if seen[pid] {
			break
		}
		if _, ok := g.ByID[pid]; !ok {
			break
		}
		seen[pid] = true
		out = append(out, pid)
		cur = pid
	}
	return out
}

// SubtreeIDs returns the set of taskID and all its non-deleted descendants.
func (g *TaskGraph) SubtreeIDs(rootID string) map[string]bool {
	set := map[string]bool{rootID: true}
	if g == nil {
		return set
	}
	queue := []string{rootID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range g.ChildrenByParent[cur] {
			if set[ch.ID] {
				continue
			}
			set[ch.ID] = true
			queue = append(queue, ch.ID)
		}
	}
	return set
}

// SubtaskStats returns recursive (done, total) counts of all descendants under taskID.
func (g *TaskGraph) SubtaskStats(taskID string) (done, total int) {
	if g == nil {
		return 0, 0
	}
	seen := map[string]bool{taskID: true}
	queue := []string{taskID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range g.ChildrenByParent[cur] {
			if seen[ch.ID] {
				continue
			}
			seen[ch.ID] = true
			total++
			if isTaskResolved(ch) {
				done++
			}
			queue = append(queue, ch.ID)
		}
	}
	return done, total
}

// SequentialPredecessor returns the immediate preceding sibling when taskID's parent
// has SequentialSubtasks() enabled.
func (g *TaskGraph) SequentialPredecessor(taskID string) (*engine.Task, bool) {
	if g == nil {
		return nil, false
	}
	parent, ok := g.Parent(taskID)
	if !ok || !parent.SequentialSubtasks() {
		return nil, false
	}
	siblings := g.ChildrenByParent[parent.ID]
	for i := range siblings {
		if siblings[i].ID == taskID {
			if i == 0 {
				return nil, false
			}
			cp := siblings[i-1]
			return &cp, true
		}
	}
	return nil, false
}

// SequentialSuccessor returns the immediate following sibling when taskID's parent
// has SequentialSubtasks() enabled.
func (g *TaskGraph) SequentialSuccessor(taskID string) (*engine.Task, bool) {
	if g == nil {
		return nil, false
	}
	parent, ok := g.Parent(taskID)
	if !ok || !parent.SequentialSubtasks() {
		return nil, false
	}
	siblings := g.ChildrenByParent[parent.ID]
	for i := range siblings {
		if siblings[i].ID == taskID {
			if i+1 >= len(siblings) {
				return nil, false
			}
			cp := siblings[i+1]
			return &cp, true
		}
	}
	return nil, false
}

// DirectPrereqEntries returns all direct prerequisites of taskID (explicit + sequential
// predecessor), including already-completed ones, for clean inspector display.
func (g *TaskGraph) DirectPrereqEntries(taskID string) []PrereqEntry {
	if g == nil {
		return nil
	}
	var out []PrereqEntry
	seen := map[string]bool{}
	for _, dep := range g.ExplicitPrereqs[taskID] {
		seen[dep.ID] = true
		out = append(out, PrereqEntry{
			Task:         dep,
			IsSequential: false,
			Resolved:     isTaskResolved(dep),
		})
	}
	if prev, ok := g.SequentialPredecessor(taskID); ok && !seen[prev.ID] {
		out = append(out, PrereqEntry{
			Task:         *prev,
			IsSequential: true,
			Resolved:     isTaskResolved(*prev),
		})
	}
	return out
}

// DirectDependents returns tasks that directly wait on taskID (explicit + sequential successor).
func (g *TaskGraph) DirectDependents(taskID string) []PrereqEntry {
	if g == nil {
		return nil
	}
	var out []PrereqEntry
	seen := map[string]bool{}
	for _, dep := range g.ExplicitDependents[taskID] {
		seen[dep.ID] = true
		out = append(out, PrereqEntry{
			Task:         dep,
			IsSequential: false,
			Resolved:     isTaskResolved(dep),
		})
	}
	if next, ok := g.SequentialSuccessor(taskID); ok && !seen[next.ID] {
		out = append(out, PrereqEntry{
			Task:         *next,
			IsSequential: true,
			Resolved:     isTaskResolved(*next),
		})
	}
	return out
}

func (g *TaskGraph) directBlockersExcluding(taskID string, exclude map[string]bool) []engine.Task {
	var out []engine.Task
	seen := map[string]bool{}
	for _, dep := range g.ExplicitPrereqs[taskID] {
		if exclude[dep.ID] || seen[dep.ID] || isTaskResolved(dep) {
			continue
		}
		seen[dep.ID] = true
		out = append(out, dep)
	}
	if parent, ok := g.Parent(taskID); ok && parent.SequentialSubtasks() {
		siblings := g.ChildrenByParent[parent.ID]
		var prevUnresolved *engine.Task
		for i := range siblings {
			if siblings[i].ID == taskID {
				if prevUnresolved != nil && !exclude[prevUnresolved.ID] && !seen[prevUnresolved.ID] {
					seen[prevUnresolved.ID] = true
					out = append(out, *prevUnresolved)
				}
				break
			}
			if !isTaskResolved(siblings[i]) {
				cp := siblings[i]
				prevUnresolved = &cp
			}
		}
	}
	return out
}

// EffectiveBlockers matches engine.CompleteTask's blocking rules:
// unresolved explicit/sequential prerequisites of taskID OR of any unfinished descendant
// that lie outside taskID's own subtree.
func (g *TaskGraph) EffectiveBlockers(taskID string) []engine.Task {
	if g == nil {
		return nil
	}
	t, ok := g.ByID[taskID]
	if !ok || isTaskResolved(t) {
		return nil
	}
	subtree := g.SubtreeIDs(taskID)
	var out []engine.Task
	seen := map[string]bool{}
	add := func(list []engine.Task) {
		for _, b := range list {
			if seen[b.ID] {
				continue
			}
			seen[b.ID] = true
			out = append(out, b)
		}
	}
	// Check task itself first, then unfinished descendants in tree order.
	add(g.directBlockersExcluding(taskID, subtree))
	queue := []string{taskID}
	visited := map[string]bool{taskID: true}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range g.ChildrenByParent[cur] {
			if visited[ch.ID] {
				continue
			}
			visited[ch.ID] = true
			if !isTaskResolved(ch) {
				add(g.directBlockersExcluding(ch.ID, subtree))
			}
			queue = append(queue, ch.ID)
		}
	}
	return out
}

// isAncestorOrDescendant checks whether a and b are in the same parent-child lineage.
func (g *TaskGraph) isAncestorOrDescendant(a, b string) bool {
	for _, anc := range g.AncestorIDs(a) {
		if anc == b {
			return true
		}
	}
	for _, anc := range g.AncestorIDs(b) {
		if anc == a {
			return true
		}
	}
	return false
}

// wouldCreateCycle checks if adding taskID -> dependsOnID creates a cycle in the combined
// (explicit + sequential) dependency graph.
func (g *TaskGraph) wouldCreateCycle(taskID, dependsOnID string) bool {
	if taskID == dependsOnID {
		return true
	}
	visited := map[string]bool{}
	queue := []string{dependsOnID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == taskID {
			return true
		}
		if visited[cur] {
			continue
		}
		visited[cur] = true
		for _, dep := range g.ExplicitPrereqs[cur] {
			if !visited[dep.ID] {
				queue = append(queue, dep.ID)
			}
		}
		if prev, ok := g.SequentialPredecessor(cur); ok && !visited[prev.ID] {
			queue = append(queue, prev.ID)
		}
	}
	return false
}

// EligiblePrerequisites returns non-deleted tasks that can validly be added as an
// explicit prerequisite of taskID:
//  1. Subtasks may only depend on other direct subtasks under the same parent_id.
//  2. Top-level tasks may only depend on other top-level tasks in the same list/project (or Inbox).
//
// Also excludes self, existing explicit prereqs, ancestors/descendants, and anything that would form a cycle.
func (g *TaskGraph) EligiblePrerequisites(taskID string) []engine.Task {
	if g == nil {
		return nil
	}
	task, ok := g.ByID[taskID]
	if !ok {
		return nil
	}
	var out []engine.Task
	for _, cand := range g.ByID {
		if cand.ID == taskID {
			continue
		}
		if !engine.TasksShareDependencyScope(task, cand) {
			continue
		}
		if g.DepEdgeSet[taskID+":"+cand.ID] {
			continue
		}
		if g.isAncestorOrDescendant(taskID, cand.ID) {
			continue
		}
		if g.wouldCreateCycle(taskID, cand.ID) {
			continue
		}
		out = append(out, cand)
	}
	sort.Slice(out, func(i, j int) bool {
		ri := isTaskResolved(out[i])
		rj := isTaskResolved(out[j])
		if ri != rj {
			return !ri // active candidates first
		}
		if out[i].Title != out[j].Title {
			return out[i].Title < out[j].Title
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// FilterTopLevelForView folds subtasks under their parent in middle-pane task lists:
// - In Inbox / List / All / Completed views, subtasks whose non-deleted parent exists
//   are hidden from top-level rows (they appear inside their parent's inline expanded card).
// - In Today / Search / Tag views, a subtask is folded only if one of its ancestors is also
//   present in viewTasks; otherwise it surfaces directly with a parent context badge.
func (g *TaskGraph) FilterTopLevelForView(nav, searchQuery string, viewTasks []engine.Task) []engine.Task {
	if g == nil || len(viewTasks) == 0 {
		return viewTasks
	}
	inView := make(map[string]bool, len(viewTasks))
	for _, t := range viewTasks {
		inView[t.ID] = true
	}

	isContextualView := strings.TrimSpace(searchQuery) != "" || nav == "today" || strings.HasPrefix(nav, "tag:")

	out := make([]engine.Task, 0, len(viewTasks))
	for _, t := range viewTasks {
		if t.ParentID == nil || *t.ParentID == "" {
			out = append(out, t)
			continue
		}
		// If parent does not exist in non-deleted graph (orphan), show it at top level.
		parent, hasParent := g.ByID[*t.ParentID]
		if !hasParent {
			out = append(out, t)
			continue
		}
		if isContextualView {
			// Fold only if any ancestor is already in the current view slice.
			ancestorInView := false
			for _, ancID := range g.AncestorIDs(t.ID) {
				if inView[ancID] {
					ancestorInView = true
					break
				}
			}
			if !ancestorInView {
				out = append(out, t)
			}
			continue
		}
		// In Completed view, keep a completed subtask visible if its parent is still active
		// (so the user can still find recently completed subtasks whose parent isn't done yet).
		if nav == "completed" && !isTaskResolved(parent) {
			out = append(out, t)
			continue
		}
		// Otherwise fold subtask under its parent.
	}
	return out
}
