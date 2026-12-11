# Feature Specification: Agents page pool and schedule controls

**Issue**: #126  **Status**: Draft  **Areas**: area:config, area:dashboard

## User Scenarios and Testing

### User Story 1 - See what each pool entry will do next (Priority: P1)

An operator opens the Agents page to answer "which agent runs now, which ones are blocked, and when does that change" without opening configuration on the host.

**Independent test**: Load the page against a configuration with agents in several states (available, outside hours, exhausted, unsupported runtime) and read every state, the schedule behind it, and the next change time directly from the rendered page.

**Acceptance scenarios**:

1. Given a fleet with pool entries in different states, When the operator opens the Agents page, Then each entry shows its runtime, model, schedule, current state (available, outside hours, exhausted until T, or unsupported with the reason), and the next change time.
2. Given a work rule that overrides the agent, model, or schedule for matched items, When the operator opens the Agents page, Then the override is shown read-only together with the rule it comes from.
3. Given agent credentials stored as environment variable references, When the operator opens the Agents page, Then no secret value appears anywhere; each reference shows only the variable name and whether it is set.

### User Story 2 - Change schedule, order, and enabled state (Priority: P1)

An operator adjusts an agent's hours, moves it up or down in its pool, or disables it, and the running system picks agents according to the change without a process restart.

**Independent test**: Change one entry's schedule, move one entry within its pool, and disable one entry; reload the page and confirm the persisted configuration matches, the invalid input case writes nothing, and the next agent selection follows the new order, hours, and enabled state.

**Acceptance scenarios**:

1. Given a valid new schedule for an entry, When the operator saves it, Then the configuration is validated before anything is written, the previous content is kept as a backup, the write is atomic, and the page confirms the change is applied.
2. Given an invalid schedule, When the operator saves it, Then nothing is written and the page shows the validation findings next to the unsent input.
3. Given the configuration changed on disk after the page was opened, When the operator saves, Then the save is refused, the page says the file changed, and the operator's input is not lost.
4. Given an entry in a pool, When the operator moves it up or down, Then the pool order in the persisted configuration changes accordingly and the next agent selection follows the new order.
5. Given a disabled entry that would otherwise be selected, When agent selection runs, Then the entry is never picked until re-enabled. [NEEDS CLARIFICATION: q-enable — what "disabled" persists as]

### User Story 3 - Clear an exhausted mark (Priority: P2)

An operator clears an agent's exhausted-until mark from the page instead of waiting it out, with exactly the same effect as the command-line command for the same action.

**Independent test**: Exhaust an agent, clear it from the page, and show the agent becomes selectable again; repeat via the command-line command and show both paths produce the identical stored state, covered by one test that exercises both.

**Acceptance scenarios**:

1. Given an exhausted entry, When the operator clears it, Then the entry becomes selectable at the next agent selection without restarting the process, and the page shows that the clear has been applied.
2. Given the dashboard clear action and the command-line clear command, When both are run against the same exhausted state in a test, Then both leave the identical stored state.
3. Given an entry that is not exhausted, When the operator invokes clear, Then the action is a harmless no-op and the page says so.

## Requirements

