package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kinged007/jigz/internal/loopsrc"
	"github.com/kinged007/jigz/internal/rollup"
	"github.com/kinged007/jigz/internal/store"
)

// openLoopDB opens a loop database read-write for fixture setup.
func openLoopDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func mustTime(t *testing.T, ts string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		t.Fatal(err)
	}
	return tm
}

// stubSource is a fleet source with a fixed set of loops, so dismissal
// tests do not need a registry, a supervisor or a status document.
type stubSource struct{ fleet rollup.Fleet }

func (s stubSource) Name() string                       { return "stub" }
func (s stubSource) Capabilities() loopsrc.Capabilities { return loopsrc.Capabilities{} }
func (s stubSource) Fleet() rollup.Fleet                { return s.fleet }

// pinDismissEngine points the rig at a stub engine that probes as a known
// release, so the capability alerts stay empty whether or not an engine
// is installed on the machine running the test.
func pinDismissEngine(t *testing.T) {
	t.Helper()
	bin := writeScript(t, t.TempDir(), "sortie", `if [ "$1" = "-dumpversion" ]; then
  echo "v1.29.0"
  exit 0
fi
cat <<'EOF'
{"errors":[
  {"check":"tracker_adapter","message":"tracker kind not available, registered: [file, github, github-pr, jira]"},
  {"check":"agent_adapter","message":"agent kind not available, registered: [claude-code, codex, mock, pi]"}
]}
EOF
`)
	t.Setenv("JIG_ENGINE_BIN", bin)
}

// pinAlertClock fixes the top-list recency clock near the fixture times,
// so dismissal tests with fixed occurrences stay inside the 48h window.
func pinAlertClock(t *testing.T) {
	t.Helper()
	old := opsAlertsNow
	opsAlertsNow = func() time.Time { return mustTime(t, "2026-11-25T12:00:00Z") }
	t.Cleanup(func() { opsAlertsNow = old })
}

