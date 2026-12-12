use std::collections::{HashMap, HashSet};

use astraia_protocol::{new_entity_id, ENTITY_WORKDAY_PROFILE, EXT_PREFIX, FIELD_DELETED};
use chrono::{DateTime, Datelike, Duration, Months, NaiveDate, Utc};
use rrule::Tz;
use rusqlite::{params, OptionalExtension, Row, Transaction};
use serde_json::Value;

use crate::error::{EngineError, Result};
use crate::fields::parse_ext_json;
use crate::models::{
    CachedSubEvent, OccurrencePreview, RecurrencePolicy, WorkdayIcsRule, WorkdayProfile,
};
use crate::mutate::LocalFieldChange;
use crate::rrule_util::{naive_date_start_in_tz, next_task_occurrence, rrule_after};
use crate::Engine;

pub(crate) const WORKDAY_PROFILE_SELECT_COLS: &str =
    "id, name, mode, weekly_workdays_json, shift_anchor_date, shift_pattern,
     ics_rules_json, extra_holidays_json, extra_workdays_json, is_default, ext_json, deleted";

pub(crate) fn scan_workday_profile(r: &Row<'_>) -> rusqlite::Result<WorkdayProfile> {
    let id: String = r.get(0)?;
    let name: String = r.get(1)?;
    let raw_mode: String = r.get(2)?;
    let weekly_json: String = r.get(3)?;
    let shift_anchor_date: String = r.get(4)?;
    let shift_pattern: String = r.get(5)?;
    let ics_json: String = r.get(6)?;
    let hol_json: String = r.get(7)?;
    let work_json: String = r.get(8)?;
    let is_def: i64 = r.get(9)?;
    let ext_json: String = r.get(10)?;
    let del: i64 = r.get(11)?;

    let mode = if raw_mode.is_empty() {
        "weekly".to_owned()
    } else {
        raw_mode
    };
    Ok(WorkdayProfile {
        id,
        name,
        mode,
        weekly_workdays: serde_json::from_str(&weekly_json).unwrap_or_default(),
        shift_anchor_date,
        shift_pattern,
        ics_rules: serde_json::from_str(&ics_json).unwrap_or_default(),
        extra_holidays: serde_json::from_str(&hol_json).unwrap_or_default(),
        extra_workdays: serde_json::from_str(&work_json).unwrap_or_default(),
        is_default: is_def != 0,
        ext: parse_ext_json(&ext_json),
        deleted: del != 0,
    })
}

pub fn default_workday_profile() -> WorkdayProfile {
    WorkdayProfile {
        name: "默认周一至周五".to_owned(),
        mode: "weekly".to_owned(),
        weekly_workdays: vec![1, 2, 3, 4, 5],
        ..Default::default()
    }
}

fn dedupe_sorted_dates(input: Vec<String>) -> Vec<String> {
    let mut set = HashSet::new();
    let mut out = Vec::with_capacity(input.len());
    for raw in input {
        let d = raw.trim().to_owned();
        if NaiveDate::parse_from_str(&d, "%Y-%m-%d").is_ok() && set.insert(d.clone()) {
            out.push(d);
        }
    }
    out.sort();
    out
}

pub fn normalize_workday_profile(mut p: WorkdayProfile) -> WorkdayProfile {
    if p.mode != "shift_cycle" {
        p.mode = "weekly".to_owned();
    }
    if p.mode == "weekly" && p.weekly_workdays.is_empty() {
        p.weekly_workdays = vec![1, 2, 3, 4, 5];
    }
    let mut seen_wd = HashSet::new();
    let mut clean_wd = Vec::new();
    for wd in p.weekly_workdays {
        if (0..=6).contains(&wd) && seen_wd.insert(wd) {
            clean_wd.push(wd);
        }
    }
    clean_wd.sort_unstable();
    p.weekly_workdays = clean_wd;

    if !p.shift_pattern.is_empty() {
        let mut sb = String::new();
        for ch in p.shift_pattern.trim().to_uppercase().chars() {
            match ch {
                'W' | '1' => sb.push('W'),
                'O' | '0' => sb.push('O'),
                _ => {}
            }
        }
        p.shift_pattern = sb;
    }

    p.extra_holidays = dedupe_sorted_dates(p.extra_holidays);
    p.extra_workdays = dedupe_sorted_dates(p.extra_workdays);
    p
}

