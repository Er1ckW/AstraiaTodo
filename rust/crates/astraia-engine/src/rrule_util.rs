use std::collections::{HashMap, HashSet};
use std::str::FromStr;

use chrono::{DateTime, Duration, NaiveDate, SecondsFormat, TimeZone, Utc};
use rrule::{RRule, RRuleSet, Tz, Unvalidated};

use crate::error::{EngineError, Result};
use crate::models::{Event, EventOccurrence};

const MAX_RRULE_HITS: usize = 10_000;

pub fn parse_tz(tz_name: Option<&str>) -> Tz {
    let Some(name) = tz_name.map(str::trim).filter(|s| !s.is_empty()) else {
        return Tz::UTC;
    };
    chrono_tz::Tz::from_str(name)
        .map(Tz::from)
        .unwrap_or(Tz::UTC)
}

pub fn naive_date_start_in_tz(date: NaiveDate, tz: Tz) -> Result<DateTime<Tz>> {
    let ndt = date
        .and_hms_opt(0, 0, 0)
        .ok_or_else(|| EngineError::InvalidSchedule("invalid midnight".to_owned()))?;
    tz.from_local_datetime(&ndt)
        .earliest()
        .ok_or_else(|| EngineError::InvalidSchedule(format!("invalid local date {date} in tz")))
}

pub fn parse_event_bounds_in_tz(
    start_str: &str,
    end_str: &str,
    is_all_day: bool,
    tz: Tz,
) -> Result<(DateTime<Tz>, DateTime<Tz>)> {
    if is_all_day {
        let s = NaiveDate::parse_from_str(start_str, "%Y-%m-%d")
            .map_err(|e| EngineError::InvalidSchedule(format!("parse all-day start {start_str:?}: {e}")))?;
        let e = NaiveDate::parse_from_str(end_str, "%Y-%m-%d")
            .map_err(|e| EngineError::InvalidSchedule(format!("parse all-day end {end_str:?}: {e}")))?;
        return Ok((naive_date_start_in_tz(s, tz)?, naive_date_start_in_tz(e, tz)?));
    }
    let s = DateTime::parse_from_rfc3339(start_str)
        .map_err(|e| EngineError::InvalidSchedule(format!("parse start_at {start_str:?}: {e}")))?;
    let e = DateTime::parse_from_rfc3339(end_str)
        .map_err(|e| EngineError::InvalidSchedule(format!("parse end_at {end_str:?}: {e}")))?;
    Ok((s.with_timezone(&tz), e.with_timezone(&tz)))
}

pub fn build_rrule_set(rrule_str: &str, dt_start: DateTime<Tz>) -> Result<RRuleSet> {
    let cleaned = rrule_str.trim();
    let body = cleaned.strip_prefix("RRULE:").unwrap_or(cleaned);
    let parsed: RRule<Unvalidated> = body.parse().map_err(|e| {
        EngineError::InvalidSchedule(format!("parse rrule {rrule_str:?}: {e}"))
    })?;
    let validated = parsed.validate(dt_start).map_err(|e| {
        EngineError::InvalidSchedule(format!("validate rrule {rrule_str:?}: {e}"))
    })?;
    Ok(RRuleSet::new(dt_start).rrule(validated))
}

/// Emulates `rrule-go`'s `rule.After(anchor, inclusive)`.
pub fn rrule_after(
    rrule_str: &str,
    dt_start: DateTime<Tz>,
    anchor: DateTime<Tz>,
    inclusive: bool,
) -> Result<Option<DateTime<Tz>>> {
    let set = build_rrule_set(rrule_str, dt_start)?;
    for occ in set.into_iter().take(MAX_RRULE_HITS) {
        if inclusive {
            if occ >= anchor {
                return Ok(Some(occ));
            }
        } else if occ > anchor {
            return Ok(Some(occ));
        }
    }
    Ok(None)
}

