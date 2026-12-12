package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"astraia-todo/pkg/engine"
)

const (
	timelineHourHeight         float32 = 56
	timelineSnapMinutes                = 15
	timelineMinDurationMinutes         = 15
	timelineRulerWidth         float32 = 54

	calModeMonth = 0
	calModeWeek  = 1
	calModeDay   = 2
)

type timelineBlockKind uint8

const (
	blockKindEvent timelineBlockKind = iota
	blockKindTimeBlock
	blockKindSubEvent
)

type timelinePreviewKind uint8

const (
	previewCreate timelinePreviewKind = iota
	previewMove
	previewResize
	previewDropTask
)

type timelinePreview struct {
	DayDate   string
	StartMin  int
	EndMin    int
	Label     string
	Kind      timelinePreviewKind
	SourceKey string
}

type timelineBlock struct {
	Key           string
	Kind          timelineBlockKind
	DayDate       string
	StartMin      int
	EndMin        int
	ActualStartAt string
	ActualEndAt   string
	Title         string
	EventOcc      *engine.EventOccurrence
	TimeBlock     *engine.TimeBlockWithTask
	SubEvent      *engine.CachedSubEvent
}

type positionedBlock struct {
	Block     timelineBlock
	Lane      int
	LaneCount int
	Top       float32
	Height    float32
	LeftPct   float32
	WidthPct  float32
}

type dayTimelineData struct {
	Day             time.Time
	DayDate         string
	IsToday         bool
	AllDayEvents    []engine.EventOccurrence
	AllDaySubEvents []engine.CachedSubEvent
	DueTasks        []engine.Task
	TimedBlocks     []positionedBlock
}

type dueTaskVisualState uint8

const (
	dueVisualUpcoming dueTaskVisualState = iota
	dueVisualOverdue
	dueVisualResolved
)

type timeBlockVisualState uint8

const (
	tbVisualUpcoming timeBlockVisualState = iota
	tbVisualElapsedUnresolved
	tbVisualDone
)

// IsDayPast reports whether dayDate ("YYYY-MM-DD") strictly precedes todayDate ("YYYY-MM-DD").
func IsDayPast(dayDate, todayDate string) bool {
	return dayDate != "" && todayDate != "" && dayDate < todayDate
}

// IsIntervalElapsed reports whether an interval ending at endStr has already ended at or before nowUTC.
// All-day intervals use exclusive YYYY-MM-DD end dates ([start_at, end_at)).
func IsIntervalElapsed(endStr string, isAllDay bool, nowUTC time.Time) bool {
	if endStr == "" {
		return false
	}
	if isAllDay {
		todayUTC := nowUTC.UTC().Format("2006-01-02")
		return endStr <= todayUTC
	}
	en, err := time.Parse(time.RFC3339Nano, endStr)
	if err != nil {
		return false
	}
	return !en.UTC().After(nowUTC.UTC())
}

// IsEventSliceElapsed reports whether an event occurrence shown on dayDate should appear desaturated.
func IsEventSliceElapsed(occ engine.EventOccurrence, dayDate string, nowUTC time.Time) bool {
	if occ.Status == "canceled" {
		return true
	}
	todayUTC := nowUTC.UTC().Format("2006-01-02")
	if IsDayPast(dayDate, todayUTC) {
		return true
	}
	return IsIntervalElapsed(occ.EndAt, occ.IsAllDay, nowUTC)
}

// IsSubEventSliceElapsed reports whether an external ICS subscription event shown on dayDate has elapsed.
func IsSubEventSliceElapsed(sev engine.CachedSubEvent, dayDate string, nowUTC time.Time) bool {
	todayUTC := nowUTC.UTC().Format("2006-01-02")
	if IsDayPast(dayDate, todayUTC) {
		return true
	}
	return IsIntervalElapsed(sev.EndAt, sev.IsAllDay, nowUTC)
}

// DueTaskVisualState classifies a DueTask into upcoming, overdue unresolved, or resolved.
func DueTaskVisualState(t engine.Task, todayDate string) dueTaskVisualState {
	if t.Status == "done" || t.Status == "canceled" {
		return dueVisualResolved
	}
	if t.DueDate != nil && *t.DueDate != "" && todayDate != "" && *t.DueDate < todayDate {
		return dueVisualOverdue
	}
	return dueVisualUpcoming
}

