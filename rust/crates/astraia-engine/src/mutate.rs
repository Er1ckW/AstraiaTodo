use std::collections::{HashMap, HashSet, VecDeque};

use astraia_protocol::{
    initial_key, key_between, new_entity_id, recurring_task_instance_id, task_dependency_id,
    task_tag_id, validate_ext_field, ENTITY_ATTACHMENT, ENTITY_CALENDAR_SUBSCRIPTION,
    ENTITY_EVENT, ENTITY_LIST, ENTITY_TAG, ENTITY_TASK, ENTITY_TASK_DEPENDENCY, ENTITY_TASK_TAG,
    ENTITY_TIME_BLOCK, EXT_PREFIX, FIELD_DELETED,
};
use chrono::{DateTime, SecondsFormat, Utc};
use rusqlite::{params, OptionalExtension, Transaction};
use serde_json::{Map, Value};

use crate::dag::break_cycles;
use crate::error::{BlockedError, EngineError, Result};
use crate::fields::write_field_to_storage;
use crate::models::{
    Attachment, CalendarSubscription, Event, ExtMap, List, RecurrencePolicy, Tag, Task,
    TaskDependency, TaskTag, TimeBlock, EXT_KEY_RECURRENCE, EXT_KEY_SEQUENTIAL_SUBTASKS,
};
use crate::query::{get_task_tx, scan_event, scan_task, EVENT_SELECT_COLS, TASK_SELECT_COLS};
use crate::rrule_util::{next_occurrence_key, next_task_occurrence};
use crate::workday::{
    first_task_occurrence_with_policy, load_workday_calendar_tx, next_task_occurrence_with_policy,
};
use crate::{Engine, EngineContext};

#[derive(Debug, Clone)]
pub(crate) struct LocalFieldChange {
    pub entity_type: String,
    pub entity_id: String,
    pub field: String,
    pub value: Value,
}

impl LocalFieldChange {
    pub fn new(
        entity_type: impl Into<String>,
        entity_id: impl Into<String>,
        field: impl Into<String>,
        value: Value,
    ) -> Self {
        Self {
            entity_type: entity_type.into(),
            entity_id: entity_id.into(),
            field: field.into(),
            value,
        }
    }
}

impl EngineContext {
    pub(crate) fn apply_local_field_changes(
        &self,
        tx: &Transaction<'_>,
        specs: &[LocalFieldChange],
    ) -> Result<()> {
        if specs.is_empty() {
            return Ok(());
        }
        let now = (self.now_fn)();
        let mut last_hlc = String::new();
        let mut parent_changed_ids = Vec::new();

        for s in specs {
            let hlc = self.clock.tick(now)?;
            let hlc_str = hlc.to_string();
            last_hlc = hlc_str.clone();

            write_field_to_storage(
                tx,
                &s.entity_type,
                &s.entity_id,
                &s.field,
                &s.value,
                false,
            )?;

            if s.entity_type == ENTITY_TASK && s.field == "parent_id" {
                parent_changed_ids.push(s.entity_id.clone());
            }

            tx.execute(
                "INSERT INTO sync_clocks (entity_type, entity_id, field, hlc)
                 VALUES (?1, ?2, ?3, ?4)
                 ON CONFLICT(entity_type, entity_id, field) DO UPDATE SET hlc = excluded.hlc",
                params![s.entity_type, s.entity_id, s.field, hlc_str],
            )?;

            let val_str = serde_json::to_string(&s.value)?;
            let existing_seq: Option<i64> = tx
                .query_row(
                    "SELECT local_seq FROM pending_deltas
                     WHERE batch_id IS NULL AND entity_type = ?1 AND entity_id = ?2 AND field = ?3
                     ORDER BY local_seq DESC LIMIT 1",
                    params![s.entity_type, s.entity_id, s.field],
                    |r| r.get(0),
                )
                .optional()?;

            if let Some(seq) = existing_seq {
                tx.execute(
                    "UPDATE pending_deltas SET value_json = ?1, hlc = ?2 WHERE local_seq = ?3",
                    params![val_str, hlc_str, seq],
                )?;
            } else {
                tx.execute(
                    "INSERT INTO pending_deltas (entity_type, entity_id, field, value_json, hlc)
                     VALUES (?1, ?2, ?3, ?4, ?5)",
                    params![s.entity_type, s.entity_id, s.field, val_str, hlc_str],
                )?;
            }
        }

        if !parent_changed_ids.is_empty() {
            break_cycles(tx, &parent_changed_ids)?;
        }

        if !last_hlc.is_empty() {
            tx.execute(
                "UPDATE sync_state SET last_hlc = ?1 WHERE singleton_id = 1",
                params![last_hlc],
            )?;
        }
        Ok(())
    }
}

fn with_recurrence_policy_ext(
    ext: Option<&ExtMap>,
    pol: Option<&RecurrencePolicy>,
) -> Option<ExtMap> {
    let mut out = ext.cloned().unwrap_or_default();
    match pol {
        None => {
            out.remove(EXT_KEY_RECURRENCE);
            if out.is_empty() {
                None
            } else {
                Some(out)
            }
        }
        Some(p) => {
            if let Ok(val) = serde_json::to_value(p) {
                out.insert(EXT_KEY_RECURRENCE.to_owned(), val);
            }
            Some(out)
        }
    }
}

fn task_field_changes(t: &Task) -> Vec<LocalFieldChange> {
    let mut changes = vec![
        LocalFieldChange::new(ENTITY_TASK, &t.id, "title", Value::String(t.title.clone())),
        LocalFieldChange::new(ENTITY_TASK, &t.id, "notes", Value::String(t.notes.clone())),
        LocalFieldChange::new(ENTITY_TASK, &t.id, "status", Value::String(t.status.clone())),
        LocalFieldChange::new(
            ENTITY_TASK,
            &t.id,
            "priority",
            Value::Number((t.priority as i64).into()),
        ),
        LocalFieldChange::new(ENTITY_TASK, &t.id, "sort_key", Value::String(t.sort_key.clone())),
        LocalFieldChange::new(ENTITY_TASK, &t.id, "is_template", Value::Bool(t.is_template)),
        LocalFieldChange::new(ENTITY_TASK, &t.id, FIELD_DELETED, Value::Bool(false)),
    ];
    if let Some(ref v) = t.list_id {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "list_id", Value::String(v.clone())));
    }
    if let Some(ref v) = t.parent_id {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "parent_id", Value::String(v.clone())));
    }
    if let Some(ref v) = t.start_date {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "start_date", Value::String(v.clone())));
    }
    if let Some(ref v) = t.due_date {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "due_date", Value::String(v.clone())));
    }
    if let Some(ref v) = t.due_time {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "due_time", Value::String(v.clone())));
    }
    if let Some(ref v) = t.timezone {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "timezone", Value::String(v.clone())));
    }
    if let Some(ref v) = t.series_id {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "series_id", Value::String(v.clone())));
    }
    if let Some(ref v) = t.occurrence_key {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "occurrence_key", Value::String(v.clone())));
    }
    if let Some(ref v) = t.rrule {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "rrule", Value::String(v.clone())));
    }
    if let Some(ref v) = t.rrule_mode {
        changes.push(LocalFieldChange::new(ENTITY_TASK, &t.id, "rrule_mode", Value::String(v.clone())));
    }
    if let Some(ref ext) = t.ext {
        for (k, v) in ext {
            changes.push(LocalFieldChange::new(
                ENTITY_TASK,
                &t.id,
                format!("{EXT_PREFIX}{k}"),
                v.clone(),
            ));
        }
    }
    changes
}

fn is_task_unresolved(t: &Task) -> bool {
    !t.deleted && (t.status == "todo" || t.status == "doing")
}