/// Emulates `rrule-go`'s `rule.Between(after, before, true)` (inclusive on both ends).
pub fn rrule_between_inclusive(
    rrule_str: &str,
    dt_start: DateTime<Tz>,
    after: DateTime<Tz>,
    before: DateTime<Tz>,
) -> Result<Vec<DateTime<Tz>>> {
    let set = build_rrule_set(rrule_str, dt_start)?;
    let mut out = Vec::new();
    for occ in set.into_iter().take(MAX_RRULE_HITS) {
        if occ > before {
            break;
        }
        if occ >= after {
            out.push(occ);
        }
    }
    Ok(out)
}

/// Computes the next `"YYYY-MM-DD"` `due_date` for a recurring task.
pub fn next_task_occurrence(
    rrule_str: &str,
    mode: &str,
    current_due_date: &str,
    completed_at: DateTime<Utc>,
) -> Result<Option<String>> {
    if rrule_str.trim().is_empty() {
        return Ok(None);
    }

    let anchor_date = if mode.eq_ignore_ascii_case("COMPLETION") {
        completed_at.date_naive()
    } else if !current_due_date.is_empty() {
        NaiveDate::parse_from_str(current_due_date, "%Y-%m-%d").map_err(|e| {
            EngineError::InvalidSchedule(format!("parse current_due_date {current_due_date:?}: {e}"))
        })?
    } else {
        completed_at.date_naive()
    };

    let anchor_dt = naive_date_start_in_tz(anchor_date, Tz::UTC)?;
    let next = rrule_after(rrule_str, anchor_dt, anchor_dt, false)?;
    Ok(next.map(|dt| dt.format("%Y-%m-%d").to_string()))
}

/// Computes the deterministic `occurrence_key` for the next recurring task instance.
pub fn next_occurrence_key(mode: &str, current_key: &str, next_due_date: &str) -> String {
    if mode.eq_ignore_ascii_case("COMPLETION") {
        let mut n = 1i64;
        if let Some(rest) = current_key.strip_prefix("seq_") {
            if let Ok(parsed) = rest.parse::<i64>() {
                if parsed >= 1 {
                    n = parsed;
                }
            }
        }
        return format!("seq_{}", n + 1);
    }
    next_due_date.to_owned()
}

