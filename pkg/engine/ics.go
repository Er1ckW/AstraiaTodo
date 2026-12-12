package engine

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	ics "github.com/arran4/golang-ical"
	"github.com/teambition/rrule-go"
)

func isEightDigits(s string) bool {
	if len(s) != 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isICSAllDayStart(ev *ics.VEvent) bool {
	if ev == nil {
		return false
	}
	p := ev.GetProperty(ics.ComponentPropertyDtStart)
	if p == nil {
		return false
	}
	if vals, ok := p.ICalParameters["VALUE"]; ok {
		for _, v := range vals {
			if strings.EqualFold(strings.TrimSpace(v), "DATE") {
				return true
			}
		}
	}
	return isEightDigits(strings.TrimSpace(p.Value))
}

func parseICSEventTimes(ev *ics.VEvent) (startAt, endAt time.Time, isAllDay bool, ok bool) {
	if isICSAllDayStart(ev) {
		st, err := ev.GetAllDayStartAtWithOptions(time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, false, false
		}
		isAllDay = true
		startAt = st
		en, err := ev.GetAllDayEndAtWithOptions(time.UTC)
		if err != nil {
			if durVal, durErr := ev.GetDuration(); durErr == nil {
				if td := durVal.TimeDuration(); td > 0 {
					en = startAt.Add(td)
				}
			}
		}
		if en.IsZero() || !en.After(startAt) {
			en = startAt.AddDate(0, 0, 1)
		}
		return startAt, en, true, true
	}

	st, err := ev.GetStartAt()
	if err != nil {
		st, err = ev.GetAllDayStartAtWithOptions(time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, false, false
		}
		isAllDay = true
	}
	startAt = st

	if isAllDay {
		en, err := ev.GetAllDayEndAtWithOptions(time.UTC)
		if err != nil {
			if durVal, durErr := ev.GetDuration(); durErr == nil {
				if td := durVal.TimeDuration(); td > 0 {
					en = startAt.Add(td)
				}
			}
		}
		if en.IsZero() || !en.After(startAt) {
			en = startAt.AddDate(0, 0, 1)
		}
		return startAt, en, true, true
	}

	en, err := ev.GetEndAt()
	if err != nil {
		if durVal, durErr := ev.GetDuration(); durErr == nil {
			if td := durVal.TimeDuration(); td > 0 {
				en = startAt.Add(td)
			}
		}
	}
	if en.IsZero() || !en.After(startAt) {
		en = startAt.Add(time.Hour)
	}
	return startAt, en, false, true
}

// ParseICS parses an iCalendar (.ics) stream into CachedSubEvent records.
// When horizonStart/horizonEnd are non-zero, events are filtered/expanded over [horizonStart, horizonEnd).
// When zero bounds are supplied, all non-recurring events are kept and RRULE series expand over [now-5y, now+5y).
// It does not write to any sync tables.
func ParseICS(r io.Reader, subscriptionID string, horizonStart, horizonEnd, now time.Time) ([]CachedSubEvent, error) {
	cal, err := ics.ParseCalendar(r)
	if err != nil {
		return nil, fmt.Errorf("parse ics: %w", err)
	}
	fetchedAt := now.UTC().Format(time.RFC3339)
	var out []CachedSubEvent

	for _, ev := range cal.Events() {
		uid := ev.Id()
		if uid == "" {
			continue
		}
		summary := ""
		if p := ev.GetProperty(ics.ComponentPropertySummary); p != nil {
			summary = ics.FromText(p.Value)
		}
		desc := ""
		if p := ev.GetProperty(ics.ComponentPropertyDescription); p != nil {
			desc = ics.FromText(p.Value)
		}
		var location *string
		if p := ev.GetProperty(ics.ComponentPropertyLocation); p != nil && p.Value != "" {
			v := ics.FromText(p.Value)
			location = &v
		}
		var urlPtr *string
		if p := ev.GetProperty(ics.ComponentPropertyUrl); p != nil && p.Value != "" {
			v := strings.TrimSpace(p.Value)
			urlPtr = &v
		}

		startAt, endAt, isAllDay, ok := parseICSEventTimes(ev)
		if !ok {
			continue
		}

		rrProps := ev.GetProperties(ics.ComponentPropertyRrule)
		if len(rrProps) == 0 {
			if !horizonStart.IsZero() && !endAt.After(horizonStart) {
				continue
			}
			if !horizonEnd.IsZero() && !startAt.Before(horizonEnd) {
				continue
			}
			var startStr, endStr string
			if isAllDay {
				startStr = startAt.Format("2006-01-02")
				endStr = endAt.Format("2006-01-02")
			} else {
				startStr = startAt.UTC().Format(time.RFC3339)
				endStr = endAt.UTC().Format(time.RFC3339)
			}
			recID := ""
			if p := ev.GetProperty(ics.ComponentPropertyRecurrenceId); p != nil {
				recID = p.Value
			}
			out = append(out, CachedSubEvent{
				SubscriptionID: subscriptionID,
				UID:            uid,
				RecurrenceID:   recID,
				Title:          summary,
				Notes:          desc,
				Location:       location,
				URL:            urlPtr,
				IsAllDay:       isAllDay,
				StartAt:        startStr,
				EndAt:          endStr,
				FetchedAt:      fetchedAt,
			})
			continue
		}

		dur := endAt.Sub(startAt)
		if dur <= 0 {
			if isAllDay {
				dur = 24 * time.Hour
			} else {
				dur = time.Hour
			}
		}

		recStart := horizonStart
		if recStart.IsZero() {
			recStart = now.AddDate(-5, 0, 0)
		}
		recEnd := horizonEnd
		if recEnd.IsZero() {
			recEnd = now.AddDate(5, 0, 0)
		}

		exSet := map[string]struct{}{}
		var exDates []time.Time
		if isAllDay {
			exDates, _ = ev.GetExDatesWithOptions(time.UTC)
		} else {
			exDates, _ = ev.GetExDates()
		}
		for _, exd := range exDates {
			if isAllDay {
				exSet[exd.UTC().Format("2006-01-02")] = struct{}{}
			} else {
				exSet[exd.UTC().Format(time.RFC3339)] = struct{}{}
			}
		}

		rrVal := strings.TrimPrefix(strings.TrimSpace(rrProps[0].Value), "RRULE:")
		rule, err := rrule.StrToRRule(rrVal)
		if err != nil {
			continue
		}
		loc := startAt.Location()
		if isAllDay {
			loc = time.UTC
		}
		rule.DTStart(startAt)
		hits := rule.Between(recStart.In(loc).Add(-dur), recEnd.In(loc), true)
		for _, occStart := range hits {
			occEnd := occStart.Add(dur)
			if !(occStart.Before(recEnd) && occEnd.After(recStart)) {
				continue
			}
			var startStr, endStr, recID string
			if isAllDay {
				startStr = occStart.Format("2006-01-02")
				endStr = occEnd.Format("2006-01-02")
				recID = startStr
			} else {
				startStr = occStart.UTC().Format(time.RFC3339)
				endStr = occEnd.UTC().Format(time.RFC3339)
				recID = startStr
			}
			if _, excluded := exSet[recID]; excluded {
				continue
			}
			out = append(out, CachedSubEvent{
				SubscriptionID: subscriptionID,
				UID:            uid,
				RecurrenceID:   recID,
				Title:          summary,
				Notes:          desc,
				Location:       location,
				URL:            urlPtr,
				IsAllDay:       isAllDay,
				StartAt:        startStr,
				EndAt:          endStr,
				FetchedAt:      fetchedAt,
			})
		}
	}
	return out, nil
}

// ReplaceSubscriptionCache atomically replaces local cached events for subscriptionID.
// It NEVER touches sync_clocks or pending_deltas.
func (e *Engine) ReplaceSubscriptionCache(subscriptionID string, events []CachedSubEvent) error {
	return e.withTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM subscription_events_cache WHERE subscription_id = ?`, subscriptionID); err != nil {
			return err
		}
		stmt, err := tx.Prepare(
			`INSERT INTO subscription_events_cache
			 (subscription_id, uid, recurrence_id, title, notes, location, url, is_all_day, start_at, end_at, fetched_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(subscription_id, uid, recurrence_id) DO UPDATE SET
			   title = excluded.title,
			   notes = excluded.notes,
			   location = excluded.location,
			   url = excluded.url,
			   is_all_day = excluded.is_all_day,
			   start_at = excluded.start_at,
			   end_at = excluded.end_at,
			   fetched_at = excluded.fetched_at`,
		)
		if err != nil {
			return err
		}
		defer stmt.Close()

		for _, ev := range events {
			allDay := 0
			if ev.IsAllDay {
				allDay = 1
			}
			var locVal, urlVal any
			if ev.Location != nil {
				locVal = *ev.Location
			}
			if ev.URL != nil {
				urlVal = *ev.URL
			}
			if _, err := stmt.Exec(
				subscriptionID, ev.UID, ev.RecurrenceID, ev.Title, ev.Notes,
				locVal, urlVal, allDay, ev.StartAt, ev.EndAt, ev.FetchedAt,
			); err != nil {
				return err
			}
		}
		return nil
	})
}

// RefreshSubscription fetches a subscription's ICS feed (normalizing webcal:// -> https://)
// and updates subscription_events_cache, retaining all non-recurring past/future events and
// expanding recurring RRULE series across [now-5y, now+5y).
func (e *Engine) RefreshSubscription(ctx context.Context, subID string, httpClient *http.Client) error {
	sub, err := e.GetCalendarSubscription(subID)
	if err != nil {
		return err
	}
	if !sub.Enabled || sub.Deleted {
		return nil
	}
	feedURL := sub.URL
	if strings.HasPrefix(feedURL, "webcal://") {
		feedURL = "https://" + strings.TrimPrefix(feedURL, "webcal://")
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("fetch ics %s: HTTP %d", feedURL, resp.StatusCode)
	}
	now := e.nowFn()
	events, err := ParseICS(resp.Body, subID, time.Time{}, time.Time{}, now)
	if err != nil {
		return err
	}
	return e.ReplaceSubscriptionCache(subID, events)
}
