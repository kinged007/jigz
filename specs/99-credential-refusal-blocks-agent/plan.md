# Plan: Refused credential blocks the agent (#99)

Spec: `specs/99-credential-refusal-blocks-agent/spec.md` (Status: Clarified; no spec open points, no blocking questions).

## Approach

Mirror the `Classify` precedence inside `IsUnusable` and share one refused-credential pattern between them.

Today `Classify` (`internal/machine/classify.go`) recognises the engine's session-start
credential-check failure (`builtinCredentialUnverified`: `credential_unverified`,
`could not confirm its credential`, `credential (was )?refused or could not be confirmed`)
as `FailureAuth`, but `IsUnusable` (`internal/machine/unusable.go`) only checks
`BuiltinUnusable`, which lacks that wording. So `cmd/jig/agentexec.go` never calls
`MarkUnusable` for it and the loop dispatches every queued item to the broken agent.

Design, mirroring `Classify` exactly for the auth-relevant subset:

1. Export the existing pattern once (e.g. `CredentialUnverified` in `classify.go`;
   `unusable.go` uses it instead of its own copy). No new wording is invented; the
   "virtual key is required" cause needs no separate entry because the
   `credential_unverified` carrier already matches.
2. In `IsUnusable`, keep the current order and insert the credential check where
   `Classify` has it — after crash/transient:
   limit → false; `BuiltinUnusable` match → true (auth wording keeps winning over
   crash/transient, as in `Classify`); crash/transient match → false; shared
   credential match → true; else false.
3. No dispatch change: `runAgentTarget` (`cmd/jig/agentexec.go`) already refuses a
   marked agent and `gate.go` already skips unusable entries, so AC-3 is covered by
   making the first failure mark correctly.

Why this shape: the ordering is the whole bug fix (AC-2), and sharing one compiled
pattern (AC-4) makes re-drift impossible without touching two files. Alternatives
rejected: duplicating the wording into `BuiltinUnusable` (re-drifts); putting the
credential check before crash/transient (contradicts `Classify` precedence);
changing claim-blocking in `gate.go` (explicitly out of scope, tracked under specs/73).

## Files to change

- `internal/machine/classify.go` — export the refused-credential pattern (one shared
  definition); `Classify` logic unchanged.
- `internal/machine/unusable.go` — `IsUnusable` uses the shared pattern with
  `Classify` precedence (limit first, then existing auth wording, then
  crash/transient guard, then credential wording).
- `internal/machine/unusable_test.go` — new cases: `credential_unverified` and
  "virtual key is required" lines → true; limit-wrapped credential → false;
  crash/transient-named credential output → false.
- `internal/machine/classify_test.go` — pin that `Classify` and `IsUnusable` agree
  on the shared-wording cases (or assert both reference the same pattern).
- `cmd/jig/agentexec_test.go` — extend the existing `execUnusableAgent` coverage:
  refused-credential script marks the agent unusable on first run; a second
  dispatch to the same agent is refused without running the child.

## Data and contract changes

None. No public API, schema, persisted state format, config key, or dependency
changes. The state-file reason text for this failure is new observable content
(the CLI line), but the `unusable: ` prefix format and clear path are unchanged.

## Test plan

Tests first, per AC (all exist as files/helpers today):

- AC-1: `internal/machine/unusable_test.go` — table rows for a
  `credential_unverified` line and a "virtual key is required" line (both true),
  plus `cmd/jig/agentexec_test.go` — refused-credential script via
  `execUnusableAgent` marks entry unusable after one run.
- AC-2: `internal/machine/unusable_test.go` — limit-wrapped credential line stays
  false; credential output naming a crash (`panic:`) or transient
  (`connection refused`, `deadline exceeded`) stays false; existing
  `TestAgentExecLimitBeatsCredentialWording` keeps passing.
- AC-3: `cmd/jig/agentexec_test.go` — two sequential dispatches on one agent:
  first fails and marks unusable, second returns the "is unusable" refusal
  without executing the child (dispatch path in `cmd/jig/agentexec.go`
  `runAgentTarget` + `cmd/jig/gate.go` skip).
- AC-4: compile-level sharing — both checks reference the one exported pattern;
  review diff shows a single definition site in `internal/machine/classify.go`.
- AC-5: quality gate from `AGENTS.md` / `Makefile` / CI (`.github/workflows/ci.yml`):
  `gofmt -l cmd internal` empty, `go vet ./...`, `go test ./...` (~70s, no engine
  needed). Acceptance suites (`make acceptance`) not run — docs reserve them for
  engine-adjacent changes and this change needs no engine binary.
- Smoke test: `go build ./...` then the built CLI's `--help` (smallest real run
  of the artifact).

## Risks

- Over-blocking: adding credential wording to the unusable path could block a
  healthy agent if the pattern is too broad. Mitigated by reusing the exact
  pattern `Classify` already parks on, keeping limit-first precedence, and the
  crash/transient guard; no new wording added.
- Under-blocking a variant: a refused-credential line that matches neither the
  shared pattern nor `BuiltinUnusable` still parks without blocking. Acceptable:
  AC-1 names the two wordings and the catalog grows from recorded engine logs.
- `internal/store/outcome.go` has its own narrower `credential` display pattern
  (`credential_unverified|could not confirm its credential`) used only for
  dashboard outcome labels. Out of scope: it does not decide parking or blocking;
  unifying it is not needed for AC-4 (per-item `Classify` vs `IsUnusable`).
  Flagged so the implementer does not silently expand scope.

## Rollback

Revert the `unusable.go` hunk only: `IsUnusable` returns to ignoring the shared
pattern and behaviour returns to today (items park one-by-one without blocking).
Single-commit change; no migration, no state-format change, existing
`ClearUnusable` releases any blocks already recorded.
