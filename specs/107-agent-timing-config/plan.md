# Plan: agent timing parameters in config.yaml (#107)

Spec: `specs/107-agent-timing-config/spec.md`. Placement decided by owner answer: per work entry only; per-agent keys are a follow-up (out of scope).

## Approach

Add five optional millisecond keys to the work entry (`work.<slug>`), defaulting to today's generated values, and render them into each of the entry's loop documents instead of the hardcoded values in `internal/gen/skeleton.tmpl:53-57`.

Why this shape: it follows the existing timing-adjacent keys (`max_turns`, `max_sessions`, `polling_interval_ms` in `internal/config/work.go`): plain `int` fields on `workFile`/`Work`, carried through `Resolved` in `Resolve()`, read by small helpers in `internal/gen/render.go` (`polling`, `maxTurns`, `maxConcurrent` pattern), and rendered via the `data` struct into `skeleton.tmpl`. No precedence rule is needed (one level only). Unset keys render today's values, so existing configs generate byte-identical documents and no golden churn occurs for unconfigured entries. Validation is positive-integer at config load with the key named in the error, matching `validateHooks`/`validateWorkEntry` style. Unmanaged entries (`managed: false`): keys are accepted and ignored (no document is generated for them). Per-rule overrides are not supported; the entry value applies to all of the entry's loops.

## Files to change

- `internal/config/work.go`: add `TurnTimeoutMS`, `ReadTimeoutMS`, `StallTimeoutMS`, `StopGraceMS`, `MaxRetryBackoffMS` to `Work` and `workFile` (yaml tags `turn_timeout_ms`, `read_timeout_ms`, `stall_timeout_ms`, `stop_grace_ms`, `max_retry_backoff_ms`), copy in `workFile.resolve()`, carry in `Resolved`/`Resolve()`, reject `<= 0` in `validateWorkEntry()` with an error naming the key. The strict-key check in `internal/config/strict.go` accepts them automatically via yaml tags; no change there.
- `internal/gen/render.go`: add the five fields to `data`, add helpers following `polling()`/`maxTurns()` (return entry value when non-zero, else the current defaults), fill them in `Render()`.
- `internal/gen/skeleton.tmpl`: replace the five hardcoded numbers (lines 53-57) with the template variables.
- `internal/config/work_keys_test.go` (extend, following `TestWorkMaxSessionsAndPartials`): load with/without keys, custom values resolve, zero/negative fail naming the key, misspelled key fails as unknown key.
- `internal/gen/optional_keys_test.go` or `internal/gen/gen_test.go` (extend, following `TestPartialsAndMaxSessions`): default render carries today's five values; custom values render verbatim in every split loop; unset renders no extra keys beyond today's behavior (byte-identical).
- `internal/gen/testdata/golden/*`: regenerate with `go test ./internal/gen/ -update` only if output for unconfigured entries changes (expectation: no diff); review any diff.
- `docs/configuration.md`: add five rows to the `work.<slug> keys` table (type, millisecond units, defaults) and one line in the paragraph naming keys that sit next to `budget` (line ~221).

## Data and contract changes

Config-file surface: five new optional ints on `work.<slug>` (`turn_timeout_ms` default 3600000, `read_timeout_ms` default 120000, `stall_timeout_ms` default 300000, `stop_grace_ms` default 5000, `max_retry_backoff_ms` default 120000). Absent/`0` means the default. Negative/zero rejected at load; non-integer rejected at YAML decode (error must name the key; wrap if the raw decode error does not). Very large values pass config load; engine-range rejections surface at engine validation of the generated document (AC-6). No other schema, persisted data, or dependency changes.

## Test plan

Write config tests first, then render tests, per AC:

- AC-1: work entry with all five keys loads with no unknown-key error (`internal/config/work_keys_test.go`).
- AC-2: no timing keys → render carries 3600000/120000/300000/5000/120000, byte-identical to today (gen test + golden diff empty).
- AC-3: custom values on one entry render verbatim in every split loop; re-render without config change is stable.
- AC-4: `0`, negative, non-integer each fail config load naming the key.
- AC-5: misspelled timing-like key (e.g. `stal_timeout_ms`) fails as unknown key.
- AC-6: generated document with custom values passes engine validation (existing contract/profile validation path; no engine binary needed — same mechanism `TestGoldenVariants` uses).
- AC-7: docs rows present (review only).
- Smoke test: `go build ./... && go test ./internal/config/... ./internal/gen/...` (focused checks from `.agents/areas/config.md`); full gate via `make verify` (Makefile) before PR.

## Risks

- Wrong default silently changes stall/retry behavior and budget burn — mitigated by byte-identical default render test plus empty golden diff.
- Non-integer YAML decode error may not name the key without wrapping — handle in `resolve()`/load path and cover with a test.
- Golden churn if the template change alters whitespace for unconfigured entries — mitigated by keeping the same layout, only substituting values.

## Rollback

Revert the commit and re-run `go test ./internal/gen/ -update` to restore goldens; configs that set the new keys will fail load with unknown-key errors (strict check), which is the pre-change behavior. Safe because no persisted data changes.
