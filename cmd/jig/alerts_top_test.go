package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/kinged007/jigz/internal/rollup"
)

func topAlertAt(t *testing.T, now time.Time, ago time.Duration) string {
	t.Helper()
	return now.Add(-ago).UTC().Format(time.RFC3339)
}

// The top list holds at most topAlertMax alerts.
func TestTopAlertsCapsAtSix(t *testing.T) {
	now := time.Now().UTC()
	var in []alert
	for i := 0; i < 10; i++ {
		in = append(in, alert{Sev: "warn", Kind: "Disk", Msg: fmt.Sprintf("alert %d", i),
			Key: fmt.Sprintf("disk|%d", i), Occurrence: topAlertAt(t, now, time.Hour)})
	}
	if got := filterTopAlerts(in, now); len(got) != topAlertMax {
		t.Fatalf("top alerts = %d, want %d", len(got), topAlertMax)
	}
}

// Only alerts from within the last 48 hours are shown.
func TestTopAlertsFiltersOlderThan48h(t *testing.T) {
	now := time.Now().UTC()
	in := []alert{
		{Sev: "warn", Kind: "Old", Msg: "old", Key: "old|", Occurrence: topAlertAt(t, now, 49*time.Hour)},
		{Sev: "warn", Kind: "Fresh", Msg: "fresh", Key: "fresh|", Occurrence: topAlertAt(t, now, 47*time.Hour)},
		{Sev: "warn", Kind: "New", Msg: "no occurrence yet", Key: "new|"},
	}
	got := filterTopAlerts(in, now)
	if len(got) != 2 || got[0].Key != "fresh|" || got[1].Key != "new|" {
		t.Fatalf("top alerts = %+v, want the fresh and the occurrence-less alerts", got)
	}
}

// A non-empty occurrence that does not parse as RFC3339 is dropped from
// the top list; fractional-seconds RFC3339 occurrences follow the 48h
// window like plain ones.
func TestTopAlertsDropsUnparseableOccurrence(t *testing.T) {
	now := time.Now().UTC()
	in := []alert{
		{Sev: "warn", Kind: "Odd", Msg: "odd", Key: "odd|", Occurrence: "2026-10-14 09:30:00"},
		{Sev: "warn", Kind: "FracFresh", Msg: "frac fresh", Key: "fracfresh|", Occurrence: now.Add(-time.Hour - 123*time.Millisecond).UTC().Format(time.RFC3339Nano)},
		{Sev: "warn", Kind: "FracOld", Msg: "frac old", Key: "fracold|", Occurrence: now.Add(-49*time.Hour - 456*time.Millisecond).UTC().Format(time.RFC3339Nano)},
	}
	got := filterTopAlerts(in, now)
	if len(got) != 1 || got[0].Key != "fracfresh|" {
		t.Fatalf("top alerts = %+v, want only the fracfresh alert", got)
	}
}

// Errors still sort before warnings within the shown alerts, through
// the full opsAlerts path (sort, recency, cap).
func TestTopAlertsKeepsErrorsFirst(t *testing.T) {
	fresh := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	a := dismissRig(t, []rollup.Loop{{
		Repo: "o/a", Loop: "build",
		Parked:     []rollup.Held{{ID: "79", Reason: "agent_blocked", HeldAt: fresh}},
		BudgetHeld: []rollup.Held{{ID: "80", Reason: "over budget", HeldAt: fresh}},
	}})
	d := a.data("", "")
	alerts, _ := a.opsAlerts(d, a.opsProjects(d))
	if len(alerts) == 0 {
		t.Fatal("shown = none, want the parked and held alerts")
	}
	seenWarn := false
	for _, al := range alerts {
		if al.Sev == "warn" {
			seenWarn = true
		}
		if al.Sev == "err" && seenWarn {
			t.Fatalf("shown = %+v, want errors before warnings", alerts)
		}
	}
}