fn workday_profile_field_changes(p: &WorkdayProfile) -> Result<Vec<LocalFieldChange>> {
    let weekly_str = serde_json::to_string(&p.weekly_workdays)?;
    let ics_str = serde_json::to_string(&p.ics_rules)?;
    let hol_str = serde_json::to_string(&p.extra_holidays)?;
    let work_str = serde_json::to_string(&p.extra_workdays)?;
    let mut changes = vec![
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "name", Value::String(p.name.clone())),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "mode", Value::String(p.mode.clone())),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "weekly_workdays_json", Value::String(weekly_str)),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "shift_anchor_date", Value::String(p.shift_anchor_date.clone())),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "shift_pattern", Value::String(p.shift_pattern.clone())),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "ics_rules_json", Value::String(ics_str)),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "extra_holidays_json", Value::String(hol_str)),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "extra_workdays_json", Value::String(work_str)),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, "is_default", Value::Bool(p.is_default)),
        LocalFieldChange::new(ENTITY_WORKDAY_PROFILE, &p.id, FIELD_DELETED, Value::Bool(p.deleted)),
    ];
    if let Some(ref ext) = p.ext {
        for (k, v) in ext {
            changes.push(LocalFieldChange::new(
                ENTITY_WORKDAY_PROFILE,
                &p.id,
                format!("{EXT_PREFIX}{k}"),
                v.clone(),
            ));
        }
    }
    Ok(changes)
}

/// Evaluates whether any date `YYYY-MM-DD` is a workday or offday.
#[derive(Debug, Clone)]
pub struct WorkdayCalendar {
    pub profile: WorkdayProfile,
    weekly_set: HashSet<i32>,
    shift_anchor: Option<NaiveDate>,
    extra_holidays: HashSet<String>,
    extra_workdays: HashSet<String>,
    ics_holidays: HashMap<String, String>,
    ics_workdays: HashMap<String, String>,
}

impl WorkdayCalendar {
    pub fn build(profile: WorkdayProfile, cached_events: &[CachedSubEvent]) -> Self {
        let p = normalize_workday_profile(profile);
        let weekly_set: HashSet<i32> = p.weekly_workdays.iter().copied().collect();
        let shift_anchor = if p.mode == "shift_cycle"
            && !p.shift_pattern.is_empty()
            && !p.shift_anchor_date.is_empty()
        {
            NaiveDate::parse_from_str(&p.shift_anchor_date, "%Y-%m-%d").ok()
        } else {
            None
        };
        let extra_holidays: HashSet<String> = p.extra_holidays.iter().cloned().collect();
        let extra_workdays: HashSet<String> = p.extra_workdays.iter().cloned().collect();

        let mut rules_by_sub: HashMap<&str, Vec<&WorkdayIcsRule>> = HashMap::new();
        for r in &p.ics_rules {
            if !r.subscription_id.is_empty() {
                rules_by_sub
                    .entry(r.subscription_id.as_str())
                    .or_default()
                    .push(r);
            }
        }

        let mut ics_holidays: HashMap<String, String> = HashMap::new();
        let mut ics_workdays: HashMap<String, String> = HashMap::new();

        for ev in cached_events {
            let Some(rules) = rules_by_sub.get(ev.subscription_id.as_str()) else {
                continue;
            };
            let days = expand_cached_event_dates(ev);
            for rule in rules {
                let Some(cls) = classify_ics_event(&ev.title, rule) else {
                    continue;
                };
                for d in &days {
                    if cls == "workday" {
                        ics_workdays.entry(d.clone()).or_insert_with(|| ev.title.clone());
                    } else if cls == "holiday" {
                        ics_holidays.entry(d.clone()).or_insert_with(|| ev.title.clone());
                    }
                }
            }
        }

        Self {
            profile: p,
            weekly_set,
            shift_anchor,
            extra_holidays,
            extra_workdays,
            ics_holidays,
            ics_workdays,
        }
    }

