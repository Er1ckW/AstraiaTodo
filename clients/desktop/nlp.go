package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ParsedQuickEntry holds structured metadata extracted from a natural-language task/event string.
type ParsedQuickEntry struct {
	CleanTitle string
	DueDate    string // YYYY-MM-DD
	DueTime    string // HH:mm
	Priority   int    // 0..3
	Tags       []string
	RRule      string
	RRuleMode  string // SCHEDULE | COMPLETION
	IsEvent    bool
}

// HasMetadata reports whether any date, time, priority, tag, recurrence, or event marker was parsed.
func (p ParsedQuickEntry) HasMetadata() bool {
	return p.DueDate != "" || p.DueTime != "" || p.Priority > 0 ||
		len(p.Tags) > 0 || p.RRule != "" || p.IsEvent
}

var (
	reEventPrefix   = regexp.MustCompile(`(?i)^\s*(?:日程\s*[:：]|event\s*:)`)
	reTag           = regexp.MustCompile(`#([\p{Han}A-Za-z0-9_-]+)`)
	rePrio3         = regexp.MustCompile(`(?i)(?:^|\s)(?:!高|!紧急|!p3|!3|!!!)(?:\s|$)`)
	rePrio2         = regexp.MustCompile(`(?i)(?:^|\s)(?:!中|!p2|!2|!!)(?:\s|$)`)
	rePrio1         = regexp.MustCompile(`(?i)(?:^|\s)(?:!低|!p1|!1)(?:\s|$)`)
	reRecCompletion = regexp.MustCompile(`完成后`)
	reRecDaily      = regexp.MustCompile(`(?i)(?:每天|每日|\bevery\s+day\b|\bdaily\b)`)
	reRecWeeklyDay  = regexp.MustCompile(`每周([一二三四五六日天])`)
	reRecWeekly     = regexp.MustCompile(`(?i)(?:每周|\bweekly\b)`)
	reRecMonthly    = regexp.MustCompile(`(?i)(?:每月|\bmonthly\b)`)
	reISODate       = regexp.MustCompile(`\b(20\d{2}-\d{2}-\d{2})\b`)
	reCNMonthDay    = regexp.MustCompile(`(\d{1,2})月(\d{1,2})[日号]`)
	reNextWeekCN    = regexp.MustCompile(`下周([一二三四五六日天])`)
	reThisWeekCN    = regexp.MustCompile(`(?:本周|周)([一二三四五六日天])`)
	reNextWeekEN    = regexp.MustCompile(`(?i)\bnext\s+(mon(?:day)?|tue(?:sday)?|wed(?:nesday)?|thu(?:rsday)?|fri(?:day)?|sat(?:urday)?|sun(?:day)?)\b`)
	reRelDay        = regexp.MustCompile(`(?i)(?:大后天|后天|明天|明日|今天|今日|\btomorrow\b|\btoday\b)`)
	reCNTime        = regexp.MustCompile(`(上午|早上|早|中午|下午|晚上|晚)?\s*(\d{1,2})点(?:(半)|(\d{1,2})分?)?`)
	re24Time        = regexp.MustCompile(`\b([01]?\d|2[0-3]):([0-5]\d)\b`)
	re12Time        = regexp.MustCompile(`(?i)\b(1[0-2]|[1-9])(?::([0-5]\d))?\s*(am|pm)\b`)
	reSpaces        = regexp.MustCompile(`\s+`)
)

func cnWeekdayToGo(ch string) (time.Weekday, string) {
	switch ch {
	case "一":
		return time.Monday, "MO"
	case "二":
		return time.Tuesday, "TU"
	case "三":
		return time.Wednesday, "WE"
	case "四":
		return time.Thursday, "TH"
	case "五":
		return time.Friday, "FR"
	case "六":
		return time.Saturday, "SA"
	default:
		return time.Sunday, "SU"
	}
}

func enWeekdayToGo(tok string) time.Weekday {
	switch strings.ToLower(tok[:3]) {
	case "mon":
		return time.Monday
	case "tue":
		return time.Tuesday
	case "wed":
		return time.Wednesday
	case "thu":
		return time.Thursday
	case "fri":
		return time.Friday
	case "sat":
		return time.Saturday
	default:
		return time.Sunday
	}
}

