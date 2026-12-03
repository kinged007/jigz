# Checklist: Refused credential blocks the agent (#99)

- [x] CHK001 Is AC-1 measurable? Yes: named wordings (`credential_unverified`, "virtual key is required") must make `IsUnusable` true and mark the entry after one failure.
- [x] CHK002 Is AC-2 measurable? Yes: limit-wrapped credential stays a limit; crash/transient-named wording is not marked unusable — both are false-cases in `unusable_test.go`.
- [x] CHK003 Is AC-3 measurable? Yes: two queued items, first fails and blocks, second is not dispatched — asserted in `agentexec_test.go`.
- [x] CHK004 Is AC-4 measurable? Yes: one definition site in `internal/machine/classify.go` referenced by both checks; a diff review can verify it.
- [x] CHK005 Is AC-5 measurable? Yes: exact commands from AGENTS.md/Makefile/CI (`gofmt -l cmd internal`, `go vet ./...`, `go test ./...`).
- [x] CHK006 Does every FR have a task? FR-001 → T001/T003/T005; FR-002/FR-003 → T002/T005; FR-004 → T004/T006; FR-005 → T007.
- [x] CHK007 Does every task name an AC or polish purpose? Yes: T001–T006 name AC-1..AC-4, T007 names AC-5, T008 is the smoke test.
- [x] CHK008 Are all named files/functions confirmed? Yes: via `grep`/`cat` — `internal/machine/classify.go`, `unusable.go`, `classify_test.go`, `unusable_test.go`, `cmd/jig/agentexec.go` (`runAgentTarget`, `IsUnusable`/`MarkUnusable` call sites), `cmd/jig/agentexec_test.go` (`execUnusableAgent`, `TestAgentExecLimitBeatsCredentialWording`), `cmd/jig/gate.go` (unusable skip).
- [x] CHK009 Does the plan change only what the ACs need? Yes: no `gate.go` dispatch change, no `outcome.go` change, no config/schema/state change; out-of-scope items listed.
- [x] CHK010 Does the plan keep `Classify` precedence intact? Yes: order limit → auth wording → crash/transient → credential wording is specified in plan.md and tested by T002/T006.
