package rollup

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// holdDB builds a loop database with schema 38 hold tables in the given
// shape: "new" carries display_id and hold-start columns, "old" carries
// only identity and reason, "absent" creates no hold tables.
func holdDB(t *testing.T, shape string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "w.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE schema_migrations (version INTEGER)`,
		`INSERT INTO schema_migrations VALUES (38)`,
	}
	switch shape {
	case "new":
		stmts = append(stmts,
			`CREATE TABLE budget_hold_notices (issue_id TEXT, reason TEXT, noticed_at TEXT)`,
			`CREATE TABLE parked_issues (issue_id TEXT, identifier TEXT, display_id TEXT, reason TEXT, parked_state TEXT, label TEXT, label_applied INTEGER, parked_at TEXT)`,
			`INSERT INTO budget_hold_notices VALUES ('1', 'over cap', '2026-10-14T09:30:00Z')`,
			`INSERT INTO parked_issues VALUES ('2', '2', 'acme/app#2', 'needs human', 'in-progress', 'needs-human', 1, '2026-10-13T16:04:12Z')`,
		)
	case "old":
		stmts = append(stmts,
			`CREATE TABLE budget_hold_notices (issue_id TEXT, reason TEXT)`,
			`CREATE TABLE parked_issues (issue_id TEXT, reason TEXT)`,
			`INSERT INTO budget_hold_notices VALUES ('1', 'over cap')`,
			`INSERT INTO parked_issues VALUES ('2', 'needs human')`,
		)
	case "absent":
	default:
		t.Fatalf("unknown holdDB shape %q", shape)
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestReadHeldReadsStartAndDisplayID(t *testing.T) {
	l := Reader{}.Loop("acme/app", "build", holdDB(t, "new"), false, nil, true)
	if len(l.BudgetHeld) != 1 || l.BudgetHeld[0] != (Held{ID: "1", Reason: "over cap", HeldAt: "2026-10-14T09:30:00Z"}) {
		t.Errorf("budget held = %+v", l.BudgetHeld)
	}
	if len(l.Parked) != 1 || l.Parked[0] != (Held{ID: "2", Reason: "needs human", DisplayID: "acme/app#2", HeldAt: "2026-10-13T16:04:12Z"}) {
		t.Errorf("parked = %+v", l.Parked)
	}
	if got := l.Parked[0].Label(); got != "acme/app#2" {
		t.Errorf("parked label = %q, want acme/app#2", got)
	}
	if got := l.BudgetHeld[0].Label(); got != "#1" {
		t.Errorf("budget label = %q, want #1", got)
	}
}

// TestReadHeldToleratesMissingColumns guards AC-4: hold tables from an
// engine without the newer columns still read identity and reason.
func TestReadHeldToleratesMissingColumns(t *testing.T) {
	l := Reader{}.Loop("acme/app", "build", holdDB(t, "old"), false, nil, true)
	if len(l.BudgetHeld) != 1 || l.BudgetHeld[0] != (Held{ID: "1", Reason: "over cap"}) {
		t.Errorf("budget held = %+v", l.BudgetHeld)
	}
	if len(l.Parked) != 1 || l.Parked[0] != (Held{ID: "2", Reason: "needs human"}) {
		t.Errorf("parked = %+v", l.Parked)
	}
}

func TestReadHeldToleratesMissingTables(t *testing.T) {
	l := Reader{}.Loop("acme/app", "build", holdDB(t, "absent"), false, nil, true)
	if len(l.BudgetHeld) != 0 || len(l.Parked) != 0 {
		t.Errorf("holds = %+v %+v, want none", l.BudgetHeld, l.Parked)
	}
}
