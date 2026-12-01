package store

// Streak is an issue whose latest attempts all failed. StreakStart is
// the start of the current consecutive run (the oldest failure's
// started_at): a dismissal holds while the same streak keeps failing, and
// a new streak after a success alerts again.
type Streak struct {
	Project, Workflow, IssueID, Identifier string
	Count                                  int
	LastError                              string
	StreakStart                            string
}

// FailureStreaks lists issues whose most recent attempts, among runs
// started since the given timestamp, are at least atLeast consecutive
// failures. A later success or cancellation ends a streak. The start of a
// streak that reaches the window edge is walked back past the window, so
// the identity stays stable for the life of the streak.
func (s *Store) FailureStreaks(atLeast int, since string) ([]Streak, error) {
	rows, err := s.db.Query(`SELECT project, workflow, issue_id, display_identifier, status, started_at, error
		FROM runs_cache WHERE started_at >= ?
		ORDER BY project, workflow, issue_id, started_at DESC, run_id DESC`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Streak
	openEnded := []bool{}
	var cur Streak
	terminated := false
	counting := false
	flush := func() {
		if cur.Count >= atLeast {
			out = append(out, cur)
			openEnded = append(openEnded, counting && !terminated)
		}
	}
	for rows.Next() {
		var project, workflow, issue, ident, status, started, errText string
		if err := rows.Scan(&project, &workflow, &issue, &ident, &status, &started, &errText); err != nil {
			return nil, err
		}
		if cur.Project != project || cur.Workflow != workflow || cur.IssueID != issue {
			if cur.Project != "" || cur.Count > 0 {
				flush()
			}
			cur = Streak{Project: project, Workflow: workflow, IssueID: issue, Identifier: ident, LastError: errText}
			counting = true
			terminated = false
		}
		if counting && status == "failed" {
			cur.Count++
			cur.StreakStart = started
		} else {
			counting = false
			terminated = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cur.Project != "" || cur.Count > 0 {
		flush()
	}
	for i, streak := range out {
		if !openEnded[i] {
			continue
		}
		older, err := s.db.Query(`SELECT status, started_at FROM runs_cache
			WHERE project = ? AND workflow = ? AND issue_id = ? AND started_at < ?
			ORDER BY started_at DESC, run_id DESC`,
			streak.Project, streak.Workflow, streak.IssueID, since)
		if err != nil {
			return nil, err
		}
		for older.Next() {
			var status, started string
			if err := older.Scan(&status, &started); err != nil {
				older.Close()
				return nil, err
			}
			if status != "failed" {
				break
			}
			out[i].Count++
			out[i].StreakStart = started
		}
		err = older.Err()
		older.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