- **FR-001**: The system MUST show, for each pool entry, its runtime, model, schedule, current state (available, outside hours, exhausted until T, unsupported with reason), and the next change time. [NEEDS CLARIFICATION: q-row-scope — per-agent rows vs per pool-membership rows; q-next-change — fleet-wide value vs per-entry value]
- **FR-002**: The system MUST let the operator change an entry's schedule, validating the new hours with the same rules as configuration load and writing nothing on failure.
- **FR-003**: The system MUST let the operator move an entry up or down within its pool and persist the new order. [NEEDS CLARIFICATION: q-row-scope]
- **FR-004**: The system MUST let the operator enable and disable an entry, and a disabled entry MUST never be selected. [NEEDS CLARIFICATION: q-enable — what disabled persists as]
- **FR-005**: Every persisted configuration change MUST validate before write, keep a backup of the previous content, write atomically, and refuse when the content changed on disk since the editor opened it, reusing the established safe-write path.
- **FR-006**: The system MUST offer a clear-exhausted action per entry that takes effect no later than the next agent selection without a restart; the dashboard action and the command-line command MUST share one code path, proven by a single test exercising both; if no such command exists, one MUST be added.
- **FR-007**: Configuration changes MUST take effect without restarting the process (through the existing reload mechanism or the live state file), and the page MUST show when a change has been applied.
- **FR-008**: Per-rule agent overrides (agent selection, model, schedule) MUST be shown read-only with the rule they come from.
- **FR-009**: No page MUST show a secret value or a referenced environment variable's value; references show the variable name and whether it is set.
- **FR-010**: Every write MUST go through the central CSRF check as a POST; no write route may accept GET, PUT, or DELETE.
- **FR-011**: The dashboard guide and the configuration guide MUST describe the page: what each state means, which actions exist, how safe-write and conflict refusal work, and how to tell a change has been applied.

## Acceptance Criteria

- **AC-1**: Each pool entry row shows runtime, model, schedule, current state with reason/time, and the next change time (covers FR-001).
- **AC-2**: An operator can save a valid schedule change; the persisted configuration contains it and the page confirms it is applied (covers FR-002, FR-005, FR-007).
- **AC-3**: An invalid schedule is rejected with findings shown, and nothing is written or backed up (covers FR-002, FR-005).
- **AC-4**: A save after an on-disk change is refused with a changed-file message and the operator's input preserved (covers FR-005).
- **AC-5**: Moving an entry up or down persists the new pool order, and the next agent selection follows it (covers FR-003, FR-007).
- **AC-6**: Disabling an entry removes it from selection until re-enabled (covers FR-004, FR-007).
- **AC-7**: Clearing an exhausted entry makes it selectable again without a restart, and the page shows the clear is applied (covers FR-006, FR-007).
- **AC-8**: One test proves the dashboard clear and the command-line clear leave identical stored state (covers FR-006).
- **AC-9**: Per-rule overrides appear read-only with their rule names, and no control edits them (covers FR-008).
- **AC-10**: Automated checks assert no secret value or referenced variable value appears in any page output, while the variable name and set/unset indicator do (covers FR-009).
- **AC-11**: Automated checks assert every write route rejects requests without a valid CSRF token and rejects non-POST methods (covers FR-010).
- **AC-12**: The dashboard guide and configuration guide describe the page's states, actions, safe-write behavior, and applied signalling (covers FR-011).

## Edge Cases

- An agent listed in more than one pool: order changes apply to the pool the operator acted in, and state display stays consistent across both listings.
- An empty pool or an agent referenced by no pool: the page shows the fact plainly; reorder controls do not appear where there is nothing to order.
- Clearing an entry that is simultaneously marked unusable vs merely exhausted: the clear applies to the exhausted mark; the unusable condition still blocks selection and the page keeps showing its reason.
- An unsupported runtime: shown with the reason, never selectable, and schedule/order/enable edits still persist normally.
- Unresolved environment references: the entry shows unavailable with the missing variable named, and the variable value is never rendered.
- Concurrent saves from two pages: the second save is refused as a conflict rather than silently overwriting the first.

## Out of Scope

- Adding or removing agent accounts, or entering credentials, in the dashboard.
- Bulk actions (for example clear-all-exhausted); every mutation acts on one entry.
- Diff or merge views for conflict resolution; the page offers reload-and-retry only.
- Authentication; protection of the new write routes is the central CSRF check plus the existing bind rules.
- Editing workflow or prompt files; that belongs to the workflow editor item.

## Clarifications

No answers yet. Four blocking questions are open with the item (q-enable, q-row-scope, q-next-change, q-bind-scope); suggested answers are in the issue comments. The spec stays Draft until they are answered.