    /// Reports `(is_workday, reason)`.
    /// Precedence: `ExtraWorkdays > ExtraHolidays > ICS Workday > ICS Holiday > Base Schedule`.
    pub fn classify(&self, d: NaiveDate) -> (bool, String) {
        let date_str = d.format("%Y-%m-%d").to_string();
        if self.extra_workdays.contains(&date_str) {
            return (true, "个人工作日".to_owned());
        }
        if self.extra_holidays.contains(&date_str) {
            return (false, "个人休假".to_owned());
        }
        if let Some(title) = self.ics_workdays.get(&date_str) {
            let r = if title.is_empty() { "调休上班" } else { title.as_str() };
            return (true, r.to_owned());
        }
        if let Some(title) = self.ics_holidays.get(&date_str) {
            let r = if title.is_empty() { "节假日" } else { title.as_str() };
            return (false, r.to_owned());
        }
        if let Some(anchor) = self.shift_anchor {
            let pat = self.profile.shift_pattern.as_bytes();
            if !pat.is_empty() {
                let diff_days = (d - anchor).num_days();
                let n = pat.len() as i64;
                let idx = diff_days.rem_euclid(n) as usize;
                if pat[idx] == b'W' {
                    return (true, "排班工作日".to_owned());
                }
                return (false, "排班休息日".to_owned());
            }
        }
        let wd = d.weekday().num_days_from_sunday() as i32;
        if self.weekly_set.contains(&wd) {
            (true, "常规工作日".to_owned())
        } else {
            (false, "休息日".to_owned())
        }
    }

    pub fn is_workday(&self, d: NaiveDate) -> bool {
        self.classify(d).0
    }
}

fn classify_ics_event(title: &str, rule: &WorkdayIcsRule) -> Option<&'static str> {
    match rule.role.as_str() {
        "workday" => Some("workday"),
        "holiday" => Some("holiday"),
        "keyword" => {
            let low = title.to_lowercase();
            for kw in &rule.workday_keywords {
                let k = kw.trim().to_lowercase();
                if !k.is_empty() && low.contains(&k) {
                    return Some("workday");
                }
            }
            if rule.holiday_keywords.is_empty() {
                return Some("holiday");
            }
            for kw in &rule.holiday_keywords {
                let k = kw.trim().to_lowercase();
                if !k.is_empty() && low.contains(&k) {
                    return Some("holiday");
                }
            }
            None
        }
        _ => None,
    }
}

fn expand_cached_event_dates(ev: &CachedSubEvent) -> Vec<String> {
    let (start_day, end_day) = if ev.is_all_day {
        let Ok(s) = NaiveDate::parse_from_str(&ev.start_at, "%Y-%m-%d") else {
            return Vec::new();
        };
        let e = NaiveDate::parse_from_str(&ev.end_at, "%Y-%m-%d")
            .ok()
            .filter(|&ed| ed > s)
            .unwrap_or_else(|| s + Duration::days(1));
        (s, e)
    } else {
        let Ok(s) = DateTime::parse_from_rfc3339(&ev.start_at) else {
            return Vec::new();
        };
        let e = DateTime::parse_from_rfc3339(&ev.end_at)
            .ok()
            .filter(|&ed| ed > s)
            .unwrap_or_else(|| s + Duration::hours(1));
        let start_d = s.with_timezone(&Utc).date_naive();
        let last_inst = (e.with_timezone(&Utc) - Duration::nanoseconds(1)).date_naive();
        (start_d, last_inst + Duration::days(1))
    };

    let mut out = Vec::new();
    let mut cur = start_day;
    let mut steps = 0;
    while cur < end_day && steps < 62 {
        out.push(cur.format("%Y-%m-%d").to_string());
        cur += Duration::days(1);
        steps += 1;
    }
    out
}

