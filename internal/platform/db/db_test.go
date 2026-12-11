package db

import (
	"testing"
	"time"
)

func TestIndianFYBoundariesIST(t *testing.T) {
	// 2026-03-31 23:30 UTC is 2026-04-01 05:00 IST -> FY 2026-27!
	utcBeforeApril := time.Date(2026, time.March, 31, 23, 30, 0, 0, time.UTC)
	if got := IndianFY(utcBeforeApril); got != "2026-27" {
		t.Fatalf("got %s, want 2026-27 (IST rollover)", got)
	}

	// 2026-03-31 18:00 UTC is 2026-03-31 23:30 IST -> FY 2025-26!
	utcStillMarchIST := time.Date(2026, time.March, 31, 18, 0, 0, 0, time.UTC)
	if got := IndianFY(utcStillMarchIST); got != "2025-26" {
		t.Fatalf("got %s, want 2025-26", got)
	}

	start, end, err := IndianFYBounds("2026-27")
	if err != nil {
		t.Fatalf("IndianFYBounds: %v", err)
	}
	if start.Year() != 2026 || start.Month() != time.April || start.Day() != 1 {
		t.Fatalf("unexpected FY start: %v", start)
	}
	if end.Year() != 2027 || end.Month() != time.March || end.Day() != 31 {
		t.Fatalf("unexpected FY end: %v", end)
	}
}
