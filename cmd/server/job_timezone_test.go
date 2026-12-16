package main

import (
	"testing"
	"time"

	"github.com/youthlin/wenlog/internal/timezone"
)

func TestNextBackupUsesSiteTimezoneAndCalendarDay(t *testing.T) {
	sh := timezone.Location("Asia/Shanghai")
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	next := nextAutoBackupAt(now, sh, 3, 0)
	want := time.Date(2026, 12, 16, 19, 0, 0, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("Shanghai 03:00 next=%s, want %s", next, want)
	}
	ny := timezone.Location("America/New_York")
	for _, tt := range []struct {
		now   time.Time
		hours float64
	}{
		{time.Date(2026, 3, 7, 3, 0, 0, 0, ny), 23},
		{time.Date(2026, 10, 31, 3, 0, 0, 0, ny), 25},
	} {
		next := nextAutoBackupAt(tt.now, ny, 3, 0)
		if next.Hour() != 3 || next.Sub(tt.now).Hours() != tt.hours {
			t.Fatalf("DST next=%s elapsed=%s", next, next.Sub(tt.now))
		}
	}
}
