# Tasks: Refused credential blocks the agent (#99)

## Phase 1 — Setup and failing tests

- [x] T001 [P] [AC-1] internal/machine/unusable_test.go — add failing rows: `credential_unverified` line and "virtual key is required" line both expect `IsUnusable` true.
- [x] T002 [P] [AC-2] internal/machine/unusable_test.go — add failing rows: limit-wrapped credential line and crash/transient-named credential lines expect `IsUnusable` false.
- [x] T003 [P] [AC-3] cmd/jig/agentexec_test.go — add failing test: second dispatch to the agent marked unusable by a refused-credential first run is refused without running the child.

## Phase 2 — Implementation

- [x] T004 [AC-4] internal/machine/classify.go — export the refused-credential pattern as one shared definition; keep `Classify` behaviour unchanged.
- [x] T005 [AC-1, AC-2] internal/machine/unusable.go — `IsUnusable` checks the shared pattern with `Classify` precedence (limit → false, existing auth wording → true, crash/transient → false, shared credential → true).
- [x] T006 [AC-4] internal/machine/classify_test.go — pin agreement between `Classify` and `IsUnusable` on the shared-wording cases.

## Phase 3 — Polish

- [x] T007 [AC-5] repo quality gate — run `gofmt -l cmd internal` (expect empty), `go vet ./...`, `go test ./...` (~70s); fix what fails.
- [x] T008 [polish] smoke test — `go build ./...` and run the built CLI `--help` as the smallest real run of the artifact.
