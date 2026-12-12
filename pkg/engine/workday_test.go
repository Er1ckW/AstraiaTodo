package engine

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"astraia-todo/pkg/protocol"
)

func TestWorkdayCalendarProfilesAndPrecedence(t *testing.T) {
	// 1. Custom weekly schedule (Sun-Thu, e.g. Middle East workweek)
	sunThu := BuildWorkdayCalendar(WorkdayProfile{
		Name:           "Sun-Thu",
		Mode:           "weekly",
		WeeklyWorkdays: []int{0, 1, 2, 3, 4},
	}, nil)
	if !sunThu.IsWorkday(time.Date(2026, 5, 3, 0, 0, 0, 0, time.UTC)) { // Sunday
		t.Fatalf("expected Sunday to be a workday in Sun-Thu profile")
	}
	if sunThu.IsWorkday(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)) { // Friday
		t.Fatalf("expected Friday to be an offday in Sun-Thu profile")
	}

	// 2. Shift cycle (4-on-2-off: WWWWOO starting 2026-05-01)
	shift42 := BuildWorkdayCalendar(WorkdayProfile{
		Name:            "4-on-2-off",
		Mode:            "shift_cycle",
		ShiftAnchorDate: "2026-05-01",
		ShiftPattern:    "WWWWOO",
	}, nil)
	wantShift := []bool{true, true, true, true, false, false, true, true}
	for i, want := range wantShift {
		d := time.Date(2026, 5, 1+i, 0, 0, 0, 0, time.UTC)
		if got := shift42.IsWorkday(d); got != want {
			t.Fatalf("shift day +%d (%s): got %v want %v", i, d.Format("2006-01-02"), got, want)
		}
	}

	// 3. ICS keyword classification (mixed holiday + makeup workday feed) + manual override precedence
	subID := "sub-cn-holidays"
	cached := []CachedSubEvent{
		{
			SubscriptionID: subID,
			UID:            "labor-hol",
			Title:          "劳动节（休）",
			IsAllDay:       true,
			StartAt:        "2026-05-01",
			EndAt:          "2026-05-04", // May 1, 2, 3
		},
		{
			SubscriptionID: subID,
			UID:            "labor-makeup",
			Title:          "劳动节（调休上班）",
			IsAllDay:       true,
			StartAt:        "2026-05-09", // Saturday makeup workday
			EndAt:          "2026-05-10",
		},
	}
	cnCal := BuildWorkdayCalendar(WorkdayProfile{
		Name:           "CN-Custom",
		Mode:           "weekly",
		WeeklyWorkdays: []int{1, 2, 3, 4, 5},
		ICSRules: []WorkdayICSRule{{
			SubscriptionID:  subID,
			Role:            "keyword",
			WorkdayKeywords: []string{"班", "补班", "调休上班"},
			HolidayKeywords: []string{"休", "假"},
		}},
		ExtraHolidays: []string{"2026-05-05", "2026-05-09"}, // PTO on Tue May 5 & overrides makeup Sat May 9
		ExtraWorkdays: []string{"2026-05-02"},               // Manual overtime overrides ICS holiday on Sat May 2
	}, cached)

	// Fri May 1 -> ICS holiday -> offday
	if ok, _ := cnCal.Classify(time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)); ok {
		t.Fatalf("expected 2026-05-01 to be offday via ICS holiday")
	}
	// Sat May 2 -> Manual ExtraWorkday beats ICS holiday
	if ok, reason := cnCal.Classify(time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)); !ok || reason != "个人工作日" {
		t.Fatalf("expected 2026-05-02 to be workday via ExtraWorkdays, got ok=%v reason=%q", ok, reason)
	}
	// Tue May 5 -> Manual ExtraHoliday beats weekly Mon-Fri
	if ok, reason := cnCal.Classify(time.Date(2026, 5, 5, 0, 0, 0, 0, time.UTC)); ok || reason != "个人休假" {
		t.Fatalf("expected 2026-05-05 to be offday via ExtraHolidays, got ok=%v reason=%q", ok, reason)
	}
	// Sat May 9 -> Manual ExtraHoliday beats ICS makeup workday
	if ok, _ := cnCal.Classify(time.Date(2026, 5, 9, 0, 0, 0, 0, time.UTC)); ok {
		t.Fatalf("expected 2026-05-09 ExtraHoliday to override ICS workday")
	}

	// Without ExtraHoliday on May 9, Sat May 9 MUST be classified as workday via ICS keyword precedence
	cnNoPTO := BuildWorkdayCalendar(WorkdayProfile{
		Name:           "CN-ICS",
		Mode:           "weekly",
		WeeklyWorkdays: []int{1, 2, 3, 4, 5},
		ICSRules: []WorkdayICSRule{{
			SubscriptionID:  subID,
			Role:            "keyword",
			WorkdayKeywords: []string{"班", "补班", "调休上班"},
			HolidayKeywords: []string{"休", "假"},
		}},
	}, cached)
	if ok, _ := cnNoPTO.Classify(time.Date(2026, 5, 9, 0, 0, 0, 0, time.UTC)); !ok {
		t.Fatalf("expected 2026-05-09 to be workday via ICS makeup keyword")
	}
}