pub(crate) fn load_workday_calendar_tx(
    tx: &Transaction<'_>,
    profile_id: &str,
) -> Result<WorkdayCalendar> {
    let mut profile: Option<WorkdayProfile> = None;
    if !profile_id.is_empty() {
        profile = tx
            .query_row(
                &format!(
                    "SELECT {WORKDAY_PROFILE_SELECT_COLS} FROM workday_profiles WHERE id = ?1 AND deleted = 0"
                ),
                params![profile_id],
                scan_workday_profile,
            )
            .optional()?;
    }
    if profile.is_none() {
        let candidate = tx
            .query_row(
                &format!(
                    "SELECT {WORKDAY_PROFILE_SELECT_COLS} FROM workday_profiles WHERE deleted = 0 ORDER BY is_default DESC, name ASC, id ASC LIMIT 1"
                ),
                [],
                scan_workday_profile,
            )
            .optional()?;
        if let Some(p) = candidate {
            if profile_id.is_empty() || p.is_default {
                profile = Some(p);
            }
        }
    }
    let profile = profile.unwrap_or_else(default_workday_profile);

    let mut sub_ids = Vec::new();
    let mut seen = HashSet::new();
    for r in &profile.ics_rules {
        if !r.subscription_id.is_empty() && seen.insert(r.subscription_id.clone()) {
            sub_ids.push(r.subscription_id.clone());
        }
    }

    let mut cached = Vec::new();
    if !sub_ids.is_empty() {
        let placeholders = vec!["?"; sub_ids.len()].join(",");
        let sql = format!(
            "SELECT subscription_id, uid, recurrence_id, title, notes, location, url, is_all_day, start_at, end_at, fetched_at
             FROM subscription_events_cache
             WHERE subscription_id IN ({placeholders})"
        );
        let mut stmt = tx.prepare(&sql)?;
        let rows = stmt.query_map(rusqlite::params_from_iter(sub_ids.iter()), |r| {
            let all_day: i64 = r.get(7)?;
            Ok(CachedSubEvent {
                subscription_id: r.get(0)?,
                uid: r.get(1)?,
                recurrence_id: r.get(2)?,
                title: r.get(3)?,
                notes: r.get(4)?,
                location: r.get(5)?,
                url: r.get(6)?,
                is_all_day: all_day != 0,
                start_at: r.get(8)?,
                end_at: r.get(9)?,
                fetched_at: r.get(10)?,
            })
        })?;
        for row in rows {
            cached.push(row?);
        }
    }

    Ok(WorkdayCalendar::build(profile, &cached))
}

fn extract_rrule_interval(rrule_str: &str) -> u32 {
    let cleaned = rrule_str.trim();
    let body = cleaned.strip_prefix("RRULE:").unwrap_or(cleaned);
    for part in body.split(';') {
        if let Some((k, v)) = part.trim().split_once('=') {
            if k.trim().eq_ignore_ascii_case("INTERVAL") {
                if let Ok(n) = v.trim().parse::<u32>() {
                    if n >= 1 {
                        return n;
                    }
                }
            }
        }
    }
    1
}

fn month_workday(year: i32, month: u32, first: bool, cal: &WorkdayCalendar) -> (NaiveDate, bool) {
    let first_day = NaiveDate::from_ymd_opt(year, month, 1).expect("valid month start");
    let next_month = first_day
        .checked_add_months(Months::new(1))
        .expect("valid next month");
    let last_day = next_month - Duration::days(1);

    if first {
        let mut d = first_day;
        while d <= last_day {
            if cal.is_workday(d) {
                return (d, true);
            }
            d += Duration::days(1);
        }
        (first_day, false)
    } else {
        let mut d = last_day;
        while d >= first_day {
            if cal.is_workday(d) {
                return (d, true);
            }
            d -= Duration::days(1);
        }
        (last_day, false)
    }
}

