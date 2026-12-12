use chrono::{DateTime, Duration, NaiveDate, NaiveDateTime, SecondsFormat, TimeZone, Utc};
use rrule::Tz;
use rusqlite::params;

use crate::error::{EngineError, Result};
use crate::models::CachedSubEvent;
use crate::rrule_util::{parse_tz, rrule_between_inclusive};
use crate::Engine;

#[derive(Debug, Clone)]
struct ContentLine {
    name: String,
    value_type: Option<String>,
    tzid: Option<String>,
    value: String,
}

#[derive(Default)]
struct RawVEvent {
    uid: String,
    recurrence_id: String,
    summary: String,
    description: String,
    location: Option<String>,
    url: Option<String>,
    dtstart: Option<ContentLine>,
    dtend: Option<ContentLine>,
    duration: Option<String>,
    rrules: Vec<String>,
    exdates: Vec<ContentLine>,
}

fn unfold_lines(input: &str) -> Vec<String> {
    let mut lines: Vec<String> = Vec::new();
    for raw in input.lines() {
        let line = raw.strip_suffix('\r').unwrap_or(raw);
        if let Some(rest) = line.strip_prefix(' ').or_else(|| line.strip_prefix('\t')) {
            if let Some(prev) = lines.last_mut() {
                prev.push_str(rest);
                continue;
            }
        }
        lines.push(line.to_owned());
    }
    lines
}

fn split_unquoted_colon(line: &str) -> Option<(&str, &str)> {
    let mut in_quotes = false;
    for (idx, ch) in line.char_indices() {
        match ch {
            '"' => in_quotes = !in_quotes,
            ':' if !in_quotes => return Some((&line[..idx], &line[idx + 1..])),
            _ => {}
        }
    }
    None
}

fn parse_content_line(line: &str) -> Option<ContentLine> {
    let (lhs, val) = split_unquoted_colon(line)?;
    let mut parts = lhs.split(';');
    let name = parts.next()?.trim().to_ascii_uppercase();
    let mut value_type = None;
    let mut tzid = None;
    for param in parts {
        if let Some((k, v)) = param.split_once('=') {
            let key = k.trim().to_ascii_uppercase();
            let cleaned_v = v.trim().trim_matches('"').to_owned();
            if key == "VALUE" {
                value_type = Some(cleaned_v.to_ascii_uppercase());
            } else if key == "TZID" && !cleaned_v.is_empty() {
                tzid = Some(cleaned_v);
            }
        }
    }
    Some(ContentLine {
        name,
        value_type,
        tzid,
        value: val.to_owned(),
    })
}

fn unescape_ics_text(s: &str) -> String {
    let mut out = String::with_capacity(s.len());
    let mut chars = s.chars();
    while let Some(ch) = chars.next() {
        if ch == '\\' {
            match chars.next() {
                Some('n') | Some('N') => out.push('\n'),
                Some(',') => out.push(','),
                Some(';') => out.push(';'),
                Some('\\') => out.push('\\'),
                Some(other) => {
                    out.push('\\');
                    out.push(other);
                }
                None => out.push('\\'),
            }
        } else {
            out.push(ch);
        }
    }
    out
}

fn is_eight_digits(s: &str) -> bool {
    s.len() == 8 && s.bytes().all(|b| b.is_ascii_digit())
}

fn parse_ics_date_value(val: &str) -> Option<DateTime<Tz>> {
    let s = val.trim();
    if is_eight_digits(s) {
        let d = NaiveDate::parse_from_str(s, "%Y%m%d").ok()?;
        let ndt = d.and_hms_opt(0, 0, 0)?;
        return Tz::UTC.from_local_datetime(&ndt).earliest();
    }
    if let Ok(d) = NaiveDate::parse_from_str(s, "%Y-%m-%d") {
        let ndt = d.and_hms_opt(0, 0, 0)?;
        return Tz::UTC.from_local_datetime(&ndt).earliest();
    }
    None
}

