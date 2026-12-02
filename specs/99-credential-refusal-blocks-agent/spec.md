# Feature Specification: Refused credential blocks the agent

**Issue**: #99  **Status**: Clarified  **Areas**: area:config, area:supervisor

## User Scenarios and Testing

### User Story 1 - One bad credential blocks the agent once (Priority: P1)
An operator whose agent credential is refused (the engine reports the session-start credential check failed, e.g. the wording carrying `credential_unverified` or "virtual key is required") has several items queued on that agent. The first item fails, the agent is blocked, and the remaining queued items are not sent to the blocked agent, so recovery costs one fix of the credential instead of one manual restart per queued item.
**Independent test**: Configure two queued items on one agent whose credential is refused; run the first; assert the agent entry is marked unusable and the second item is not dispatched to that agent.
**Acceptance scenarios**:
1. Given one agent with a refused credential and two queued items, When the first item runs and fails with refused-credential output, Then the agent entry is marked unusable after that first failure.
2. Given the agent entry is marked unusable from a refused credential, When the next queued item is scheduled, Then that item is not dispatched to the blocked agent.

### User Story 2 - Limits and transient failures keep their behaviour (Priority: P1)
An operator hitting a usage limit, or an agent that crashes or hits a temporary network error, sees no change: limits still carry their reset behaviour, and crashes / transient network errors are still retried rather than blocking the agent.
**Independent test**: Feed usage-limit, crash-wording, and transient-network outputs through the unusable check; assert limits are not marked unusable and crash / transient wordings are not marked unusable.
**Acceptance scenarios**:
1. Given output that carries both refused-credential wording and a usage limit, When the unusable check runs, Then the result stays a usage limit (not unusable).
2. Given output that names a crash or a temporary network error, When the unusable check runs, Then the agent is not marked unusable.

## Requirements

- **FR-001**: The system MUST treat refused-credential output (the engine's session-start credential-check failure, including the `credential_unverified` wording and the "virtual key is required" cause) as an agent-blocking failure, marking the agent entry unusable after the first such failure.
- **FR-002**: The system MUST give a usage limit precedence over the refused-credential wording: output that carries a usage limit stays a usage limit and MUST NOT mark the agent unusable.
- **FR-003**: The system MUST NOT mark an agent unusable for output whose operative cause is a crash or a temporary network error, even when refused-credential-adjacent wording is present.
- **FR-004**: The system MUST define the refused-credential wording once and share it between the per-item failure classification and the agent-blocking check, so the two cannot recognise different wordings.
- **FR-005**: The change MUST pass the repository's quality gate (format check empty, vet and full test suite green).

## Acceptance Criteria

- **AC-1**: An agent CLI line that carries `credential_unverified` or "virtual key is required" makes the unusable check return true, and the agent entry is marked unusable after the first failure. (covers FR-001)
- **AC-2**: Precedence holds in the unusable check: a usage limit wrapped in refused-credential wording stays a usage limit, and a wording that names a crash or a temporary network error is not marked unusable. (covers FR-002, FR-003)
- **AC-3**: With two queued items on one agent whose credential is refused, the first item fails and the agent is blocked, and the second item is not dispatched to that agent. (covers FR-001)
- **AC-4**: The refused-credential wording is defined in one place and shared by the per-item classification and the unusable check, so the two lists cannot drift apart again. (covers FR-004)
- **AC-5**: The format check reports nothing, and the vet and test suites pass. (covers FR-005)

## Edge Cases

- Output carrying both a usage limit and refused-credential wording resolves to the usage limit with its reset behaviour.
- Output naming a crash or temporary network cause keeps retry behaviour and never blocks the agent.
- A refused-credential match is case-insensitive; surrounding sentence forms of the same failure still match.
- Only the failing agent entry is blocked; healthy agents are unaffected.
- The block lasts until the existing unusable-clear path releases it; per-item retries do not clear it.

## Out of Scope

- Changing the per-item outcome for the failed attempt itself (it already parks with one notice; that behaviour is unchanged).
- Changing how the next claim is blocked for an unusable agent beyond recognising this wording (tracked separately under specs/73).
- Bulk unparking or auto-restart of items that parked before this fix.
- The milestone's week-of-operation exit criterion, which measures operations over time rather than this change.

## Clarifications

- None. The description's AC-1..AC-5 list plus the precedence already observable in the per-item classification left no scope-changing open points (chosen by agent).
