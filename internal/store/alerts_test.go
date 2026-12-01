package store

import (
	"fmt"
	"testing"
	"time"
)

func alertTime(h int) time.Time {
	return time.Date(2026, 11, 25, h, 0, 0, 0, time.UTC)
}

func TestAlertsMigrationCreatesTheTable(t *testing.T) {
	s := open(t)
	var name string
	if err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'alerts'`).Scan(&name); err != nil || name != "alerts" {
		t.Fatalf("alerts table = %q, %v, want the migration to create it", name, err)
	}
}

func TestObserveOpensAndRefreshesSightings(t *testing.T) {
	s := open(t)
	sight := []AlertSighting{{Key: "disk|", Kind: "Disk", Message: "Disk use is 91%"}}
	if err := s.ObserveAlerts(alertTime(10), sight); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenAlerts()
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Occurrence != "2026-11-25T10:00:00Z" || open[0].FirstSeen != "2026-11-25T10:00:00Z" {
		t.Fatalf("open = %+v, want one observer-assigned occurrence at first sighting", open)
	}
	if err := s.ObserveAlerts(alertTime(11), sight); err != nil {
		t.Fatal(err)
	}
	open, err = s.OpenAlerts()
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Occurrence != "2026-11-25T10:00:00Z" || open[0].LastSeen != "2026-11-25T11:00:00Z" {
		t.Fatalf("open = %+v, want the same occurrence refreshed, not a new one", open)
	}
}

func TestObserveClosesAndReopensWithANewOccurrence(t *testing.T) {
	s := open(t)
	sight := []AlertSighting{{Key: "disk|", Kind: "Disk", Message: "Disk use is 91%"}}
	if err := s.ObserveAlerts(alertTime(10), sight); err != nil {
		t.Fatal(err)
	}
	if err := s.ObserveAlerts(alertTime(11), nil); err != nil {
		t.Fatal(err)
	}
	if open, err := s.OpenAlerts(); err != nil || len(open) != 0 {
		t.Fatalf("open = %+v, %v, want the cleared alert closed", open, err)
	}
	if err := s.ObserveAlerts(alertTime(12), sight); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenAlerts()
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Occurrence != "2026-11-25T12:00:00Z" {
		t.Fatalf("open = %+v, want a new occurrence after the clear-and-return", open)
	}
}

func TestObserveKeepsEngineOccurrencesStable(t *testing.T) {
	s := open(t)
	sight := []AlertSighting{{Key: "parked|o/a#7", Kind: "Parked issue", Project: "o/a",
		Subject: "build#7", Message: "o/a/build: parked #7", Occurrence: "2026-11-24T13:20:00Z"}}
	if err := s.ObserveAlerts(alertTime(10), sight); err != nil {
		t.Fatal(err)
	}
	if err := s.ObserveAlerts(alertTime(11), sight); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenAlerts()
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Occurrence != "2026-11-24T13:20:00Z" || open[0].ResolvedAt != "" {
		t.Fatalf("open = %+v, want the engine occurrence kept and open", open)
	}
}

func TestDismissAndRestoreAnOccurrence(t *testing.T) {
	s := open(t)
	sight := []AlertSighting{{Key: "parked|o/a#7", Kind: "Parked issue",
		Message: "o/a/build: parked #7", Occurrence: "2026-11-24T13:20:00Z"}}
	if err := s.ObserveAlerts(alertTime(10), sight); err != nil {
		t.Fatal(err)
	}
	if err := s.DismissAlert("parked|o/a#7", "2026-11-24T13:20:00Z", "dashboard", alertTime(12)); err != nil {
		t.Fatal(err)
	}
	if err := s.DismissAlert("parked|o/a#7", "2026-11-24T13:20:00Z", "dashboard", alertTime(12)); err != nil {
		t.Fatalf("second dismiss = %v, want idempotent success", err)
	}
	got, err := s.DismissedAlerts()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].DismissedAt != "2026-11-25T12:00:00Z" || got[0].DismissedBy != "dashboard" {
		t.Fatalf("dismissed = %+v, want the occurrence with its dismissal time", got)
	}
	ok, err := s.RestoreAlert("parked|o/a#7", "2026-11-24T13:20:00Z")
	if err != nil || !ok {
		t.Fatalf("restore = %v, %v, want true, nil", ok, err)
	}
	if got, err := s.DismissedAlerts(); err != nil || len(got) != 0 {
		t.Fatalf("dismissed = %+v, %v, want empty after restore", got, err)
	}
	if ok, err := s.RestoreAlert("parked|o/a#7", "2026-11-24T13:20:00Z"); err != nil || ok {
		t.Fatalf("second restore = %v, %v, want false, nil", ok, err)
	}
}

func TestResolvedDismissedRowsStayUntilRestored(t *testing.T) {
	s := open(t)
	sight := []AlertSighting{{Key: "disk|", Kind: "Disk", Message: "Disk use is 91%"}}
	if err := s.ObserveAlerts(alertTime(10), sight); err != nil {
		t.Fatal(err)
	}
	open, _ := s.OpenAlerts()
	if err := s.DismissAlert("disk|", open[0].Occurrence, "dashboard", alertTime(11)); err != nil {
		t.Fatal(err)
	}
	// The cause clears: the row resolves but the dismissal is kept.
	if err := s.ObserveAlerts(alertTime(12), nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.DismissedAlerts()
	if err != nil || len(got) != 1 {
		t.Fatalf("dismissed = %+v, %v, want the resolved dismissal still listed", got, err)
	}
}

func TestObservePrunesOldResolvedRows(t *testing.T) {
	s := open(t)
	kept := []AlertSighting{{Key: "disk|", Kind: "Disk", Message: "Disk use is 91%"}}
	if err := s.ObserveAlerts(alertTime(10), kept); err != nil {
		t.Fatal(err)
	}
	open, _ := s.OpenAlerts()
	old := open[0].Occurrence
	if err := s.DismissAlert("disk|", old, "dashboard", alertTime(11)); err != nil {
		t.Fatal(err)
	}
	gone := []AlertSighting{{Key: "schema|o/a/build", Kind: "Schema", Message: "o/a/build: notice"}}
	if err := s.ObserveAlerts(alertTime(10), gone); err != nil {
		t.Fatal(err)
	}
	// Both causes clear; only the dismissed row survives the retention cut.
	if err := s.ObserveAlerts(alertTime(11), nil); err != nil {
		t.Fatal(err)
	}
	future := alertTime(10).Add(AlertRetention + 48*time.Hour)
	if err := s.ObserveAlerts(future, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.DismissedAlerts()
	if err != nil || len(got) != 1 || got[0].Key != "disk|" {
		t.Fatalf("dismissed = %+v, %v, want only the dismissed row", got, err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM alerts`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("rows = %d, %v, want the pruned table to hold only the dismissal", n, err)
	}
}

