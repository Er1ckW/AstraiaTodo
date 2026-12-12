use std::collections::HashMap;

use astraia_protocol::{ENTITY_TASK, ENTITY_TASK_DEPENDENCY};
use rusqlite::{params, OptionalExtension, Transaction};

use crate::error::Result;

/// Checks tasks whose `parent_id` changed for cycles in `tasks.parent_id`.
/// Deterministically breaks each cycle by clearing `parent_id = NULL` for the
/// edge with the lexicographically smallest HLC in `sync_clocks`.
/// Crucially, `sync_clocks` is NOT modified so LWW remains commutative and idempotent.
pub fn break_cycles(tx: &Transaction<'_>, candidate_task_ids: &[String]) -> Result<usize> {
    if candidate_task_ids.is_empty() {
        return Ok(0);
    }

    let mut parent_of: HashMap<String, String> = HashMap::new();
    {
        let mut stmt = tx.prepare(
            "SELECT id, parent_id FROM tasks WHERE deleted = 0 AND parent_id IS NOT NULL",
        )?;
        let rows = stmt.query_map([], |r| {
            let id: String = r.get(0)?;
            let pid: String = r.get(1)?;
            Ok((id, pid))
        })?;
        for row in rows {
            let (id, pid) = row?;
            parent_of.insert(id, pid);
        }
    }

    for cid in candidate_task_ids {
        if !parent_of.contains_key(cid) {
            let pid: Option<Option<String>> = tx
                .query_row(
                    "SELECT parent_id FROM tasks WHERE id = ?1",
                    params![cid],
                    |r| r.get(0),
                )
                .optional()?;
            if let Some(Some(p)) = pid {
                if !p.is_empty() {
                    parent_of.insert(cid.clone(), p);
                }
            }
        }
    }

    let mut broken = 0usize;
    for start in candidate_task_ids {
        loop {
            let cycle = find_cycle_from(start, &parent_of);
            if cycle.is_empty() {
                break;
            }
            let victim = pick_earliest_cycle_edge(tx, &cycle)?;
            tx.execute(
                "UPDATE tasks SET parent_id = NULL WHERE id = ?1",
                params![victim],
            )?;
            parent_of.remove(&victim);
            broken += 1;
        }
    }

    Ok(broken)
}

fn find_cycle_from(start: &str, parent_of: &HashMap<String, String>) -> Vec<String> {
    let mut visited_idx: HashMap<String, usize> = HashMap::new();
    let mut path: Vec<String> = Vec::new();
    let mut cur = start.to_owned();
    while !cur.is_empty() {
        if let Some(&idx) = visited_idx.get(&cur) {
            return path[idx..].to_vec();
        }
        visited_idx.insert(cur.clone(), path.len());
        path.push(cur.clone());
        match parent_of.get(&cur) {
            Some(next) if !next.is_empty() => cur = next.clone(),
            _ => return Vec::new(),
        }
    }
    Vec::new()
}

fn pick_earliest_cycle_edge(tx: &Transaction<'_>, cycle: &[String]) -> Result<String> {
    if cycle.len() == 1 {
        return Ok(cycle[0].clone());
    }
    let mut best_id = String::new();
    let mut best_hlc = String::new();
    for id in cycle {
        let hlc: String = tx
            .query_row(
                "SELECT hlc FROM sync_clocks WHERE entity_type = ?1 AND entity_id = ?2 AND field = 'parent_id'",
                params![ENTITY_TASK, id],
                |r| r.get(0),
            )
            .optional()?
            .unwrap_or_default();
        if best_id.is_empty() || hlc < best_hlc || (hlc == best_hlc && *id < best_id) {
            best_id = id.clone();
            best_hlc = hlc;
        }
    }
    Ok(best_id)
}

#[derive(Debug, Clone)]
struct DepEdge {
    id: String,
    task_id: String,
    depends_on_id: String,
}