fn adjust_candidate_by_holiday_policy(
    cand: NaiveDate,
    holiday_policy: &str,
    cal: &WorkdayCalendar,
    min_exclusive: Option<NaiveDate>,
) -> (NaiveDate, String) {
    let (is_work, reason) = cal.classify(cand);
    match holiday_policy {
        "next_workday" => {
            if is_work {
                let note = if reason != "常规工作日" && reason != "排班工作日" {
                    reason
                } else {
                    String::new()
                };
                return (cand, note);
            }
            for step in 1..=90 {
                let d = cand + Duration::days(step);
                if cal.is_workday(d) {
                    return (d, format!("顺延（原 {} {}）", cand.format("%m-%d"), reason));
                }
            }
            (cand, String::new())
        }
        "prev_workday" => {
            if is_work {
                let note = if reason != "常规工作日" && reason != "排班工作日" {
                    reason
                } else {
                    String::new()
                };
                return (cand, note);
            }
            for step in 1..=90 {
                let d = cand - Duration::days(step);
                if let Some(min_d) = min_exclusive {
                    if d <= min_d {
                        break;
                    }
                }
                if cal.is_workday(d) {
                    return (d, format!("提前（原 {} {}）", cand.format("%m-%d"), reason));
                }
            }
            for step in 1..=90 {
                let d = cand + Duration::days(step);
                if cal.is_workday(d) {
                    return (d, format!("顺延（原 {} {}）", cand.format("%m-%d"), reason));
                }
            }
            (cand, String::new())
        }
        _ => {
            let note = if is_work && reason != "常规工作日" && reason != "排班工作日" {
                reason
            } else {
                String::new()
            };
            (cand, note)
        }
    }
}

pub fn next_task_occurrence_with_policy(
    rrule_str: &str,
    mode: &str,
    policy: Option<&RecurrencePolicy>,
    cal: &WorkdayCalendar,
    current_due_date: &str,
    completed_at: DateTime<Utc>,
) -> Result<(String, String, String)> {
    if rrule_str.trim().is_empty() {
        return Ok((String::new(), String::new(), String::new()));
    }
    let Some(policy) = policy else {
        let next = next_task_occurrence(rrule_str, mode, current_due_date, completed_at)?
            .unwrap_or_default();
        return Ok((next.clone(), next, String::new()));
    };

    let cur_idx = if policy.occurrence_index <= 0 {
        1
    } else {
        policy.occurrence_index
    };
    if policy.end_type == "count" && policy.end_count > 0 && cur_idx >= policy.end_count {
        return Ok((String::new(), String::new(), String::new()));
    }

    let mut min_exclusive = if !current_due_date.is_empty() {
        NaiveDate::parse_from_str(current_due_date, "%Y-%m-%d").ok()
    } else {
        None
    };

    let anchor_date = if mode.eq_ignore_ascii_case("COMPLETION") {
        let d = completed_at.date_naive();
        min_exclusive = Some(d);
        d
    } else {
        let base_str = if !policy.nominal_date.is_empty() {
            policy.nominal_date.as_str()
        } else {
            current_due_date
        };
        if !base_str.is_empty() {
            NaiveDate::parse_from_str(base_str, "%Y-%m-%d").map_err(|e| {
                EngineError::InvalidSchedule(format!("parse anchor date {base_str:?}: {e}"))
            })?
        } else {
            completed_at.date_naive()
        }
    };

    if policy.monthly_special == "first_workday" || policy.monthly_special == "last_workday" {
        let interval = extract_rrule_interval(rrule_str);
        let first_of_month = NaiveDate::from_ymd_opt(anchor_date.year(), anchor_date.month(), 1)
            .expect("valid month start");
        let target_month = first_of_month
            .checked_add_months(Months::new(interval))
            .ok_or_else(|| EngineError::InvalidSchedule("month overflow".to_owned()))?;
        let first_flag = policy.monthly_special == "first_workday";
        let (d, _) = month_workday(target_month.year(), target_month.month(), first_flag, cal);
        let final_str = d.format("%Y-%m-%d").to_string();
        if policy.end_type == "until" && !policy.end_until.is_empty() && final_str > policy.end_until
        {
            return Ok((String::new(), String::new(), String::new()));
        }
        let label = if first_flag {
            "本月首个工作日"
        } else {
            "本月末工作日"
        };
        return Ok((
            final_str,
            target_month.format("%Y-%m-%d").to_string(),
            label.to_owned(),
        ));
    }

    let anchor_dt = naive_date_start_in_tz(anchor_date, Tz::UTC)?;
    let Some(mut cand_dt) = rrule_after(rrule_str, anchor_dt, anchor_dt, false)? else {
        return Ok((String::new(), String::new(), String::new()));
    };

    finish_holiday_adjustment(
        rrule_str,
        anchor_dt,
        &mut cand_dt,
        policy,
        cal,
        min_exclusive,
    )
}