// dismissRig is an app whose fleet holds the given loops under project
// o/a, with history in a fresh directory. The loops carry their held
// issues inline, so no loop database is read.
func dismissRig(t *testing.T, loops []rollup.Loop) *app {
	t.Helper()
	pinAlertClock(t)
	pinDismissEngine(t)
	regDir := t.TempDir()
	t.Setenv("JIG_REGISTRY_DIR", regDir)
	root := t.TempDir()
	reg := map[string]any{"entries": map[string]any{root: map[string]any{"repo_name": "o/a", "pid": 0}}}
	data, _ := json.Marshal(reg)
	if err := os.WriteFile(filepath.Join(regDir, "registry.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := &app{sizes: newRepoSizes(), stateDir: t.TempDir(), store: st,
		source: stubSource{fleet: rollup.Fleet{Loops: loops}}}
	a.sup = &fleetSupervisor{app: a}
	return a
}

func parkedLoop(held ...rollup.Held) rollup.Loop {
	return rollup.Loop{Repo: "o/a", Loop: "build", Parked: held}
}

func shownKeys(t *testing.T, a *app) []string {
	t.Helper()
	d := a.data("", "")
	alerts, _ := a.opsAlerts(d, a.opsProjects(d))
	var out []string
	for _, al := range alerts {
		out = append(out, al.Key+"@"+al.Occurrence)
	}
	return out
}

func dismissPost(t *testing.T, a *app, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return serveForm(a.routes(newHostGuard("127.0.0.1")), "POST", path, body, "")
}

// The occurrence is the identity, not the message text: the same kind of
// alert about the same item with a new occurrence time is a new alert.
func TestHeldAlertIdentityIsKeyPlusOccurrence(t *testing.T) {
	at := func(when string) []alert {
		return loopDBAlerts(rollup.Loop{Repo: "o/a", Loop: "build",
			Parked: []rollup.Held{{ID: "79", Reason: "agent_blocked", HeldAt: when}}})
	}
	one, two := at("2026-11-24T13:20:00Z"), at("2026-11-26T13:20:00Z")
	if len(one) != 1 || len(two) != 1 {
		t.Fatalf("alerts = %+v, %+v, want one per occurrence", one, two)
	}
	if one[0].Key != two[0].Key {
		t.Fatalf("keys = %q, %q, want the same key for the same item", one[0].Key, two[0].Key)
	}
	if one[0].Occurrence == two[0].Occurrence {
		t.Fatalf("occurrences = %q, want distinct occurrences", one[0].Occurrence)
	}
	other := loopDBAlerts(rollup.Loop{Repo: "o/a", Loop: "build",
		Parked: []rollup.Held{{ID: "80", HeldAt: "2026-11-24T13:20:00Z"}}})
	if other[0].Key == one[0].Key {
		t.Fatalf("key = %q for both #79 and #80, want per-item keys", one[0].Key)
	}
}

// Dismissing hides the occurrence on the next render, and the dismissal
// survives a dashboard restart: reopening the same history still hides it.
func TestDismissHidesOccurrenceAcrossRestart(t *testing.T) {
	pinAlertClock(t)
	pinDismissEngine(t)
	dir := t.TempDir()
	regDir := t.TempDir()
	t.Setenv("JIG_REGISTRY_DIR", regDir)
	root := t.TempDir()
	reg := map[string]any{"entries": map[string]any{root: map[string]any{"repo_name": "o/a", "pid": 0}}}
	data, _ := json.Marshal(reg)
	if err := os.WriteFile(filepath.Join(regDir, "registry.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	mkapp := func(st *store.Store) *app {
		a := &app{sizes: newRepoSizes(), stateDir: t.TempDir(), store: st,
			source: stubSource{fleet: rollup.Fleet{Loops: []rollup.Loop{parkedLoop(
				rollup.Held{ID: "79", Reason: "agent_blocked", HeldAt: "2026-11-24T13:20:00Z"})}}}}
		a.sup = &fleetSupervisor{app: a}
		return a
	}
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := mkapp(st)
	before := shownKeys(t, a)
	if len(before) != 1 || !strings.Contains(before[0], "parked|o/a/build#79@2026-11-24T13:20:00Z") {
		t.Fatalf("shown = %v, want the parked alert with its engine occurrence", before)
	}
	rec := dismissPost(t, a, "/alerts/dismiss",
		"key=parked%7Co%2Fa%2Fbuild%2379&occurrence=2026-11-24T13%3A20%3A00Z")
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("dismiss = %d (%s), want 303", rec.Code, rec.Body.String())
	}
	if got := shownKeys(t, a); len(got) != 0 {
		t.Fatalf("shown after dismiss = %v, want none", got)
	}
	st.Close()
	st2, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if got := shownKeys(t, mkapp(st2)); len(got) != 0 {
		t.Fatalf("shown after restart = %v, want the dismissal to survive", got)
	}
}

// The park/dismiss/re-park sequence: occurrence 1 stays hidden while
// occurrence 2 of the same kind and item is shown.
func TestParkDismissReparkShowsNewOccurrence(t *testing.T) {
	a := dismissRig(t, []rollup.Loop{parkedLoop(
		rollup.Held{ID: "79", Reason: "agent_blocked", HeldAt: "2026-11-24T13:20:00Z"})})
	key := "parked%7Co%2Fa%2Fbuild%2379"
	if rec := dismissPost(t, a, "/alerts/dismiss", "key="+key+"&occurrence=2026-11-24T13%3A20%3A00Z"); rec.Code != http.StatusSeeOther {
		t.Fatalf("dismiss = %d, want 303", rec.Code)
	}
	// The item goes round the loop and is parked again: a new occurrence.
	a.source = stubSource{fleet: rollup.Fleet{Loops: []rollup.Loop{parkedLoop(
		rollup.Held{ID: "79", Reason: "agent_blocked", HeldAt: "2026-11-26T13:20:00Z"})}}}
	got := shownKeys(t, a)
	if len(got) != 1 || got[0] != "parked|o/a/build#79@2026-11-26T13:20:00Z" {
		t.Fatalf("shown = %v, want the new occurrence shown", got)
	}
}

// Dismissing one item at one time hides neither the same item at another
// time nor another held item.
func TestDismissDoesNotHideOtherItemsOrTimes(t *testing.T) {
	a := dismissRig(t, []rollup.Loop{parkedLoop(
		rollup.Held{ID: "79", Reason: "agent_blocked", HeldAt: "2026-11-24T13:20:00Z"},
		rollup.Held{ID: "80", Reason: "agent_blocked", HeldAt: "2026-11-24T13:20:00Z"})})
	if rec := dismissPost(t, a, "/alerts/dismiss",
		"key=parked%7Co%2Fa%2Fbuild%2379&occurrence=2026-11-24T13%3A20%3A00Z"); rec.Code != http.StatusSeeOther {
		t.Fatalf("dismiss = %d, want 303", rec.Code)
	}
	got := shownKeys(t, a)
	if len(got) != 1 || got[0] != "parked|o/a/build#80@2026-11-24T13:20:00Z" {
		t.Fatalf("shown = %v, want only #80 still shown", got)
	}
}

// A warning that clears for one observer pass and returns is a new
// occurrence: the earlier dismissal does not hide it.
func TestClearAndReturnShowsAgain(t *testing.T) {
	a := dismissRig(t, nil)
	key, kind := "disk|", "Disk"
	sight := func() []store.AlertSighting {
		return []store.AlertSighting{{Key: key, Kind: kind, Message: "Disk use is 91%"}}
	}
	st := a.store
	if err := st.ObserveAlerts(mustTime(t, "2026-11-25T10:00:00Z"), sight()); err != nil {
		t.Fatal(err)
	}
	open, err := st.OpenAlerts()
	if err != nil || len(open) != 1 {
		t.Fatalf("open = %+v, %v, want the disk sighting", open, err)
	}
	occ := open[0].Occurrence
	if err := st.DismissAlert(key, occ, "dashboard", mustTime(t, "2026-11-25T11:00:00Z")); err != nil {
		t.Fatal(err)
	}
	if shown, _ := a.applyDismissals([]alert{{Sev: "warn", Kind: kind, Msg: "Disk use is 91%", Key: key}}); len(shown) != 0 {
		t.Fatalf("shown = %+v, want the dismissed occurrence hidden", shown)
	}
	// The warning clears for a pass, then returns.
	if err := st.ObserveAlerts(mustTime(t, "2026-11-25T12:00:00Z"), nil); err != nil {
		t.Fatal(err)
	}
	if err := st.ObserveAlerts(mustTime(t, "2026-11-25T13:00:00Z"), sight()); err != nil {
		t.Fatal(err)
	}
	shown, _ := a.applyDismissals([]alert{{Sev: "warn", Kind: kind, Msg: "Disk use is 91%", Key: key}})
	if len(shown) != 1 || shown[0].Occurrence == occ {
		t.Fatalf("shown = %+v, want the returned warning as a new occurrence", shown)
	}
}

// A dismissed occurrence is listed with its dismissal time and restored
// with the undo control; after a restore the alert is shown again.
func TestRestoreShowsAlertAgain(t *testing.T) {
	a := dismissRig(t, []rollup.Loop{parkedLoop(
		rollup.Held{ID: "79", Reason: "agent_blocked", HeldAt: "2026-11-24T13:20:00Z"})})
	key := "parked%7Co%2Fa%2Fbuild%2379"
	occ := "occurrence=2026-11-24T13%3A20%3A00Z"
	dismissPost(t, a, "/alerts/dismiss", "key="+key+"&"+occ)
	d := a.data("", "")
	if _, dismissed := a.opsAlerts(d, a.opsProjects(d)); len(dismissed) != 1 ||
		!strings.Contains(dismissed[0].DismissedAt, "2026") {
		t.Fatalf("dismissed = %+v, want the occurrence with its dismissal time", dismissed)
	}
	if rec := dismissPost(t, a, "/alerts/restore", "key="+key+"&"+occ); rec.Code != http.StatusSeeOther {
		t.Fatalf("restore = %d (%s), want 303", rec.Code, rec.Body.String())
	}
	if got := shownKeys(t, a); len(got) != 1 {
		t.Fatalf("shown after restore = %v, want the alert back", got)
	}
}

// A dismissal for an occurrence the dashboard is not computing hides
// nothing: a stale tab cannot pre-hide a future occurrence.
func TestDismissUnknownPairRefused(t *testing.T) {
	a := dismissRig(t, []rollup.Loop{parkedLoop(
		rollup.Held{ID: "79", Reason: "agent_blocked", HeldAt: "2026-11-24T13:20:00Z"})})
	before := shownKeys(t, a)
	for _, body := range []string{
		"key=parked%7Co%2Fa%2Fbuild%2380&occurrence=2026-11-24T13%3A20%3A00Z",
		"key=parked%7Co%2Fa%2Fbuild%2379&occurrence=2026-11-26T13%3A20%3A00Z",
		"key=disk%7C&occurrence=1999-01-01T00%3A00%3A00Z",
	} {
		if rec := dismissPost(t, a, "/alerts/dismiss", body); rec.Code != http.StatusNotFound {
			t.Fatalf("dismiss %s = %d, want 404", body, rec.Code)
		}
	}
	if got := shownKeys(t, a); strings.Join(got, ",") != strings.Join(before, ",") {
		t.Fatalf("shown = %v, want the refused dismissals to hide nothing", got)
	}
}

// Dismissing and restoring change no loop behaviour: the loop database
// is byte-identical before and after.
func TestDismissLeavesLoopDatabaseAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "loop.db")
	writeTestDB(t, path)
	db := openLoopDB(t, path)
	for _, s := range []string{
		`CREATE TABLE schema_migrations (version INTEGER)`,
		`INSERT INTO schema_migrations VALUES (38)`,
		`CREATE TABLE budget_hold_notices (issue_id TEXT, reason TEXT, noticed_at TEXT)`,
		`CREATE TABLE parked_issues (issue_id TEXT, reason TEXT, parked_at TEXT)`,
		`INSERT INTO parked_issues VALUES ('79', 'agent_blocked', '2026-11-24T13:20:00Z')`,
	} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	digest := func() [32]byte {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return sha256.Sum256(raw)
	}
	l := rollup.Reader{}.Loop("o/a", "build", path, true, nil, true)
	a := dismissRig(t, []rollup.Loop{l})
	want := digest()
	key := "parked%7Co%2Fa%2Fbuild%2379"
	occ := "occurrence=2026-11-24T13%3A20%3A00Z"
	if rec := dismissPost(t, a, "/alerts/dismiss", "key="+key+"&"+occ); rec.Code != http.StatusSeeOther {
		t.Fatalf("dismiss = %d (%s), want 303", rec.Code, rec.Body.String())
	}
	if rec := dismissPost(t, a, "/alerts/restore", "key="+key+"&"+occ); rec.Code != http.StatusSeeOther {
		t.Fatalf("restore = %d (%s), want 303", rec.Code, rec.Body.String())
	}
	if got := digest(); got != want {
		t.Fatalf("loop database changed by dismiss+restore")
	}
}