fn collect_subtree_tx(tx: &Transaction<'_>, root_id: &str) -> Result<Vec<Task>> {
    let root = get_task_tx(tx, root_id)?;
    let mut children_of: HashMap<String, Vec<Task>> = HashMap::new();
    {
        let mut stmt = tx.prepare(&format!(
            "SELECT {TASK_SELECT_COLS} FROM tasks WHERE deleted = 0 AND is_template = 0 ORDER BY sort_key ASC, id ASC"
        ))?;
        let rows = stmt.query_map([], scan_task)?;
        for row in rows {
            let t = row?;
            if let Some(ref pid) = t.parent_id {
                if !pid.is_empty() {
                    children_of.entry(pid.clone()).or_default().push(t);
                }
            }
        }
    }

    let mut out = vec![root.clone()];
    let mut seen = HashSet::new();
    seen.insert(root.id.clone());
    let mut queue = VecDeque::new();
    queue.push_back(root.id);

    while let Some(cur) = queue.pop_front() {
        if let Some(kids) = children_of.get(&cur) {
            for ch in kids {
                if seen.insert(ch.id.clone()) {
                    queue.push_back(ch.id.clone());
                    out.push(ch.clone());
                }
            }
        }
    }
    Ok(out)
}

pub(crate) fn effective_blockers_tx(
    tx: &Transaction<'_>,
    task_id: &str,
    exclude_set: Option<&HashSet<String>>,
) -> Result<Vec<Task>> {
    let t = get_task_tx(tx, task_id)?;
    let mut blockers = Vec::new();
    let mut seen = HashSet::new();

    // 1. Explicit task_dependencies
    {
        let mut stmt = tx.prepare(
            "SELECT t.id, t.list_id, t.parent_id, t.title, t.notes, t.status, t.priority, t.sort_key,
                    t.start_date, t.due_date, t.due_time, t.timezone, t.completed_at,
                    t.is_template, t.series_id, t.occurrence_key, t.rrule, t.rrule_mode, t.ext_json, t.deleted
             FROM tasks t
             INNER JOIN task_dependencies d ON d.depends_on_id = t.id
             WHERE d.task_id = ?1 AND d.deleted = 0 AND t.deleted = 0
             ORDER BY t.sort_key ASC, t.id ASC",
        )?;
        let rows = stmt.query_map(params![task_id], scan_task)?;
        for row in rows {
            let dep = row?;
            let excluded = exclude_set.is_some_and(|s| s.contains(&dep.id));
            if excluded || !is_task_unresolved(&dep) || !seen.insert(dep.id.clone()) {
                continue;
            }
            blockers.push(dep);
        }
    }

    // 2. Implicit sequential predecessor when parent has sequential mode enabled
    if let Some(ref pid) = t.parent_id {
        if !pid.is_empty() {
            if let Ok(parent) = get_task_tx(tx, pid) {
                if !parent.deleted && parent.sequential_subtasks() {
                    let mut stmt = tx.prepare(&format!(
                        "SELECT {TASK_SELECT_COLS} FROM tasks
                         WHERE deleted = 0 AND is_template = 0 AND parent_id = ?1
                         ORDER BY sort_key ASC, id ASC"
                    ))?;
                    let siblings: Vec<Task> = stmt
                        .query_map(params![parent.id], scan_task)?
                        .collect::<std::result::Result<Vec<_>, _>>()?;
                    let mut prev_unresolved: Option<Task> = None;
                    for sib in siblings {
                        if sib.id == task_id {
                            if let Some(prev) = prev_unresolved {
                                let excluded = exclude_set.is_some_and(|s| s.contains(&prev.id));
                                if !excluded && seen.insert(prev.id.clone()) {
                                    blockers.push(prev);
                                }
                            }
                            break;
                        }
                        if is_task_unresolved(&sib) {
                            prev_unresolved = Some(sib);
                        }
                    }
                }
            }
        }
    }

    Ok(blockers)
}

fn is_ancestor_or_descendant_tx(tx: &Transaction<'_>, a: &str, b: &str) -> Result<bool> {
    let mut parent_of = HashMap::new();
    let mut stmt =
        tx.prepare("SELECT id, parent_id FROM tasks WHERE deleted = 0 AND parent_id IS NOT NULL")?;
    let rows = stmt.query_map([], |r| Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?)))?;
    for row in rows {
        let (id, pid) = row?;
        parent_of.insert(id, pid);
    }

    let walk_up = |start: &str, target: &str| -> bool {
        let mut seen = HashSet::new();
        let mut cur = parent_of.get(start).cloned().unwrap_or_default();
        while !cur.is_empty() && seen.insert(cur.clone()) {
            if cur == target {
                return true;
            }
            cur = parent_of.get(&cur).cloned().unwrap_or_default();
        }
        false
    };

    Ok(walk_up(a, b) || walk_up(b, a))
}

fn would_create_dep_cycle_tx(
    tx: &Transaction<'_>,
    task_id: &str,
    depends_on_id: &str,
) -> Result<bool> {
    if task_id == depends_on_id {
        return Ok(true);
    }
    let mut adj: HashMap<String, Vec<String>> = HashMap::new();

    {
        let mut stmt =
            tx.prepare("SELECT task_id, depends_on_id FROM task_dependencies WHERE deleted = 0")?;
        let rows = stmt.query_map([], |r| Ok((r.get::<_, String>(0)?, r.get::<_, String>(1)?)))?;
        for row in rows {
            let (from, to) = row?;
            adj.entry(from).or_default().push(to);
        }
    }

    {
        let mut stmt = tx.prepare(&format!(
            "SELECT {TASK_SELECT_COLS} FROM tasks WHERE deleted = 0 AND is_template = 0 ORDER BY sort_key ASC, id ASC"
        ))?;
        let mut seq_parents = HashSet::new();
        let mut children_by_parent: HashMap<String, Vec<String>> = HashMap::new();
        let rows = stmt.query_map([], scan_task)?;
        for row in rows {
            let t = row?;
            if t.sequential_subtasks() {
                seq_parents.insert(t.id.clone());
            }
            if let Some(ref pid) = t.parent_id {
                if !pid.is_empty() {
                    children_by_parent.entry(pid.clone()).or_default().push(t.id);
                }
            }
        }
        for pid in seq_parents {
            if let Some(kids) = children_by_parent.get(&pid) {
                for i in 1..kids.len() {
                    adj.entry(kids[i].clone())
                        .or_default()
                        .push(kids[i - 1].clone());
                }
            }
        }
    }

    let mut visited = HashSet::new();
    visited.insert(depends_on_id.to_owned());
    let mut queue = VecDeque::new();
    queue.push_back(depends_on_id.to_owned());
    while let Some(cur) = queue.pop_front() {
        if let Some(nexts) = adj.get(&cur) {
            for nxt in nexts {
                if nxt == task_id {
                    return Ok(true);
                }
                if visited.insert(nxt.clone()) {
                    queue.push_back(nxt.clone());
                }
            }
        }
    }
    Ok(false)
}

fn marshal_exdates_json(exdates: &[String]) -> Result<String> {
    if exdates.is_empty() {
        return Ok("[]".to_owned());
    }
    Ok(serde_json::to_string(exdates)?)
}

impl Engine {
    pub fn create_list(&self, mut l: List) -> Result<List> {
        if l.id.is_empty() {
            l.id = new_entity_id();
        }
        if l.sort_key.is_empty() {
            l.sort_key = initial_key().to_owned();
        }
        if l.kind.is_empty() {
            l.kind = "hybrid".to_owned();
        }
        let mut changes = vec![
            LocalFieldChange::new(ENTITY_LIST, &l.id, "title", Value::String(l.title.clone())),
            LocalFieldChange::new(ENTITY_LIST, &l.id, "sort_key", Value::String(l.sort_key.clone())),
            LocalFieldChange::new(ENTITY_LIST, &l.id, "archived", Value::Bool(l.archived)),
            LocalFieldChange::new(ENTITY_LIST, &l.id, "kind", Value::String(l.kind.clone())),
            LocalFieldChange::new(ENTITY_LIST, &l.id, FIELD_DELETED, Value::Bool(false)),
        ];
        if let Some(ref icon) = l.icon {
            changes.push(LocalFieldChange::new(ENTITY_LIST, &l.id, "icon", Value::String(icon.clone())));
        }
        if let Some(ref color) = l.color {
            changes.push(LocalFieldChange::new(ENTITY_LIST, &l.id, "color", Value::String(color.clone())));
        }
        if let Some(ref ext) = l.ext {
            for (k, v) in ext {
                changes.push(LocalFieldChange::new(
                    ENTITY_LIST,
                    &l.id,
                    format!("{EXT_PREFIX}{k}"),
                    v.clone(),
                ));
            }
        }
        self.with_tx(|ctx, tx| ctx.apply_local_field_changes(tx, &changes))?;
        Ok(l)
    }

