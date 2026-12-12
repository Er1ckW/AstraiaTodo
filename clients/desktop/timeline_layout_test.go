package main

import (
	"math"
	"testing"
	"time"

	"astraia-todo/pkg/engine"
)

func TestYToSnappedMinutes(t *testing.T) {
	cases := []struct {
		y    float32
		want int
	}{
		{-25, 0},
		{0, 0},
		{6, 0},       // ~6.4 min -> rounds to 0
		{8, 15},      // ~8.5 min -> rounds to 15
		{28, 30},     // 0.5h -> 30
		{56 * 10, 600},
		{56*10 + 14, 615},
		{56 * 24, 1440},
		{56 * 26, 1440},
	}
	for _, tc := range cases {
		got := YToSnappedMinutes(tc.y, timelineHourHeight, 15)
		if got != tc.want {
			t.Fatalf("YToSnappedMinutes(%.1f) = %d, want %d", tc.y, got, tc.want)
		}
	}
}

func TestDayMinutesToRFC3339(t *testing.T) {
	if got := DayMinutesToRFC3339("2026-12-14", 0); got != "2026-12-14T00:00:00Z" {
		t.Fatalf("0 mins = %q", got)
	}
	if got := DayMinutesToRFC3339("2026-12-14", 10*60+30); got != "2026-12-14T10:30:00Z" {
		t.Fatalf("630 mins = %q", got)
	}
	if got := DayMinutesToRFC3339("2026-12-14", 1440); got != "2026-12-15T00:00:00Z" {
		t.Fatalf("1440 mins = %q, want next day midnight", got)
	}
}

func TestAssignOverlapLanes(t *testing.T) {
	blocks := []timelineBlock{
		// Cluster 1: 3-way overlapping set
		{Key: "a", StartMin: 9 * 60, EndMin: 10*60 + 30},
		{Key: "b", StartMin: 9*60 + 30, EndMin: 11 * 60},
		{Key: "c", StartMin: 10 * 60, EndMin: 10*60 + 45},
		{Key: "d", StartMin: 10*60 + 30, EndMin: 11*60 + 30}, // reuses lane 0 once "a" ends!
		// Cluster 2: independent block after Cluster 1 ends
		{Key: "e", StartMin: 14 * 60, EndMin: 15 * 60},
	}

	pos := AssignOverlapLanes(blocks, timelineHourHeight)
	if len(pos) != len(blocks) {
		t.Fatalf("expected %d positioned blocks, got %d", len(blocks), len(pos))
	}

	byKey := map[string]positionedBlock{}
	for _, p := range pos {
		byKey[p.Block.Key] = p
	}

	// Cluster 1 needs 3 lanes max (a+b+c overlap at 10:00-10:30; d reuses a's lane at 10:30)
	for _, k := range []string{"a", "b", "c", "d"} {
		if byKey[k].LaneCount != 3 {
			t.Fatalf("block %s expected LaneCount=3, got %d", k, byKey[k].LaneCount)
		}
		if math.Abs(float64(byKey[k].WidthPct-100.0/3.0)) > 0.05 {
			t.Fatalf("block %s unexpected WidthPct=%v", k, byKey[k].WidthPct)
		}
	}
	if byKey["d"].Lane != 0 {
		t.Fatalf("expected block d to reuse lane 0 after a ends, got lane %d", byKey["d"].Lane)
	}

	// Cluster 2 has zero overlap -> spans 100% width in 1 lane
	if byKey["e"].LaneCount != 1 || byKey["e"].Lane != 0 || byKey["e"].WidthPct != 100 || byKey["e"].LeftPct != 0 {
		t.Fatalf("unexpected standalone block geometry: %+v", byKey["e"])
	}
}

