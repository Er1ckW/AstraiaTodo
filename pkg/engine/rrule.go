package engine

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/teambition/rrule-go"
)

// NextTaskOccurrence computes the next "YYYY-MM-DD" due_date for a recurring task.
// For SCHEDULE mode, it advances from currentDueDate (or completedAt if currentDueDate is empty).
// For COMPLETION mode, it advances from completedAt's UTC/local calendar date.
func NextTaskOccurrence(rruleStr, mode, currentDueDate string, completedAt time.Time) (string, error) {
	if strings.TrimSpace(rruleStr) == "" {
		return "", nil
	}
	rule, err := rrule.StrToRRule(strings.TrimPrefix(strings.TrimSpace(rruleStr), "RRULE:"))
	if err != nil {
		return "", fmt.Errorf("parse rrule %q: %w", rruleStr, err)
	}

	var anchor time.Time
	if strings.EqualFold(mode, "COMPLETION") {
		y, m, d := completedAt.UTC().Date()
		anchor = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	} else {
		if currentDueDate != "" {
			parsed, err := time.Parse("2006-01-02", currentDueDate)
			if err != nil {
				return "", fmt.Errorf("parse currentDueDate %q: %w", currentDueDate, err)
			}
			anchor = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
		} else {
			y, m, d := completedAt.UTC().Date()
			anchor = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		}
	}

	rule.DTStart(anchor)
	next := rule.After(anchor, false)
	if next.IsZero() {
		return "", nil
	}
	return next.Format("2006-01-02"), nil
}

// NextOccurrenceKey computes the deterministic occurrence_key for the next recurring task instance.
func NextOccurrenceKey(mode, currentKey, nextDueDate string) string {
	if strings.EqualFold(mode, "COMPLETION") {
		n := 1
		if strings.HasPrefix(currentKey, "seq_") {
			if parsed, err := strconv.Atoi(strings.TrimPrefix(currentKey, "seq_")); err == nil && parsed >= 1 {
				n = parsed
			}
		}
		return fmt.Sprintf("seq_%d", n+1)
	}
	return nextDueDate
}