// TimeBlockVisualState classifies a TimeBlock into upcoming, elapsed-but-unresolved, or done.
func TimeBlockVisualState(tbw engine.TimeBlockWithTask, dayDate string, nowUTC time.Time) timeBlockVisualState {
	if tbw.TaskDone {
		return tbVisualDone
	}
	todayUTC := nowUTC.UTC().Format("2006-01-02")
	if IsDayPast(dayDate, todayUTC) || IsIntervalElapsed(tbw.TimeBlock.EndAt, false, nowUTC) {
		return tbVisualElapsedUnresolved
	}
	return tbVisualUpcoming
}

// MinutesToY converts minutes from 00:00 [0..1440] into vertical DIPs.
func MinutesToY(mins int, hourH float32) float32 {
	if hourH <= 0 {
		hourH = timelineHourHeight
	}
	return float32(mins) / 60.0 * hourH
}

// YToSnappedMinutes converts a local vertical offset inside the 24h grid into
// snapped minutes [0..1440] rounded to the nearest snapMins increment.
func YToSnappedMinutes(y float32, hourH float32, snapMins int) int {
	if hourH <= 0 {
		hourH = timelineHourHeight
	}
	if snapMins <= 0 {
		snapMins = timelineSnapMinutes
	}
	raw := (float64(y) / float64(hourH)) * 60.0
	snapped := int(math.Round(raw/float64(snapMins))) * snapMins
	if snapped < 0 {
		return 0
	}
	if snapped > 1440 {
		return 1440
	}
	return snapped
}

// FormatMinutesHHMM formats [0..1440] minutes as "HH:MM" ("24:00" for 1440).
func FormatMinutesHHMM(mins int) string {
	if mins <= 0 {
		return "00:00"
	}
	if mins >= 1440 {
		return "24:00"
	}
	return fmt.Sprintf("%02d:%02d", mins/60, mins%60)
}

// DayMinutesToRFC3339 converts a "YYYY-MM-DD" day and minute offset [0..1440]
// into a UTC RFC3339 timestamp (with 1440 rolling cleanly to next day 00:00:00Z).
func DayMinutesToRFC3339(dayDate string, mins int) string {
	d, err := time.Parse("2006-01-02", dayDate)
	if err != nil {
		return dayDate + "T00:00:00Z"
	}
	ts := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC).
		Add(time.Duration(mins) * time.Minute)
	return ts.Format(time.RFC3339)
}

// ParseTimedDaySpan computes the [startMin, endMin) span of an RFC3339 interval
// clipped to [dayStartUTC, dayEndUTC).
func ParseTimedDaySpan(startStr, endStr string, dayStartUTC, dayEndUTC time.Time) (startMin, endMin int, ok bool) {
	st, err1 := time.Parse(time.RFC3339Nano, startStr)
	en, err2 := time.Parse(time.RFC3339Nano, endStr)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	stUTC := st.UTC()
	enUTC := en.UTC()
	if !stUTC.Before(dayEndUTC) {
		return 0, 0, false
	}
	if enUTC.After(stUTC) {
		if !enUTC.After(dayStartUTC) {
			return 0, 0, false
		}
	} else {
		// Zero-length or malformed instant strictly inside the day window.
		if stUTC.Before(dayStartUTC) {
			return 0, 0, false
		}
		enUTC = stUTC.Add(timelineMinDurationMinutes * time.Minute)
	}

	if stUTC.Before(dayStartUTC) {
		stUTC = dayStartUTC
	}
	if enUTC.After(dayEndUTC) {
		enUTC = dayEndUTC
	}

	startMin = int(math.Round(stUTC.Sub(dayStartUTC).Minutes()))
	endMin = int(math.Round(enUTC.Sub(dayStartUTC).Minutes()))
	if startMin < 0 {
		startMin = 0
	}
	if startMin > 1440-timelineMinDurationMinutes {
		startMin = 1440 - timelineMinDurationMinutes
	}
	minEnd := startMin + timelineMinDurationMinutes
	if minEnd > 1440 {
		minEnd = 1440
	}
	if endMin < minEnd {
		endMin = minEnd
	}
	if endMin > 1440 {
		endMin = 1440
	}
	return startMin, endMin, true
}

