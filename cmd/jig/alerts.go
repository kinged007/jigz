package main

import (
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kinged007/jigz/internal/loopsrc"
	"github.com/kinged007/jigz/internal/rollup"
	"github.com/kinged007/jigz/internal/store"
	"github.com/kinged007/jigz/internal/supervise"
)

const (
	// streakAlertMin is how many failed attempts in a row on one issue
	// raise an alert, counted over the last streakWindowDays.
	streakAlertMin   = 5
	streakWindowDays = 30
	diskAlertPercent = 90
	// dbAlertTTL bounds how often the loop databases and run history are
	// read for alerts, since the page refreshes every few seconds.
	dbAlertTTL = 10 * time.Second
)

// alert is one line of the Alerts list. Sev is err or warn. Key and
// Occurrence are the dismissal identity: the kind plus the subject, and
// the time of the occurrence shown. A dismissal hides only the exact
// pair, never a later occurrence of the same problem. Occurrence is
// empty until the store supplies first_seen for alerts whose sources
// record no time.
type alert struct {
	Sev, Kind, Msg, Href string
	Key, Occurrence      string
	// Project and Subject are the stored identity of the alert for the
	// dismissed list; the key already carries them for matching.
	Project, Subject string
}

// dismissedAlert is one dismissed occurrence for the dismissed area of
// the Operations page.
type dismissedAlert struct {
	Key, Occurrence, Kind, Msg, DismissedAt string
}

// dbAlertCache holds the alerts that need a database read.
type dbAlertCache struct {
	mu  sync.Mutex
	at  time.Time
	out []alert
}

// AlertChip is the chip class of the Alerts count.
func (v opsView) AlertChip() string {
	for _, a := range v.Alerts {
		if a.Sev == "err" {
			return "failed"
		}
	}
	return "warn"
}

// projectAlerts are the alerts one project's supervisor, status document
// and loops give rise to.
func projectAlerts(p opsProject) []alert {
	href := "/projects/" + p.Slug
	var out []alert
	switch p.State {
	case supervise.StateFailed:
		msg := p.Slug + ": " + orText(p.Err, "the supervisor exited unexpectedly")
		if n := len(p.Output); n > 0 {
			msg += " (last output: " + trunc(strings.TrimSpace(p.Output[n-1]), 120) + ")"
		}
		out = append(out, alert{Sev: "err", Kind: "Failed child", Msg: msg, Href: href, Key: "failed_child|" + p.Slug, Project: p.Slug})
	case supervise.StateInvalid:
		msg := p.Slug + ": " + orText(p.Err, "the workflow files did not validate")
		if len(p.Diags.Errors) > 0 {
			msg = p.Slug + ": " + p.Diags.Errors[0]
			if n := len(p.Diags.Errors) - 1; n > 0 {
				msg += fmt.Sprintf(" (and %d more)", n)
			}
		}
		out = append(out, alert{Sev: "err", Kind: "Invalid workflow", Msg: msg, Href: href, Key: "invalid_workflow|" + p.Slug, Project: p.Slug})
	}
	if st := p.Status; st != nil && p.State != supervise.StateFailed {
		switch st.Liveness {
		case loopsrc.Stale:
			out = append(out, alert{Sev: "err", Kind: "Stale supervisor", Msg: fmt.Sprintf("%s: the status document says running but process %d is gone", p.Slug, st.PID), Href: href, Key: "stale_supervisor|" + p.Slug, Project: p.Slug})
		case loopsrc.Exited:
			out = append(out, alert{Sev: "err", Kind: "Supervisor exited", Msg: p.Slug + ": the status document says it exited", Href: href, Key: "supervisor_exited|" + p.Slug, Project: p.Slug})
		}
		for _, w := range st.FailedWorkflows() {
			out = append(out, alert{Sev: "err", Kind: "Failed child", Msg: fmt.Sprintf("%s/%s: exited with code %d%s", p.Slug, w.Name, *w.LastExitCode, restartNote(w)), Href: href, Key: "failed_child|" + p.Slug + "/" + w.Name, Project: p.Slug, Subject: w.Name})
		}
	}
	for _, l := range p.Loops {
		switch {
		case l.L.Schema != nil:
			out = append(out, alert{Sev: "warn", Kind: "Schema", Msg: fmt.Sprintf("%s/%s: %s", p.Slug, l.L.Loop, l.L.Schema), Href: href, Key: "schema|" + p.Slug + "/" + l.L.Loop, Project: p.Slug, Subject: l.L.Loop})
		}
	}
	if p.Status != nil {
		for _, w := range p.Status.Workflows {
			if w.Agent != "" && w.Primary != "" && w.Agent != w.Primary {
				msg := fmt.Sprintf("%s/%s: on fallback agent %s", p.Slug, w.Name, w.Agent)
				if w.FallbackReason != "" {
					msg += " (" + w.FallbackReason + ")"
				}
				out = append(out, alert{Sev: "warn", Kind: "Fallback agent", Msg: msg, Href: href, Key: "fallback_agent|" + p.Slug + "/" + w.Name, Project: p.Slug, Subject: w.Name})
			}
		}
	}
	return out
}