pub fn first_task_occurrence_with_policy(
    rrule_str: &str,
    policy: Option<&RecurrencePolicy>,
    cal: &WorkdayCalendar,
    start_date: &str,
) -> Result<(String, String, String)> {
    if start_date.trim().is_empty() {
        return Err(EngineError::InvalidInput(
            "start_date is required".to_owned(),
        ));
    }
    let start = NaiveDate::parse_from_str(start_date, "%Y-%m-%d").map_err(|e| {
        EngineError::InvalidSchedule(format!("parse start_date {start_date:?}: {e}"))
    })?;

    let Some(policy) = policy else {
        return Ok((start_date.to_owned(), start_date.to_owned(), String::new()));
    };
    if policy.end_type == "until" && !policy.end_until.is_empty() && start_date > policy.end_until.as_str() {
        return Ok((String::new(), String::new(), String::new()));
    }

    if policy.monthly_special == "first_workday" || policy.monthly_special == "last_workday" {
        let first_flag = policy.monthly_special == "first_workday";
        let (mut d, _) = month_workday(start.year(), start.month(), first_flag, cal);
        let mut month_anchor =
            NaiveDate::from_ymd_opt(start.year(), start.month(), 1).expect("valid month start");
        if d < start {
            let interval = extract_rrule_interval(rrule_str);
            month_anchor = month_anchor
                .checked_add_months(Months::new(interval))
                .ok_or_else(|| EngineError::InvalidSchedule("month overflow".to_owned()))?;
            (d, _) = month_workday(month_anchor.year(), month_anchor.month(), first_flag, cal);
        }
        let final_str = d.format("%Y-%m-%d").to_string();
        if policy.end_type == "until" && !policy.end_until.is_empty() && final_str > policy.end_until
        {
            return Ok((String::new(), String::new(), String::new()));
        }
        let label = if first_flag {
            "本月首个工作日"
        } else {
            "本月末工作日"
        };
        return Ok((
            final_str,
            month_anchor.format("%Y-%m-%d").to_string(),
            label.to_owned(),
        ));
    }

    if rrule_str.trim().is_empty() {
        return Ok((start_date.to_owned(), start_date.to_owned(), String::new()));
    }

    let start_dt = naive_date_start_in_tz(start, Tz::UTC)?;
    let Some(mut cand_dt) = rrule_after(rrule_str, start_dt, start_dt, true)? else {
        return Ok((String::new(), String::new(), String::new()));
    };

    finish_holiday_adjustment(rrule_str, start_dt, &mut cand_dt, policy, cal, None)
}