    pub fn create_task(&self, mut t: Task) -> Result<Task> {
        if t.id.is_empty() {
            t.id = new_entity_id();
        }
        if t.status.is_empty() {
            t.status = "todo".to_owned();
        }
        self.with_tx(|ctx, tx| {
            if let Some(ref pid) = t.parent_id {
                if !pid.is_empty() {
                    if t.list_id.is_none() {
                        if let Ok(parent) = get_task_tx(tx, pid) {
                            if !parent.deleted && parent.list_id.is_some() {
                                t.list_id = parent.list_id;
                            }
                        }
                    }
                    if t.sort_key.is_empty() {
                        let max_key: Option<Option<String>> = tx
                            .query_row(
                                "SELECT MAX(sort_key) FROM tasks WHERE deleted = 0 AND parent_id = ?1",
                                params![pid],
                                |r| r.get(0),
                            )
                            .optional()?;
                        if let Some(Some(mk)) = max_key {
                            if !mk.is_empty() {
                                if let Ok(next_key) = key_between(&mk, "") {
                                    t.sort_key = next_key;
                                }
                            }
                        }
                    }
                }
            }
            if t.sort_key.is_empty() {
                t.sort_key = initial_key().to_owned();
            }
            let changes = task_field_changes(&t);
            ctx.apply_local_field_changes(tx, &changes)?;
            Ok(t)
        })
    }

    pub fn create_recurring_task(
        &self,
        mut tmpl: Task,
        first_due_date: &str,
    ) -> Result<(Task, Task)> {
        if tmpl.id.is_empty() {
            tmpl.id = new_entity_id();
        }
        if tmpl.status.is_empty() {
            tmpl.status = "todo".to_owned();
        }
        if tmpl.sort_key.is_empty() {
            tmpl.sort_key = initial_key().to_owned();
        }
        tmpl.is_template = true;
        if tmpl.rrule_mode.as_deref().unwrap_or("").is_empty() {
            tmpl.rrule_mode = Some("SCHEDULE".to_owned());
        }
        let rrule_str = tmpl.rrule.clone().unwrap_or_default();
        if rrule_str.is_empty() {
            return Err(EngineError::InvalidInput(
                "rrule is required for create_recurring_task".to_owned(),
            ));
        }

        self.with_tx(|ctx, tx| {
            if let Some(ref pid) = tmpl.parent_id {
                if !pid.is_empty() && tmpl.list_id.is_none() {
                    if let Ok(parent) = get_task_tx(tx, pid) {
                        if !parent.deleted && parent.list_id.is_some() {
                            tmpl.list_id = parent.list_id;
                        }
                    }
                }
            }

            let mode = tmpl.rrule_mode.as_deref().unwrap_or("SCHEDULE");
            let mut start_due = if first_due_date.is_empty() {
                (ctx.now_fn)().format("%Y-%m-%d").to_string()
            } else {
                first_due_date.to_owned()
            };
            let mut nom_date = start_due.clone();
            let pol = tmpl.recurrence_policy();
            if let Some(ref p) = pol {
                let cal = load_workday_calendar_tx(tx, &p.profile_id)?;
                let (adj_due, adj_nom, _) =
                    first_task_occurrence_with_policy(&rrule_str, Some(p), &cal, &start_due)?;
                if adj_due.is_empty() {
                    return Err(EngineError::InvalidSchedule(format!(
                        "recurrence policy produced no valid occurrence on or after {start_due}"
                    )));
                }
                start_due = adj_due;
                nom_date = adj_nom;
            }

            let occ_key = if mode == "COMPLETION" {
                "seq_1".to_owned()
            } else {
                start_due.clone()
            };
            let inst_id = recurring_task_instance_id(&tmpl.id, &occ_key)?;

            let mut inst_ext = tmpl.ext.clone();
            if let Some(ref p) = pol {
                let mut clean_tmpl_pol = p.clone();
                clean_tmpl_pol.occurrence_index = 0;
                clean_tmpl_pol.nominal_date.clear();
                tmpl.ext = with_recurrence_policy_ext(tmpl.ext.as_ref(), Some(&clean_tmpl_pol));

                let mut inst_pol = clean_tmpl_pol;
                inst_pol.occurrence_index = 1;
                inst_pol.nominal_date = nom_date;
                inst_ext = with_recurrence_policy_ext(inst_ext.as_ref(), Some(&inst_pol));
            }

            let inst = Task {
                id: inst_id,
                list_id: tmpl.list_id.clone(),
                parent_id: tmpl.parent_id.clone(),
                title: tmpl.title.clone(),
                notes: tmpl.notes.clone(),
                status: "todo".to_owned(),
                priority: tmpl.priority,
                sort_key: tmpl.sort_key.clone(),
                start_date: tmpl.start_date.clone(),
                due_date: Some(start_due),
                due_time: tmpl.due_time.clone(),
                timezone: tmpl.timezone.clone(),
                is_template: false,
                series_id: Some(tmpl.id.clone()),
                occurrence_key: Some(occ_key),
                ext: inst_ext,
                ..Default::default()
            };

            let mut changes = task_field_changes(&tmpl);
            changes.extend(task_field_changes(&inst));
            ctx.apply_local_field_changes(tx, &changes)?;
            Ok((tmpl, inst))
        })
    }

