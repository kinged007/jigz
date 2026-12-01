package main

import (
	"net/http"
	"time"

	"github.com/kinged007/jigz/internal/store"
)

// alertDismiss is the dashboard's dismiss action: it hides the alert
// occurrence shown, never a later occurrence of the same problem. Like
// the run restart, it is a POST-only route guarded by the host and
// origin checks, and it records an audit entry. A dismissal for an
// occurrence the dashboard does not currently compute is refused, so a
// stale page cannot pre-hide a future occurrence.
func (a *app) alertDismiss(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	key, occ := r.FormValue("key"), r.FormValue("occurrence")
	if key == "" || occ == "" {
		http.Error(w, "a dismissal names a key and an occurrence", http.StatusBadRequest)
		return
	}
	st := a.store
	if st == nil {
		http.Error(w, "run history is unavailable", http.StatusServiceUnavailable)
		return
	}
	sight, ok := a.computedSighting(key, occ)
	if !ok {
		http.Error(w, "no such alert", http.StatusNotFound)
		return
	}
	actor := restartDashboardActor(r)
	if err := st.DismissAlert(key, occ, actor, time.Now()); err != nil {
		http.Error(w, "dismissal failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	a.auditAs(actor, "dismiss", sight.Project, key, occ)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// alertRestore withdraws the dismissal of an occurrence, so the alert is
// shown again while its cause still holds. Restoring an occurrence whose
// cause cleared shows nothing; the withdrawal is still recorded, so the
// restore does not require the occurrence to be currently computed.
func (a *app) alertRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	key, occ := r.FormValue("key"), r.FormValue("occurrence")
	if key == "" || occ == "" {
		http.Error(w, "a restore names a key and an occurrence", http.StatusBadRequest)
		return
	}
	st := a.store
	if st == nil {
		http.Error(w, "run history is unavailable", http.StatusServiceUnavailable)
		return
	}
	ok, err := st.RestoreAlert(key, occ)
	if err != nil {
		http.Error(w, "restore failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	if !ok {
		http.Error(w, "no such dismissal", http.StatusNotFound)
		return
	}
	actor := restartDashboardActor(r)
	a.auditAs(actor, "restore", "", key, occ)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// computedSighting returns the currently computed occurrence for a
// (key, occurrence) pair: engine-identified occurrences come from the
// computation itself, observer-assigned ones from the open store rows.
// It reports false for anything the dashboard is not showing, including
// pairs with no occurrence the store has seen yet.
func (a *app) computedSighting(key, occ string) (store.AlertSighting, bool) {
	if occ == "" {
		return store.AlertSighting{}, false
	}
	st := a.store
	if st == nil {
		return store.AlertSighting{}, false
	}
	open, err := st.OpenAlerts()
	if err != nil {
		return store.AlertSighting{}, false
	}
	seen := make(map[string]string, len(open))
	project := ""
	for _, r := range open {
		seen[r.Key] = r.Occurrence
		if r.Key == key && r.Occurrence == occ {
			project = r.Project
		}
	}
	d := a.data("", "")
	for _, al := range a.sightedAlerts(d, a.opsProjects(d)) {
		if al.Key != key {
			continue
		}
		o := al.Occurrence
		if o == "" {
			o = seen[al.Key]
		}
		if o == occ {
			return store.AlertSighting{Key: key, Kind: al.Kind,
				Project: orText(al.Project, project), Subject: al.Subject,
				Message:    al.Msg,
				Occurrence: occ}, true
		}
	}
	return store.AlertSighting{}, false
}
