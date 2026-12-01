package store

import "time"

// AlertRetention is how long a resolved, never-dismissed occurrence is
// kept. Dismissed rows are kept, so a restore stays possible; they are
// one small row per dismissal.
const AlertRetention = 30 * 24 * time.Hour

// AlertSighting is one alert the dashboard currently computes.
// Occurrence is the engine-recorded identity of the occurrence shown,
// empty when the observer assigns the run's first sighting instead.
type AlertSighting struct {
	Key, Kind, Project, Subject, Message string
	Occurrence                           string
}

// AlertRow is one stored alert occurrence. ResolvedAt, DismissedAt and
// DismissedBy are empty when unset.
type AlertRow struct {
	Key, Occurrence, Kind, Project, Subject, Message string
	FirstSeen, LastSeen, ResolvedAt, DismissedAt     string
	DismissedBy                                      string
}

func scanAlertRow(rows interface {
	Scan(...any) error
}, r *AlertRow) error {
	return rows.Scan(&r.Key, &r.Occurrence, &r.Kind, &r.Project, &r.Subject,
		&r.Message, &r.FirstSeen, &r.LastSeen, &r.ResolvedAt, &r.DismissedAt, &r.DismissedBy)
}

const alertColumns = `key, occurrence, kind, project, subject, message,
	first_seen, last_seen, resolved_at, dismissed_at, dismissed_by`

// ObserveAlerts records one background pass: sighted occurrences are
// opened or refreshed, occurrences the pass no longer sees are closed, and
// resolved occurrences nobody dismissed age out. A dismissal is never
// touched: a re-sighted occurrence keeps its dismissed_at, and a
// reappearance after a close gets a new occurrence (and so a new row) for
// observer-assigned identities.
func (s *Store) ObserveAlerts(now time.Time, sightings []AlertSighting) error {
	stamp := now.UTC().Format(time.RFC3339)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	pairs := make([][2]string, 0, len(sightings))
	for _, sight := range sightings {
		occ := sight.Occurrence
		if occ == "" {
			if err := tx.QueryRow(`SELECT occurrence FROM alerts
				WHERE key = ? AND resolved_at = ''`, sight.Key).Scan(&occ); err != nil {
				occ = stamp
			}
		}
		pairs = append(pairs, [2]string{sight.Key, occ})
		if _, err := tx.Exec(`INSERT INTO alerts
			(key, occurrence, kind, project, subject, message, first_seen, last_seen)
			VALUES (?,?,?,?,?,?,?,?)
			ON CONFLICT (key, occurrence) DO UPDATE SET
			kind = excluded.kind, project = excluded.project,
			subject = excluded.subject, message = excluded.message,
			last_seen = excluded.last_seen, resolved_at = ''`,
			sight.Key, occ, sight.Kind, sight.Project, sight.Subject,
			sight.Message, stamp, stamp); err != nil {
			return err
		}
	}
	seen := make([]any, 0, 2*len(pairs))
	place := ""
	for i, p := range pairs {
		if i > 0 {
			place += ","
		}
		place += "(?,?)"
		seen = append(seen, p[0], p[1])
	}
	closeQ := `UPDATE alerts SET resolved_at = ? WHERE resolved_at = ''`
	if len(seen) > 0 {
		closeQ += ` AND (key, occurrence) NOT IN (` + place + `)`
	}
	if _, err := tx.Exec(closeQ, append([]any{stamp}, seen...)...); err != nil {
		return err
	}
	cutoff := now.Add(-AlertRetention).UTC().Format(time.RFC3339)
	if _, err := tx.Exec(`DELETE FROM alerts
		WHERE resolved_at <> '' AND dismissed_at = '' AND resolved_at < ?`, cutoff); err != nil {
		return err
	}
	return tx.Commit()
}

// DismissAlert hides the occurrence shown: it records the dismissal next
// to the occurrence, creating the row when the observer has not seen it
// yet (engine-identified occurrences exist before the first pass).
// Dismissing twice is idempotent.
func (s *Store) DismissAlert(key, occurrence, by string, at time.Time) error {
	stamp := at.UTC().Format(time.RFC3339)
	_, err := s.db.Exec(`INSERT INTO alerts (key, occurrence, first_seen, last_seen, dismissed_at, dismissed_by)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT (key, occurrence) DO UPDATE SET
		dismissed_at = excluded.dismissed_at, dismissed_by = excluded.dismissed_by,
		last_seen = excluded.last_seen`,
		key, occurrence, stamp, stamp, stamp, by)
	return err
}

// RestoreAlert withdraws the dismissal of an occurrence, so the alert is
// shown again while its cause still holds. Restoring an occurrence whose
// cause cleared shows nothing; the withdrawal is still recorded.
func (s *Store) RestoreAlert(key, occurrence string) (bool, error) {
	res, err := s.db.Exec(`UPDATE alerts SET dismissed_at = '', dismissed_by = ''
		WHERE key = ? AND occurrence = ? AND dismissed_at <> ''`, key, occurrence)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// OpenAlerts lists the occurrences of the current continuous runs,
// dismissed or not, for the render join.
func (s *Store) OpenAlerts() ([]AlertRow, error) {
	rows, err := s.db.Query(`SELECT ` + alertColumns + ` FROM alerts
		WHERE resolved_at = '' ORDER BY key, occurrence`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AlertRow
	for rows.Next() {
		var r AlertRow
		if err := scanAlertRow(rows, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// dismissedAlertLimit bounds the dismissed area of the Operations page.
// Dismissed rows are never pruned, so the query needs its own bound.
const dismissedAlertLimit = 200

// DismissedAlerts lists the most recently dismissed occurrences, newest
// first, for the dismissed area of the Operations page.
func (s *Store) DismissedAlerts() ([]AlertRow, error) {
	rows, err := s.db.Query(`SELECT `+alertColumns+` FROM alerts
		WHERE dismissed_at <> '' ORDER BY dismissed_at DESC LIMIT ?`, dismissedAlertLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AlertRow
	for rows.Next() {
		var r AlertRow
		if err := scanAlertRow(rows, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
