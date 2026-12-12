package engine

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"astraia-todo/pkg/protocol"

	"github.com/teambition/rrule-go"
)

const workdayProfileSelectCols = `id, name, mode, weekly_workdays_json, shift_anchor_date, shift_pattern,
	ics_rules_json, extra_holidays_json, extra_workdays_json, is_default, ext_json, deleted`

func scanWorkdayProfile(s rowScanner) (WorkdayProfile, error) {
	var p WorkdayProfile
	var weeklyJSON, icsJSON, holJSON, workJSON, extJSON string
	var isDef, del int
	err := s.Scan(
		&p.ID, &p.Name, &p.Mode, &weeklyJSON, &p.ShiftAnchorDate, &p.ShiftPattern,
		&icsJSON, &holJSON, &workJSON, &isDef, &extJSON, &del,
	)
	if err != nil {
		return p, err
	}
	p.IsDefault = isDef != 0
	p.Deleted = del != 0
	if p.Mode == "" {
		p.Mode = "weekly"
	}
	_ = json.Unmarshal([]byte(weeklyJSON), &p.WeeklyWorkdays)
	_ = json.Unmarshal([]byte(icsJSON), &p.ICSRules)
	_ = json.Unmarshal([]byte(holJSON), &p.ExtraHolidays)
	_ = json.Unmarshal([]byte(workJSON), &p.ExtraWorkdays)
	p.Ext = parseExtJSON(extJSON)
	return p, nil
}

// DefaultWorkdayProfile returns a neutral fallback Mon-Fri profile when no custom profile is configured.
func DefaultWorkdayProfile() WorkdayProfile {
	return WorkdayProfile{
		Name:           "默认周一至周五",
		Mode:           "weekly",
		WeeklyWorkdays: []int{1, 2, 3, 4, 5},
	}
}

func normalizeWorkdayProfile(p WorkdayProfile) WorkdayProfile {
	if p.Mode != "shift_cycle" {
		p.Mode = "weekly"
	}
	if p.Mode == "weekly" && len(p.WeeklyWorkdays) == 0 {
		p.WeeklyWorkdays = []int{1, 2, 3, 4, 5}
	}
	// Deduplicate & sort weekdays 0..6
	seenWD := map[int]bool{}
	var cleanWD []int
	for _, wd := range p.WeeklyWorkdays {
		if wd >= 0 && wd <= 6 && !seenWD[wd] {
			seenWD[wd] = true
			cleanWD = append(cleanWD, wd)
		}
	}
	sort.Ints(cleanWD)
	p.WeeklyWorkdays = cleanWD

	// Normalize shift pattern to uppercase W/O characters
	if p.ShiftPattern != "" {
		var sb strings.Builder
		for _, r := range strings.ToUpper(strings.TrimSpace(p.ShiftPattern)) {
			switch r {
			case 'W', '1':
				sb.WriteByte('W')
			case 'O', '0':
				sb.WriteByte('O')
			}
		}
		p.ShiftPattern = sb.String()
	}

	p.ExtraHolidays = dedupeSortedDates(p.ExtraHolidays)
	p.ExtraWorkdays = dedupeSortedDates(p.ExtraWorkdays)
	if p.ICSRules == nil {
		p.ICSRules = []WorkdayICSRule{}
	}
	return p
}