fn finish_holiday_adjustment(
    rrule_str: &str,
    dt_start: DateTime<Tz>,
    cand_dt: &mut DateTime<Tz>,
    policy: &RecurrencePolicy,
    cal: &WorkdayCalendar,
    min_exclusive: Option<NaiveDate>,
) -> Result<(String, String, String)> {
    match policy.holiday_policy.as_str() {
        "skip_offday" => {
            for _ in 0..730 {
                if cal.is_workday(cand_dt.date_naive()) {
                    break;
                }
                let Some(next) = rrule_after(rrule_str, dt_start, *cand_dt, false)? else {
                    return Ok((String::new(), String::new(), String::new()));
                };
                *cand_dt = next;
            }
            let d = cand_dt.date_naive();
            let final_str = d.format("%Y-%m-%d").to_string();
            if policy.end_type == "until"
                && !policy.end_until.is_empty()
                && final_str > policy.end_until
            {
                return Ok((String::new(), String::new(), String::new()));
            }
            let (_, reason) = cal.classify(d);
            let note = if reason != "常规工作日" && reason != "排班工作日" {
                reason
            } else {
                String::new()
            };
            Ok((final_str.clone(), final_str, note))
        }
        "only_offday" => {
            for _ in 0..730 {
                if !cal.is_workday(cand_dt.date_naive()) {
                    break;
                }
                let Some(next) = rrule_after(rrule_str, dt_start, *cand_dt, false)? else {
                    return Ok((String::new(), String::new(), String::new()));
                };
                *cand_dt = next;
            }
            let d = cand_dt.date_naive();
            let final_str = d.format("%Y-%m-%d").to_string();
            if policy.end_type == "until"
                && !policy.end_until.is_empty()
                && final_str > policy.end_until
            {
                return Ok((String::new(), String::new(), String::new()));
            }
            let (_, reason) = cal.classify(d);
            Ok((final_str.clone(), final_str, reason))
        }
        "next_workday" | "prev_workday" => {
            let cand_naive = cand_dt.date_naive();
            let (adj, adj_note) = adjust_candidate_by_holiday_policy(
                cand_naive,
                &policy.holiday_policy,
                cal,
                min_exclusive,
            );
            let final_str = adj.format("%Y-%m-%d").to_string();
            if policy.end_type == "until"
                && !policy.end_until.is_empty()
                && final_str > policy.end_until
            {
                return Ok((String::new(), String::new(), String::new()));
            }
            Ok((final_str, cand_naive.format("%Y-%m-%d").to_string(), adj_note))
        }
        _ => {
            let final_str = cand_dt.date_naive().format("%Y-%m-%d").to_string();
            if policy.end_type == "until"
                && !policy.end_until.is_empty()
                && final_str > policy.end_until
            {
                return Ok((String::new(), String::new(), String::new()));
            }
            Ok((final_str.clone(), final_str, String::new()))
        }
    }
}

impl Engine {
    pub fn create_workday_profile(&self, mut p: WorkdayProfile) -> Result<WorkdayProfile> {
        if p.id.is_empty() {
            p.id = new_entity_id();
        }
        if p.name.trim().is_empty() {
            p.name = "自定义工作日历".to_owned();
        }
        p = normalize_workday_profile(p);

        self.with_tx(|ctx, tx| {
            let mut changes = Vec::new();
            if p.is_default {
                let mut stmt = tx.prepare(
                    "SELECT id FROM workday_profiles WHERE deleted = 0 AND is_default = 1 AND id != ?1",
                )?;
                let prev_ids: Vec<String> = stmt
                    .query_map(params![p.id], |r| r.get(0))?
                    .collect::<std::result::Result<Vec<_>, _>>()?;
                for pid in prev_ids {
                    changes.push(LocalFieldChange::new(
                        ENTITY_WORKDAY_PROFILE,
                        pid,
                        "is_default",
                        Value::Bool(false),
                    ));
                }
            }
            changes.extend(workday_profile_field_changes(&p)?);
            ctx.apply_local_field_changes(tx, &changes)?;
            Ok(p.clone())
        })
    }

    pub fn update_workday_profile(&self, mut p: WorkdayProfile) -> Result<()> {
        if p.id.is_empty() {
            return Err(EngineError::InvalidInput(
                "workday profile ID is required".to_owned(),
            ));
        }
        p = normalize_workday_profile(p);

        self.with_tx(|ctx, tx| {
            let mut changes = Vec::new();
            if p.is_default {
                let mut stmt = tx.prepare(
                    "SELECT id FROM workday_profiles WHERE deleted = 0 AND is_default = 1 AND id != ?1",
                )?;
                let prev_ids: Vec<String> = stmt
                    .query_map(params![p.id], |r| r.get(0))?
                    .collect::<std::result::Result<Vec<_>, _>>()?;
                for pid in prev_ids {
                    changes.push(LocalFieldChange::new(
                        ENTITY_WORKDAY_PROFILE,
                        pid,
                        "is_default",
                        Value::Bool(false),
                    ));
                }
            }
            changes.extend(workday_profile_field_changes(&p)?);
            ctx.apply_local_field_changes(tx, &changes)
        })
    }

