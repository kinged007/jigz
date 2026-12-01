# Plan: dismiss a dashboard alert for the occurrence shown (#83)

Spec: `specs/83-dismiss-dashboard-alert/spec.md` (Status: Clarified, no open markers).
Area context: present and used (`dashboard`, `docs`).

## Approach

Keep computing the live alert list on every render exactly as today
(`app.opsAlerts` in `cmd/jig/alerts.go`), and join a new dismissal store
for `(key, occurrence)`: an alert whose pair is dismissed is hidden, every
other alert is shown. Nothing is served from the store, so a new alert
never waits for a background pass.

Identity per kind:

- `Parked issue` / `Budget hold`: one alert per held item (not one line per
  loop), key `parked|`+`<project>/<loop>#<id>`
  (resp. `budget_hold|…`), occurrence = the engine's own timestamp
  (`parked_issues.parked_at`, `budget_hold_notices.noticed_at`). Confirmed
  the engine writes both (`internal/collector/collector_test.go:121`
  inserts `parked_at`; `readHeld` selects `noticed_at` the same way).
  Missing date columns fall back to the observer's `first_seen`.
- `Non-retryable failure`: key `nonretryable|`+`<project>/<workflow>#<id>`,
  occurrence = the park's recorded time (`issue_parks.ts`).
- `Failure streak`: occurrence = start of the current streak (oldest
  consecutive failure's `started_at`, per the owner's answer to
  `q-streak-occurrence`). Extend `store.FailureStreaks` (or a sibling
  query) to return it.
- Everything without a source timestamp (supervisor/state-document,
  schema, disk, enrichment, capability alerts): occurrence = `first_seen`
  of the current continuous run, recorded by a background sighting pass in
  the style of `Enricher.Run` (`internal/collector/enrich.go:91`), started
  beside the collector in `startHistory` (`cmd/jig/history.go:24`). The
  pass records `first_seen`/`last_seen` per key and closes the row when a
  pass no longer computes the alert; a reappearance after a closed row gets
  a new `first_seen`. It must not be driven by page views.

Write path reuses the restart-action conventions (`runRestart` in
`cmd/jig/rundetail.go:146`, routes in `cmd/jig/hide.go` via `routeMux`):
`POST /alerts/dismiss` and `POST /alerts/restore` with key + occurrence as
form fields, same-method pattern style as the restart route (no method
prefix + explicit method check, so `HidesLink` keeps resolving pages),
fronted by the existing `hostGuard` + `sameOrigin` checks
(`cmd/jig/web.go:255-360`). Unknown `(key, occurrence)` pairs are refused
so a stale tab cannot pre-hide a future occurrence. No store open
(`--no-dashboard`, table tests) answers 4xx/5xx and leaves alerts shown.
Dismissal/restore records an `AddAudit` entry (`internal/store/store.go:271`).

Templates (`cmd/jig/templates/live.html`, `alerts` block ~line 42): one
dismiss form per alert, plus a collapsed "Dismissed" area listing
dismissed occurrences with time + undo control. Works without scripting.

## Files to change

- `internal/rollup/rollup.go` — add occurrence timestamp to `Held`;
  `readHeld` selects `parked_at`/`noticed_at` when the columns exist.
- `internal/store/store.go` — append one `alerts` migration at the end of
  `migrations` (never edit a released entry).
- `internal/store/alerts.go` (new) — sighting upsert/close queries,
  dismiss/restore/clear-dismissal queries, dismissed-pair lookup.
- `internal/store/streaks.go` — return the streak-start `started_at`
  alongside each streak.
- `cmd/jig/alerts.go` — compute `(key, occurrence)` per alert kind; filter
  dismissed pairs on render; expose the dismissed list for the template.
- `cmd/jig/alerts_observe.go` (new, or inside `alerts.go`) — sighting pass
  (`first_seen`/`last_seen`/close), started from `startHistory`.
- `cmd/jig/history.go` — start/stop the sighting pass beside the
  collector/enricher/scanner.
- `cmd/jig/alerts_dismiss.go` (new) — dismiss + restore handlers reusing
  restart-action protections and audit.