/// Expands a recurring (or non-recurring) `Event` within `[range_start, range_end)`,
/// honoring timezone, `exdates`, and exception override events.
pub fn expand_recurring_event(
    ev: &Event,
    range_start: DateTime<Utc>,
    range_end: DateTime<Utc>,
    exceptions: &[Event],
) -> Result<Vec<EventOccurrence>> {
    if ev.deleted {
        return Ok(Vec::new());
    }

    let mut ex_map: HashMap<&str, &Event> = HashMap::with_capacity(exceptions.len());
    for ex in exceptions {
        if let Some(ref orig) = ex.original_start_at {
            if !orig.is_empty() {
                ex_map.insert(orig.as_str(), ex);
            }
        }
    }

    let exdate_set: HashSet<&str> = ev.exdates.iter().map(String::as_str).collect();

    let empty_rrule = ev
        .rrule
        .as_deref()
        .map(str::trim)
        .unwrap_or("")
        .is_empty();
    if empty_rrule {
        let (ev_start, ev_end) =
            parse_event_bounds_in_tz(&ev.start_at, &ev.end_at, ev.is_all_day, Tz::UTC)?;
        let s_utc = ev_start.with_timezone(&Utc);
        let e_utc = ev_end.with_timezone(&Utc);
        if !(s_utc < range_end && e_utc > range_start) {
            return Ok(Vec::new());
        }
        return Ok(vec![EventOccurrence {
            event_id: ev.id.clone(),
            series_id: None,
            original_start_at: String::new(),
            calendar_id: ev.calendar_id.clone(),
            title: ev.title.clone(),
            notes: ev.notes.clone(),
            location: ev.location.clone(),
            url: ev.url.clone(),
            is_all_day: ev.is_all_day,
            start_at: ev.start_at.clone(),
            end_at: ev.end_at.clone(),
            status: ev.status.clone(),
            color: ev.color.clone(),
        }]);
    }

    let tz = parse_tz(ev.timezone.as_deref());
    let (dt_start, dt_end) =
        parse_event_bounds_in_tz(&ev.start_at, &ev.end_at, ev.is_all_day, tz)?;
    let mut duration = dt_end.signed_duration_since(dt_start);
    if duration <= Duration::zero() {
        duration = Duration::hours(1);
    }

    let search_after = range_start.with_timezone(&tz) - duration;
    let range_end_tz = range_end.with_timezone(&tz);
    let rrule_str = ev.rrule.as_deref().unwrap_or("");
    let hits = rrule_between_inclusive(rrule_str, dt_start, search_after, range_end_tz)?;

    let mut out = Vec::with_capacity(hits.len());
    for occ_start in hits {
        let occ_end = occ_start + duration;
        let s_utc = occ_start.with_timezone(&Utc);
        let e_utc = occ_end.with_timezone(&Utc);
        if !(s_utc < range_end && e_utc > range_start) {
            continue;
        }
        let orig_key = if ev.is_all_day {
            occ_start.format("%Y-%m-%d").to_string()
        } else {
            s_utc.to_rfc3339_opts(SecondsFormat::Secs, true)
        };
        if exdate_set.contains(orig_key.as_str()) || ex_map.contains_key(orig_key.as_str()) {
            continue;
        }
        let (start_str, end_str) = if ev.is_all_day {
            (
                occ_start.format("%Y-%m-%d").to_string(),
                occ_end.format("%Y-%m-%d").to_string(),
            )
        } else {
            (
                s_utc.to_rfc3339_opts(SecondsFormat::Secs, true),
                e_utc.to_rfc3339_opts(SecondsFormat::Secs, true),
            )
        };
        out.push(EventOccurrence {
            event_id: ev.id.clone(),
            series_id: Some(ev.id.clone()),
            original_start_at: orig_key,
            calendar_id: ev.calendar_id.clone(),
            title: ev.title.clone(),
            notes: ev.notes.clone(),
            location: ev.location.clone(),
            url: ev.url.clone(),
            is_all_day: ev.is_all_day,
            start_at: start_str,
            end_at: end_str,
            status: ev.status.clone(),
            color: ev.color.clone(),
        });
    }

    let mut seen_ex = HashSet::with_capacity(exceptions.len());
    for ex in exceptions {
        if ex.deleted || !seen_ex.insert(ex.id.as_str()) {
            continue;
        }
        let orig_key = ex.original_start_at.clone().unwrap_or_default();
        if !orig_key.is_empty() && exdate_set.contains(orig_key.as_str()) {
            continue;
        }
        let ex_tz = parse_tz(ex.timezone.as_deref().or(ev.timezone.as_deref()));
        let Ok((ex_s, ex_e)) = parse_event_bounds_in_tz(&ex.start_at, &ex.end_at, ex.is_all_day, ex_tz)
        else {
            continue;
        };
        if !(ex_s.with_timezone(&Utc) < range_end && ex_e.with_timezone(&Utc) > range_start) {
            continue;
        }
        out.push(EventOccurrence {
            event_id: ex.id.clone(),
            series_id: Some(ev.id.clone()),
            original_start_at: orig_key,
            calendar_id: ex.calendar_id.clone(),
            title: ex.title.clone(),
            notes: ex.notes.clone(),
            location: ex.location.clone(),
            url: ex.url.clone(),
            is_all_day: ex.is_all_day,
            start_at: ex.start_at.clone(),
            end_at: ex.end_at.clone(),
            status: ex.status.clone(),
            color: ex.color.clone(),
        });
    }

    out.sort_by(|a, b| {
        a.start_at
            .cmp(&b.start_at)
            .then_with(|| a.event_id.cmp(&b.event_id))
    });
    Ok(out)
}