func orText(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// topAlertMax bounds the top Alerts list of the Operations page; the
// rest stays reachable on the project page.
const topAlertMax = 6

// topAlertWindow bounds how old a top-list alert may be. An alert with
// no occurrence is brand new (the observer has not sighted it yet) and
// is kept; a non-empty occurrence that does not parse is dropped so a
// stale alert with an odd timestamp cannot hold a top slot.
const topAlertWindow = 48 * time.Hour

// opsAlertsNow is the clock for the top-list recency filter, stubbed in
// tests that use fixed fixture times.
var opsAlertsNow = time.Now

// opsAlerts collects every alert for the Operations page, errors first,
// hiding the occurrences the dashboard dismissed. The shown list holds
// at most topAlertMax alerts from within topAlertWindow. It also returns
// the dismissed list for the dismissed area of the page.
func (a *app) opsAlerts(d pageData, projects []opsProject) ([]alert, []dismissedAlert) {
	out := a.renderAlerts(d, projects, a.dbAlerts(projects))
	shown, dismissed := a.applyDismissals(out)
	sort.SliceStable(shown, func(i, j int) bool { return shown[i].Sev == "err" && shown[j].Sev != "err" })
	return filterTopAlerts(shown, opsAlertsNow()), dismissed
}

// filterTopAlerts keeps the alerts from within topAlertWindow of now,
// errors-first order preserved, capped at topAlertMax.
func filterTopAlerts(alerts []alert, now time.Time) []alert {
	cutoff := now.Add(-topAlertWindow)
	var out []alert
	for _, al := range alerts {
		if al.Occurrence != "" {
			t, err := time.Parse(time.RFC3339, al.Occurrence)
			if err != nil || t.Before(cutoff) {
				continue
			}
		}
		out = append(out, al)
	}
	if len(out) > topAlertMax {
		out = out[:topAlertMax]
	}
	return out
}

// sightedAlerts computes every alert with its dismissal identity, reading
// the databases fresh instead of through the render cache, for the
// background sighting pass.
func (a *app) sightedAlerts(d pageData, projects []opsProject) []alert {
	return a.renderAlerts(d, projects, a.dbAlertsFresh(projects))
}

// renderAlerts assembles every alert the dashboard currently computes.
// db supplies the database-read part: cached on render, fresh in the
// observer.
func (a *app) renderAlerts(d pageData, projects []opsProject, db []alert) []alert {
	var out []alert
	for _, p := range projects {
		out = append(out, projectAlerts(p)...)
		if a.enricher != nil && a.githubOn() {
			if s := a.enricher.Status(p.Slug); !s.At.IsZero() && !s.OK {
				out = append(out, alert{Sev: "warn", Kind: "GitHub enrichment", Msg: p.Slug + ": " + s.Text(), Href: "/settings", Key: "github_enrichment|" + p.Slug, Project: p.Slug})
			}
		}
	}
	out = append(out, db...)
	out = append(out, a.capabilityAlerts()...)
	if d.Sys.DiskTotal > 0 && d.Sys.DiskUsed*100/d.Sys.DiskTotal > diskAlertPercent {
		out = append(out, alert{Sev: "warn", Kind: "Disk", Msg: "Disk use is " + pct(d.Sys.DiskUsed, d.Sys.DiskTotal) + " of " + gib(d.Sys.DiskTotal), Href: "/settings", Key: "disk|"})
	}
	return out
}

// applyDismissals hides the computed alerts whose (key, occurrence) the
// dashboard dismissed, and fills the observer-assigned occurrences from
// the open rows. Without the store, or when it errors, every alert is
// shown: a dismissal hides an alert, it never hides one by accident.
func (a *app) applyDismissals(all []alert) ([]alert, []dismissedAlert) {
	if a.store == nil {
		return all, nil
	}
	open, err := a.store.OpenAlerts()
	if err != nil {
		return all, nil
	}
	byKey := make(map[string]store.AlertRow, len(open))
	dismissed := make(map[[2]string]bool)
	for _, r := range open {
		byKey[r.Key] = r
		if r.DismissedAt != "" {
			dismissed[[2]string{r.Key, r.Occurrence}] = true
		}
	}
	var shown []alert
	for _, al := range all {
		occ := al.Occurrence
		if occ == "" {
			if r, ok := byKey[al.Key]; ok {
				occ = r.Occurrence
			}
		}
		if occ != "" && dismissed[[2]string{al.Key, occ}] {
			continue
		}
		al.Occurrence = occ
		shown = append(shown, al)
	}
	rows, err := a.store.DismissedAlerts()
	if err != nil {
		return shown, nil
	}
	var out []dismissedAlert
	for _, r := range rows {
		out = append(out, dismissedAlert{Key: r.Key, Occurrence: r.Occurrence, Kind: r.Kind, Msg: r.Message, DismissedAt: r.DismissedAt})
	}
	return shown, out
}

// dbAlerts are the alerts read from the loops' databases and from run
// history. They are cached, since the page asks every few seconds.
func (a *app) dbAlerts(projects []opsProject) []alert {
	c := &a.alertCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < dbAlertTTL {
		return c.out
	}
	c.at, c.out = time.Now(), a.dbAlertsFresh(projects)
	return c.out
}

// dbAlertsFresh reads the database alerts without the render cache, for
// the background sighting pass and the dismiss checks.
func (a *app) dbAlertsFresh(projects []opsProject) []alert {
	var out []alert
	known := map[string]bool{}
	for _, p := range projects {
		known[p.Slug] = true
		for _, l := range p.Loops {
			out = append(out, loopDBAlerts(*l.L)...)
		}
	}
	if a.store != nil {
		since := time.Now().UTC().AddDate(0, 0, -streakWindowDays).Format(tsLayout)
		streaks, err := a.store.FailureStreaks(streakAlertMin, since)
		if err == nil {
			for _, s := range streaks {
				if !known[s.Project] {
					continue
				}
				q := url.Values{"project": {s.Project}, "workflow": {s.Workflow}, "q": {s.Identifier}}
				msg := fmt.Sprintf("%s: %d failed attempts in a row", s.Identifier, s.Count)
				if s.LastError != "" {
					msg += ", last error: " + trunc(s.LastError, 100)
				}
				out = append(out, alert{Sev: "err", Kind: "Failure streak", Msg: msg, Href: "/runs?" + q.Encode(),
					Key: "streak|" + s.Project + "/" + s.Workflow + "#" + s.IssueID, Occurrence: s.StreakStart,
					Project: s.Project, Subject: s.Workflow + "#" + s.IssueID})
			}
		}
		out = append(out, parkAlerts(a.store, known)...)
	}
	return out
}

// loopDBAlerts gives the budget holds and parked issues of one loop, as
// its database lists them.
func loopDBAlerts(l rollup.Loop) []alert {
	return heldAlerts(l, l.BudgetHeld, l.Parked, " (see Held below)")
}

// parkAlerts surfaces the issues Jigz parked after a non-retryable
// failure: one alert per park, naming the failure class and the
// one-line fix, next to the engine's own parked issues above.
func parkAlerts(st *store.Store, known map[string]bool) []alert {
	parks, err := st.ActiveParks()
	if err != nil {
		return nil
	}
	var out []alert
	for _, p := range parks {
		if !known[p.Project] {
			continue
		}
		q := url.Values{"project": {p.Project}, "workflow": {p.Workflow}, "issue": {p.IssueID}}
		msg := fmt.Sprintf("%s/%s#%s [%s]: %s", p.Project, p.Workflow, p.IssueID, p.Class, p.Fix)
		out = append(out, alert{Sev: "err", Kind: "Non-retryable failure", Msg: msg, Href: "/runs?" + q.Encode(),
			Key: "nonretryable|" + p.Project + "/" + p.Workflow + "#" + p.IssueID, Occurrence: p.TS,
			Project: p.Project, Subject: p.Workflow + "#" + p.IssueID})
	}
	return out
}

func heldAlerts(l rollup.Loop, budget, parked []rollup.Held, suffix string) []alert {
	var out []alert
	for _, q := range []struct {
		items              []rollup.Held
		kind, what, anchor string
		keyKind            string
	}{
		{budget, "Budget hold", "held by the budget", "budget", "budget_hold"},
		{parked, "Parked issue", "parked", "parked", "parked"},
	} {
		items := slices.Clone(q.items)
		slices.SortFunc(items, func(a, b rollup.Held) int { return strings.Compare(a.ID, b.ID) })
		for _, h := range items {
			item := h.Label()
			if h.Reason != "" {
				item += " (" + trunc(h.Reason, 80) + ")"
			}
			msg := fmt.Sprintf("%s/%s: %s %s", l.Repo, l.Loop, q.what, item) + suffix
			href := "/projects/" + l.Repo + "#held-" + l.Loop + "-" + q.anchor
			out = append(out, alert{Sev: "warn", Kind: q.kind, Msg: msg, Href: href,
				Key: q.keyKind + "|" + l.Repo + "/" + l.Loop + "#" + h.ID, Occurrence: h.HeldAt,
				Project: l.Repo, Subject: l.Loop + "#" + h.ID})
		}
	}
	return out
}