fn parse_ics_datetime_value(line: &ContentLine) -> Option<(DateTime<Tz>, bool)> {
    let raw = line.value.trim();
    let explicit_date = line.value_type.as_deref() == Some("DATE");
    if explicit_date || is_eight_digits(raw) {
        let dt = parse_ics_date_value(raw)?;
        return Some((dt, true));
    }

    if let Some(utc_body) = raw.strip_suffix('Z') {
        let ndt = NaiveDateTime::parse_from_str(utc_body, "%Y%m%dT%H%M%S").ok()?;
        return Tz::UTC
            .from_local_datetime(&ndt)
            .earliest()
            .map(|dt| (dt, false));
    }

    if let Ok(ndt) = NaiveDateTime::parse_from_str(raw, "%Y%m%dT%H%M%S") {
        let tz = parse_tz(line.tzid.as_deref());
        return tz.from_local_datetime(&ndt).earliest().map(|dt| (dt, false));
    }

    if let Ok(dt) = DateTime::parse_from_rfc3339(raw) {
        return Some((dt.with_timezone(&Tz::UTC), false));
    }

    None
}

fn parse_iso_duration(raw: &str) -> Option<Duration> {
    let s = raw.trim();
    let (sign, rest) = if let Some(r) = s.strip_prefix('-') {
        (-1i64, r)
    } else if let Some(r) = s.strip_prefix('+') {
        (1i64, r)
    } else {
        (1i64, s)
    };
    let rest = rest.strip_prefix('P')?;
    if rest.is_empty() {
        return None;
    }

    let mut total_secs: i64 = 0;
    let mut num_buf = String::new();
    let mut in_time = false;
    for ch in rest.chars() {
        if ch == 'T' {
            in_time = true;
            continue;
        }
        if ch.is_ascii_digit() {
            num_buf.push(ch);
            continue;
        }
        let n: i64 = num_buf.parse().ok()?;
        num_buf.clear();
        match (in_time, ch) {
            (false, 'W') => total_secs += n * 7 * 86_400,
            (false, 'D') => total_secs += n * 86_400,
            (true, 'H') => total_secs += n * 3_600,
            (true, 'M') => total_secs += n * 60,
            (true, 'S') => total_secs += n,
            _ => return None,
        }
    }
    Some(Duration::seconds(sign * total_secs))
}

fn parse_ics_event_times(ev: &RawVEvent) -> Option<(DateTime<Tz>, DateTime<Tz>, bool)> {
    let dtstart_line = ev.dtstart.as_ref()?;
    let (start_at, is_all_day) = parse_ics_datetime_value(dtstart_line)?;

    let mut end_at: Option<DateTime<Tz>> = ev
        .dtend
        .as_ref()
        .and_then(parse_ics_datetime_value)
        .map(|(dt, _)| dt);

    if end_at.is_none() {
        if let Some(ref dur_str) = ev.duration {
            if let Some(d) = parse_iso_duration(dur_str) {
                if d > Duration::zero() {
                    end_at = Some(start_at + d);
                }
            }
        }
    }

    let resolved_end = match end_at {
        Some(en) if en > start_at => en,
        _ => {
            if is_all_day {
                start_at + Duration::days(1)
            } else {
                start_at + Duration::hours(1)
            }
        }
    };

    Some((start_at, resolved_end, is_all_day))
}

fn parse_exdate_keys(lines: &[ContentLine], is_all_day: bool) -> Vec<String> {
    let mut keys = Vec::new();
    for line in lines {
        for part in line.value.split(',') {
            let trimmed = part.trim();
            if trimmed.is_empty() {
                continue;
            }
            let sub_line = ContentLine {
                name: line.name.clone(),
                value_type: line.value_type.clone(),
                tzid: line.tzid.clone(),
                value: trimmed.to_owned(),
            };
            if let Some((dt, _)) = parse_ics_datetime_value(&sub_line) {
                let utc = dt.with_timezone(&Utc);
                if is_all_day {
                    keys.push(utc.format("%Y-%m-%d").to_string());
                } else {
                    keys.push(utc.to_rfc3339_opts(SecondsFormat::Secs, true));
                }
            }
        }
    }
    keys
}