// AssignOverlapLanes packs overlapping timeline intervals into deterministic side-by-side lanes
// using connected-component clustering so non-overlapping items span full column width.
func AssignOverlapLanes(blocks []timelineBlock, hourH float32) []positionedBlock {
	if len(blocks) == 0 {
		return nil
	}
	if hourH <= 0 {
		hourH = timelineHourHeight
	}

	sorted := append([]timelineBlock(nil), blocks...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].StartMin != sorted[j].StartMin {
			return sorted[i].StartMin < sorted[j].StartMin
		}
		if sorted[i].EndMin != sorted[j].EndMin {
			return sorted[i].EndMin > sorted[j].EndMin
		}
		return sorted[i].Key < sorted[j].Key
	})

	out := make([]positionedBlock, 0, len(sorted))
	i := 0
	for i < len(sorted) {
		clusterStart := i
		clusterMaxEnd := sorted[i].EndMin
		j := i + 1
		for j < len(sorted) && sorted[j].StartMin < clusterMaxEnd {
			if sorted[j].EndMin > clusterMaxEnd {
				clusterMaxEnd = sorted[j].EndMin
			}
			j++
		}

		cluster := sorted[clusterStart:j]
		laneEnds := make([]int, 0, 4)
		clusterPos := make([]positionedBlock, len(cluster))

		for idx, b := range cluster {
			lane := -1
			for l, endMin := range laneEnds {
				if endMin <= b.StartMin {
					lane = l
					laneEnds[l] = b.EndMin
					break
				}
			}
			if lane == -1 {
				lane = len(laneEnds)
				laneEnds = append(laneEnds, b.EndMin)
			}

			h := MinutesToY(b.EndMin-b.StartMin, hourH)
			if h < 22 {
				h = 22
			}
			clusterPos[idx] = positionedBlock{
				Block:  b,
				Lane:   lane,
				Top:    MinutesToY(b.StartMin, hourH),
				Height: h,
			}
		}

		laneCount := len(laneEnds)
		if laneCount < 1 {
			laneCount = 1
		}
		wPct := float32(100) / float32(laneCount)
		for idx := range clusterPos {
			clusterPos[idx].LaneCount = laneCount
			clusterPos[idx].LeftPct = float32(clusterPos[idx].Lane) * wPct
			clusterPos[idx].WidthPct = wPct
		}
		out = append(out, clusterPos...)
		i = j
	}
	return out
}

// BuildDayTimelineData projects CalendarRangeResult into sticky all-day bars and lane-packed
// timed columns for each displayed day.
func BuildDayTimelineData(
	days []time.Time,
	todayDate string,
	cal *engine.CalendarRangeResult,
	showEv, showTB, showDue, showSub bool,
	hourH float32,
) []dayTimelineData {
	if cal == nil {
		cal = &engine.CalendarRangeResult{}
	}
	out := make([]dayTimelineData, 0, len(days))
	for _, day := range days {
		dayDate := day.Format("2006-01-02")
		dayStartUTC := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		dayEndUTC := dayStartUTC.AddDate(0, 0, 1)

		item := dayTimelineData{
			Day:     day,
			DayDate: dayDate,
			IsToday: dayDate == todayDate,
		}

		var timed []timelineBlock

		if showEv {
			for _, occ := range cal.Events {
				occCopy := occ
				if occCopy.IsAllDay {
					if occCopy.StartAt <= dayDate && occCopy.EndAt > dayDate {
						item.AllDayEvents = append(item.AllDayEvents, occCopy)
					}
					continue
				}
				stMin, enMin, ok := ParseTimedDaySpan(occCopy.StartAt, occCopy.EndAt, dayStartUTC, dayEndUTC)
				if !ok {
					continue
				}
				timed = append(timed, timelineBlock{
					Key:           fmt.Sprintf("ev:%s:%s:%s", occCopy.EventID, occCopy.OriginalStartAt, dayDate),
					Kind:          blockKindEvent,
					DayDate:       dayDate,
					StartMin:      stMin,
					EndMin:        enMin,
					ActualStartAt: occCopy.StartAt,
					ActualEndAt:   occCopy.EndAt,
					Title:         occCopy.Title,
					EventOcc:      &occCopy,
				})
			}
		}

		if showTB {
			for _, tbw := range cal.TimeBlocks {
				tbCopy := tbw
				stMin, enMin, ok := ParseTimedDaySpan(tbCopy.TimeBlock.StartAt, tbCopy.TimeBlock.EndAt, dayStartUTC, dayEndUTC)
				if !ok {
					continue
				}
				title := tbCopy.TaskTitle
				if title == "" {
					title = "(关联任务)"
				}
				timed = append(timed, timelineBlock{
					Key:           fmt.Sprintf("tb:%s:%s", tbCopy.TimeBlock.ID, dayDate),
					Kind:          blockKindTimeBlock,
					DayDate:       dayDate,
					StartMin:      stMin,
					EndMin:        enMin,
					ActualStartAt: tbCopy.TimeBlock.StartAt,
					ActualEndAt:   tbCopy.TimeBlock.EndAt,
					Title:         title,
					TimeBlock:     &tbCopy,
				})
			}
		}

		if showSub {
			for _, sev := range cal.SubscriptionEvents {
				sevCopy := sev
				if sevCopy.IsAllDay {
					if sevCopy.StartAt <= dayDate && sevCopy.EndAt > dayDate {
						item.AllDaySubEvents = append(item.AllDaySubEvents, sevCopy)
					}
					continue
				}
				stMin, enMin, ok := ParseTimedDaySpan(sevCopy.StartAt, sevCopy.EndAt, dayStartUTC, dayEndUTC)
				if !ok {
					continue
				}
				timed = append(timed, timelineBlock{
					Key:           fmt.Sprintf("sub:%s:%s:%s:%s", sevCopy.SubscriptionID, sevCopy.UID, sevCopy.RecurrenceID, dayDate),
					Kind:          blockKindSubEvent,
					DayDate:       dayDate,
					StartMin:      stMin,
					EndMin:        enMin,
					ActualStartAt: sevCopy.StartAt,
					ActualEndAt:   sevCopy.EndAt,
					Title:         sevCopy.Title,
					SubEvent:      &sevCopy,
				})
			}
		}

		if showDue {
			for _, dt := range cal.DueTasks {
				if dt.DueDate != nil && *dt.DueDate == dayDate {
					item.DueTasks = append(item.DueTasks, dt)
				}
			}
		}

		item.TimedBlocks = AssignOverlapLanes(timed, hourH)
		out = append(out, item)
	}
	return out
}