func TestExtensibleRecurrencePoliciesAndEndConditions(t *testing.T) {
	e := openTestEngine(t, "devrec01", time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC))

	// Create an ICS subscription with May 1 holiday & May 9 makeup Saturday
	sub, err := e.CreateCalendarSubscription(CalendarSubscription{
		Title:   "Holiday ICS",
		URL:     "https://example.invalid/hol.ics",
		Enabled: true,
	})
	if err != nil {
		t.Fatalf("CreateCalendarSubscription: %v", err)
	}
	if err := e.ReplaceSubscriptionCache(sub.ID, []CachedSubEvent{
		{
			SubscriptionID: sub.ID,
			UID:            "may-day",
			Title:          "劳动节（休）",
			IsAllDay:       true,
			StartAt:        "2026-05-01",
			EndAt:          "2026-05-04",
		},
		{
			SubscriptionID: sub.ID,
			UID:            "may-makeup",
			Title:          "调休上班",
			IsAllDay:       true,
			StartAt:        "2026-05-09",
			EndAt:          "2026-05-10",
		},
	}); err != nil {
		t.Fatalf("ReplaceSubscriptionCache: %v", err)
	}

	prof, err := e.CreateWorkdayProfile(WorkdayProfile{
		Name:           "Default Workdays",
		Mode:           "weekly",
		WeeklyWorkdays: []int{1, 2, 3, 4, 5},
		ICSRules: []WorkdayICSRule{{
			SubscriptionID:  sub.ID,
			Role:            "keyword",
			WorkdayKeywords: []string{"班", "调休上班"},
			HolidayKeywords: []string{"休"},
		}},
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("CreateWorkdayProfile: %v", err)
	}

	// 1. Monthly on the 1st with next_workday:
	//    May 1 (Holiday) -> shifts to May 4 (Mon); June MUST stay on June 1 (no drift to June 4!)
	monthlyShiftPol := &RecurrencePolicy{
		ProfileID:     prof.ID,
		HolidayPolicy: "next_workday",
		EndType:       "count",
		EndCount:      3,
	}
	previews, err := e.PreviewTaskRecurrence("FREQ=MONTHLY;INTERVAL=1", "SCHEDULE", monthlyShiftPol, "2026-05-01", 5)
	if err != nil {
		t.Fatalf("PreviewTaskRecurrence next_workday: %v", err)
	}
	if len(previews) != 3 {
		t.Fatalf("expected EndCount=3 to cap previews at 3, got %d (%+v)", len(previews), previews)
	}
	wantDates := []string{"2026-05-04", "2026-06-01", "2026-07-01"}
	for i, w := range wantDates {
		if previews[i].Date != w {
			t.Fatalf("occurrence #%d: got %s want %s (all=%+v)", i+1, previews[i].Date, w, previews)
		}
	}

	// 2. Every workday (skip_offday) across May 1..10: skips May 1-3, includes May 4-8 AND Sat May 9 makeup!
	workdayPol := &RecurrencePolicy{
		ProfileID:     prof.ID,
		HolidayPolicy: "skip_offday",
		EndType:       "until",
		EndUntil:      "2026-05-09",
	}
	wdPrev, err := e.PreviewTaskRecurrence("FREQ=DAILY;INTERVAL=1", "SCHEDULE", workdayPol, "2026-05-01", 10)
	if err != nil {
		t.Fatalf("PreviewTaskRecurrence skip_offday: %v", err)
	}
	wantWD := []string{"2026-05-04", "2026-05-05", "2026-05-06", "2026-05-07", "2026-05-08", "2026-05-09"}
	if len(wdPrev) != len(wantWD) {
		t.Fatalf("expected %d workdays through 2026-05-09, got %d (%+v)", len(wantWD), len(wdPrev), wdPrev)
	}
	for i, w := range wantWD {
		if wdPrev[i].Date != w {
			t.Fatalf("workday #%d: got %s want %s", i+1, wdPrev[i].Date, w)
		}
	}

	// 3. Monthly first_workday & last_workday
	firstWD, err := e.PreviewTaskRecurrence("FREQ=MONTHLY;INTERVAL=1", "SCHEDULE", &RecurrencePolicy{
		ProfileID:      prof.ID,
		MonthlySpecial: "first_workday",
	}, "2026-05-01", 2)
	if err != nil || len(firstWD) != 2 || firstWD[0].Date != "2026-05-04" || firstWD[1].Date != "2026-06-01" {
		t.Fatalf("unexpected first_workday previews: %+v err=%v", firstWD, err)
	}
	lastWD, err := e.PreviewTaskRecurrence("FREQ=MONTHLY;INTERVAL=1", "SCHEDULE", &RecurrencePolicy{
		ProfileID:      prof.ID,
		MonthlySpecial: "last_workday",
	}, "2026-05-01", 2)
	// May 31 2026 is Sunday -> last workday is Fri May 29; June 30 2026 is Tuesday -> June 30
	if err != nil || len(lastWD) != 2 || lastWD[0].Date != "2026-05-29" || lastWD[1].Date != "2026-06-30" {
		t.Fatalf("unexpected last_workday previews: %+v err=%v", lastWD, err)
	}

	// 4. prev_workday: Aug 1 2026 is Saturday -> shifts back to Fri July 31
	prevWD, err := e.PreviewTaskRecurrence("FREQ=MONTHLY;INTERVAL=1", "SCHEDULE", &RecurrencePolicy{
		ProfileID:     prof.ID,
		HolidayPolicy: "prev_workday",
	}, "2026-08-01", 2)
	if err != nil || len(prevWD) != 2 || prevWD[0].Date != "2026-07-31" || prevWD[1].Date != "2026-09-01" {
		t.Fatalf("unexpected prev_workday previews: %+v err=%v", prevWD, err)
	}

	// 5. only_offday: starting May 1 (Fri holiday), May 2 (Sat), May 3 (Sun)
	offPrev, err := e.PreviewTaskRecurrence("FREQ=DAILY;INTERVAL=1", "SCHEDULE", &RecurrencePolicy{
		ProfileID:     prof.ID,
		HolidayPolicy: "only_offday",
	}, "2026-05-01", 3)
	if err != nil || len(offPrev) != 3 || offPrev[0].Date != "2026-05-01" || offPrev[1].Date != "2026-05-02" || offPrev[2].Date != "2026-05-03" {
		t.Fatalf("unexpected only_offday previews: %+v err=%v", offPrev, err)
	}
}

