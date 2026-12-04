# Feature Specification: Agent timing parameters in config.yaml

**Issue**: #107  **Status**: Draft  **Areas**: config

## User Scenarios and Testing

### User Story 1 - Tune stall timeout for long-running turns (Priority: P1)

An operator whose agent turns legitimately produce no progress output for a long time (long test or build output) raises the stall timeout for a work entry, so the engine no longer cancels those turns after 5 minutes of silence and retries no longer waste budget and time.
**Independent test**: Set a higher stall value on one work entry, regenerate, and confirm the generated loop document carries that value and passes engine validation.
**Acceptance scenarios**:
1. Given a work entry with `stall_timeout_ms` set to 900000, When the loop document is generated, Then it carries `stall_timeout_ms: 900000` and passes engine validation.
2. Given the config from the issue report (no timing keys), When the loop document is generated, Then it carries today's values and behaves exactly as before.

### User Story 2 - Tune all agent timing values durably (Priority: P1)

An operator sets any of the five agent timing values (turn, read, stall, stop grace, retry backoff) in `config.yaml`, so the settings survive re-running setup instead of being lost when hand-edited generated files are overwritten.
**Independent test**: Set all five values on a work entry, run setup twice, and confirm both generations carry the values with no manual edits.
**Acceptance scenarios**:
1. Given a work entry with all five timing values set, When setup generates the loop document, Then all five values appear in it verbatim.
2. Given a previously generated document with custom values, When setup runs again without config changes, Then the values are unchanged.

### User Story 3 - Invalid timing values fail fast with a clear error (Priority: P2)

An operator who mistypes a timing value (zero, negative, or non-numeric) gets a config load error naming the key, so the mistake is caught before any loop starts instead of silently changing stall/retry behaviour.
**Independent test**: Set a timing value to zero or a negative number and confirm config load fails with an error naming the key.
**Acceptance scenarios**:
1. Given a work entry with `stall_timeout_ms: 0`, When the config loads, Then it fails with an error naming `stall_timeout_ms`.
2. Given a work entry with `turn_timeout_ms: -1`, When the config loads, Then it fails with an error naming `turn_timeout_ms`.

## Requirements

- **FR-001**: The system MUST accept the five agent timing keys (`turn_timeout_ms`, `read_timeout_ms`, `stall_timeout_ms`, `stop_grace_ms`, `max_retry_backoff_ms`) on a work entry [NEEDS CLARIFICATION: placement — per work entry only, or also per fleet agent with a precedence rule? Suggested: per work entry only; see q-placement].
- **FR-002**: The system MUST default each unset timing key to its current generated value (turn 3600000, read 120000, stall 300000, stop grace 5000, retry backoff 120000), so configs without the keys behave exactly as today.
- **FR-003**: The system MUST carry the configured (or defaulted) values into every generated loop document for that work entry on setup/generation, replacing the currently hardcoded values.
- **FR-004**: The system MUST reject a non-positive or non-integer timing value at config load with an error naming the offending key.
- **FR-005**: The system MUST keep rejecting genuinely unknown config keys as errors (the strict-key check stays intact for all other keys).
- **FR-006**: The system MUST document the five keys, their units (milliseconds), their defaults, and where they are set in the configuration docs.

## Acceptance Criteria

- **AC-1**: A config that sets timing keys in the approved location loads with no unknown-key error (covers FR-001).
- **AC-2**: A config with no timing keys generates loop documents with today's values (3600000 / 120000 / 300000 / 5000 / 120000) (covers FR-002).
- **AC-3**: A config with custom timing values on a work entry generates loop documents carrying those exact values, and re-running setup preserves them without manual edits (covers FR-003).
- **AC-4**: A config with a zero, negative, or non-integer timing value fails config load with an error naming the key (covers FR-004).
- **AC-5**: A config with a misspelled timing-like key in any location still fails with an unknown-key error (covers FR-005).
- **AC-6**: A generated document with custom values passes engine validation (covers FR-001, FR-003).
- **AC-7**: The configuration docs describe the five keys, their millisecond units, their defaults, and where they are set (covers FR-006).

## Edge Cases

- Only some of the five keys are set on an entry: the rest fall back to their defaults.
- An entry sets timing keys but is marked unmanaged (not generated): the keys are accepted and ignored, or rejected — whichever the plan stage chooses, documented in one line.
- Very large values: accepted by config load; values the engine itself rejects surface as engine validation errors on the generated document.
- Existing configs without timing keys: byte-identical generation to today (no golden churn for unconfigured entries).
- Per-rule overrides of timing values are not supported; the entry-level value applies to all of the entry's loops.

## Out of Scope

- Per-fleet-agent timing keys (pending the placement decision; follow-up if wanted).
- Changing stall detection, retry, or backoff semantics in the engine itself.
- Migrating or preserving hand-edited values already sitting in generated files (regeneration from config wins).
- Dashboard display of the configured timing values.
- Any change to non-timing timeouts (hook timeouts, polling intervals, sleep settings).

## Clarifications

- Q: Should the five timing keys live per work entry only, or also per fleet agent (with a precedence rule)? -> A: Pending human answer; suggested: per work entry only, matching the existing timing-adjacent keys (`max_turns`, `max_sessions`, `polling_interval_ms`, `max_concurrent_agents`) and keeping the change to one level with no precedence rule (awaiting person).
