package main

import (
	"slices"
	"testing"
	"time"
)

func TestParseQuickEntry(t *testing.T) {
	// Monday 2026-12-14 09:00
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		input     string
		wantTitle string
		wantDate  string
		wantTime  string
		wantPrio  int
		wantTags  []string
		wantRRule string
		wantMode  string
		wantEvent bool
	}{
		{
			name:      "Chinese full task with tags and priority",
			input:     "明天 14:30 提交周报 !高 #工作 #汇报",
			wantTitle: "提交周报",
			wantDate:  "2026-12-15",
			wantTime:  "14:30",
			wantPrio:  3,
			wantTags:  []string{"工作", "汇报"},
		},
		{
			name:      "English tomorrow 3:30pm",
			input:     "Pay invoice tomorrow 3:30pm !2 #finance",
			wantTitle: "Pay invoice",
			wantDate:  "2026-12-15",
			wantTime:  "15:30",
			wantPrio:  2,
			wantTags:  []string{"finance"},
		},
		{
			name:      "Chinese PM time and next week day",
			input:     "下周五 晚上8点 看F1排位赛 !低",
			wantTitle: "看F1排位赛",
			wantDate:  "2026-12-25",
			wantTime:  "20:00",
			wantPrio:  1,
		},
		{
			name:      "Recurring weekly weekday",
			input:     "每周三 10:00 同步架构进度",
			wantTitle: "同步架构进度",
			wantDate:  "2026-12-16",
			wantTime:  "10:00",
			wantRRule: "FREQ=WEEKLY;INTERVAL=1;BYDAY=WE",
			wantMode:  "SCHEDULE",
		},
		{
			name:      "Completion mode recurring",
			input:     "每天 完成后 给绿植浇水",
			wantTitle: "给绿植浇水",
			wantDate:  "2026-12-14",
			wantRRule: "FREQ=DAILY;INTERVAL=1",
			wantMode:  "COMPLETION",
		},
		{
			name:      "Event prefix",
			input:     "日程: 12月20日 下午2点半 朋友聚餐",
			wantTitle: "朋友聚餐",
			wantDate:  "2026-12-20",
			wantTime:  "14:30",
			wantEvent: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseQuickEntry(tc.input, now)
			if got.CleanTitle != tc.wantTitle {
				t.Errorf("CleanTitle = %q, want %q", got.CleanTitle, tc.wantTitle)
			}
			if got.DueDate != tc.wantDate {
				t.Errorf("DueDate = %q, want %q", got.DueDate, tc.wantDate)
			}
			if got.DueTime != tc.wantTime {
				t.Errorf("DueTime = %q, want %q", got.DueTime, tc.wantTime)
			}
			if got.Priority != tc.wantPrio {
				t.Errorf("Priority = %d, want %d", got.Priority, tc.wantPrio)
			}
			if !slices.Equal(got.Tags, tc.wantTags) {
				t.Errorf("Tags = %v, want %v", got.Tags, tc.wantTags)
			}
			if got.RRule != tc.wantRRule {
				t.Errorf("RRule = %q, want %q", got.RRule, tc.wantRRule)
			}
			if got.RRuleMode != tc.wantMode {
				t.Errorf("RRuleMode = %q, want %q", got.RRuleMode, tc.wantMode)
			}
			if got.IsEvent != tc.wantEvent {
				t.Errorf("IsEvent = %v, want %v", got.IsEvent, tc.wantEvent)
			}
		})
	}
}
