package engine

import (
	"database/sql"
	"fmt"

	"astraia-todo/pkg/protocol"
)

// breakCycles checks any task whose parent_id changed (or all tasks if checkAll)
// for cycles in tasks.parent_id. Whenever a cycle is detected, it deterministically
// breaks the edge whose parent_id clock in sync_clocks has the lexicographically
// smallest HLC (falling back to smallest task_id if clocks are missing).
// Crucially, sync_clocks is NOT modified so LWW remains strictly commutative and idempotent.
func breakCycles(tx *sql.Tx, candidateTaskIDs []string) (int, error) {
	if len(candidateTaskIDs) == 0 {
		return 0, nil
	}

	// Build in-memory parent map for active tasks (and any candidate tasks) so cycle
	// detection handles arbitrary-length cycles cleanly in O(V) without recursive SQL.
	rows, err := tx.Query(`SELECT id, parent_id FROM tasks WHERE deleted = 0 AND parent_id IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	parentOf := make(map[string]string)
	for rows.Next() {
		var id, pid string
		if err := rows.Scan(&id, &pid); err != nil {
			_ = rows.Close()
			return 0, err
		}
		parentOf[id] = pid
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}

	// Also include deleted candidates if parent_id was modified on them, just in case.
	for _, cid := range candidateTaskIDs {
		if _, exists := parentOf[cid]; !exists {
			var pid sql.NullString
			err := tx.QueryRow(`SELECT parent_id FROM tasks WHERE id = ?`, cid).Scan(&pid)
			if err == nil && pid.Valid && pid.String != "" {
				parentOf[cid] = pid.String
			}
		}
	}

	broken := 0
	for _, start := range candidateTaskIDs {
		for {
			cycle := findCycleFrom(start, parentOf)
			if len(cycle) == 0 {
				break
			}
			victim, err := pickEarliestCycleEdge(tx, cycle)
			if err != nil {
				return broken, err
			}
			if _, err := tx.Exec(`UPDATE tasks SET parent_id = NULL WHERE id = ?`, victim); err != nil {
				return broken, err
			}
			delete(parentOf, victim)
			broken++
		}
	}
	return broken, nil
}

func findCycleFrom(start string, parentOf map[string]string) []string {
	visitedIdx := make(map[string]int)
	var path []string
	cur := start
	for cur != "" {
		if idx, seen := visitedIdx[cur]; seen {
			return append([]string(nil), path[idx:]...)
		}
		visitedIdx[cur] = len(path)
		path = append(path, cur)
		next, ok := parentOf[cur]
		if !ok || next == "" {
			return nil
		}
		cur = next
	}
	return nil
}

func pickEarliestCycleEdge(tx *sql.Tx, cycle []string) (string, error) {
	if len(cycle) == 1 {
		return cycle[0], nil
	}
	var bestID string
	var bestHLC string
	for _, id := range cycle {
		var hlc string
		err := tx.QueryRow(
			`SELECT hlc FROM sync_clocks WHERE entity_type = ? AND entity_id = ? AND field = 'parent_id'`,
			protocol.EntityTask, id,
		).Scan(&hlc)
		if err == sql.ErrNoRows {
			hlc = ""
		} else if err != nil {
			return "", fmt.Errorf("query parent_id clock for %s: %w", id, err)
		}
		if bestID == "" || hlc < bestHLC || (hlc == bestHLC && id < bestID) {
			bestID = id
			bestHLC = hlc
		}
	}
	return bestID, nil
}

type depEdge struct {
	id          string
	taskID      string
	dependsOnID string
}

// breakDependencyCycles checks active task_dependencies for directed cycles reachable from
// candidateTaskIDs and deterministically disables the edge in each cycle with the smallest
// sync_clocks HLC (without mutating sync_clocks, preserving LWW commutativity).
func breakDependencyCycles(tx *sql.Tx, candidateTaskIDs []string) (int, error) {
	if len(candidateTaskIDs) == 0 {
		return 0, nil
	}
	rows, err := tx.Query(`SELECT id, task_id, depends_on_id FROM task_dependencies WHERE deleted = 0 ORDER BY id ASC`)
	if err != nil {
		return 0, err
	}
	adj := make(map[string][]depEdge)
	for rows.Next() {
		var e depEdge
		if err := rows.Scan(&e.id, &e.taskID, &e.dependsOnID); err != nil {
			_ = rows.Close()
			return 0, err
		}
		if e.taskID == "" || e.dependsOnID == "" {
			continue
		}
		adj[e.taskID] = append(adj[e.taskID], e)
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}

	broken := 0
	for _, start := range candidateTaskIDs {
		for {
			cycle := findDepCycleFrom(start, adj)
			if len(cycle) == 0 {
				break
			}
			victim, err := pickEarliestDepEdge(tx, cycle)
			if err != nil {
				return broken, err
			}
			if _, err := tx.Exec(`UPDATE task_dependencies SET deleted = 1 WHERE id = ?`, victim.id); err != nil {
				return broken, err
			}
			edges := adj[victim.taskID]
			filtered := edges[:0]
			for _, e := range edges {
				if e.id != victim.id {
					filtered = append(filtered, e)
				}
			}
			adj[victim.taskID] = filtered
			broken++
		}
	}
	return broken, nil
}

func findDepCycleFrom(start string, adj map[string][]depEdge) []depEdge {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	color := map[string]int{}
	var edgeStack []depEdge
	nodePos := map[string]int{}

	var dfs func(u string) []depEdge
	dfs = func(u string) []depEdge {
		color[u] = visiting
		nodePos[u] = len(edgeStack)
		for _, e := range adj[u] {
			v := e.dependsOnID
			if v == u {
				return []depEdge{e}
			}
			if color[v] == visiting {
				pos := nodePos[v]
				cycle := make([]depEdge, 0, len(edgeStack)-pos+1)
				cycle = append(cycle, edgeStack[pos:]...)
				cycle = append(cycle, e)
				return cycle
			}
			if color[v] == unvisited {
				edgeStack = append(edgeStack, e)
				if cyc := dfs(v); len(cyc) > 0 {
					return cyc
				}
				edgeStack = edgeStack[:len(edgeStack)-1]
			}
		}
		delete(nodePos, u)
		color[u] = visited
		return nil
	}
	return dfs(start)
}

func pickEarliestDepEdge(tx *sql.Tx, cycle []depEdge) (depEdge, error) {
	if len(cycle) == 1 {
		return cycle[0], nil
	}
	best := cycle[0]
	bestHLC := ""
	first := true
	for _, e := range cycle {
		var hlc string
		err := tx.QueryRow(
			`SELECT MAX(hlc) FROM sync_clocks WHERE entity_type = ? AND entity_id = ?`,
			protocol.EntityTaskDependency, e.id,
		).Scan(&hlc)
		if err != nil {
			hlc = ""
		}
		if first || hlc < bestHLC || (hlc == bestHLC && e.id < best.id) {
			best = e
			bestHLC = hlc
			first = false
		}
	}
	return best, nil
}