    pub fn delete_workday_profile(&self, id: &str) -> Result<()> {
        self.delete_entity(ENTITY_WORKDAY_PROFILE, id)
    }

    pub fn list_workday_profiles(&self) -> Result<Vec<WorkdayProfile>> {
        self.with_tx(|_ctx, tx| {
            let mut stmt = tx.prepare(&format!(
                "SELECT {WORKDAY_PROFILE_SELECT_COLS} FROM workday_profiles WHERE deleted = 0 ORDER BY is_default DESC, name ASC, id ASC"
            ))?;
            let rows = stmt
                .query_map([], scan_workday_profile)?
                .collect::<std::result::Result<Vec<_>, _>>()?;
            Ok(rows)
        })
    }

    pub fn get_workday_profile(&self, id: &str) -> Result<WorkdayProfile> {
        self.with_tx(|_ctx, tx| {
            tx.query_row(
                &format!("SELECT {WORKDAY_PROFILE_SELECT_COLS} FROM workday_profiles WHERE id = ?1"),
                params![id],
                scan_workday_profile,
            )
            .map_err(Into::into)
        })
    }

    pub fn build_workday_calendar_for_profile(&self, profile_id: &str) -> Result<WorkdayCalendar> {
        self.with_tx(|_ctx, tx| load_workday_calendar_tx(tx, profile_id))
    }

    pub fn preview_task_recurrence(
        &self,
        rrule_str: &str,
        mode: &str,
        policy: Option<&RecurrencePolicy>,
        start_date: &str,
        count: usize,
    ) -> Result<Vec<OccurrencePreview>> {
        let count = if count == 0 { 5 } else { count };
        let start_buf;
        let effective_start = if start_date.is_empty() {
            start_buf = self.now().format("%Y-%m-%d").to_string();
            start_buf.as_str()
        } else {
            start_date
        };
        let profile_id = policy.map(|p| p.profile_id.as_str()).unwrap_or("");
        let cal = self.build_workday_calendar_for_profile(profile_id)?;

        let (first_final, first_nom, first_note) =
            first_task_occurrence_with_policy(rrule_str, policy, &cal, effective_start)?;
        if first_final.is_empty() {
            return Ok(Vec::new());
        }

        let mut out = vec![OccurrencePreview {
            date: first_final.clone(),
            original_date: first_nom.clone(),
            note: first_note,
        }];

        let mut cur_final = first_final;
        let mut cur_nom = first_nom;
        for i in 2..=count {
            let step_policy = policy.map(|p| {
                let mut cp = p.clone();
                cp.occurrence_index = (i - 1) as i32;
                cp.nominal_date = cur_nom.clone();
                cp
            });
            let sim_date = NaiveDate::parse_from_str(&cur_final, "%Y-%m-%d")
                .unwrap_or_else(|_| self.now().date_naive());
            let sim_completed = naive_date_start_in_tz(sim_date, Tz::UTC)
                .unwrap()
                .with_timezone(&Utc);
            let (next_final, next_nom, next_note) = next_task_occurrence_with_policy(
                rrule_str,
                mode,
                step_policy.as_ref(),
                &cal,
                &cur_final,
                sim_completed,
            )?;
            if next_final.is_empty() {
                break;
            }
            out.push(OccurrencePreview {
                date: next_final.clone(),
                original_date: next_nom.clone(),
                note: next_note,
            });
            cur_final = next_final;
            cur_nom = next_nom;
        }

        Ok(out)
    }
}