/// Checks active `task_dependencies` for directed cycles reachable from `candidate_task_ids`
/// and deterministically sets `deleted = 1` on the cycle edge with the smallest HLC
/// (without modifying `sync_clocks`).
pub fn break_dependency_cycles(
    tx: &Transaction<'_>,
    candidate_task_ids: &[String],
) -> Result<usize> {
    if candidate_task_ids.is_empty() {
        return Ok(0);
    }

    let mut adj: HashMap<String, Vec<DepEdge>> = HashMap::new();
    {
        let mut stmt = tx.prepare(
            "SELECT id, task_id, depends_on_id FROM task_dependencies WHERE deleted = 0 ORDER BY id ASC",
        )?;
        let rows = stmt.query_map([], |r| {
            Ok(DepEdge {
                id: r.get(0)?,
                task_id: r.get(1)?,
                depends_on_id: r.get(2)?,
            })
        })?;
        for row in rows {
            let edge = row?;
            if edge.task_id.is_empty() || edge.depends_on_id.is_empty() {
                continue;
            }
            adj.entry(edge.task_id.clone()).or_default().push(edge);
        }
    }

    let mut broken = 0usize;
    for start in candidate_task_ids {
        loop {
            let cycle = find_dep_cycle_from(start, &adj);
            if cycle.is_empty() {
                break;
            }
            let victim = pick_earliest_dep_edge(tx, &cycle)?;
            tx.execute(
                "UPDATE task_dependencies SET deleted = 1 WHERE id = ?1",
                params![victim.id],
            )?;
            if let Some(edges) = adj.get_mut(&victim.task_id) {
                edges.retain(|e| e.id != victim.id);
            }
            broken += 1;
        }
    }

    Ok(broken)
}

fn find_dep_cycle_from(start: &str, adj: &HashMap<String, Vec<DepEdge>>) -> Vec<DepEdge> {
    #[derive(Clone, Copy, PartialEq, Eq)]
    enum Color {
        Visiting,
        Visited,
    }

    let mut color: HashMap<String, Color> = HashMap::new();
    let mut edge_stack: Vec<DepEdge> = Vec::new();
    let mut node_pos: HashMap<String, usize> = HashMap::new();

    fn dfs(
        u: &str,
        adj: &HashMap<String, Vec<DepEdge>>,
        color: &mut HashMap<String, Color>,
        edge_stack: &mut Vec<DepEdge>,
        node_pos: &mut HashMap<String, usize>,
    ) -> Vec<DepEdge> {
        color.insert(u.to_owned(), Color::Visiting);
        node_pos.insert(u.to_owned(), edge_stack.len());

        if let Some(neighbors) = adj.get(u) {
            for e in neighbors {
                let v = &e.depends_on_id;
                if v == u {
                    return vec![e.clone()];
                }
                match color.get(v).copied() {
                    Some(Color::Visiting) => {
                        let pos = node_pos[v];
                        let mut cycle = edge_stack[pos..].to_vec();
                        cycle.push(e.clone());
                        return cycle;
                    }
                    None => {
                        edge_stack.push(e.clone());
                        let cyc = dfs(v, adj, color, edge_stack, node_pos);
                        if !cyc.is_empty() {
                            return cyc;
                        }
                        edge_stack.pop();
                    }
                    Some(Color::Visited) => {}
                }
            }
        }

        node_pos.remove(u);
        color.insert(u.to_owned(), Color::Visited);
        Vec::new()
    }

    dfs(start, adj, &mut color, &mut edge_stack, &mut node_pos)
}

fn pick_earliest_dep_edge(tx: &Transaction<'_>, cycle: &[DepEdge]) -> Result<DepEdge> {
    if cycle.len() == 1 {
        return Ok(cycle[0].clone());
    }
    let mut best = cycle[0].clone();
    let mut best_hlc = String::new();
    let mut first = true;
    for e in cycle {
        let hlc: Option<Option<String>> = tx
            .query_row(
                "SELECT MAX(hlc) FROM sync_clocks WHERE entity_type = ?1 AND entity_id = ?2",
                params![ENTITY_TASK_DEPENDENCY, e.id],
                |r| r.get(0),
            )
            .optional()?;
        let hlc = hlc.flatten().unwrap_or_default();
        if first || hlc < best_hlc || (hlc == best_hlc && e.id < best.id) {
            best = e.clone();
            best_hlc = hlc;
            first = false;
        }
    }
    Ok(best)
}