// ExpandRecurringEvent expands a recurring (or non-recurring) event within [rangeStart, rangeEnd),
// honoring timezone, exdates, and exception override events.
func ExpandRecurringEvent(ev Event, rangeStart, rangeEnd time.Time, exceptions []Event) ([]EventOccurrence, error) {
	if ev.Deleted {
		return nil, nil
	}

	exMap := make(map[string]Event, len(exceptions))
	for _, ex := range exceptions {
		if ex.OriginalStartAt != nil && *ex.OriginalStartAt != "" {
			exMap[*ex.OriginalStartAt] = ex
		}
	}

	exdateSet := make(map[string]struct{}, len(ev.Exdates))
	for _, d := range ev.Exdates {
		exdateSet[d] = struct{}{}
	}

	if ev.RRule == nil || strings.TrimSpace(*ev.RRule) == "" {
		// Non-recurring event
		evStart, evEnd, err := parseEventBounds(ev.StartAt, ev.EndAt, ev.IsAllDay)
		if err != nil {
			return nil, err
		}
		if !(evStart.Before(rangeEnd) && evEnd.After(rangeStart)) {
			return nil, nil
		}
		return []EventOccurrence{{
			EventID:    ev.ID,
			CalendarID: ev.CalendarID,
			Title:      ev.Title,
			Notes:      ev.Notes,
			Location:   ev.Location,
			URL:        ev.URL,
			IsAllDay:   ev.IsAllDay,
			StartAt:    ev.StartAt,
			EndAt:      ev.EndAt,
			Status:     ev.Status,
			Color:      ev.Color,
		}}, nil
	}

	loc := time.UTC
	if ev.Timezone != nil && *ev.Timezone != "" {
		if loaded, err := time.LoadLocation(*ev.Timezone); err == nil {
			loc = loaded
		}
	}

	dtStart, dtEnd, err := parseEventBoundsInLoc(ev.StartAt, ev.EndAt, ev.IsAllDay, loc)
	if err != nil {
		return nil, err
	}
	duration := dtEnd.Sub(dtStart)
	if duration <= 0 {
		duration = time.Hour
	}

	rule, err := rrule.StrToRRule(strings.TrimPrefix(strings.TrimSpace(*ev.RRule), "RRULE:"))
	if err != nil {
		return nil, fmt.Errorf("parse event rrule %q: %w", *ev.RRule, err)
	}
	rule.DTStart(dtStart)

	// Search slightly before rangeStart to catch occurrences that start before rangeStart but overlap into it.
	searchAfter := rangeStart.In(loc).Add(-duration)
	hits := rule.Between(searchAfter, rangeEnd.In(loc), true)

	out := make([]EventOccurrence, 0, len(hits))
	for _, occStart := range hits {
		occEnd := occStart.Add(duration)
		if !(occStart.Before(rangeEnd) && occEnd.After(rangeStart)) {
			continue
		}
		var origKey string
		if ev.IsAllDay {
			origKey = occStart.Format("2006-01-02")
		} else {
			origKey = occStart.UTC().Format(time.RFC3339)
		}
		if _, excluded := exdateSet[origKey]; excluded {
			continue
		}
		if _, overridden := exMap[origKey]; overridden {
			// Emitted below based on the exception's own start_at/end_at so moved exceptions
			// appear on their target date/time rather than the original occurrence slot.
			continue
		}

		var startStr, endStr string
		if ev.IsAllDay {
			startStr = occStart.Format("2006-01-02")
			endStr = occEnd.Format("2006-01-02")
		} else {
			startStr = occStart.UTC().Format(time.RFC3339)
			endStr = occEnd.UTC().Format(time.RFC3339)
		}
		seriesID := ev.ID
		out = append(out, EventOccurrence{
			EventID:         ev.ID,
			SeriesID:        &seriesID,
			OriginalStartAt: origKey,
			CalendarID:      ev.CalendarID,
			Title:           ev.Title,
			Notes:           ev.Notes,
			Location:        ev.Location,
			URL:             ev.URL,
			IsAllDay:        ev.IsAllDay,
			StartAt:         startStr,
			EndAt:           endStr,
			Status:          ev.Status,
			Color:           ev.Color,
		})
	}

	seenEx := make(map[string]struct{}, len(exceptions))
	for _, ex := range exceptions {
		if ex.Deleted {
			continue
		}
		if _, dup := seenEx[ex.ID]; dup {
			continue
		}
		seenEx[ex.ID] = struct{}{}

		origKey := ""
		if ex.OriginalStartAt != nil {
			origKey = *ex.OriginalStartAt
			if _, excluded := exdateSet[origKey]; excluded {
				continue
			}
		}

		exLoc := loc
		if ex.Timezone != nil && *ex.Timezone != "" {
			if loaded, err := time.LoadLocation(*ex.Timezone); err == nil {
				exLoc = loaded
			}
		}
		exStart, exEnd, err := parseEventBoundsInLoc(ex.StartAt, ex.EndAt, ex.IsAllDay, exLoc)
		if err != nil {
			continue
		}
		if !(exStart.Before(rangeEnd) && exEnd.After(rangeStart)) {
			continue
		}

		seriesID := ev.ID
		out = append(out, EventOccurrence{
			EventID:         ex.ID,
			SeriesID:        &seriesID,
			OriginalStartAt: origKey,
			CalendarID:      ex.CalendarID,
			Title:           ex.Title,
			Notes:           ex.Notes,
			Location:        ex.Location,
			URL:             ex.URL,
			IsAllDay:        ex.IsAllDay,
			StartAt:         ex.StartAt,
			EndAt:           ex.EndAt,
			Status:          ex.Status,
			Color:           ex.Color,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].StartAt != out[j].StartAt {
			return out[i].StartAt < out[j].StartAt
		}
		return out[i].EventID < out[j].EventID
	})
	return out, nil
}

func parseEventBounds(startStr, endStr string, isAllDay bool) (time.Time, time.Time, error) {
	return parseEventBoundsInLoc(startStr, endStr, isAllDay, time.UTC)
}

func parseEventBoundsInLoc(startStr, endStr string, isAllDay bool, loc *time.Location) (time.Time, time.Time, error) {
	if isAllDay {
		s, err := time.ParseInLocation("2006-01-02", startStr, loc)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		e, err := time.ParseInLocation("2006-01-02", endStr, loc)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		return s, e, nil
	}
	s, err := time.Parse(time.RFC3339Nano, startStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	e, err := time.Parse(time.RFC3339Nano, endStr)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return s.In(loc), e.In(loc), nil
}
