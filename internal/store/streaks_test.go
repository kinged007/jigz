package store

import (
	"testing"
)

func insertStreakRun(t *testing.T, s *Store, runID int, status, started string) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO runs_cache (project, workflow, run_id, issue_id, display_identifier, status, started_at,
		completed_at, attempt, turns_completed, agent_adapter, input_tokens, output_tokens, total_tokens,
		cache_read_tokens, tokens_measured)
		VALUES ('o/a', 'build', ?, '7', 'o/a#7', ?, ?, '2026-11-25T00:00:00Z', 1, 0, 'pi', 0, 0, 0, 0, 0)`,
		runID, status, started); err != nil {
		t.Fatal(err)
	}
}

// The occurrence of a failure streak is the start of the streak: a
// dismissal holds while the same streak keeps failing.
func TestFailureStreakReturnsTheStreakStart(t *testing.T) {
	s := open(t)
	for i, started := range []string{
		"2026-11-20T00:00:00Z", "2026-11-21T00:00:00Z", "2026-11-22T00:00:00Z",
		"2026-11-23T00:00:00Z", "2026-11-24T00:00:00Z", "2026-11-25T00:00:00Z",
	} {
		insertStreakRun(t, s, i+1, "failed", started)
	}
	got, err := s.FailureStreaks(5, "2026-10-26T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Count != 6 || got[0].StreakStart != "2026-11-20T00:00:00Z" {
		t.Fatalf("streaks = %+v, want one streak of 6 starting 2026-11-20", got)
	}
	// A newer failure in the same streak does not move the start.
	insertStreakRun(t, s, 7, "failed", "2026-11-26T00:00:00Z")
	got, err = s.FailureStreaks(5, "2026-10-26T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Count != 7 || got[0].StreakStart != "2026-11-20T00:00:00Z" {
		t.Fatalf("streaks = %+v, want the same streak start after another failure", got)
	}
}

// A success ends the streak: later failures are a new streak with a new
// start, so they alert again after a dismissal of the old one.
func TestFailureStreakRestartsAfterASuccess(t *testing.T) {
	s := open(t)
	for i, tc := range []struct{ status, started string }{
		{"failed", "2026-11-10T00:00:00Z"},
		{"failed", "2026-11-11T00:00:00Z"},
		{"succeeded", "2026-11-12T00:00:00Z"},
	} {
		insertStreakRun(t, s, i+1, tc.status, tc.started)
	}
	if got, err := s.FailureStreaks(2, "2026-10-26T00:00:00Z"); err != nil || len(got) != 0 {
		t.Fatalf("streaks = %+v, %v, want no streak across the success", got, err)
	}
	for i, started := range []string{"2026-11-20T00:00:00Z", "2026-11-21T00:00:00Z"} {
		insertStreakRun(t, s, i+10, "failed", started)
	}
	got, err := s.FailureStreaks(2, "2026-10-26T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Count != 2 || got[0].StreakStart != "2026-11-20T00:00:00Z" {
		t.Fatalf("streaks = %+v, want a new streak starting 2026-11-20", got)
	}
}

// A streak longer than the query window keeps its original start: the
// window edge must not advance the occurrence, or a dismissal would
// reappear daily as a "new" occurrence.
func TestFailureStreakStartSurvivesTheWindowEdge(t *testing.T) {
	s := open(t)
	for i, started := range []string{
		"2026-10-20T00:00:00Z", "2026-10-25T00:00:00Z", "2026-10-30T00:00:00Z",
		"2026-11-05T00:00:00Z", "2026-11-10T00:00:00Z", "2026-11-15T00:00:00Z",
	} {
		insertStreakRun(t, s, i+1, "failed", started)
	}
	got, err := s.FailureStreaks(2, "2026-11-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Count != 6 || got[0].StreakStart != "2026-10-20T00:00:00Z" {
		t.Fatalf("streaks = %+v, want one streak of 6 starting 2026-10-20", got)
	}
}

// A run starting exactly at the window edge is counted once: the window
// query covers started_at >= since, so the first walk-back page stays
// strictly older.
func TestFailureStreakBoundaryRunCountedOnce(t *testing.T) {
	s := open(t)
	for i, started := range []string{
		"2026-10-20T00:00:00Z", "2026-11-01T00:00:00Z", "2026-11-05T00:00:00Z",
	} {
		insertStreakRun(t, s, i+1, "failed", started)
	}
	got, err := s.FailureStreaks(2, "2026-11-01T00:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Count != 3 || got[0].StreakStart != "2026-10-20T00:00:00Z" {
		t.Fatalf("streaks = %+v, want one streak of 3 starting 2026-10-20", got)
	}
}