type monthCellData struct {
	Day            time.Time
	DayDate        string
	InCurrentMonth bool
	IsToday        bool
	Events         []engine.EventOccurrence
	TimeBlocks     []engine.TimeBlockWithTask
	DueTasks       []engine.Task
	SubEvents      []engine.CachedSubEvent
}

func dayOverlapsInterval(startStr, endStr string, isAllDay bool, dayDate string, dayStartUTC, dayEndUTC time.Time) bool {
	if isAllDay {
		return startStr <= dayDate && endStr > dayDate
	}
	st, err1 := time.Parse(time.RFC3339Nano, startStr)
	en, err2 := time.Parse(time.RFC3339Nano, endStr)
	if err1 != nil || err2 != nil {
		return strings.HasPrefix(startStr, dayDate)
	}
	return st.Before(dayEndUTC) && en.After(dayStartUTC)
}

// StepMonth shifts focus by deltaMonths using the 1st of the month to prevent
// month-end date overflow (e.g. Jan 31 -> Mar 3).
func StepMonth(focus time.Time, deltaMonths int) time.Time {
	return time.Date(focus.Year(), focus.Month(), 1, 0, 0, 0, 0, focus.Location()).
		AddDate(0, deltaMonths, 0)
}

// MonthGridDays returns all calendar dates (Monday..Sunday rows) covering the month
// of focus along with the inclusive gridStart and exclusive gridEnd bounds.
func MonthGridDays(focus time.Time) (days []time.Time, gridStart, gridEnd time.Time) {
	firstOfMonth := time.Date(focus.Year(), focus.Month(), 1, 0, 0, 0, 0, time.UTC)
	gridStart = startOfWeekMonday(firstOfMonth)
	lastOfMonth := firstOfMonth.AddDate(0, 1, -1)
	gridEnd = startOfWeekMonday(lastOfMonth).AddDate(0, 0, 7)

	for d := gridStart; d.Before(gridEnd); d = d.AddDate(0, 0, 1) {
		days = append(days, d)
	}
	return days, gridStart, gridEnd
}