func TestObserveClosesSupersededOccurrence(t *testing.T) {
	s := open(t)
	first := []AlertSighting{{Key: "parked|o/a#7", Kind: "Parked issue",
		Message: "o/a/build: parked #7", Occurrence: "2026-11-24T13:20:00Z"}}
	if err := s.ObserveAlerts(alertTime(10), first); err != nil {
		t.Fatal(err)
	}
	moved := []AlertSighting{{Key: "parked|o/a#7", Kind: "Parked issue",
		Message: "o/a/build: parked #7", Occurrence: "2026-11-25T09:00:00Z"}}
	if err := s.ObserveAlerts(alertTime(11), moved); err != nil {
		t.Fatal(err)
	}
	open, err := s.OpenAlerts()
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Occurrence != "2026-11-25T09:00:00Z" {
		t.Fatalf("open = %+v, want only the superseding occurrence", open)
	}
}

func TestDismissedAlertsAreBounded(t *testing.T) {
	s := open(t)
	for i := 0; i < dismissedAlertLimit+5; i++ {
		key := fmt.Sprintf("disk|%d", i)
		if err := s.DismissAlert(key, "2026-11-25T10:00:00Z", "dashboard", alertTime(11)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.DismissedAlerts()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != dismissedAlertLimit {
		t.Fatalf("dismissed = %d rows, want the newest %d", len(got), dismissedAlertLimit)
	}
}
