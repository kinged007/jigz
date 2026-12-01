package main

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kinged007/jigz/internal/rollup"
	"github.com/kinged007/jigz/internal/store"
	"github.com/kinged007/jigz/internal/supervise"
)

// heldResolveDB builds a loop database whose hold tables carry the
// engine's display and hold-start columns, with two budget holds on one
// loop so the kind-level anchor must cover both items.
func heldResolveDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "w.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`CREATE TABLE schema_migrations (version INTEGER)`,
		`INSERT INTO schema_migrations VALUES (38)`,
		`CREATE TABLE budget_hold_notices (issue_id TEXT, reason TEXT, noticed_at TEXT)`,
		`CREATE TABLE parked_issues (issue_id TEXT, identifier TEXT, display_id TEXT, reason TEXT, parked_state TEXT, label TEXT, label_applied INTEGER, parked_at TEXT)`,
		`INSERT INTO budget_hold_notices VALUES ('1', 'over cap', '2026-10-14T09:30:00Z')`,
		`INSERT INTO budget_hold_notices VALUES ('3', 'also over', '2026-10-15T10:00:00Z')`,
		`INSERT INTO parked_issues VALUES ('2', '2', 'acme/app#2', 'needs human', 'in-progress', 'needs-human', 1, '2026-10-13T16:04:12Z')`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	return path
}

// TestAlertHrefsResolveToTheirSubjects asserts AC-5: every alert href
// opens a view that names the alert's subject, for at least one held
// alert and one streak alert.
func TestAlertHrefsResolveToTheirSubjects(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	loop := rollup.Reader{}.Loop("acme/app", "build", heldResolveDB(t), false, nil, true)

	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	var runs []store.Run
	for i, id := range []int64{11, 12, 13, 14, 15} {
		runs = append(runs, store.Run{
			Project: "acme/app", Workflow: "build", ID: id,
			IssueID: "7", DisplayIdentifier: "acme/app#7", Status: "failed",
			StartedAt: now.Add(time.Duration(i-5) * time.Hour).Format(tsLayout),
			Error:     "exit 1",
		})
	}
	if err := st.AddRuns(runs); err != nil {
		t.Fatal(err)
	}

	projects := []opsProject{{
		repoView: repoView{Repo: supervise.Repo{Slug: "acme/app"}},
		Loops:    []opsLoop{{L: &loop}},
	}}
	alerts := (&app{store: st}).dbAlerts(projects)
	if len(alerts) != 4 {
		t.Fatalf("alerts = %+v, want 2 budget + 1 parked + 1 streak", alerts)
	}

	// Drive the production filter the project page uses: detail builds Rows
	// from loopsFor(d.Fleet, slug), so a regression that drops holds there
	// must break this test.
	filtered := loopsFor(rollup.Fleet{Loops: []rollup.Loop{loop}}, "acme/app")
	if len(filtered) != 1 || len(filtered[0].Parked) == 0 || len(filtered[0].BudgetHeld) == 0 {
		t.Fatalf("loopsFor dropped held items: %+v", filtered)
	}
	body := render(t, "project", projectView{Slug: "acme/app", Rows: []projLoop{{L: filtered[0]}}})
	seen := map[string]bool{}
	for _, a := range alerts {
		u, err := url.Parse(a.Href)
		if err != nil {
			t.Fatalf("alert href %q does not parse: %v", a.Href, err)
		}
		switch a.Kind {
		case "Budget hold", "Parked issue":
			seen[a.Kind] = true
			if u.Path != "/projects/acme/app" {
				t.Errorf("%s href path = %q, want /projects/acme/app", a.Kind, u.Path)
			}
			if u.Fragment == "" || !strings.Contains(body, `id="`+u.Fragment+`"`) {
				t.Errorf("%s href #%s has no anchor in the project page", a.Kind, u.Fragment)
			}
			if !strings.Contains(a.Msg, "Held") {
				t.Errorf("%s msg %q does not name the Held destination", a.Kind, a.Msg)
			}
		case "Failure streak":
			seen[a.Kind] = true
			if u.Path != "/runs" || u.Query().Get("q") != "acme/app#7" {
				t.Errorf("streak href = %q, want a /runs link filtered to acme/app#7", a.Href)
			}
			got, err := st.Runs(store.RunFilter{Project: "acme/app", Workflow: "build", Q: "acme/app#7"})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range got {
				if r.DisplayIdentifier == "acme/app#7" {
					found = true
				}
			}
			if !found {
				t.Errorf("streak subject acme/app#7 missing from the filtered runs view (%d rows)", len(got))
			}
			if !strings.Contains(a.Msg, "acme/app#7") {
				t.Errorf("streak msg %q does not name its subject", a.Msg)
			}
		}
	}
	for _, k := range []string{"Budget hold", "Parked issue", "Failure streak"} {
		if !seen[k] {
			t.Errorf("no %q alert in %+v", k, alerts)
		}
	}

	// Both budget items share one kind-level anchor; both must show under it.
	for _, want := range []string{
		`id="held-build-budget"`, "over cap", "also over", "#1", "#3",
		`id="held-build-parked"`, "acme/app#2", "needs human", "2026-10-13T16:04:12Z",
		"https://github.com/acme/app/issues/1", "https://github.com/acme/app/issues/2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("project page lacks %q", want)
		}
	}
}