// CalendarQueryBounds returns the [startUTC, endUTC) query interval for the given calendar view mode.
func CalendarQueryBounds(mode int, focus time.Time) (startUTC, endUTC time.Time) {
	fUTC := time.Date(focus.Year(), focus.Month(), focus.Day(), 0, 0, 0, 0, time.UTC)
	if mode == calModeMonth {
		_, gs, ge := MonthGridDays(fUTC)
		return gs, ge
	}
	ws := startOfWeekMonday(fUTC)
	return ws, ws.AddDate(0, 0, 7)
}

// BuildMonthGridData projects CalendarRangeResult into 35/42 day cells aligned to Monday..Sunday.
func BuildMonthGridData(
	focus time.Time,
	todayDate string,
	cal *engine.CalendarRangeResult,
	showEv, showTB, showDue, showSub bool,
) []monthCellData {
	if cal == nil {
		cal = &engine.CalendarRangeResult{}
	}
	days, _, _ := MonthGridDays(focus)
	out := make([]monthCellData, 0, len(days))

	for _, d := range days {
		dayDate := d.Format("2006-01-02")
		dayStartUTC := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
		dayEndUTC := dayStartUTC.AddDate(0, 0, 1)

		cell := monthCellData{
			Day:            d,
			DayDate:        dayDate,
			InCurrentMonth: d.Year() == focus.Year() && d.Month() == focus.Month(),
			IsToday:        dayDate == todayDate,
		}

		if showEv {
			for _, occ := range cal.Events {
				if dayOverlapsInterval(occ.StartAt, occ.EndAt, occ.IsAllDay, dayDate, dayStartUTC, dayEndUTC) {
					cell.Events = append(cell.Events, occ)
				}
			}
			sort.Slice(cell.Events, func(i, j int) bool {
				if cell.Events[i].IsAllDay != cell.Events[j].IsAllDay {
					return cell.Events[i].IsAllDay
				}
				if cell.Events[i].StartAt != cell.Events[j].StartAt {
					return cell.Events[i].StartAt < cell.Events[j].StartAt
				}
				return cell.Events[i].EventID < cell.Events[j].EventID
			})
		}

		if showTB {
			for _, tbw := range cal.TimeBlocks {
				if dayOverlapsInterval(tbw.TimeBlock.StartAt, tbw.TimeBlock.EndAt, false, dayDate, dayStartUTC, dayEndUTC) {
					cell.TimeBlocks = append(cell.TimeBlocks, tbw)
				}
			}
			sort.Slice(cell.TimeBlocks, func(i, j int) bool {
				if cell.TimeBlocks[i].TimeBlock.StartAt != cell.TimeBlocks[j].TimeBlock.StartAt {
					return cell.TimeBlocks[i].TimeBlock.StartAt < cell.TimeBlocks[j].TimeBlock.StartAt
				}
				return cell.TimeBlocks[i].TimeBlock.ID < cell.TimeBlocks[j].TimeBlock.ID
			})
		}

		if showSub {
			for _, sev := range cal.SubscriptionEvents {
				if dayOverlapsInterval(sev.StartAt, sev.EndAt, sev.IsAllDay, dayDate, dayStartUTC, dayEndUTC) {
					cell.SubEvents = append(cell.SubEvents, sev)
				}
			}
			sort.Slice(cell.SubEvents, func(i, j int) bool {
				if cell.SubEvents[i].IsAllDay != cell.SubEvents[j].IsAllDay {
					return cell.SubEvents[i].IsAllDay
				}
				if cell.SubEvents[i].StartAt != cell.SubEvents[j].StartAt {
					return cell.SubEvents[i].StartAt < cell.SubEvents[j].StartAt
				}
				return cell.SubEvents[i].Title < cell.SubEvents[j].Title
			})
		}

		if showDue {
			for _, dt := range cal.DueTasks {
				if dt.DueDate != nil && *dt.DueDate == dayDate {
					cell.DueTasks = append(cell.DueTasks, dt)
				}
			}
			sort.Slice(cell.DueTasks, func(i, j int) bool {
				if cell.DueTasks[i].Priority != cell.DueTasks[j].Priority {
					return cell.DueTasks[i].Priority > cell.DueTasks[j].Priority
				}
				if cell.DueTasks[i].SortKey != cell.DueTasks[j].SortKey {
					return cell.DueTasks[i].SortKey < cell.DueTasks[j].SortKey
				}
				return cell.DueTasks[i].ID < cell.DueTasks[j].ID
			})
		}

		out = append(out, cell)
	}
	return out
}