// Without the history store a dismissal fails with an error status, the
// alerts stay shown, and the dashboard keeps serving.
func TestDismissWithoutStoreFails(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a := &app{sizes: newRepoSizes(), stateDir: t.TempDir()}
	h := a.routes(newHostGuard("127.0.0.1"))
	if rec := serveForm(h, "POST", "/alerts/dismiss", "key=disk%7C&occurrence=x", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("dismiss without store = %d, want 503", rec.Code)
	}
	if rec := serveForm(h, "POST", "/alerts/restore", "key=disk%7C&occurrence=x", ""); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("restore without store = %d, want 503", rec.Code)
	}
	for _, path := range []string{"/", "/live"} {
		if rec := serveForm(h, "GET", path, "", ""); rec.Code != http.StatusOK {
			t.Fatalf("GET %s without store = %d, want 200", path, rec.Code)
		}
	}
}

// The dismiss and restore routes refuse anything but POST with a key and
// an occurrence.
func TestDismissRoutesRefuseBadRequests(t *testing.T) {
	a := dismissRig(t, nil)
	h := a.routes(newHostGuard("127.0.0.1"))
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/alerts/dismiss", ""},
		{"GET", "/alerts/restore", ""},
		{"POST", "/alerts/dismiss", ""},
		{"POST", "/alerts/dismiss", "key=disk%7C"},
		{"POST", "/alerts/restore", "key=disk%7C"},
	} {
		if rec := serveForm(h, c.method, c.path, c.body, ""); rec.Code != http.StatusMethodNotAllowed && rec.Code != http.StatusBadRequest {
			t.Fatalf("%s %s = %d, want 405 or 400", c.method, c.path, rec.Code)
		}
	}
	if rec := serveForm(h, "POST", "/alerts/restore", "key=disk%7C&occurrence=x", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("restore of nothing = %d, want 404", rec.Code)
	}
}