func nextWeekdayOnOrAfter(now time.Time, target time.Weekday) time.Time {
	offset := (int(target) - int(now.Weekday()) + 7) % 7
	return now.AddDate(0, 0, offset)
}

func nextCalendarWeekDay(now time.Time, target time.Weekday) time.Time {
	// Monday of current week + 7 days + target offset from Monday.
	curOffsetFromMon := (int(now.Weekday()) + 6) % 7
	curMon := now.AddDate(0, 0, -curOffsetFromMon)
	targetOffsetFromMon := (int(target) + 6) % 7
	return curMon.AddDate(0, 0, 7+targetOffsetFromMon)
}

// ParseQuickEntry extracts dates, times, priorities, tags, recurrence rules, and event hints from raw input.
func ParseQuickEntry(raw string, now time.Time) ParsedQuickEntry {
	var out ParsedQuickEntry
	work := strings.TrimSpace(raw)
	if work == "" {
		return out
	}

	// 1. Event prefix
	if loc := reEventPrefix.FindStringIndex(work); loc != nil {
		out.IsEvent = true
		work = work[:loc[0]] + " " + work[loc[1]:]
	}

	// 2. Tags (#tag)
	seenTags := map[string]bool{}
	work = reTag.ReplaceAllStringFunc(work, func(m string) string {
		tag := strings.TrimPrefix(m, "#")
		if tag != "" && !seenTags[tag] {
			seenTags[tag] = true
			out.Tags = append(out.Tags, tag)
		}
		return " "
	})

	// 3. Priority (!高, !中, !低, !1..3, !!!)
	for rePrio3.MatchString(work) {
		out.Priority = 3
		work = rePrio3.ReplaceAllString(work, " ")
	}
	for rePrio2.MatchString(work) {
		if out.Priority == 0 {
			out.Priority = 2
		}
		work = rePrio2.ReplaceAllString(work, " ")
	}
	for rePrio1.MatchString(work) {
		if out.Priority == 0 {
			out.Priority = 1
		}
		work = rePrio1.ReplaceAllString(work, " ")
	}

	// 4. Recurrence rules (before bare weekday matching)
	if reRecCompletion.MatchString(work) {
		out.RRuleMode = "COMPLETION"
		work = reRecCompletion.ReplaceAllString(work, " ")
	}
	if m := reRecWeeklyDay.FindStringSubmatch(work); len(m) == 2 {
		wd, byDay := cnWeekdayToGo(m[1])
		out.RRule = "FREQ=WEEKLY;INTERVAL=1;BYDAY=" + byDay
		out.DueDate = nextWeekdayOnOrAfter(now, wd).Format("2006-01-02")
		work = reRecWeeklyDay.ReplaceAllString(work, " ")
	} else if reRecDaily.MatchString(work) {
		out.RRule = "FREQ=DAILY;INTERVAL=1"
		work = reRecDaily.ReplaceAllString(work, " ")
	} else if reRecWeekly.MatchString(work) {
		out.RRule = "FREQ=WEEKLY;INTERVAL=1"
		work = reRecWeekly.ReplaceAllString(work, " ")
	} else if reRecMonthly.MatchString(work) {
		out.RRule = "FREQ=MONTHLY;INTERVAL=1"
		work = reRecMonthly.ReplaceAllString(work, " ")
	}
	if out.RRule != "" && out.RRuleMode == "" {
		out.RRuleMode = "SCHEDULE"
	}
	if out.RRule != "" && out.DueDate == "" {
		out.DueDate = now.Format("2006-01-02")
	}

	// 5. Explicit & relative dates
	if m := reISODate.FindStringSubmatch(work); len(m) == 2 {
		if _, err := time.Parse("2006-01-02", m[1]); err == nil {
			out.DueDate = m[1]
			work = reISODate.ReplaceAllString(work, " ")
		}
	} else if m := reCNMonthDay.FindStringSubmatch(work); len(m) == 3 {
		mon, _ := strconv.Atoi(m[1])
		day, _ := strconv.Atoi(m[2])
		if mon >= 1 && mon <= 12 && day >= 1 && day <= 31 {
			cand := time.Date(now.Year(), time.Month(mon), day, 0, 0, 0, 0, now.Location())
			todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
			if cand.Before(todayStart) {
				cand = time.Date(now.Year()+1, time.Month(mon), day, 0, 0, 0, 0, now.Location())
			}
			out.DueDate = cand.Format("2006-01-02")
			work = reCNMonthDay.ReplaceAllString(work, " ")
		}
	} else if m := reNextWeekCN.FindStringSubmatch(work); len(m) == 2 {
		wd, _ := cnWeekdayToGo(m[1])
		out.DueDate = nextCalendarWeekDay(now, wd).Format("2006-01-02")
		work = reNextWeekCN.ReplaceAllString(work, " ")
	} else if m := reNextWeekEN.FindStringSubmatch(work); len(m) == 2 {
		wd := enWeekdayToGo(m[1])
		out.DueDate = nextCalendarWeekDay(now, wd).Format("2006-01-02")
		work = reNextWeekEN.ReplaceAllString(work, " ")
	} else if m := reThisWeekCN.FindStringSubmatch(work); len(m) == 2 {
		wd, _ := cnWeekdayToGo(m[1])
		out.DueDate = nextWeekdayOnOrAfter(now, wd).Format("2006-01-02")
		work = reThisWeekCN.ReplaceAllString(work, " ")
	} else if m := reRelDay.FindString(work); m != "" {
		low := strings.ToLower(m)
		switch low {
		case "今天", "今日", "today":
			out.DueDate = now.Format("2006-01-02")
		case "明天", "明日", "tomorrow":
			out.DueDate = now.AddDate(0, 0, 1).Format("2006-01-02")
		case "后天":
			out.DueDate = now.AddDate(0, 0, 2).Format("2006-01-02")
		case "大后天":
			out.DueDate = now.AddDate(0, 0, 3).Format("2006-01-02")
		}
		work = reRelDay.ReplaceAllString(work, " ")
	}

	// 6. Times (24h HH:mm, 12h am/pm, or Chinese 点/分)
	if m := re24Time.FindStringSubmatch(work); len(m) == 3 {
		hr, _ := strconv.Atoi(m[1])
		mn, _ := strconv.Atoi(m[2])
		out.DueTime = fmt.Sprintf("%02d:%02d", hr, mn)
		work = re24Time.ReplaceAllString(work, " ")
	} else if m := re12Time.FindStringSubmatch(work); len(m) == 4 {
		hr, _ := strconv.Atoi(m[1])
		mn := 0
		if m[2] != "" {
			mn, _ = strconv.Atoi(m[2])
		}
		ampm := strings.ToLower(m[3])
		if ampm == "pm" && hr < 12 {
			hr += 12
		} else if ampm == "am" && hr == 12 {
			hr = 0
		}
		out.DueTime = fmt.Sprintf("%02d:%02d", hr, mn)
		work = re12Time.ReplaceAllString(work, " ")
	} else if m := reCNTime.FindStringSubmatch(work); len(m) == 5 {
		hr, _ := strconv.Atoi(m[2])
		mn := 0
		if m[3] == "半" {
			mn = 30
		} else if m[4] != "" {
			mn, _ = strconv.Atoi(m[4])
		}
		period := m[1]
		if (period == "下午" || period == "晚上" || period == "晚") && hr < 12 {
			hr += 12
		} else if (period == "上午" || period == "早上" || period == "早") && hr == 12 {
			hr = 0
		}
		if hr >= 0 && hr <= 23 && mn >= 0 && mn <= 59 {
			out.DueTime = fmt.Sprintf("%02d:%02d", hr, mn)
			work = reCNTime.ReplaceAllString(work, " ")
		}
	}

	if out.DueTime != "" && out.DueDate == "" {
		out.DueDate = now.Format("2006-01-02")
	}

	clean := strings.TrimSpace(reSpaces.ReplaceAllString(work, " "))
	if clean == "" {
		clean = strings.TrimSpace(raw)
	}
	out.CleanTitle = clean
	return out
}