func TestWorkdayProfileSyncConvergence(t *testing.T) {
	t0 := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	engA := openTestEngine(t, "devsynca", t0)
	engB := openTestEngine(t, "devsyncb", t0)

	created, err := engA.CreateWorkdayProfile(WorkdayProfile{
		Name:            "Shift Team",
		Mode:            "shift_cycle",
		ShiftAnchorDate: "2026-05-01",
		ShiftPattern:    "WWWWOO",
		ExtraHolidays:   []string{"2026-05-03"},
		ExtraWorkdays:   []string{"2026-05-06"},
		IsDefault:       true,
	})
	if err != nil {
		t.Fatalf("CreateWorkdayProfile: %v", err)
	}

	// Extract pending deltas from A and apply on B
	rows, err := engA.db.Query(`SELECT entity_type, entity_id, field, value_json, hlc FROM pending_deltas ORDER BY local_seq ASC`)
	if err != nil {
		t.Fatalf("query pending_deltas: %v", err)
	}
	var changes []protocol.Change
	for rows.Next() {
		var c protocol.Change
		var valStr string
		if err := rows.Scan(&c.EntityType, &c.EntityID, &c.Field, &valStr, &c.HLC); err != nil {
			t.Fatalf("scan pending_delta: %v", err)
		}
		c.Value = json.RawMessage(valStr)
		changes = append(changes, c)
	}
	_ = rows.Close()
	if len(changes) == 0 {
		t.Fatalf("expected non-empty pending_deltas for workday_profile")
	}
	if _, err := engB.ApplyRemoteChanges(changes); err != nil {
		t.Fatalf("ApplyRemoteChanges on B: %v", err)
	}

	gotB, err := engB.GetWorkdayProfile(created.ID)
	if err != nil {
		t.Fatalf("GetWorkdayProfile on B: %v", err)
	}
	if gotB.Name != "Shift Team" || gotB.Mode != "shift_cycle" || gotB.ShiftPattern != "WWWWOO" || !gotB.IsDefault || len(gotB.ExtraHolidays) != 1 || len(gotB.ExtraWorkdays) != 1 {
		t.Fatalf("workday profile did not converge cleanly on B: %+v", gotB)
	}
}