    pub fn convert_task_to_recurring(
        &self,
        task_id: &str,
        rrule_str: &str,
        mode: &str,
        policy: Option<&RecurrencePolicy>,
        first_due_date: &str,
    ) -> Result<(Task, Task)> {
        if rrule_str.is_empty() {
            return Err(EngineError::InvalidInput("rrule is required".to_owned()));
        }
        let mode = if mode.is_empty() { "SCHEDULE" } else { mode };

        self.with_tx(|ctx, tx| {
            let src = get_task_tx(tx, task_id)?;
            if src.deleted {
                return Err(EngineError::InvalidInput(format!(
                    "cannot convert deleted task {task_id}"
                )));
            }
            if src.is_template {
                return Err(EngineError::InvalidInput(format!(
                    "task {task_id} is already a recurring template"
                )));
            }

            if let Some(ref sid) = src.series_id {
                if !sid.is_empty() {
                    if let Ok(existing_tmpl) = get_task_tx(tx, sid) {
                        if !existing_tmpl.deleted {
                            let mut changes = vec![
                                LocalFieldChange::new(
                                    ENTITY_TASK,
                                    &existing_tmpl.id,
                                    "rrule",
                                    Value::String(rrule_str.to_owned()),
                                ),
                                LocalFieldChange::new(
                                    ENTITY_TASK,
                                    &existing_tmpl.id,
                                    "rrule_mode",
                                    Value::String(mode.to_owned()),
                                ),
                            ];
                            if let Some(p) = policy {
                                let mut clean_tmpl = p.clone();
                                clean_tmpl.occurrence_index = 0;
                                clean_tmpl.nominal_date.clear();
                                let tmpl_val = serde_json::to_value(&clean_tmpl)?;
                                changes.push(LocalFieldChange::new(
                                    ENTITY_TASK,
                                    &existing_tmpl.id,
                                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                                    tmpl_val,
                                ));

                                let mut inst_pol = clean_tmpl;
                                if let Some(old_pol) = src.recurrence_policy() {
                                    inst_pol.occurrence_index = old_pol.occurrence_index;
                                    inst_pol.nominal_date = old_pol.nominal_date;
                                }
                                if inst_pol.occurrence_index <= 0 {
                                    inst_pol.occurrence_index = 1;
                                }
                                if inst_pol.nominal_date.is_empty() {
                                    if let Some(ref d) = src.due_date {
                                        inst_pol.nominal_date = d.clone();
                                    }
                                }
                                let inst_val = serde_json::to_value(&inst_pol)?;
                                changes.push(LocalFieldChange::new(
                                    ENTITY_TASK,
                                    &src.id,
                                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                                    inst_val,
                                ));
                            } else {
                                changes.push(LocalFieldChange::new(
                                    ENTITY_TASK,
                                    &existing_tmpl.id,
                                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                                    Value::Null,
                                ));
                                changes.push(LocalFieldChange::new(
                                    ENTITY_TASK,
                                    &src.id,
                                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                                    Value::Null,
                                ));
                            }
                            ctx.apply_local_field_changes(tx, &changes)?;
                            let tmpl = get_task_tx(tx, &existing_tmpl.id)?;
                            let inst = get_task_tx(tx, &src.id)?;
                            return Ok((tmpl, inst));
                        }
                    }
                }
            }

            let mut start_due = if !first_due_date.is_empty() {
                first_due_date.to_owned()
            } else if let Some(ref d) = src.due_date {
                if !d.is_empty() {
                    d.clone()
                } else {
                    (ctx.now_fn)().format("%Y-%m-%d").to_string()
                }
            } else {
                (ctx.now_fn)().format("%Y-%m-%d").to_string()
            };
            let mut nom_date = start_due.clone();
            if let Some(p) = policy {
                let cal = load_workday_calendar_tx(tx, &p.profile_id)?;
                let (adj_due, adj_nom, _) =
                    first_task_occurrence_with_policy(rrule_str, Some(p), &cal, &start_due)?;
                if adj_due.is_empty() {
                    return Err(EngineError::InvalidSchedule(format!(
                        "recurrence policy produced no valid occurrence on or after {start_due}"
                    )));
                }
                start_due = adj_due;
                nom_date = adj_nom;
            }

            let tmpl_id = new_entity_id();
            let occ_key = if mode == "COMPLETION" {
                "seq_1".to_owned()
            } else {
                start_due.clone()
            };
            let inst_id = recurring_task_instance_id(&tmpl_id, &occ_key)?;

            let (tmpl_ext, inst_ext) = if let Some(p) = policy {
                let mut clean_tmpl = p.clone();
                clean_tmpl.occurrence_index = 0;
                clean_tmpl.nominal_date.clear();
                let te = with_recurrence_policy_ext(src.ext.as_ref(), Some(&clean_tmpl));

                let mut inst_pol = clean_tmpl;
                inst_pol.occurrence_index = 1;
                inst_pol.nominal_date = nom_date;
                let ie = with_recurrence_policy_ext(src.ext.as_ref(), Some(&inst_pol));
                (te, ie)
            } else {
                (
                    with_recurrence_policy_ext(src.ext.as_ref(), None),
                    with_recurrence_policy_ext(src.ext.as_ref(), None),
                )
            };

            let tmpl = Task {
                id: tmpl_id.clone(),
                list_id: src.list_id.clone(),
                parent_id: src.parent_id.clone(),
                title: src.title.clone(),
                notes: src.notes.clone(),
                status: "todo".to_owned(),
                priority: src.priority,
                sort_key: src.sort_key.clone(),
                start_date: src.start_date.clone(),
                due_time: src.due_time.clone(),
                timezone: src.timezone.clone(),
                is_template: true,
                rrule: Some(rrule_str.to_owned()),
                rrule_mode: Some(mode.to_owned()),
                ext: tmpl_ext,
                ..Default::default()
            };

            let inst = Task {
                id: inst_id,
                list_id: src.list_id.clone(),
                parent_id: src.parent_id.clone(),
                title: src.title.clone(),
                notes: src.notes.clone(),
                status: src.status.clone(),
                priority: src.priority,
                sort_key: src.sort_key.clone(),
                start_date: src.start_date.clone(),
                due_date: Some(start_due),
                due_time: src.due_time.clone(),
                timezone: src.timezone.clone(),
                is_template: false,
                series_id: Some(tmpl_id),
                occurrence_key: Some(occ_key),
                ext: inst_ext,
                ..Default::default()
            };

            let tag_ids: Vec<String> = {
                let mut stmt =
                    tx.prepare("SELECT tag_id FROM task_tags WHERE task_id = ?1 AND deleted = 0")?;
                let out = stmt
                    .query_map(params![src.id], |r| r.get(0))?
                    .collect::<std::result::Result<Vec<_>, _>>()?;
                out
            };

            // Fix Go mutate.go:559 column typo: actual schema column is `depends_on_id`.
            let deps: Vec<(String, String, String)> = {
                let mut stmt = tx.prepare(
                    "SELECT id, task_id, depends_on_id FROM task_dependencies
                     WHERE deleted = 0 AND (task_id = ?1 OR depends_on_id = ?2)",
                )?;
                let out = stmt
                    .query_map(params![src.id, src.id], |r| {
                        Ok((r.get(0)?, r.get(1)?, r.get(2)?))
                    })?
                    .collect::<std::result::Result<Vec<_>, _>>()?;
                out
            };

            let tb_ids: Vec<String> = {
                let mut stmt =
                    tx.prepare("SELECT id FROM time_blocks WHERE task_id = ?1 AND deleted = 0")?;
                let out = stmt
                    .query_map(params![src.id], |r| r.get(0))?
                    .collect::<std::result::Result<Vec<_>, _>>()?;
                out
            };

            let child_ids: Vec<String> = {
                let mut stmt =
                    tx.prepare("SELECT id FROM tasks WHERE parent_id = ?1 AND deleted = 0")?;
                let out = stmt
                    .query_map(params![src.id], |r| r.get(0))?
                    .collect::<std::result::Result<Vec<_>, _>>()?;
                out
            };

            let mut changes = task_field_changes(&tmpl);
            changes.extend(task_field_changes(&inst));

            for tid in tag_ids {
                let old_tt_id = task_tag_id(&src.id, &tid);
                let new_tt_id = task_tag_id(&inst.id, &tid);
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK_TAG,
                    old_tt_id,
                    FIELD_DELETED,
                    Value::Bool(true),
                ));
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK_TAG,
                    &new_tt_id,
                    "task_id",
                    Value::String(inst.id.clone()),
                ));
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK_TAG,
                    &new_tt_id,
                    "tag_id",
                    Value::String(tid),
                ));
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK_TAG,
                    new_tt_id,
                    FIELD_DELETED,
                    Value::Bool(false),
                ));
            }

            for (dr_id, dr_task_id, dr_dep_id) in deps {
                let new_task_id = if dr_task_id == src.id {
                    inst.id.clone()
                } else {
                    dr_task_id
                };
                let new_dep_id = if dr_dep_id == src.id {
                    inst.id.clone()
                } else {
                    dr_dep_id
                };
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK_DEPENDENCY,
                    dr_id,
                    FIELD_DELETED,
                    Value::Bool(true),
                ));
                if new_task_id != new_dep_id {
                    let new_id = task_dependency_id(&new_task_id, &new_dep_id);
                    changes.push(LocalFieldChange::new(
                        ENTITY_TASK_DEPENDENCY,
                        &new_id,
                        "task_id",
                        Value::String(new_task_id),
                    ));
                    changes.push(LocalFieldChange::new(
                        ENTITY_TASK_DEPENDENCY,
                        &new_id,
                        "depends_on_id",
                        Value::String(new_dep_id),
                    ));
                    changes.push(LocalFieldChange::new(
                        ENTITY_TASK_DEPENDENCY,
                        new_id,
                        FIELD_DELETED,
                        Value::Bool(false),
                    ));
                }
            }

            for tb_id in tb_ids {
                changes.push(LocalFieldChange::new(
                    ENTITY_TIME_BLOCK,
                    tb_id,
                    "task_id",
                    Value::String(inst.id.clone()),
                ));
            }
            for cid in child_ids {
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK,
                    cid,
                    "parent_id",
                    Value::String(inst.id.clone()),
                ));
            }
            changes.push(LocalFieldChange::new(
                ENTITY_TASK,
                &src.id,
                FIELD_DELETED,
                Value::Bool(true),
            ));

            ctx.apply_local_field_changes(tx, &changes)?;
            Ok((tmpl, inst))
        })
    }

    pub fn update_recurring_series_rule(
        &self,
        task_id: &str,
        rrule_str: &str,
        mode: &str,
        policy: Option<&RecurrencePolicy>,
    ) -> Result<()> {
        if rrule_str.is_empty() {
            return Err(EngineError::InvalidInput("rrule is required".to_owned()));
        }
        let mode = if mode.is_empty() { "SCHEDULE" } else { mode };

        self.with_tx(|ctx, tx| {
            let t = get_task_tx(tx, task_id)?;
            let Some(ref tmpl_id) = t.series_id else {
                return Err(EngineError::InvalidInput(format!(
                    "task {task_id} is not a recurring instance"
                )));
            };
            if tmpl_id.is_empty() {
                return Err(EngineError::InvalidInput(format!(
                    "task {task_id} is not a recurring instance"
                )));
            }
            let mut changes = vec![
                LocalFieldChange::new(ENTITY_TASK, tmpl_id, "rrule", Value::String(rrule_str.to_owned())),
                LocalFieldChange::new(ENTITY_TASK, tmpl_id, "rrule_mode", Value::String(mode.to_owned())),
            ];
            if let Some(p) = policy {
                let mut clean_tmpl = p.clone();
                clean_tmpl.occurrence_index = 0;
                clean_tmpl.nominal_date.clear();
                let tmpl_val = serde_json::to_value(&clean_tmpl)?;
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK,
                    tmpl_id,
                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                    tmpl_val,
                ));

                let mut inst_pol = clean_tmpl;
                if let Some(old_pol) = t.recurrence_policy() {
                    inst_pol.occurrence_index = old_pol.occurrence_index;
                    inst_pol.nominal_date = old_pol.nominal_date;
                }
                if inst_pol.occurrence_index <= 0 {
                    inst_pol.occurrence_index = 1;
                }
                if inst_pol.nominal_date.is_empty() {
                    if let Some(ref d) = t.due_date {
                        inst_pol.nominal_date = d.clone();
                    }
                }
                let inst_val = serde_json::to_value(&inst_pol)?;
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK,
                    task_id,
                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                    inst_val,
                ));
            } else {
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK,
                    tmpl_id,
                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                    Value::Null,
                ));
                changes.push(LocalFieldChange::new(
                    ENTITY_TASK,
                    task_id,
                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                    Value::Null,
                ));
            }
            ctx.apply_local_field_changes(tx, &changes)
        })
    }

    pub fn clear_recurring_series(&self, task_id: &str) -> Result<()> {
        self.with_tx(|ctx, tx| {
            let t = get_task_tx(tx, task_id)?;
            let mut changes = vec![
                LocalFieldChange::new(ENTITY_TASK, task_id, "series_id", Value::Null),
                LocalFieldChange::new(ENTITY_TASK, task_id, "occurrence_key", Value::Null),
                LocalFieldChange::new(
                    ENTITY_TASK,
                    task_id,
                    format!("{EXT_PREFIX}{EXT_KEY_RECURRENCE}"),
                    Value::Null,
                ),
            ];
            if let Some(ref sid) = t.series_id {
                if !sid.is_empty() {
                    changes.push(LocalFieldChange::new(
                        ENTITY_TASK,
                        sid,
                        FIELD_DELETED,
                        Value::Bool(true),
                    ));
                }
            }
            ctx.apply_local_field_changes(tx, &changes)
        })
    }

    pub fn update_entity_fields(
        &self,
        entity_type: &str,
        entity_id: &str,
        fields: &Map<String, Value>,
    ) -> Result<()> {
        let changes: Vec<LocalFieldChange> = fields
            .iter()
            .map(|(f, v)| LocalFieldChange::new(entity_type, entity_id, f, v.clone()))
            .collect();
        self.with_tx(|ctx, tx| ctx.apply_local_field_changes(tx, &changes))
    }

    pub fn update_task_fields(&self, task_id: &str, fields: &Map<String, Value>) -> Result<()> {
        if let Some(list_val) = fields.get("list_id") {
            return self.with_tx(|ctx, tx| {
                let mut changes: Vec<LocalFieldChange> = fields
                    .iter()
                    .map(|(f, v)| LocalFieldChange::new(ENTITY_TASK, task_id, f, v.clone()))
                    .collect();
                let subtree = collect_subtree_tx(tx, task_id)?;
                for desc in subtree.into_iter().skip(1) {
                    changes.push(LocalFieldChange::new(
                        ENTITY_TASK,
                        desc.id,
                        "list_id",
                        list_val.clone(),
                    ));
                }
                ctx.apply_local_field_changes(tx, &changes)
            });
        }
        self.update_entity_fields(ENTITY_TASK, task_id, fields)
    }

    pub fn set_task_sequential(&self, task_id: &str, sequential: bool) -> Result<()> {
        if task_id.is_empty() {
            return Err(EngineError::InvalidInput("task_id is required".to_owned()));
        }
        let mut fields = Map::new();
        fields.insert(
            format!("{EXT_PREFIX}{EXT_KEY_SEQUENTIAL_SUBTASKS}"),
            Value::Bool(sequential),
        );
        self.update_task_fields(task_id, &fields)
    }

    pub fn add_task_dependency(&self, task_id: &str, depends_on_id: &str) -> Result<TaskDependency> {
        if task_id.is_empty() || depends_on_id.is_empty() {
            return Err(EngineError::InvalidInput(
                "task_id and depends_on_id are required".to_owned(),
            ));
        }
        if task_id == depends_on_id {
            return Err(EngineError::InvalidInput("任务不能依赖自身".to_owned()));
        }
        let id = task_dependency_id(task_id, depends_on_id);
        let dep = TaskDependency {
            id: id.clone(),
            task_id: task_id.to_owned(),
            depends_on_id: depends_on_id.to_owned(),
            deleted: false,
        };
        self.with_tx(|ctx, tx| {
            let t = get_task_tx(tx, task_id).map_err(|_| {
                EngineError::NotFound("目标任务不存在".to_owned())
            })?;
            if t.deleted {
                return Err(EngineError::NotFound("目标任务不存在".to_owned()));
            }
            let d = get_task_tx(tx, depends_on_id).map_err(|_| {
                EngineError::NotFound("前置任务不存在".to_owned())
            })?;
            if d.deleted {
                return Err(EngineError::NotFound("前置任务不存在".to_owned()));
            }
            if is_ancestor_or_descendant_tx(tx, task_id, depends_on_id)? {
                return Err(EngineError::InvalidInput(
                    "父任务与子任务之间不能互设前置依赖".to_owned(),
                ));
            }
            if would_create_dep_cycle_tx(tx, task_id, depends_on_id)? {
                return Err(EngineError::InvalidInput("无法添加循环依赖".to_owned()));
            }
            let changes = vec![
                LocalFieldChange::new(
                    ENTITY_TASK_DEPENDENCY,
                    &id,
                    "task_id",
                    Value::String(task_id.to_owned()),
                ),
                LocalFieldChange::new(
                    ENTITY_TASK_DEPENDENCY,
                    &id,
                    "depends_on_id",
                    Value::String(depends_on_id.to_owned()),
                ),
                LocalFieldChange::new(
                    ENTITY_TASK_DEPENDENCY,
                    &id,
                    FIELD_DELETED,
                    Value::Bool(false),
                ),
            ];
            ctx.apply_local_field_changes(tx, &changes)?;
            Ok(dep)
        })
    }

    pub fn remove_task_dependency(&self, task_id: &str, depends_on_id: &str) -> Result<()> {
        let id = task_dependency_id(task_id, depends_on_id);
        self.delete_entity(ENTITY_TASK_DEPENDENCY, &id)
    }

    pub fn add_task_to_today(&self, task_id: &str, local_date: &str) -> Result<()> {
        if task_id.is_empty() || local_date.is_empty() {
            return Err(EngineError::InvalidInput(
                "task_id and local_date are required".to_owned(),
            ));
        }
        let mut fields = Map::new();
        fields.insert("start_date".to_owned(), Value::String(local_date.to_owned()));
        self.update_task_fields(task_id, &fields)
    }

    pub fn remove_task_from_today(&self, task_id: &str) -> Result<()> {
        if task_id.is_empty() {
            return Err(EngineError::InvalidInput("task_id is required".to_owned()));
        }
        let mut fields = Map::new();
        fields.insert("start_date".to_owned(), Value::Null);
        self.update_task_fields(task_id, &fields)
    }

    pub fn reorder_task_sort_key(
        &self,
        task_id: &str,
        prev_sort_key: &str,
        next_sort_key: &str,
    ) -> Result<String> {
        let new_key = key_between(prev_sort_key, next_sort_key)?;
        let mut fields = Map::new();
        fields.insert("sort_key".to_owned(), Value::String(new_key.clone()));
        self.update_task_fields(task_id, &fields)?;
        Ok(new_key)
    }

    pub fn complete_task(
        &self,
        task_id: &str,
        completed_at: DateTime<Utc>,
    ) -> Result<Option<Task>> {
        let completed_iso = completed_at.to_rfc3339_opts(SecondsFormat::Secs, true);

        self.with_tx(|ctx, tx| {
            let mut next_task: Option<Task> = None;
            let subtree = collect_subtree_tx(tx, task_id)?;
            let t = subtree[0].clone();

            let in_subtree: HashSet<String> = subtree.iter().map(|item| item.id.clone()).collect();
            let mut external_blockers = Vec::new();
            let mut seen_blocker = HashSet::new();
            for item in &subtree {
                if item.id != task_id && !is_task_unresolved(item) {
                    continue;
                }
                let blockers = effective_blockers_tx(tx, &item.id, Some(&in_subtree))?;
                for b in blockers {
                    if seen_blocker.insert(b.id.clone()) {
                        external_blockers.push(b);
                    }
                }
            }
            if !external_blockers.is_empty() {
                return Err(EngineError::Blocked(BlockedError {
                    task_id: task_id.to_owned(),
                    blockers: external_blockers,
                }));
            }

            let mut changes = vec![
                LocalFieldChange::new(ENTITY_TASK, task_id, "status", Value::String("done".to_owned())),
                LocalFieldChange::new(
                    ENTITY_TASK,
                    task_id,
                    "completed_at",
                    Value::String(completed_iso.clone()),
                ),
            ];
            for desc in subtree.iter().skip(1) {
                if is_task_unresolved(desc) {
                    changes.push(LocalFieldChange::new(
                        ENTITY_TASK,
                        &desc.id,
                        "status",
                        Value::String("done".to_owned()),
                    ));
                    changes.push(LocalFieldChange::new(
                        ENTITY_TASK,
                        &desc.id,
                        "completed_at",
                        Value::String(completed_iso.clone()),
                    ));
                }
            }

            if let Some(ref sid) = t.series_id {
                if !sid.is_empty() && !t.is_template {
                    if let Ok(tmpl) = get_task_tx(tx, sid) {
                        if !tmpl.deleted {
                            if let Some(ref rrule_str) = tmpl.rrule {
                                if !rrule_str.is_empty() {
                                    let mode = tmpl
                                        .rrule_mode
                                        .as_deref()
                                        .filter(|s| !s.is_empty())
                                        .unwrap_or("SCHEDULE");
                                    let cur_due = t.due_date.as_deref().unwrap_or("");

                                    let mut eff_pol = tmpl.recurrence_policy();
                                    if let Some(ip) = t.recurrence_policy() {
                                        match eff_pol {
                                            None => eff_pol = Some(ip),
                                            Some(ref mut ep) => {
                                                if ip.occurrence_index > 0 {
                                                    ep.occurrence_index = ip.occurrence_index;
                                                }
                                                if !ip.nominal_date.is_empty() {
                                                    ep.nominal_date = ip.nominal_date;
                                                }
                                            }
                                        }
                                    }

                                    let (next_due, next_nom) = if let Some(ref p) = eff_pol {
                                        let cal = load_workday_calendar_tx(tx, &p.profile_id)?;
                                        let (nd, nn, _) = next_task_occurrence_with_policy(
                                            rrule_str,
                                            mode,
                                            Some(p),
                                            &cal,
                                            cur_due,
                                            completed_at,
                                        )?;
                                        (nd, nn)
                                    } else {
                                        let nd = next_task_occurrence(
                                            rrule_str,
                                            mode,
                                            cur_due,
                                            completed_at,
                                        )?
                                        .unwrap_or_default();
                                        (nd.clone(), nd)
                                    };

                                    if !next_due.is_empty() {
                                        let cur_key = t.occurrence_key.as_deref().unwrap_or("");
                                        let next_key =
                                            next_occurrence_key(mode, cur_key, &next_due);
                                        let next_id =
                                            recurring_task_instance_id(sid, &next_key)?;
                                        let parent_id = t.parent_id.clone().or(tmpl.parent_id);
                                        let list_id = t.list_id.clone().or(tmpl.list_id);

                                        let mut next_ext = tmpl.ext.clone();
                                        if let Some(ref p) = eff_pol {
                                            let mut next_pol = p.clone();
                                            let cur_idx = if p.occurrence_index <= 0 {
                                                1
                                            } else {
                                                p.occurrence_index
                                            };
                                            next_pol.occurrence_index = cur_idx + 1;
                                            next_pol.nominal_date = next_nom;
                                            next_ext = with_recurrence_policy_ext(
                                                next_ext.as_ref(),
                                                Some(&next_pol),
                                            );
                                        }

                                        let nt = Task {
                                            id: next_id,
                                            list_id,
                                            parent_id,
                                            title: tmpl.title.clone(),
                                            notes: tmpl.notes.clone(),
                                            status: "todo".to_owned(),
                                            priority: tmpl.priority,
                                            sort_key: tmpl.sort_key.clone(),
                                            start_date: tmpl.start_date.clone(),
                                            due_date: Some(next_due),
                                            due_time: tmpl.due_time.clone(),
                                            timezone: tmpl.timezone.clone(),
                                            is_template: false,
                                            series_id: Some(sid.clone()),
                                            occurrence_key: Some(next_key),
                                            ext: next_ext,
                                            ..Default::default()
                                        };
                                        changes.extend(task_field_changes(&nt));
                                        next_task = Some(nt);
                                    }
                                }
                            }
                        }
                    }
                }
            }

            ctx.apply_local_field_changes(tx, &changes)?;
            Ok(next_task)
        })
    }

    pub fn create_tag(&self, mut tag: Tag) -> Result<Tag> {
        if tag.id.is_empty() {
            tag.id = new_entity_id();
        }
        let mut changes = vec![
            LocalFieldChange::new(ENTITY_TAG, &tag.id, "name", Value::String(tag.name.clone())),
            LocalFieldChange::new(ENTITY_TAG, &tag.id, FIELD_DELETED, Value::Bool(false)),
        ];
        if let Some(ref color) = tag.color {
            changes.push(LocalFieldChange::new(ENTITY_TAG, &tag.id, "color", Value::String(color.clone())));
        }
        if let Some(ref ext) = tag.ext {
            for (k, v) in ext {
                changes.push(LocalFieldChange::new(
                    ENTITY_TAG,
                    &tag.id,
                    format!("{EXT_PREFIX}{k}"),
                    v.clone(),
                ));
            }
        }
        self.with_tx(|ctx, tx| ctx.apply_local_field_changes(tx, &changes))?;
        Ok(tag)
    }

    pub fn add_task_tag(&self, task_id: &str, tag_id: &str) -> Result<TaskTag> {
        let id = task_tag_id(task_id, tag_id);
        let tt = TaskTag {
            id: id.clone(),
            task_id: task_id.to_owned(),
            tag_id: tag_id.to_owned(),
            deleted: false,
        };
        let changes = vec![
            LocalFieldChange::new(ENTITY_TASK_TAG, &id, "task_id", Value::String(task_id.to_owned())),
            LocalFieldChange::new(ENTITY_TASK_TAG, &id, "tag_id", Value::String(tag_id.to_owned())),
            LocalFieldChange::new(ENTITY_TASK_TAG, &id, FIELD_DELETED, Value::Bool(false)),
        ];
        self.with_tx(|ctx, tx| ctx.apply_local_field_changes(tx, &changes))?;
        Ok(tt)
    }

    pub fn remove_task_tag(&self, task_id: &str, tag_id: &str) -> Result<()> {
        let id = task_tag_id(task_id, tag_id);
        self.delete_entity(ENTITY_TASK_TAG, &id)
    }

    pub fn create_attachment(&self, mut att: Attachment) -> Result<Attachment> {
        if att.id.is_empty() {
            att.id = new_entity_id();
        }
        if att.sort_key.is_empty() {
            att.sort_key = initial_key().to_owned();
        }
        if att.mime_type.is_empty() {
            att.mime_type = "application/octet-stream".to_owned();
        }
        let changes = vec![
            LocalFieldChange::new(ENTITY_ATTACHMENT, &att.id, "task_id", Value::String(att.task_id.clone())),
            LocalFieldChange::new(ENTITY_ATTACHMENT, &att.id, "blob_sha256", Value::String(att.blob_sha256.clone())),
            LocalFieldChange::new(ENTITY_ATTACHMENT, &att.id, "cipher_sha256", Value::String(att.cipher_sha256.clone())),
            LocalFieldChange::new(ENTITY_ATTACHMENT, &att.id, "file_name", Value::String(att.file_name.clone())),
            LocalFieldChange::new(ENTITY_ATTACHMENT, &att.id, "mime_type", Value::String(att.mime_type.clone())),
            LocalFieldChange::new(ENTITY_ATTACHMENT, &att.id, "size_bytes", Value::Number(att.size_bytes.into())),
            LocalFieldChange::new(ENTITY_ATTACHMENT, &att.id, "sort_key", Value::String(att.sort_key.clone())),
            LocalFieldChange::new(ENTITY_ATTACHMENT, &att.id, FIELD_DELETED, Value::Bool(false)),
        ];
        self.with_tx(|ctx, tx| ctx.apply_local_field_changes(tx, &changes))?;
        Ok(att)
    }

    pub fn create_event(&self, mut ev: Event) -> Result<Event> {
        if ev.id.is_empty() {
            ev.id = new_entity_id();
        }
        if ev.status.is_empty() {
            ev.status = "confirmed".to_owned();
        }
        let exdates_json = marshal_exdates_json(&ev.exdates)?;
        let mut changes = vec![
            LocalFieldChange::new(ENTITY_EVENT, &ev.id, "title", Value::String(ev.title.clone())),
            LocalFieldChange::new(ENTITY_EVENT, &ev.id, "notes", Value::String(ev.notes.clone())),
            LocalFieldChange::new(ENTITY_EVENT, &ev.id, "is_all_day", Value::Bool(ev.is_all_day)),
            LocalFieldChange::new(ENTITY_EVENT, &ev.id, "start_at", Value::String(ev.start_at.clone())),
            LocalFieldChange::new(ENTITY_EVENT, &ev.id, "end_at", Value::String(ev.end_at.clone())),
            LocalFieldChange::new(ENTITY_EVENT, &ev.id, "status", Value::String(ev.status.clone())),
            LocalFieldChange::new(ENTITY_EVENT, &ev.id, "exdates_json", Value::String(exdates_json)),
            LocalFieldChange::new(ENTITY_EVENT, &ev.id, FIELD_DELETED, Value::Bool(false)),
        ];
        if let Some(ref v) = ev.calendar_id {
            changes.push(LocalFieldChange::new(ENTITY_EVENT, &ev.id, "calendar_id", Value::String(v.clone())));
        }
        if let Some(ref v) = ev.location {
            changes.push(LocalFieldChange::new(ENTITY_EVENT, &ev.id, "location", Value::String(v.clone())));
        }
        if let Some(ref v) = ev.url {
            changes.push(LocalFieldChange::new(ENTITY_EVENT, &ev.id, "url", Value::String(v.clone())));
        }
        if let Some(ref v) = ev.timezone {
            changes.push(LocalFieldChange::new(ENTITY_EVENT, &ev.id, "timezone", Value::String(v.clone())));
        }
        if let Some(ref v) = ev.color {
            changes.push(LocalFieldChange::new(ENTITY_EVENT, &ev.id, "color", Value::String(v.clone())));
        }
        if let Some(ref v) = ev.rrule {
            changes.push(LocalFieldChange::new(ENTITY_EVENT, &ev.id, "rrule", Value::String(v.clone())));
        }
        if let Some(ref v) = ev.series_id {
            changes.push(LocalFieldChange::new(ENTITY_EVENT, &ev.id, "series_id", Value::String(v.clone())));
        }
        if let Some(ref v) = ev.original_start_at {
            changes.push(LocalFieldChange::new(ENTITY_EVENT, &ev.id, "original_start_at", Value::String(v.clone())));
        }
        if let Some(ref ext) = ev.ext {
            for (k, v) in ext {
                changes.push(LocalFieldChange::new(
                    ENTITY_EVENT,
                    &ev.id,
                    format!("{EXT_PREFIX}{k}"),
                    v.clone(),
                ));
            }
        }
        self.with_tx(|ctx, tx| ctx.apply_local_field_changes(tx, &changes))?;
        Ok(ev)
    }

    pub fn exclude_event_occurrence(
        &self,
        series_event_id: &str,
        occurrence_start_at: &str,
    ) -> Result<()> {
        if series_event_id.is_empty() || occurrence_start_at.is_empty() {
            return Err(EngineError::InvalidInput(
                "series_event_id and occurrence_start_at are required".to_owned(),
            ));
        }
        self.with_tx(|ctx, tx| {
            let mut ev = tx.query_row(
                &format!("SELECT {EVENT_SELECT_COLS} FROM events WHERE id = ?1"),
                params![series_event_id],
                scan_event,
            )?;
            if !ev.exdates.iter().any(|d| d == occurrence_start_at) {
                ev.exdates.push(occurrence_start_at.to_owned());
            }
            let exdates_json = marshal_exdates_json(&ev.exdates)?;
            let mut changes = vec![LocalFieldChange::new(
                ENTITY_EVENT,
                series_event_id,
                "exdates_json",
                Value::String(exdates_json),
            )];

            let mut stmt = tx.prepare(
                "SELECT id FROM events WHERE series_id = ?1 AND original_start_at = ?2 AND deleted = 0",
            )?;
            let ex_ids: Vec<String> = stmt
                .query_map(params![series_event_id, occurrence_start_at], |r| r.get(0))?
                .collect::<std::result::Result<Vec<_>, _>>()?;
            for ex_id in ex_ids {
                changes.push(LocalFieldChange::new(
                    ENTITY_EVENT,
                    ex_id,
                    FIELD_DELETED,
                    Value::Bool(true),
                ));
            }
            ctx.apply_local_field_changes(tx, &changes)
        })
    }

    pub fn restore_event_occurrence(
        &self,
        series_event_id: &str,
        occurrence_start_at: &str,
    ) -> Result<()> {
        if series_event_id.is_empty() || occurrence_start_at.is_empty() {
            return Err(EngineError::InvalidInput(
                "series_event_id and occurrence_start_at are required".to_owned(),
            ));
        }
        self.with_tx(|ctx, tx| {
            let ev = tx.query_row(
                &format!("SELECT {EVENT_SELECT_COLS} FROM events WHERE id = ?1"),
                params![series_event_id],
                scan_event,
            )?;
            let filtered: Vec<String> = ev
                .exdates
                .into_iter()
                .filter(|d| d != occurrence_start_at)
                .collect();
            let exdates_json = marshal_exdates_json(&filtered)?;
            ctx.apply_local_field_changes(
                tx,
                &[LocalFieldChange::new(
                    ENTITY_EVENT,
                    series_event_id,
                    "exdates_json",
                    Value::String(exdates_json),
                )],
            )
        })
    }

    pub fn create_or_update_event_exception(
        &self,
        series_event_id: &str,
        original_start_at: &str,
        mut ov: Event,
    ) -> Result<Event> {
        if series_event_id.is_empty() || original_start_at.is_empty() {
            return Err(EngineError::InvalidInput(
                "series_event_id and original_start_at are required".to_owned(),
            ));
        }
        if ov.start_at.is_empty() || ov.end_at.is_empty() {
            return Err(EngineError::InvalidInput(
                "override start_at and end_at are required".to_owned(),
            ));
        }

        self.with_tx(|ctx, tx| {
            let tmpl = tx.query_row(
                &format!("SELECT {EVENT_SELECT_COLS} FROM events WHERE id = ?1"),
                params![series_event_id],
                scan_event,
            )?;

            let existing = tx
                .query_row(
                    &format!(
                        "SELECT {EVENT_SELECT_COLS} FROM events
                         WHERE series_id = ?1 AND original_start_at = ?2
                         ORDER BY deleted ASC, id ASC LIMIT 1"
                    ),
                    params![series_event_id, original_start_at],
                    scan_event,
                )
                .optional()?;

            if let Some(ex) = existing {
                ov.id = ex.id;
            } else if ov.id.is_empty() {
                ov.id = new_entity_id();
            }

            if ov.title.is_empty() {
                ov.title = tmpl.title.clone();
            }
            if ov.status.is_empty() {
                ov.status = if tmpl.status.is_empty() {
                    "confirmed".to_owned()
                } else {
                    tmpl.status.clone()
                };
            }
            if ov.calendar_id.is_none() {
                ov.calendar_id = tmpl.calendar_id.clone();
            }
            if ov.timezone.is_none() {
                ov.timezone = tmpl.timezone.clone();
            }
            if ov.color.is_none() {
                ov.color = tmpl.color.clone();
            }
            if ov.location.is_none() {
                ov.location = tmpl.location.clone();
            }
            if ov.url.is_none() {
                ov.url = tmpl.url.clone();
            }

            ov.series_id = Some(series_event_id.to_owned());
            ov.original_start_at = Some(original_start_at.to_owned());
            ov.rrule = None;
            ov.exdates.clear();
            ov.deleted = false;

            let mut changes = vec![
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "title", Value::String(ov.title.clone())),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "notes", Value::String(ov.notes.clone())),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "is_all_day", Value::Bool(ov.is_all_day)),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "start_at", Value::String(ov.start_at.clone())),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "end_at", Value::String(ov.end_at.clone())),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "status", Value::String(ov.status.clone())),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "exdates_json", Value::String("[]".to_owned())),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "rrule", Value::Null),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, "series_id", Value::String(series_event_id.to_owned())),
                LocalFieldChange::new(
                    ENTITY_EVENT,
                    &ov.id,
                    "original_start_at",
                    Value::String(original_start_at.to_owned()),
                ),
                LocalFieldChange::new(ENTITY_EVENT, &ov.id, FIELD_DELETED, Value::Bool(false)),
            ];

            let mut push_nullable = |field: &str, opt: &Option<String>| {
                let val = match opt {
                    Some(s) => Value::String(s.clone()),
                    None => Value::Null,
                };
                changes.push(LocalFieldChange::new(ENTITY_EVENT, &ov.id, field, val));
            };
            push_nullable("calendar_id", &ov.calendar_id);
            push_nullable("location", &ov.location);
            push_nullable("url", &ov.url);
            push_nullable("timezone", &ov.timezone);
            push_nullable("color", &ov.color);

            if let Some(ref ext) = ov.ext {
                for (k, v) in ext {
                    changes.push(LocalFieldChange::new(
                        ENTITY_EVENT,
                        &ov.id,
                        format!("{EXT_PREFIX}{k}"),
                        v.clone(),
                    ));
                }
            }

            if tmpl.exdates.iter().any(|d| d == original_start_at) {
                let filtered_ex: Vec<String> = tmpl
                    .exdates
                    .into_iter()
                    .filter(|d| d != original_start_at)
                    .collect();
                let ex_json = marshal_exdates_json(&filtered_ex)?;
                changes.push(LocalFieldChange::new(
                    ENTITY_EVENT,
                    series_event_id,
                    "exdates_json",
                    Value::String(ex_json),
                ));
            }

            ctx.apply_local_field_changes(tx, &changes)?;
            Ok(ov)
        })
    }

    pub fn create_time_block(&self, mut tb: TimeBlock) -> Result<TimeBlock> {
        if tb.id.is_empty() {
            tb.id = new_entity_id();
        }
        let mut changes = vec![
            LocalFieldChange::new(ENTITY_TIME_BLOCK, &tb.id, "task_id", Value::String(tb.task_id.clone())),
            LocalFieldChange::new(ENTITY_TIME_BLOCK, &tb.id, "start_at", Value::String(tb.start_at.clone())),
            LocalFieldChange::new(ENTITY_TIME_BLOCK, &tb.id, "end_at", Value::String(tb.end_at.clone())),
            LocalFieldChange::new(ENTITY_TIME_BLOCK, &tb.id, FIELD_DELETED, Value::Bool(false)),
        ];
        if let Some(ref tz) = tb.timezone {
            changes.push(LocalFieldChange::new(ENTITY_TIME_BLOCK, &tb.id, "timezone", Value::String(tz.clone())));
        }
        if let Some(ref notes) = tb.notes {
            changes.push(LocalFieldChange::new(ENTITY_TIME_BLOCK, &tb.id, "notes", Value::String(notes.clone())));
        }
        if let Some(ref ext) = tb.ext {
            for (k, v) in ext {
                changes.push(LocalFieldChange::new(
                    ENTITY_TIME_BLOCK,
                    &tb.id,
                    format!("{EXT_PREFIX}{k}"),
                    v.clone(),
                ));
            }
        }
        self.with_tx(|ctx, tx| ctx.apply_local_field_changes(tx, &changes))?;
        Ok(tb)
    }

    pub fn create_calendar_subscription(
        &self,
        mut sub: CalendarSubscription,
    ) -> Result<CalendarSubscription> {
        if sub.id.is_empty() {
            sub.id = new_entity_id();
        }
        if sub.sync_interval_minutes <= 0 {
            sub.sync_interval_minutes = 720;
        }
        if sub.sort_key.is_empty() {
            sub.sort_key = initial_key().to_owned();
        }
        let mut changes = vec![
            LocalFieldChange::new(
                ENTITY_CALENDAR_SUBSCRIPTION,
                &sub.id,
                "title",
                Value::String(sub.title.clone()),
            ),
            LocalFieldChange::new(
                ENTITY_CALENDAR_SUBSCRIPTION,
                &sub.id,
                "url",
                Value::String(sub.url.clone()),
            ),
            LocalFieldChange::new(
                ENTITY_CALENDAR_SUBSCRIPTION,
                &sub.id,
                "sync_interval_minutes",
                Value::Number(sub.sync_interval_minutes.into()),
            ),
            LocalFieldChange::new(
                ENTITY_CALENDAR_SUBSCRIPTION,
                &sub.id,
                "enabled",
                Value::Bool(sub.enabled),
            ),
            LocalFieldChange::new(
                ENTITY_CALENDAR_SUBSCRIPTION,
                &sub.id,
                "sort_key",
                Value::String(sub.sort_key.clone()),
            ),
            LocalFieldChange::new(
                ENTITY_CALENDAR_SUBSCRIPTION,
                &sub.id,
                FIELD_DELETED,
                Value::Bool(false),
            ),
        ];
        if let Some(ref color) = sub.color {
            changes.push(LocalFieldChange::new(
                ENTITY_CALENDAR_SUBSCRIPTION,
                &sub.id,
                "color",
                Value::String(color.clone()),
            ));
        }
        if let Some(ref ext) = sub.ext {
            for (k, v) in ext {
                changes.push(LocalFieldChange::new(
                    ENTITY_CALENDAR_SUBSCRIPTION,
                    &sub.id,
                    format!("{EXT_PREFIX}{k}"),
                    v.clone(),
                ));
            }
        }
        self.with_tx(|ctx, tx| ctx.apply_local_field_changes(tx, &changes))?;
        Ok(sub)
    }

    pub fn set_extension(
        &self,
        entity_type: &str,
        entity_id: &str,
        namespace: &str,
        key: &str,
        value: Value,
    ) -> Result<()> {
        let field = format!("{EXT_PREFIX}{namespace}.{key}");
        validate_ext_field(&field)?;
        self.with_tx(|ctx, tx| {
            ctx.apply_local_field_changes(
                tx,
                &[LocalFieldChange::new(entity_type, entity_id, field, value)],
            )
        })
    }

    pub fn delete_entity(&self, entity_type: &str, entity_id: &str) -> Result<()> {
        self.with_tx(|ctx, tx| {
            ctx.apply_local_field_changes(
                tx,
                &[LocalFieldChange::new(
                    entity_type,
                    entity_id,
                    FIELD_DELETED,
                    Value::Bool(true),
                )],
            )
        })
    }

    pub fn restore_entity(&self, entity_type: &str, entity_id: &str) -> Result<()> {
        self.with_tx(|ctx, tx| {
            ctx.apply_local_field_changes(
                tx,
                &[LocalFieldChange::new(
                    entity_type,
                    entity_id,
                    FIELD_DELETED,
                    Value::Bool(false),
                )],
            )
        })
    }
}