func TestBuildDayTimelineDataSeparation(t *testing.T) {
	days := []time.Time{
		time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
	}
	due14 := "2026-12-14"
	cal := &engine.CalendarRangeResult{
		Events: []engine.EventOccurrence{
			{EventID: "ev-all", Title: "All Day Conf", IsAllDay: true, StartAt: "2026-12-14", EndAt: "2026-12-15"},
			{EventID: "ev-timed", Title: "Morning Sync", IsAllDay: false, StartAt: "2026-12-14T09:00:00Z", EndAt: "2026-12-14T10:00:00Z"},
		},
		TimeBlocks: []engine.TimeBlockWithTask{
			{
				TimeBlock: engine.TimeBlock{ID: "tb-1", TaskID: "t1", StartAt: "2026-12-14T09:30:00Z", EndAt: "2026-12-14T10:30:00Z"},
				TaskTitle: "Deep Work",
			},
		},
		DueTasks: []engine.Task{
			{ID: "t1", Title: "Finish Docs", DueDate: &due14},
		},
		SubscriptionEvents: []engine.CachedSubEvent{
			{SubscriptionID: "s1", UID: "u1", Title: "Public Holiday", IsAllDay: true, StartAt: "2026-12-15", EndAt: "2026-12-16"},
			{SubscriptionID: "s1", UID: "u2", Title: "NBA Game", IsAllDay: false, StartAt: "2026-12-15T18:00:00Z", EndAt: "2026-12-15T20:30:00Z"},
		},
	}

	built := BuildDayTimelineData(days, "2026-12-14", cal, true, true, true, true, timelineHourHeight)
	if len(built) != 2 {
		t.Fatalf("expected 2 days, got %d", len(built))
	}

	d0 := built[0]
	if !d0.IsToday || len(d0.AllDayEvents) != 1 || len(d0.DueTasks) != 1 || len(d0.AllDaySubEvents) != 0 {
		t.Fatalf("unexpected day 0 all-day split: %+v", d0)
	}
	if len(d0.TimedBlocks) != 2 || d0.TimedBlocks[0].LaneCount != 2 || d0.TimedBlocks[1].LaneCount != 2 {
		t.Fatalf("expected 2 overlapping timed blocks on day 0, got %+v", d0.TimedBlocks)
	}

	d1 := built[1]
	if d1.IsToday || len(d1.AllDayEvents) != 0 || len(d1.AllDaySubEvents) != 1 || len(d1.TimedBlocks) != 1 {
		t.Fatalf("unexpected day 1 split: %+v", d1)
	}
	if d1.TimedBlocks[0].Block.StartMin != 18*60 || d1.TimedBlocks[0].Block.EndMin != 20*60+30 {
		t.Fatalf("unexpected timed NBA span: %+v", d1.TimedBlocks[0].Block)
	}
}

func TestStepMonthAndMonthGridDays(t *testing.T) {
	jan31 := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	feb := StepMonth(jan31, 1)
	if feb.Year() != 2026 || feb.Month() != time.February || feb.Day() != 1 {
		t.Fatalf("StepMonth overflow from Jan 31: got %v", feb)
	}

	dec2026 := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	days, gs, ge := MonthGridDays(dec2026)
	if len(days)%7 != 0 || len(days) < 28 || len(days) > 42 {
		t.Fatalf("unexpected grid day count %d", len(days))
	}
	if gs.Weekday() != time.Monday || ge.Weekday() != time.Monday {
		t.Fatalf("expected Monday boundaries, got start=%v end=%v", gs.Weekday(), ge.Weekday())
	}
	// Dec 1, 2026 is Tuesday -> gridStart should be Nov 30 (Monday); Dec 31 is Thursday -> Sun Jan 3, gridEnd Jan 4
	if gs.Format("2006-01-02") != "2026-11-30" || ge.Format("2006-01-02") != "2027-01-04" {
		t.Fatalf("unexpected Dec 2026 grid bounds: %s .. %s", gs.Format("2006-01-02"), ge.Format("2006-01-02"))
	}

	mStart, mEnd := CalendarQueryBounds(calModeMonth, dec2026)
	if !mStart.Equal(gs) || !mEnd.Equal(ge) {
		t.Fatalf("CalendarQueryBounds month mismatch: %v..%v", mStart, mEnd)
	}

	wStart, wEnd := CalendarQueryBounds(calModeWeek, dec2026)
	if wStart.Format("2006-01-02") != "2026-12-14" || wEnd.Format("2006-01-02") != "2026-12-21" {
		t.Fatalf("CalendarQueryBounds week mismatch: %v..%v", wStart, wEnd)
	}
}

func TestBuildMonthGridData(t *testing.T) {
	focus := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	due28 := "2026-12-28"
	cal := &engine.CalendarRangeResult{
		Events: []engine.EventOccurrence{
			{EventID: "e1", Title: "Timed Late", StartAt: "2026-12-14T15:00:00Z", EndAt: "2026-12-14T16:00:00Z"},
			{EventID: "e2", Title: "All Day", IsAllDay: true, StartAt: "2026-12-14", EndAt: "2026-12-15"},
			{EventID: "e3", Title: "Year End", StartAt: "2026-12-28T10:00:00Z", EndAt: "2026-12-28T11:00:00Z"},
		},
		DueTasks: []engine.Task{
			{ID: "t1", Title: "Ship Release", DueDate: &due28},
		},
	}

	cells := BuildMonthGridData(focus, "2026-12-14", cal, true, true, true, true)
	byDate := map[string]monthCellData{}
	for _, c := range cells {
		byDate[c.DayDate] = c
	}
	if byDate["2026-11-30"].InCurrentMonth {
		t.Fatalf("Nov 30 should not be InCurrentMonth")
	}
	c14 := byDate["2026-12-14"]
	if !c14.IsToday || !c14.InCurrentMonth || len(c14.Events) != 2 || c14.Events[0].Title != "All Day" {
		t.Fatalf("unexpected Dec 14 cell: %+v", c14)
	}
	c28 := byDate["2026-12-28"]
	if len(c28.Events) != 1 || len(c28.DueTasks) != 1 {
		t.Fatalf("expected Dec 28 event & due task, got %+v", c28)
	}
}