/// Parses an iCalendar (`.ics`) payload into `CachedSubEvent` records.
/// Does NOT write to `sync_clocks` or `pending_deltas`.
pub fn parse_ics(
    input: &str,
    subscription_id: &str,
    horizon_start: Option<DateTime<Utc>>,
    horizon_end: Option<DateTime<Utc>>,
    now: DateTime<Utc>,
) -> Result<Vec<CachedSubEvent>> {
    let lines = unfold_lines(input);
    let mut events: Vec<RawVEvent> = Vec::new();
    let mut current: Option<RawVEvent> = None;
    let mut in_vcalendar = false;
    let mut nesting = 0usize;

    for raw_line in lines {
        let line = raw_line.trim_end();
        if line.is_empty() {
            continue;
        }
        let upper = line.to_ascii_uppercase();
        if upper == "BEGIN:VCALENDAR" {
            in_vcalendar = true;
            continue;
        }
        if upper == "END:VCALENDAR" {
            in_vcalendar = false;
            continue;
        }
        if upper == "BEGIN:VEVENT" {
            current = Some(RawVEvent::default());
            nesting = 0;
            continue;
        }
        if upper == "END:VEVENT" {
            if let Some(ev) = current.take() {
                events.push(ev);
            }
            continue;
        }
        let Some(ref mut ev) = current else {
            continue;
        };
        if upper.starts_with("BEGIN:") {
            nesting += 1;
            continue;
        }
        if upper.starts_with("END:") {
            nesting = nesting.saturating_sub(1);
            continue;
        }
        if nesting > 0 {
            continue;
        }

        let Some(cl) = parse_content_line(line) else {
            continue;
        };
        match cl.name.as_str() {
            "UID" => ev.uid = cl.value.trim().to_owned(),
            "RECURRENCE-ID" => ev.recurrence_id = cl.value.trim().to_owned(),
            "SUMMARY" => ev.summary = unescape_ics_text(&cl.value),
            "DESCRIPTION" => ev.description = unescape_ics_text(&cl.value),
            "LOCATION" => {
                if !cl.value.is_empty() {
                    ev.location = Some(unescape_ics_text(&cl.value));
                }
            }
            "URL" => {
                let u = cl.value.trim();
                if !u.is_empty() {
                    ev.url = Some(u.to_owned());
                }
            }
            "DTSTART" => ev.dtstart = Some(cl),
            "DTEND" => ev.dtend = Some(cl),
            "DURATION" => ev.duration = Some(cl.value),
            "RRULE" => ev.rrules.push(cl.value),
            "EXDATE" => ev.exdates.push(cl),
            _ => {}
        }
    }

    if !in_vcalendar && events.is_empty() && !input.contains("BEGIN:VCALENDAR") {
        return Err(EngineError::InvalidInput(
            "parse ics: missing BEGIN:VCALENDAR".to_owned(),
        ));
    }

    let fetched_at = now.to_rfc3339_opts(SecondsFormat::Secs, true);
    let mut out = Vec::new();

    for ev in events {
        if ev.uid.is_empty() {
            continue;
        }
        let Some((start_at, end_at, is_all_day)) = parse_ics_event_times(&ev) else {
            continue;
        };

        if ev.rrules.is_empty() {
            let s_utc = start_at.with_timezone(&Utc);
            let e_utc = end_at.with_timezone(&Utc);
            if let Some(hs) = horizon_start {
                if !(e_utc > hs) {
                    continue;
                }
            }
            if let Some(he) = horizon_end {
                if !(s_utc < he) {
                    continue;
                }
            }
            let (start_str, end_str) = if is_all_day {
                (
                    start_at.format("%Y-%m-%d").to_string(),
                    end_at.format("%Y-%m-%d").to_string(),
                )
            } else {
                (
                    s_utc.to_rfc3339_opts(SecondsFormat::Secs, true),
                    e_utc.to_rfc3339_opts(SecondsFormat::Secs, true),
                )
            };
            out.push(CachedSubEvent {
                subscription_id: subscription_id.to_owned(),
                uid: ev.uid,
                recurrence_id: ev.recurrence_id,
                title: ev.summary,
                notes: ev.description,
                location: ev.location,
                url: ev.url,
                is_all_day,
                start_at: start_str,
                end_at: end_str,
                fetched_at: fetched_at.clone(),
            });
            continue;
        }

        let mut dur = end_at.signed_duration_since(start_at);
        if dur <= Duration::zero() {
            dur = if is_all_day {
                Duration::days(1)
            } else {
                Duration::hours(1)
            };
        }

        let rec_start = horizon_start.unwrap_or_else(|| now - Duration::days(365 * 5));
        let rec_end = horizon_end.unwrap_or_else(|| now + Duration::days(365 * 5));
        let ex_set: std::collections::HashSet<String> =
            parse_exdate_keys(&ev.exdates, is_all_day)
                .into_iter()
                .collect();

        let tz = if is_all_day {
            Tz::UTC
        } else {
            start_at.timezone()
        };
        let dt_start_tz = start_at.with_timezone(&tz);
        let search_after = rec_start.with_timezone(&tz) - dur;
        let search_before = rec_end.with_timezone(&tz);

        let Ok(hits) = rrule_between_inclusive(&ev.rrules[0], dt_start_tz, search_after, search_before) else {
            continue;
        };
        for occ_start in hits {
            let occ_end = occ_start + dur;
            let s_utc = occ_start.with_timezone(&Utc);
            let e_utc = occ_end.with_timezone(&Utc);
            if !(s_utc < rec_end && e_utc > rec_start) {
                continue;
            }
            let (start_str, end_str, rec_id) = if is_all_day {
                let s = occ_start.format("%Y-%m-%d").to_string();
                let e = occ_end.format("%Y-%m-%d").to_string();
                (s.clone(), e, s)
            } else {
                let s = s_utc.to_rfc3339_opts(SecondsFormat::Secs, true);
                let e = e_utc.to_rfc3339_opts(SecondsFormat::Secs, true);
                (s.clone(), e, s)
            };
            if ex_set.contains(&rec_id) {
                continue;
            }
            out.push(CachedSubEvent {
                subscription_id: subscription_id.to_owned(),
                uid: ev.uid.clone(),
                recurrence_id: rec_id,
                title: ev.summary.clone(),
                notes: ev.description.clone(),
                location: ev.location.clone(),
                url: ev.url.clone(),
                is_all_day,
                start_at: start_str,
                end_at: end_str,
                fetched_at: fetched_at.clone(),
            });
        }
    }

    Ok(out)
}

