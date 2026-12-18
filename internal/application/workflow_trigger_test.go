package application

import (
	"testing"
	"time"
)

func TestNextScheduleRunDaily(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	// 06:00 WIB, daily 07:00 -> same day 07:00 WIB.
	now := time.Date(2026, 12, 18, 6, 0, 0, 0, loc)
	next, err := nextScheduleRun(now, "daily", "07:00", 0, "Asia/Jakarta")
	if err != nil {
		t.Fatalf("next daily: %v", err)
	}
	want := time.Date(2026, 12, 18, 7, 0, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("next = %v, want %v", next, want)
	}
	// 08:00 WIB, daily 07:00 -> tomorrow.
	now = time.Date(2026, 12, 18, 8, 0, 0, 0, loc)
	next, err = nextScheduleRun(now, "daily", "07:00", 0, "Asia/Jakarta")
	if err != nil {
		t.Fatalf("next daily tomorrow: %v", err)
	}
	want = time.Date(2026, 12, 19, 7, 0, 0, 0, loc)
	if !next.Equal(want) {
		t.Fatalf("next = %v, want %v", next, want)
	}
}

func TestNextScheduleRunIntervalAndInvalid(t *testing.T) {
	now := time.Date(2026, 12, 18, 6, 0, 0, 0, time.UTC)
	next, err := nextScheduleRun(now, "interval", "", 90, "Asia/Jakarta")
	if err != nil {
		t.Fatalf("next interval: %v", err)
	}
	if !next.Equal(now.Add(90 * time.Minute)) {
		t.Fatalf("next = %v, want %v", next, now.Add(90*time.Minute))
	}
	for _, tc := range []struct {
		kind, hhmm, tz string
		interval       int
	}{
		{"daily", "25:00", "Asia/Jakarta", 0},
		{"daily", "7:00", "Asia/Jakarta", 0},
		{"interval", "", "Asia/Jakarta", 0},
		{"interval", "", "Asia/Jakarta", 20000},
		{"weekly", "", "Asia/Jakarta", 0},
		{"daily", "07:00", "Bukan/Timezone", 0},
	} {
		if _, err := nextScheduleRun(now, tc.kind, tc.hhmm, tc.interval, tc.tz); err == nil {
			t.Fatalf("nextScheduleRun(%+v) expected error", tc)
		}
	}
}