- `cmd/jig/hide.go` — two entries in `routeTable`, restart-route style.
- `cmd/jig/templates/live.html` — dismiss forms, dismissed area, undo.
- `docs/dashboard.md` — narrow the read-only claim; document dismissal,
  occurrence rule, per-dashboard scope, exposed-binding caveat.
- `docs/concepts.md` — occurrence rule with the park/dismiss/re-park example.
- Tests: extend `cmd/jig/alerts_held_test.go` (occurrence + dismissal
  cases); new `cmd/jig/alerts_dismiss_test.go`; update
  `cmd/jig/readonly_test.go` expectations (dismiss/restore join restart as
  the only write controls).

## Data and contract changes

- New `alerts` table in the dashboard's own `history.db`, one appended
  migration: `PRIMARY KEY (key, occurrence)`, columns `kind`, `project`,
  `subject`, `message`, `first_seen`, `last_seen`, `resolved_at`,
  `dismissed_at`, `dismissed_by` (timestamps RFC 3339, matching
  `tsLayout`). Dismissal history beyond the row itself stays in
  `audit_log` via `AddAudit`. No loop-DB, status-document, or tracker
  writes (read-only asserted by `openRO`, `cmd/jig/dashboard_data.go:12`).
- HTTP: two new POST routes; every other route keeps its method behavior
  (`POST /` stays 405). No new dependencies, config keys, or env vars.

## Test plan

Write tests first, one per AC where behavior exists:

- AC-1/AC-2: handler test — dismiss via POST, re-render hides; reopen
  store (restart) still hidden. (`go test ./cmd/jig -run 'Alert|Dismiss'`
  is the quick loop.)
- AC-3/AC-4: park/dismiss/re-park — occurrence 1 dismissed stays hidden,
  occurrence 2 of same kind+item shown; other item unaffected.
- AC-5: simulated sighting passes — alert cleared for one pass and
  returned shows again.
- AC-6: same hold timestamps across a re-read (loop machinery restart).
- AC-7: dismissed list shows times; restore re-shows while cause holds.
- AC-8: dismiss of a non-computed pair refused, nothing hidden.
- AC-9: loop DB / status / tracker fixtures byte-identical after
  dismiss+restore.
- AC-10: extend `readonly_test.go` — write protections cover
  dismiss/restore; all other routes reject non-read methods; no page posts
  elsewhere.
- AC-11: nil-store app — dismiss fails with error status, page still 200.
- AC-12: docs diff review (no automation; check relative links).
- AC-13: quality gate below.
- Smoke test: `go build ./...`, boot the dashboard on loopback, `GET
  /status` and `GET /live` return 200; dismiss one alert and reload.

Quality gate (from `AGENTS.md`, mirrored by `Makefile`/`make verify` and
CI `.github/workflows/ci.yml`): `gofmt -l cmd internal` empty,
`go vet ./...`, `go test ./...`, `go build ./...`. No acceptance run
needed (not required for this kind of change).

## Risks

- Observer timing flakes in tests — mitigate with a fake clock like
  `Enricher.Now` and direct `Once`-style single-pass calls.
- `readonly_test.go` and `HidesLink` couple to `routeTable`; follow the
  restart-route pattern exactly and update the pinned exceptions.
- Old engine schemas lacking `parked_at`/`noticed_at` — fall back to the
  observer's `first_seen` as the occurrence, the same fallback every other
  sourceless alert uses.
- Template errors surface only when a test renders the page — render
  `livebody`/`live`/`page` in tests as `readonly_test.go` does.

## Rollback

Revert the commits. The `alerts` table is dashboard-local and ignored by
older binaries, so a rolled-back dashboard keeps history-backed content
(metrics, runs, parks) only after migrating forward again; alert
dismissals recorded by the newer binary stay in the table and apply again
on upgrade. No loop, status, or tracker state is ever touched, so nothing
else can need repair.

Skipped: load/stress verification of the sighting pass (single-machine
dashboard, 60 s cadence like the existing collector). Retention: the
observer deletes resolved, never-dismissed rows unseen for 30 days;
dismissed rows are kept so a restore stays possible, and they are one
small row per dismissal. Risk: if the engine's `noticed_at` column name
differs, the budget-hold occurrence falls back to first-seen and must be
corrected in the PR.
