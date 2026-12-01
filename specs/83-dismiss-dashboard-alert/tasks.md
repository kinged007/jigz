# Tasks: dismiss a dashboard alert for the occurrence shown (#83)

Phases: Setup and tests first, Implementation, Polish. `[P]` = parallel-safe
(different files, no dependency). Every AC appears in at least one task.

## Setup and tests first

- [x] T001 [AC-6] `internal/rollup/rollup.go` — confirm `parked_at` and
  `noticed_at` column names against engine fixtures/tests before coding.
- [x] T002 [AC-3] `cmd/jig/alerts_held_test.go` — add failing occurrence-identity
  cases: same item held at A vs B are distinct occurrences.
- [x] T003 [P] [AC-10] `cmd/jig/readonly_test.go` — extend pinned expectations:
  dismiss/restore join restart as the only write controls, `POST /` stays 405.
- [x] T004 [P] [AC-11] `cmd/jig/alerts_dismiss_test.go` (new) — failing tests:
  nil-store dismiss fails with error status, alerts shown, page still served.

## Implementation

- [x] T005 [AC-6] `internal/rollup/rollup.go` — add occurrence timestamp to
  `Held`; `readHeld` selects engine timestamps when columns exist.
- [x] T006 [AC-5] [FR-006] `internal/store/streaks.go` — return streak-start
  (`started_at` of oldest consecutive failure) per streak. Cases: a
  dismissal holds while the same streak keeps failing; a new streak after
  a success alerts again.
- [x] T007 [AC-2] `internal/store/store.go` — append `alerts` migration
  `(key, occurrence)` + sighting/dismissal columns, end of `migrations`.
- [x] T008 [P] [AC-2] `internal/store/alerts.go` (new) — sighting
  upsert/close, dismiss/restore/clear, dismissed-pair lookup queries.
- [x] T009 [AC-1] `cmd/jig/alerts.go` — compute `(key, occurrence)` per alert
  kind; split `heldAlerts` to one alert per held item (alert counts and
  `AlertChip` follow); add the `Non-retryable failure` identity row
  (`nonretryable|<project>/<workflow>#<issue_id>`, occurrence from
  `IssuePark.ts`); hide dismissed pairs; expose dismissed list for the template.
- [x] T010 [AC-5] `cmd/jig/history.go` + sighting pass (new
  `cmd/jig/alerts_observe.go` or in `alerts.go`) — background
  `first_seen`/`last_seen`/close pass started beside the collector at the
  collector's `DefaultInterval` (60s).
- [x] T011 [AC-1, AC-8] `cmd/jig/alerts_dismiss.go` (new) + `cmd/jig/hide.go`
  — `POST /alerts/dismiss`, `POST /alerts/restore` reusing restart-action
  protections; refuse unknown pairs; audit each action.
- [x] T012 [AC-1, AC-7] `cmd/jig/templates/live.html` — dismiss form per
  alert; collapsed dismissed area with times + undo control.
- [x] T013 [AC-1, AC-2, AC-3, AC-4, AC-5, AC-6, AC-7, AC-8, AC-9] `cmd/jig/alerts_dismiss_test.go`
  — park/dismiss/re-park, no cross-item/time hiding, clear-and-return,
  restore re-shows, stale-pair refusal, loop fixtures byte-identical.

## Polish

- [x] T014 [P] [AC-12] `docs/dashboard.md` — narrow read-only claim; dismissal,
  occurrence rule, per-dashboard scope, exposed-binding caveat.
- [x] T015 [P] [AC-12] `docs/concepts.md` — occurrence rule with the
  park/dismiss/re-park example.
- [ ] T016 [AC-13] quality gate: `gofmt -l cmd internal`, `go vet ./...`,
  `go test ./...`, `go build ./...`; smoke test (boot dashboard on
  loopback, `GET /status` + `GET /live` 200, dismiss + reload).