func TestCalendarElapsedAndVisualStates(t *testing.T) {
	nowUTC := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	today := "2026-12-14"

	// IsDayPast
	if !IsDayPast("2026-12-13", today) || IsDayPast("2026-12-14", today) || IsDayPast("2026-12-15", today) || IsDayPast("", today) {
		t.Fatalf("IsDayPast check failed")
	}

	// IsIntervalElapsed
	intervalCases := []struct {
		name     string
		endAt    string
		isAllDay bool
		want     bool
	}{
		{"allday yesterday", "2026-12-14", true, true},
		{"allday today", "2026-12-15", true, false},
		{"allday tomorrow", "2026-12-16", true, false},
		{"timed before", "2026-12-14T10:00:00Z", false, true},
		{"timed equal", "2026-12-14T14:00:00Z", false, true},
		{"timed ongoing", "2026-12-14T15:00:00Z", false, false},
		{"timed future", "2026-12-14T17:00:00Z", false, false},
		{"empty", "", false, false},
		{"malformed", "not-a-timestamp", false, false},
	}
	for _, tc := range intervalCases {
		if got := IsIntervalElapsed(tc.endAt, tc.isAllDay, nowUTC); got != tc.want {
			t.Fatalf("IsIntervalElapsed(%s) = %v, want %v", tc.name, got, tc.want)
		}
	}

	// IsEventSliceElapsed
	multiDay := engine.EventOccurrence{EventID: "m1", Status: "confirmed", IsAllDay: true, StartAt: "2026-12-12", EndAt: "2026-12-16"}
	if !IsEventSliceElapsed(multiDay, "2026-12-13", nowUTC) {
		t.Fatalf("expected multi-day past slice desaturated")
	}
	if IsEventSliceElapsed(multiDay, "2026-12-14", nowUTC) || IsEventSliceElapsed(multiDay, "2026-12-15", nowUTC) {
		t.Fatalf("expected multi-day today/future slice vivid")
	}
	if !IsEventSliceElapsed(engine.EventOccurrence{Status: "canceled", StartAt: "2026-12-20T10:00:00Z", EndAt: "2026-12-20T11:00:00Z"}, "2026-12-20", nowUTC) {
		t.Fatalf("expected canceled future event desaturated")
	}
	if !IsEventSliceElapsed(engine.EventOccurrence{Status: "confirmed", StartAt: "2026-12-14T09:00:00Z", EndAt: "2026-12-14T10:00:00Z"}, "2026-12-14", nowUTC) {
		t.Fatalf("expected earlier timed event today desaturated")
	}
	if IsEventSliceElapsed(engine.EventOccurrence{Status: "confirmed", StartAt: "2026-12-14T13:00:00Z", EndAt: "2026-12-14T15:00:00Z"}, "2026-12-14", nowUTC) {
		t.Fatalf("expected ongoing timed event today vivid")
	}
	if IsEventSliceElapsed(engine.EventOccurrence{Status: "confirmed", StartAt: "2026-12-14T16:00:00Z", EndAt: "2026-12-14T17:00:00Z"}, "2026-12-14", nowUTC) {
		t.Fatalf("expected future timed event today vivid")
	}

	// IsSubEventSliceElapsed
	if !IsSubEventSliceElapsed(engine.CachedSubEvent{IsAllDay: true, StartAt: "2026-12-13", EndAt: "2026-12-14"}, "2026-12-13", nowUTC) {
		t.Fatalf("expected past ICS holiday desaturated")
	}
	if IsSubEventSliceElapsed(engine.CachedSubEvent{IsAllDay: true, StartAt: "2026-12-14", EndAt: "2026-12-15"}, "2026-12-14", nowUTC) ||
		IsSubEventSliceElapsed(engine.CachedSubEvent{IsAllDay: true, StartAt: "2026-12-15", EndAt: "2026-12-16"}, "2026-12-15", nowUTC) {
		t.Fatalf("expected today/future ICS holiday vivid")
	}
	if !IsSubEventSliceElapsed(engine.CachedSubEvent{StartAt: "2026-12-14T10:00:00Z", EndAt: "2026-12-14T11:00:00Z"}, "2026-12-14", nowUTC) ||
		IsSubEventSliceElapsed(engine.CachedSubEvent{StartAt: "2026-12-14T15:00:00Z", EndAt: "2026-12-14T16:00:00Z"}, "2026-12-14", nowUTC) {
		t.Fatalf("unexpected timed ICS sub-event elapsed classification")
	}

	// DueTaskVisualState
	pastDue, todayDue, futureDue := "2026-12-12", "2026-12-14", "2026-12-20"
	if got := DueTaskVisualState(engine.Task{Status: "done", DueDate: &pastDue}, today); got != dueVisualResolved {
		t.Fatalf("past done task = %v, want dueVisualResolved", got)
	}
	if got := DueTaskVisualState(engine.Task{Status: "done", DueDate: &futureDue}, today); got != dueVisualResolved {
		t.Fatalf("future done task = %v, want dueVisualResolved", got)
	}
	if got := DueTaskVisualState(engine.Task{Status: "canceled", DueDate: &todayDue}, today); got != dueVisualResolved {
		t.Fatalf("canceled task = %v, want dueVisualResolved", got)
	}
	if got := DueTaskVisualState(engine.Task{Status: "todo", DueDate: &pastDue}, today); got != dueVisualOverdue {
		t.Fatalf("past todo task = %v, want dueVisualOverdue", got)
	}
	if got := DueTaskVisualState(engine.Task{Status: "doing", DueDate: &pastDue}, today); got != dueVisualOverdue {
		t.Fatalf("past doing task = %v, want dueVisualOverdue", got)
	}
	if got := DueTaskVisualState(engine.Task{Status: "todo", DueDate: &todayDue}, today); got != dueVisualUpcoming {
		t.Fatalf("today todo task = %v, want dueVisualUpcoming", got)
	}
	if got := DueTaskVisualState(engine.Task{Status: "todo", DueDate: &futureDue}, today); got != dueVisualUpcoming {
		t.Fatalf("future todo task = %v, want dueVisualUpcoming", got)
	}
	if got := DueTaskVisualState(engine.Task{Status: "todo"}, today); got != dueVisualUpcoming {
		t.Fatalf("nil due date task = %v, want dueVisualUpcoming", got)
	}

	// TimeBlockVisualState
	if got := TimeBlockVisualState(engine.TimeBlockWithTask{
		TimeBlock: engine.TimeBlock{StartAt: "2026-12-13T09:00:00Z", EndAt: "2026-12-13T10:00:00Z"},
		TaskDone:  true,
	}, "2026-12-13", nowUTC); got != tbVisualDone {
		t.Fatalf("past done block = %v, want tbVisualDone", got)
	}
	if got := TimeBlockVisualState(engine.TimeBlockWithTask{
		TimeBlock: engine.TimeBlock{StartAt: "2026-12-15T09:00:00Z", EndAt: "2026-12-15T10:00:00Z"},
		TaskDone:  true,
	}, "2026-12-15", nowUTC); got != tbVisualDone {
		t.Fatalf("future done block = %v, want tbVisualDone", got)
	}
	if got := TimeBlockVisualState(engine.TimeBlockWithTask{
		TimeBlock: engine.TimeBlock{StartAt: "2026-12-14T10:00:00Z", EndAt: "2026-12-14T11:00:00Z"},
		TaskDone:  false,
	}, "2026-12-14", nowUTC); got != tbVisualElapsedUnresolved {
		t.Fatalf("earlier unfinished block today = %v, want tbVisualElapsedUnresolved", got)
	}
	if got := TimeBlockVisualState(engine.TimeBlockWithTask{
		TimeBlock: engine.TimeBlock{StartAt: "2026-12-13T15:00:00Z", EndAt: "2026-12-13T16:00:00Z"},
		TaskDone:  false,
	}, "2026-12-13", nowUTC); got != tbVisualElapsedUnresolved {
		t.Fatalf("past day unfinished block = %v, want tbVisualElapsedUnresolved", got)
	}
	if got := TimeBlockVisualState(engine.TimeBlockWithTask{
		TimeBlock: engine.TimeBlock{StartAt: "2026-12-14T13:00:00Z", EndAt: "2026-12-14T15:00:00Z"},
		TaskDone:  false,
	}, "2026-12-14", nowUTC); got != tbVisualUpcoming {
		t.Fatalf("ongoing unfinished block = %v, want tbVisualUpcoming", got)
	}
	if got := TimeBlockVisualState(engine.TimeBlockWithTask{
		TimeBlock: engine.TimeBlock{StartAt: "2026-12-14T15:00:00Z", EndAt: "2026-12-14T16:00:00Z"},
		TaskDone:  false,
	}, "2026-12-14", nowUTC); got != tbVisualUpcoming {
		t.Fatalf("future unfinished block = %v, want tbVisualUpcoming", got)
	}
}
