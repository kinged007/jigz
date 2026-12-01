package main

import (
	"context"
	"log"
	"time"

	"github.com/kinged007/jigz/internal/collector"
	"github.com/kinged007/jigz/internal/store"
)

// alertObserver records when the dashboard first and last sees each
// alert: the first sighting of the current continuous run is the
// occurrence identity for alerts whose sources record no time. The pass
// never depends on page views, so a page nobody has open does not delay
// first_seen. Dismissals are never touched: a re-sighted occurrence
// keeps its dismissal, and a reappearance after a closed run gets a new
// occurrence. Fill the exported fields before calling Run or Once.
type alertObserver struct {
	Store *store.Store
	// Sightings computes the alerts the dashboard currently shows.
	Sightings func() []store.AlertSighting
	// Interval is the time between passes, DefaultInterval when zero.
	Interval time.Duration
	Now      func() time.Time
}

func (o *alertObserver) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Run records passes until ctx is cancelled.
func (o *alertObserver) Run(ctx context.Context) {
	interval := o.Interval
	if interval <= 0 {
		interval = collector.DefaultInterval
	}
	o.Once()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			o.Once()
		}
	}
}

// Once records one pass.
func (o *alertObserver) Once() {
	if o.Store == nil || o.Sightings == nil {
		return
	}
	if err := o.Store.ObserveAlerts(o.now(), o.Sightings()); err != nil {
		log.Printf("alerts: observe: %v", err)
	}
}

// currentSightings computes the alerts the dashboard currently shows,
// with their dismissal identities, for the sighting pass.
func (a *app) currentSightings() []store.AlertSighting {
	if a.store == nil {
		return nil
	}
	d := a.data("", "")
	var out []store.AlertSighting
	for _, al := range a.sightedAlerts(d, a.opsProjects(d)) {
		out = append(out, store.AlertSighting{Key: al.Key, Kind: al.Kind,
			Project: al.Project, Subject: al.Subject, Message: al.Msg,
			Occurrence: al.Occurrence})
	}
	return out
}

// observeAlerts records alert sightings until ctx is cancelled.
func (a *app) observeAlerts(ctx context.Context) {
	(&alertObserver{Store: a.store, Sightings: a.currentSightings}).Run(ctx)
}