// The sighting pass records what the dashboard computes without waiting
// for a page view, and never touches a dismissal.
func TestObserverRecordsSightings(t *testing.T) {
	a := dismissRig(t, []rollup.Loop{parkedLoop(
		rollup.Held{ID: "79", Reason: "agent_blocked", HeldAt: "2026-11-24T13:20:00Z"})})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.observeAlerts(ctx)
	open, err := a.store.OpenAlerts()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range open {
		if r.Key == "parked|o/a/build#79" && r.Occurrence == "2026-11-24T13:20:00Z" {
			found = true
		}
	}
	if !found {
		t.Fatalf("open = %+v, want the parked sighting with its engine occurrence", open)
	}
	// No store, no sightings: the pass is a no-op, not a crash.
	(&alertObserver{}).Once()
}

// The Operations page offers two submitting controls: the dismiss form
// on each shown alert and the undo form on each dismissed one.
func TestOperationsPageOffersOnlyDismissAndRestore(t *testing.T) {
	var buf bytes.Buffer
	d := pageData{Ops: opsView{
		Alerts:    []alert{{Sev: "warn", Kind: "Disk", Msg: "Disk use is 91%", Key: "disk|", Occurrence: "2026-11-25T10:00:00Z"}},
		Dismissed: []dismissedAlert{{Key: "disk|", Occurrence: "2026-11-24T10:00:00Z", Kind: "Disk", Msg: "Disk use is 90%", DismissedAt: "2026-11-25T11:00:00Z"}},
	}}
	for _, name := range []string{"live", "page"} {
		buf.Reset()
		if err := page.ExecuteTemplate(&buf, name, d); err != nil {
			t.Fatalf("render %s: %v", name, err)
		}
		body := strings.ToLower(buf.String())
		if n := strings.Count(body, `method="post"`); n != 2 {
			t.Fatalf("%s has %d post forms, want the dismiss and undo controls", name, n)
		}
		for _, want := range []string{`action="/alerts/dismiss"`, `action="/alerts/restore"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s lacks %s", name, want)
			}
		}
	}
	// The POST routes are not links: hiding still resolves the pages.
	var h hideView
	for _, href := range []string{"/", "/runs", "/settings"} {
		if h.HidesLink(href) {
			t.Fatalf("HidesLink(%s) = true, want the pages to keep resolving", href)
		}
	}
}
