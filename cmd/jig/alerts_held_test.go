package main

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kinged007/jigz/internal/loopsrc"
	"github.com/kinged007/jigz/internal/rollup"
)

// TestFallbackAgentAlert fires while a loop runs a non-primary agent.
func TestFallbackAgentAlert(t *testing.T) {
	var p opsProject
	p.Slug = "acme/app"
	p.Status = &loopsrc.StatusInfo{Workflows: []loopsrc.WorkflowInfo{
		{Name: "issues", Agent: "spare", Primary: "main", FallbackReason: "usage limit (since 2026-10-29T00:00:00Z); main usable again unknown"},
		{Name: "prs", Agent: "reviewer", Primary: "reviewer"},
	}}
	var kinds []string
	for _, a := range projectAlerts(p) {
		kinds = append(kinds, a.Kind+"|"+a.Msg)
	}
	if len(kinds) != 1 || !strings.Contains(kinds[0], "Fallback agent|acme/app/issues: on fallback agent spare") {
		t.Errorf("alerts = %v", kinds)
	}
}

func TestLoopAlertsFromTheDatabase(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	path := filepath.Join(t.TempDir(), "w.db")
	writeTestDB(t, path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE schema_migrations (version INTEGER)`,
		`INSERT INTO schema_migrations VALUES (38)`,
		`CREATE TABLE budget_hold_notices (issue_id TEXT, reason TEXT)`,
		`CREATE TABLE parked_issues (issue_id TEXT, reason TEXT)`,
		`INSERT INTO budget_hold_notices VALUES ('1', 'db budget')`,
		`INSERT INTO parked_issues VALUES ('2', 'db parked')`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	l := rollup.Reader{}.Loop("acme/app", "build", path, true, nil, true)
	got := loopDBAlerts(l)
	if len(got) != 2 ||
		got[0].Kind != "Budget hold" || got[0].Msg != "acme/app/build: held by the budget #1 (db budget) (see Held below)" ||
		got[0].Href != "/projects/acme/app#held-build-budget" ||
		got[1].Kind != "Parked issue" || got[1].Msg != "acme/app/build: parked #2 (db parked) (see Held below)" ||
		got[1].Href != "/projects/acme/app#held-build-parked" {
		t.Errorf("alerts = %+v", got)
	}
}

// TestBudgetHoldsOmitHeldHint keeps the Usage page honest: it has no Held
// block, so its budget alerts must not claim "(see Held below)".
func TestBudgetHoldsOmitHeldHint(t *testing.T) {
	l := rollup.Loop{
		Repo:       "acme/app",
		Loop:       "build",
		BudgetHeld: []rollup.Held{{ID: "1", Reason: "db budget"}},
		Parked:     []rollup.Held{{ID: "2", Reason: "db parked"}},
	}
	got := budgetHolds([]rollup.Loop{l})
	if len(got) != 1 || got[0].Kind != "Budget hold" ||
		got[0].Href != "/projects/acme/app#held-build-budget" {
		t.Fatalf("holds = %+v, want one budget hold linking at the project page", got)
	}
	if strings.Contains(got[0].Msg, "Held") {
		t.Errorf("usage hold msg %q names a Held section the Usage page lacks", got[0].Msg)
	}
}