func dedupeSortedDates(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		d := strings.TrimSpace(raw)
		if _, err := time.Parse("2006-01-02", d); err != nil {
			continue
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

func workdayProfileFieldChanges(p WorkdayProfile) []localFieldChange {
	weeklyBytes, _ := json.Marshal(p.WeeklyWorkdays)
	icsBytes, _ := json.Marshal(p.ICSRules)
	holBytes, _ := json.Marshal(p.ExtraHolidays)
	workBytes, _ := json.Marshal(p.ExtraWorkdays)
	changes := []localFieldChange{
		{protocol.EntityWorkdayProfile, p.ID, "name", p.Name},
		{protocol.EntityWorkdayProfile, p.ID, "mode", p.Mode},
		{protocol.EntityWorkdayProfile, p.ID, "weekly_workdays_json", string(weeklyBytes)},
		{protocol.EntityWorkdayProfile, p.ID, "shift_anchor_date", p.ShiftAnchorDate},
		{protocol.EntityWorkdayProfile, p.ID, "shift_pattern", p.ShiftPattern},
		{protocol.EntityWorkdayProfile, p.ID, "ics_rules_json", string(icsBytes)},
		{protocol.EntityWorkdayProfile, p.ID, "extra_holidays_json", string(holBytes)},
		{protocol.EntityWorkdayProfile, p.ID, "extra_workdays_json", string(workBytes)},
		{protocol.EntityWorkdayProfile, p.ID, "is_default", p.IsDefault},
		{protocol.EntityWorkdayProfile, p.ID, protocol.FieldDeleted, p.Deleted},
	}
	for k, v := range p.Ext {
		changes = append(changes, localFieldChange{protocol.EntityWorkdayProfile, p.ID, protocol.ExtPrefix + k, v})
	}
	return changes
}

// CreateWorkdayProfile creates a synced personalized workday profile.
func (e *Engine) CreateWorkdayProfile(p WorkdayProfile) (WorkdayProfile, error) {
	if p.ID == "" {
		p.ID = protocol.NewEntityID()
	}
	if strings.TrimSpace(p.Name) == "" {
		p.Name = "自定义工作日历"
	}
	p = normalizeWorkdayProfile(p)
	err := e.withTx(func(tx *sql.Tx) error {
		var changes []localFieldChange
		if p.IsDefault {
			// Clear previous defaults cleanly via synced field updates.
			rows, err := tx.Query(`SELECT id FROM workday_profiles WHERE deleted = 0 AND is_default = 1 AND id != ?`, p.ID)
			if err != nil {
				return err
			}
			var prevIDs []string
			for rows.Next() {
				var pid string
				if err := rows.Scan(&pid); err != nil {
					_ = rows.Close()
					return err
				}
				prevIDs = append(prevIDs, pid)
			}
			_ = rows.Close()
			for _, pid := range prevIDs {
				changes = append(changes, localFieldChange{protocol.EntityWorkdayProfile, pid, "is_default", false})
			}
		}
		changes = append(changes, workdayProfileFieldChanges(p)...)
		return e.applyLocalFieldChanges(tx, changes)
	})
	return p, err
}

// UpdateWorkdayProfile updates an existing synced workday profile atomically.
func (e *Engine) UpdateWorkdayProfile(p WorkdayProfile) error {
	if p.ID == "" {
		return fmt.Errorf("workday profile ID is required")
	}
	p = normalizeWorkdayProfile(p)
	return e.withTx(func(tx *sql.Tx) error {
		var changes []localFieldChange
		if p.IsDefault {
			rows, err := tx.Query(`SELECT id FROM workday_profiles WHERE deleted = 0 AND is_default = 1 AND id != ?`, p.ID)
			if err != nil {
				return err
			}
			var prevIDs []string
			for rows.Next() {
				var pid string
				if err := rows.Scan(&pid); err != nil {
					_ = rows.Close()
					return err
				}
				prevIDs = append(prevIDs, pid)
			}
			_ = rows.Close()
			for _, pid := range prevIDs {
				changes = append(changes, localFieldChange{protocol.EntityWorkdayProfile, pid, "is_default", false})
			}
		}
		changes = append(changes, workdayProfileFieldChanges(p)...)
		return e.applyLocalFieldChanges(tx, changes)
	})
}

// DeleteWorkdayProfile soft-deletes a workday profile via sync tombstone.
func (e *Engine) DeleteWorkdayProfile(id string) error {
	return e.DeleteEntity(protocol.EntityWorkdayProfile, id)
}

// ListWorkdayProfiles returns all non-deleted workday profiles (default first, then by name).
func (e *Engine) ListWorkdayProfiles() ([]WorkdayProfile, error) {
	rows, err := e.db.Query(
		`SELECT ` + workdayProfileSelectCols + ` FROM workday_profiles WHERE deleted = 0 ORDER BY is_default DESC, name ASC, id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WorkdayProfile
	for rows.Next() {
		p, err := scanWorkdayProfile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetWorkdayProfile loads a single workday profile by ID.
func (e *Engine) GetWorkdayProfile(id string) (WorkdayProfile, error) {
	row := e.db.QueryRow(`SELECT `+workdayProfileSelectCols+` FROM workday_profiles WHERE id = ?`, id)
	return scanWorkdayProfile(row)
}

// WorkdayCalendar evaluates whether any date YYYY-MM-DD is a workday or offday
// according to a WorkdayProfile and its referenced local ICS cache events.
type WorkdayCalendar struct {
	Profile       WorkdayProfile
	weeklySet     map[int]bool
	shiftAnchor   time.Time
	hasShift      bool
	extraHolidays map[string]bool
	extraWorkdays map[string]bool
	icsHolidays   map[string]string // YYYY-MM-DD -> event title
	icsWorkdays   map[string]string // YYYY-MM-DD -> event title
}

// BuildWorkdayCalendar constructs a fast date evaluator from profile and cached ICS events.
func BuildWorkdayCalendar(profile WorkdayProfile, cachedEvents []CachedSubEvent) *WorkdayCalendar {
	p := normalizeWorkdayProfile(profile)
	cal := &WorkdayCalendar{
		Profile:       p,
		weeklySet:     make(map[int]bool, len(p.WeeklyWorkdays)),
		extraHolidays: make(map[string]bool, len(p.ExtraHolidays)),
		extraWorkdays: make(map[string]bool, len(p.ExtraWorkdays)),
		icsHolidays:   map[string]string{},
		icsWorkdays:   map[string]string{},
	}
	for _, wd := range p.WeeklyWorkdays {
		cal.weeklySet[wd] = true
	}
	if p.Mode == "shift_cycle" && p.ShiftPattern != "" && p.ShiftAnchorDate != "" {
		if anchor, err := time.Parse("2006-01-02", p.ShiftAnchorDate); err == nil {
			cal.shiftAnchor = time.Date(anchor.Year(), anchor.Month(), anchor.Day(), 0, 0, 0, 0, time.UTC)
			cal.hasShift = true
		}
	}
	for _, d := range p.ExtraHolidays {
		cal.extraHolidays[d] = true
	}
	for _, d := range p.ExtraWorkdays {
		cal.extraWorkdays[d] = true
	}

	rulesBySub := make(map[string][]WorkdayICSRule, len(p.ICSRules))
	for _, r := range p.ICSRules {
		if r.SubscriptionID != "" {
			rulesBySub[r.SubscriptionID] = append(rulesBySub[r.SubscriptionID], r)
		}
	}

	for _, ev := range cachedEvents {
		rules := rulesBySub[ev.SubscriptionID]
		if len(rules) == 0 {
			continue
		}
		days := expandCachedEventDates(ev)
		for _, rule := range rules {
			cls := classifyICSEvent(ev.Title, rule)
			if cls == "" {
				continue
			}
			for _, d := range days {
				if cls == "workday" {
					if _, exists := cal.icsWorkdays[d]; !exists {
						cal.icsWorkdays[d] = ev.Title
					}
				} else if cls == "holiday" {
					if _, exists := cal.icsHolidays[d]; !exists {
						cal.icsHolidays[d] = ev.Title
					}
				}
			}
		}
	}

	return cal
}

func classifyICSEvent(title string, rule WorkdayICSRule) string {
	switch rule.Role {
	case "workday":
		return "workday"
	case "holiday":
		return "holiday"
	case "keyword":
		low := strings.ToLower(title)
		// Check workday keywords FIRST so makeup-workday events like "国庆节（调休上班）" win over holiday keywords.
		for _, kw := range rule.WorkdayKeywords {
			k := strings.ToLower(strings.TrimSpace(kw))
			if k != "" && strings.Contains(low, k) {
				return "workday"
			}
		}
		if len(rule.HolidayKeywords) == 0 {
			return "holiday"
		}
		for _, kw := range rule.HolidayKeywords {
			k := strings.ToLower(strings.TrimSpace(kw))
			if k != "" && strings.Contains(low, k) {
				return "holiday"
			}
		}
		return ""
	default:
		return ""
	}
}

func expandCachedEventDates(ev CachedSubEvent) []string {
	var startDay, endDay time.Time
	if ev.IsAllDay {
		s, err := time.Parse("2006-01-02", ev.StartAt)
		if err != nil {
			return nil
		}
		startDay = time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, time.UTC)
		e, err := time.Parse("2006-01-02", ev.EndAt)
		if err != nil || !e.After(startDay) {
			endDay = startDay.AddDate(0, 0, 1)
		} else {
			endDay = time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, time.UTC)
		}
	} else {
		s, err := time.Parse(time.RFC3339Nano, ev.StartAt)
		if err != nil {
			return nil
		}
		e, err := time.Parse(time.RFC3339Nano, ev.EndAt)
		if err != nil || !e.After(s) {
			e = s.Add(time.Hour)
		}
		startDay = time.Date(s.UTC().Year(), s.UTC().Month(), s.UTC().Day(), 0, 0, 0, 0, time.UTC)
		lastInstant := e.UTC().Add(-time.Nanosecond)
		endDay = time.Date(lastInstant.Year(), lastInstant.Month(), lastInstant.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	}
	var out []string
	// Safety cap at 62 days per single event
	for cur, steps := startDay, 0; cur.Before(endDay) && steps < 62; cur, steps = cur.AddDate(0, 0, 1), steps+1 {
		out = append(out, cur.Format("2006-01-02"))
	}
	return out
}

// Classify reports whether date d is a workday and a human-readable reason.
// Precedence: Manual ExtraWorkdays > Manual ExtraHolidays > ICS Workday (调休上班) > ICS Holiday > Base Schedule.
func (c *WorkdayCalendar) Classify(d time.Time) (isWorkday bool, reason string) {
	if c == nil {
		wd := int(d.Weekday())
		if wd >= 1 && wd <= 5 {
			return true, "常规工作日"
		}
		return false, "周末"
	}
	dateStr := d.Format("2006-01-02")
	if c.extraWorkdays[dateStr] {
		return true, "个人工作日"
	}
	if c.extraHolidays[dateStr] {
		return false, "个人休假"
	}
	if title, ok := c.icsWorkdays[dateStr]; ok {
		if title == "" {
			title = "调休上班"
		}
		return true, title
	}
	if title, ok := c.icsHolidays[dateStr]; ok {
		if title == "" {
			title = "节假日"
		}
		return false, title
	}
	if c.hasShift && len(c.Profile.ShiftPattern) > 0 {
		dayUTC := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
		diffDays := int(dayUTC.Sub(c.shiftAnchor).Hours() / 24)
		n := len(c.Profile.ShiftPattern)
		idx := ((diffDays % n) + n) % n
		if c.Profile.ShiftPattern[idx] == 'W' {
			return true, "排班工作日"
		}
		return false, "排班休息日"
	}
	if c.weeklySet[int(d.Weekday())] {
		return true, "常规工作日"
	}
	return false, "休息日"
}

// IsWorkday reports whether d is a workday under this calendar.
func (c *WorkdayCalendar) IsWorkday(d time.Time) bool {
	ok, _ := c.Classify(d)
	return ok
}

type queryRower interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func loadWorkdayCalendarFromQuerier(q queryRower, profileID string) (*WorkdayCalendar, error) {
	var profile WorkdayProfile
	var found bool
	if profileID != "" {
		row := q.QueryRow(`SELECT `+workdayProfileSelectCols+` FROM workday_profiles WHERE id = ? AND deleted = 0`, profileID)
		if p, err := scanWorkdayProfile(row); err == nil {
			profile = p
			found = true
		}
	}
	if !found {
		row := q.QueryRow(`SELECT ` + workdayProfileSelectCols + ` FROM workday_profiles WHERE deleted = 0 ORDER BY is_default DESC, name ASC, id ASC LIMIT 1`)
		if p, err := scanWorkdayProfile(row); err == nil && (profileID == "" || p.IsDefault) {
			profile = p
			found = true
		}
	}
	if !found {
		profile = DefaultWorkdayProfile()
	}

	var subIDs []string
	seen := map[string]bool{}
	for _, r := range profile.ICSRules {
		if r.SubscriptionID != "" && !seen[r.SubscriptionID] {
			seen[r.SubscriptionID] = true
			subIDs = append(subIDs, r.SubscriptionID)
		}
	}

	var cached []CachedSubEvent
	if len(subIDs) > 0 {
		placeholders := make([]string, len(subIDs))
		args := make([]any, len(subIDs))
		for i, id := range subIDs {
			placeholders[i] = "?"
			args[i] = id
		}
		rows, err := q.Query(
			`SELECT subscription_id, uid, recurrence_id, title, notes, location, url, is_all_day, start_at, end_at, fetched_at
			 FROM subscription_events_cache
			 WHERE subscription_id IN (`+strings.Join(placeholders, ",")+`)`,
			args...,
		)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var ev CachedSubEvent
			var allDay int
			if err := rows.Scan(
				&ev.SubscriptionID, &ev.UID, &ev.RecurrenceID, &ev.Title, &ev.Notes,
				&ev.Location, &ev.URL, &allDay, &ev.StartAt, &ev.EndAt, &ev.FetchedAt,
			); err != nil {
				_ = rows.Close()
				return nil, err
			}
			ev.IsAllDay = allDay != 0
			cached = append(cached, ev)
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
	}

	return BuildWorkdayCalendar(profile, cached), nil
}

// BuildWorkdayCalendarForProfile loads a WorkdayCalendar for profileID (or the default profile).
func (e *Engine) BuildWorkdayCalendarForProfile(profileID string) (*WorkdayCalendar, error) {
	return loadWorkdayCalendarFromQuerier(e.db, profileID)
}

func extractRRuleInterval(rruleStr string) int {
	for _, part := range strings.Split(strings.TrimPrefix(strings.TrimSpace(rruleStr), "RRULE:"), ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 && strings.EqualFold(kv[0], "INTERVAL") {
			if n, err := strconv.Atoi(kv[1]); err == nil && n >= 1 {
				return n
			}
		}
	}
	return 1
}

func monthWorkday(year int, month time.Month, first bool, cal *WorkdayCalendar) (time.Time, bool) {
	firstDay := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	lastDay := firstDay.AddDate(0, 1, -1)
	if first {
		for d := firstDay; !d.After(lastDay); d = d.AddDate(0, 0, 1) {
			if cal.IsWorkday(d) {
				return d, true
			}
		}
		return firstDay, false
	}
	for d := lastDay; !d.Before(firstDay); d = d.AddDate(0, 0, -1) {
		if cal.IsWorkday(d) {
			return d, true
		}
	}
	return lastDay, false
}

func adjustCandidateByHolidayPolicy(
	cand time.Time,
	holidayPolicy string,
	cal *WorkdayCalendar,
	minExclusive time.Time,
) (final time.Time, note string) {
	isWork, reason := cal.Classify(cand)
	switch holidayPolicy {
	case "next_workday":
		if isWork {
			if reason != "常规工作日" && reason != "排班工作日" {
				return cand, reason
			}
			return cand, ""
		}
		for step := 1; step <= 90; step++ {
			d := cand.AddDate(0, 0, step)
			if cal.IsWorkday(d) {
				return d, fmt.Sprintf("顺延（原 %s %s）", cand.Format("01-02"), reason)
			}
		}
		return cand, ""
	case "prev_workday":
		if isWork {
			if reason != "常规工作日" && reason != "排班工作日" {
				return cand, reason
			}
			return cand, ""
		}
		for step := 1; step <= 90; step++ {
			d := cand.AddDate(0, 0, -step)
			if !minExclusive.IsZero() && !d.After(minExclusive) {
				break
			}
			if cal.IsWorkday(d) {
				return d, fmt.Sprintf("提前（原 %s %s）", cand.Format("01-02"), reason)
			}
		}
		// Fallback forward if stepping backward collided with previous occurrence
		for step := 1; step <= 90; step++ {
			d := cand.AddDate(0, 0, step)
			if cal.IsWorkday(d) {
				return d, fmt.Sprintf("顺延（原 %s %s）", cand.Format("01-02"), reason)
			}
		}
		return cand, ""
	default:
		if isWork && reason != "常规工作日" && reason != "排班工作日" {
			return cand, reason
		}
		return cand, ""
	}
}

// NextTaskOccurrenceWithPolicy computes the next trigger date (finalDate, nominalDate, note)
// honoring RFC 5545 RRULE, WorkdayCalendar, HolidayPolicy, MonthlySpecial, and End Conditions.
func NextTaskOccurrenceWithPolicy(
	rruleStr, mode string,
	policy *RecurrencePolicy,
	cal *WorkdayCalendar,
	currentDueDate string,
	completedAt time.Time,
) (finalDate, nominalDate, note string, err error) {
	if strings.TrimSpace(rruleStr) == "" {
		return "", "", "", nil
	}
	if policy == nil {
		next, err := NextTaskOccurrence(rruleStr, mode, currentDueDate, completedAt)
		return next, next, "", err
	}

	// End condition: COUNT (1-based occurrence index)
	curIdx := policy.OccurrenceIndex
	if curIdx <= 0 {
		curIdx = 1
	}
	if policy.EndType == "count" && policy.EndCount > 0 && curIdx >= policy.EndCount {
		return "", "", "", nil
	}

	// Determine anchor date (in SCHEDULE mode, prefer policy.NominalDate to prevent drift after holiday shifts)
	var anchor time.Time
	var minExclusive time.Time
	if currentDueDate != "" {
		if parsed, pErr := time.Parse("2006-01-02", currentDueDate); pErr == nil {
			minExclusive = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
		}
	}
	if strings.EqualFold(mode, "COMPLETION") {
		y, m, d := completedAt.UTC().Date()
		anchor = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		minExclusive = anchor
	} else {
		baseStr := policy.NominalDate
		if baseStr == "" {
			baseStr = currentDueDate
		}
		if baseStr != "" {
			parsed, pErr := time.Parse("2006-01-02", baseStr)
			if pErr != nil {
				return "", "", "", fmt.Errorf("parse anchor date %q: %w", baseStr, pErr)
			}
			anchor = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
		} else {
			y, m, d := completedAt.UTC().Date()
			anchor = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		}
	}

	// Special Monthly modes: first_workday / last_workday
	if policy.MonthlySpecial == "first_workday" || policy.MonthlySpecial == "last_workday" {
		interval := extractRRuleInterval(rruleStr)
		targetMonth := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, interval, 0)
		d, _ := monthWorkday(targetMonth.Year(), targetMonth.Month(), policy.MonthlySpecial == "first_workday", cal)
		finalStr := d.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		label := "本月首个工作日"
		if policy.MonthlySpecial == "last_workday" {
			label = "本月末工作日"
		}
		return finalStr, targetMonth.Format("2006-01-02"), label, nil
	}

	rule, err := rrule.StrToRRule(strings.TrimPrefix(strings.TrimSpace(rruleStr), "RRULE:"))
	if err != nil {
		return "", "", "", fmt.Errorf("parse rrule %q: %w", rruleStr, err)
	}
	rule.DTStart(anchor)

	hp := policy.HolidayPolicy
	cand := rule.After(anchor, false)
	if cand.IsZero() {
		return "", "", "", nil
	}

	switch hp {
	case "skip_offday":
		for steps := 0; steps < 730; steps++ {
			if cal.IsWorkday(cand) {
				break
			}
			next := rule.After(cand, false)
			if next.IsZero() {
				return "", "", "", nil
			}
			cand = next
		}
		finalStr := cand.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		_, reason := cal.Classify(cand)
		noteText := ""
		if reason != "常规工作日" && reason != "排班工作日" {
			noteText = reason
		}
		return finalStr, finalStr, noteText, nil

	case "only_offday":
		for steps := 0; steps < 730; steps++ {
			if !cal.IsWorkday(cand) {
				break
			}
			next := rule.After(cand, false)
			if next.IsZero() {
				return "", "", "", nil
			}
			cand = next
		}
		finalStr := cand.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		_, reason := cal.Classify(cand)
		return finalStr, finalStr, reason, nil

	case "next_workday", "prev_workday":
		adj, adjNote := adjustCandidateByHolidayPolicy(cand, hp, cal, minExclusive)
		finalStr := adj.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		return finalStr, cand.Format("2006-01-02"), adjNote, nil

	default:
		finalStr := cand.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		return finalStr, finalStr, "", nil
	}
}

// FirstTaskOccurrenceWithPolicy computes the adjusted first occurrence on or after startDate.
func FirstTaskOccurrenceWithPolicy(
	rruleStr string,
	policy *RecurrencePolicy,
	cal *WorkdayCalendar,
	startDate string,
) (finalDate, nominalDate, note string, err error) {
	if strings.TrimSpace(startDate) == "" {
		return "", "", "", fmt.Errorf("startDate is required")
	}
	parsed, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return "", "", "", err
	}
	start := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)

	if policy == nil {
		return startDate, startDate, "", nil
	}
	if policy.EndType == "until" && policy.EndUntil != "" && startDate > policy.EndUntil {
		return "", "", "", nil
	}

	if policy.MonthlySpecial == "first_workday" || policy.MonthlySpecial == "last_workday" {
		firstFlag := policy.MonthlySpecial == "first_workday"
		d, _ := monthWorkday(start.Year(), start.Month(), firstFlag, cal)
		monthAnchor := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC)
		if d.Before(start) {
			interval := extractRRuleInterval(rruleStr)
			monthAnchor = monthAnchor.AddDate(0, interval, 0)
			d, _ = monthWorkday(monthAnchor.Year(), monthAnchor.Month(), firstFlag, cal)
		}
		finalStr := d.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		label := "本月首个工作日"
		if !firstFlag {
			label = "本月末工作日"
		}
		return finalStr, monthAnchor.Format("2006-01-02"), label, nil
	}

	if strings.TrimSpace(rruleStr) == "" {
		return startDate, startDate, "", nil
	}
	rule, err := rrule.StrToRRule(strings.TrimPrefix(strings.TrimSpace(rruleStr), "RRULE:"))
	if err != nil {
		return "", "", "", err
	}
	rule.DTStart(start)
	cand := rule.After(start, true)
	if cand.IsZero() {
		return "", "", "", nil
	}

	switch policy.HolidayPolicy {
	case "skip_offday":
		for steps := 0; steps < 730; steps++ {
			if cal.IsWorkday(cand) {
				break
			}
			next := rule.After(cand, false)
			if next.IsZero() {
				return "", "", "", nil
			}
			cand = next
		}
		finalStr := cand.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		_, reason := cal.Classify(cand)
		noteText := ""
		if reason != "常规工作日" && reason != "排班工作日" {
			noteText = reason
		}
		return finalStr, finalStr, noteText, nil

	case "only_offday":
		for steps := 0; steps < 730; steps++ {
			if !cal.IsWorkday(cand) {
				break
			}
			next := rule.After(cand, false)
			if next.IsZero() {
				return "", "", "", nil
			}
			cand = next
		}
		finalStr := cand.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		_, reason := cal.Classify(cand)
		return finalStr, finalStr, reason, nil

	case "next_workday", "prev_workday":
		adj, adjNote := adjustCandidateByHolidayPolicy(cand, policy.HolidayPolicy, cal, time.Time{})
		finalStr := adj.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		return finalStr, cand.Format("2006-01-02"), adjNote, nil

	default:
		finalStr := cand.Format("2006-01-02")
		if policy.EndType == "until" && policy.EndUntil != "" && finalStr > policy.EndUntil {
			return "", "", "", nil
		}
		return finalStr, finalStr, "", nil
	}
}

// PreviewTaskRecurrence computes up to count upcoming OccurrencePreview entries for UI live preview.
func (e *Engine) PreviewTaskRecurrence(
	rruleStr, mode string,
	policy *RecurrencePolicy,
	startDate string,
	count int,
) ([]OccurrencePreview, error) {
	if count <= 0 {
		count = 5
	}
	if startDate == "" {
		startDate = e.nowFn().UTC().Format("2006-01-02")
	}
	profileID := ""
	if policy != nil {
		profileID = policy.ProfileID
	}
	cal, err := e.BuildWorkdayCalendarForProfile(profileID)
	if err != nil {
		return nil, err
	}

	firstFinal, firstNom, firstNote, err := FirstTaskOccurrenceWithPolicy(rruleStr, policy, cal, startDate)
	if err != nil {
		return nil, err
	}
	if firstFinal == "" {
		return nil, nil
	}

	out := []OccurrencePreview{{
		Date:         firstFinal,
		OriginalDate: firstNom,
		Note:         firstNote,
	}}

	curFinal := firstFinal
	curNom := firstNom
	for i := 2; i <= count; i++ {
		var stepPolicy *RecurrencePolicy
		if policy != nil {
			cp := *policy
			cp.OccurrenceIndex = i - 1
			cp.NominalDate = curNom
			stepPolicy = &cp
		}
		simCompleted, _ := time.Parse("2006-01-02", curFinal)
		nextFinal, nextNom, nextNote, err := NextTaskOccurrenceWithPolicy(rruleStr, mode, stepPolicy, cal, curFinal, simCompleted)
		if err != nil {
			return out, err
		}
		if nextFinal == "" {
			break
		}
		out = append(out, OccurrencePreview{
			Date:         nextFinal,
			OriginalDate: nextNom,
			Note:         nextNote,
		})
		curFinal = nextFinal
		curNom = nextNom
	}
	return out, nil
}