func TestRecurringSubtaskPreservesParentAndRelations(t *testing.T) {
	now := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	e := openTestEngine(t, "devsub01", now)

	list, err := e.CreateList(List{Title: "健康习惯"})
	if err != nil {
		t.Fatalf("CreateList: %v", err)
	}
	parent, err := e.CreateTask(Task{Title: "每日晨间流程", ListID: &list.ID})
	if err != nil {
		t.Fatalf("CreateTask parent: %v", err)
	}
	sub, err := e.CreateTask(Task{Title: "喝温水", ParentID: &parent.ID})
	if err != nil {
		t.Fatalf("CreateTask sub: %v", err)
	}
	grandchild, err := e.CreateTask(Task{Title: "准备杯子", ParentID: &sub.ID})
	if err != nil {
		t.Fatalf("CreateTask grandchild: %v", err)
	}
	tag, err := e.CreateTag(Tag{Name: "晨间"})
	if err != nil {
		t.Fatalf("CreateTag: %v", err)
	}
	if _, err := e.AddTaskTag(sub.ID, tag.ID); err != nil {
		t.Fatalf("AddTaskTag: %v", err)
	}
	tb, err := e.CreateTimeBlock(TimeBlock{TaskID: sub.ID, StartAt: "2026-05-01T07:00:00Z", EndAt: "2026-05-01T07:15:00Z"})
	if err != nil {
		t.Fatalf("CreateTimeBlock: %v", err)
	}

	// Convert subtask into recurring task with EndCount=2
	pol := &RecurrencePolicy{
		EndType:  "count",
		EndCount: 2,
	}
	tmpl, inst, err := e.ConvertTaskToRecurring(sub.ID, "FREQ=DAILY;INTERVAL=1", "SCHEDULE", pol, "2026-05-01")
	if err != nil {
		t.Fatalf("ConvertTaskToRecurring: %v", err)
	}
	if tmpl.ParentID == nil || *tmpl.ParentID != parent.ID {
		t.Fatalf("template lost ParentID: got %v want %s", tmpl.ParentID, parent.ID)
	}
	if inst.ParentID == nil || *inst.ParentID != parent.ID {
		t.Fatalf("instance lost ParentID: got %v want %s", inst.ParentID, parent.ID)
	}
	if inst.ListID == nil || *inst.ListID != list.ID {
		t.Fatalf("instance lost ListID: got %v want %s", inst.ListID, list.ID)
	}

	// Verify old task soft-deleted & relations migrated to inst.ID
	oldSub, _ := e.GetTask(sub.ID)
	if !oldSub.Deleted {
		t.Fatalf("expected old non-recurring subtask to be soft-deleted")
	}
	gcAfter, _ := e.GetTask(grandchild.ID)
	if gcAfter.ParentID == nil || *gcAfter.ParentID != inst.ID {
		t.Fatalf("expected grandchild reparented to new recurring instance %s, got %v", inst.ID, gcAfter.ParentID)
	}
	instTags, _ := e.GetTagsForTask(inst.ID)
	if len(instTags) != 1 || instTags[0].ID != tag.ID {
		t.Fatalf("expected tag migrated to recurring instance, got %+v", instTags)
	}
	instBlocks, _ := e.GetTimeBlocksForTask(inst.ID)
	if len(instBlocks) != 1 || instBlocks[0].ID != tb.ID {
		t.Fatalf("expected time block migrated to recurring instance, got %+v", instBlocks)
	}

	// Complete instance #1 -> spawns instance #2 STILL under parent.ID!
	nextInst, err := e.CompleteTask(inst.ID, now)
	if err != nil {
		t.Fatalf("CompleteTask inst #1: %v", err)
	}
	if nextInst == nil {
		t.Fatalf("expected next recurring instance #2")
	}
	if nextInst.ParentID == nil || *nextInst.ParentID != parent.ID {
		t.Fatalf("next recurring occurrence detached from parent! got %v want %s", nextInst.ParentID, parent.ID)
	}
	if nextInst.DueDate == nil || *nextInst.DueDate != "2026-05-02" {
		t.Fatalf("expected next due 2026-05-02, got %v", nextInst.DueDate)
	}

	// Complete instance #2 -> EndCount=2 reached, so NO instance #3 should be spawned
	thirdInst, err := e.CompleteTask(nextInst.ID, now.AddDate(0, 0, 1))
	if err != nil {
		t.Fatalf("CompleteTask inst #2: %v", err)
	}
	if thirdInst != nil {
		t.Fatalf("expected EndCount=2 to stop spawning #3, got %+v", thirdInst)
	}

	// Verify UpdateRecurringSeriesRule and ClearRecurringSeries on another subtask
	sub2, _ := e.CreateTask(Task{Title: "拉伸", ParentID: &parent.ID})
	_, inst2, err := e.ConvertTaskToRecurring(sub2.ID, "FREQ=DAILY;INTERVAL=1", "SCHEDULE", nil, "2026-05-01")
	if err != nil {
		t.Fatalf("ConvertTaskToRecurring sub2: %v", err)
	}
	if err := e.UpdateRecurringSeriesRule(inst2.ID, "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,FR", "SCHEDULE", &RecurrencePolicy{HolidayPolicy: "next_workday"}); err != nil {
		t.Fatalf("UpdateRecurringSeriesRule: %v", err)
	}
	tmpl2, _ := e.GetTask(*inst2.SeriesID)
	if tmpl2.RRule == nil || *tmpl2.RRule != "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,FR" {
		t.Fatalf("expected updated template rrule, got %v", tmpl2.RRule)
	}
	if err := e.ClearRecurringSeries(inst2.ID); err != nil {
		t.Fatalf("ClearRecurringSeries: %v", err)
	}
	cleared, _ := e.GetTask(inst2.ID)
	if cleared.SeriesID != nil || cleared.ParentID == nil || *cleared.ParentID != parent.ID {
		t.Fatalf("expected series cleared while preserving ParentID, got series=%v parent=%v", cleared.SeriesID, cleared.ParentID)
	}
	// Verify protocol entity constant is registered
	if !slices.Contains(protocol.KnownEntityTypes(), protocol.EntityWorkdayProfile) {
		t.Fatalf("expected workday_profile to be a known protocol entity")
	}
}