impl Engine {
    /// Atomically replaces local cached events for `subscription_id`.
    /// NEVER writes to `sync_clocks` or `pending_deltas`.
    pub fn replace_subscription_cache(
        &self,
        subscription_id: &str,
        events: &[CachedSubEvent],
    ) -> Result<()> {
        self.with_tx(|_ctx, tx| {
            tx.execute(
                "DELETE FROM subscription_events_cache WHERE subscription_id = ?1",
                params![subscription_id],
            )?;

            let mut stmt = tx.prepare(
                "INSERT INTO subscription_events_cache
                 (subscription_id, uid, recurrence_id, title, notes, location, url, is_all_day, start_at, end_at, fetched_at)
                 VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11)
                 ON CONFLICT(subscription_id, uid, recurrence_id) DO UPDATE SET
                   title = excluded.title,
                   notes = excluded.notes,
                   location = excluded.location,
                   url = excluded.url,
                   is_all_day = excluded.is_all_day,
                   start_at = excluded.start_at,
                   end_at = excluded.end_at,
                   fetched_at = excluded.fetched_at",
            )?;

            for ev in events {
                let all_day = if ev.is_all_day { 1i64 } else { 0i64 };
                stmt.execute(params![
                    subscription_id,
                    ev.uid,
                    ev.recurrence_id,
                    ev.title,
                    ev.notes,
                    ev.location,
                    ev.url,
                    all_day,
                    ev.start_at,
                    ev.end_at,
                    ev.fetched_at,
                ])?;
            }
            Ok(())
        })
    }
}
