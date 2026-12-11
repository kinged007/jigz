# Feature Specification: Dashboard pause, resume and budget override

**Issue**: #124  **Status**: Clarified  **Areas**: area:cli, area:dashboard

## User Scenarios and Testing

### User Story 1 - Hold or release a workflow from the dashboard (Priority: P1)

An operator watching the workflow view holds a workflow (pause) or releases a held workflow (resume) without opening a shell, for example when spend hits the cap or work must wait.

**Independent test**: pause a running workflow from the dashboard and observe the workflow reported as paused; resume it from the dashboard and observe it reported as running again.

**Acceptance scenarios**:
1. Given a running workflow, When the operator pauses it from the dashboard, Then the supervisor applies the pause and the page reports the workflow as paused.
2. Given a manually paused workflow, When the operator resumes it from the dashboard, Then the supervisor releases the pause and the page reports the workflow as running.
3. Given a workflow already in the requested state, When the operator repeats that action, Then nothing changes and the page reports there was nothing to do.

### User Story 2 - Override a budget pause from the dashboard (Priority: P1)

An operator whose workflow was paused by its budget cap lifts the cap for the rest of the current period from the dashboard, the same outcome the CLI override produces.

**Independent test**: trigger a budget pause, override it from the dashboard, and observe the workflow resumed with the cap lifted for the period.

**Acceptance scenarios**:
1. Given a workflow paused by its budget, When the operator overrides it from the dashboard, Then the supervisor clears the budget pause, lifts the cap for the rest of the period, resumes the loop, and the page reports the override.
2. Given a workflow with no budget, When the operator attempts an override, Then the attempt is refused with the same error the CLI reports for that case.

### User Story 3 - Trust what the page reports while the request is in flight (Priority: P2)

An operator acts while the supervisor is slow or the loop is down and still learns what happened: either the applied result or that the request is pending, with nothing silently lost.

**Independent test**: issue each control while the supervisor has not yet applied it (and once while the loop is down), and observe a pending indication followed by the applied result, with the down-loop request applied on the next start.

**Acceptance scenarios**:
1. Given a control request the supervisor has not yet applied, When the page responds, Then it reports the request as pending rather than as applied.
2. Given a request made while the loop is down, When the loop next starts, Then the request is applied exactly as a CLI request made at the same time would be.

## Requirements

- **FR-001**: The workflow view MUST offer a pause control, a resume control, and a budget-override control for each workflow.
- **FR-002**: Each dashboard control MUST execute the same shared control path as its CLI equivalent (same validation, same request, same apply-and-wait semantics); the web handler MUST add no behavior of its own beyond parsing the submitted form.
- **FR-003**: Budget override MUST take the same inputs as the CLI override (the workflow identity only; no new cap value) and MUST validate them the same way, surfacing the same error text the CLI shows for unknown workflows, missing budgets, and missing supervisors.
- **FR-004**: After an action, the page MUST show the applied result (paused, resumed, or override in effect) once the supervisor has applied the request, and MUST show a pending indication while it has not yet been applied.
- **FR-005**: A control request made while the loop is down MUST be applied on the next start, exactly as a CLI request is today.
- **FR-006**: Every dashboard write for these controls MUST pass the canonical cross-site request guard (token check plus refusal of an unflagged public bind); that guard MUST be merged before these controls ship.
- **FR-007**: There MUST be one parity test per action pair (CLI pause vs dashboard pause, CLI resume vs dashboard resume, CLI override vs dashboard override), each proving both paths produce the same request and the supervisor applies it the same way.
- **FR-008**: The dashboard guide and the CLI usage guide MUST each list every new control next to its CLI equivalent.

## Acceptance Criteria

- **AC-1**: Pausing a running workflow from the dashboard leaves it paused exactly as the CLI pause does (covers FR-001, FR-002).
- **AC-2**: Resuming a paused workflow from the dashboard releases it exactly as the CLI resume does, including releasing a budget pause when the workflow is at or over cap (covers FR-001, FR-002).
- **AC-3**: Overriding a budget pause from the dashboard clears the pause, lifts the cap for the rest of the period, and resumes the loop, identically to the CLI override (covers FR-001, FR-002, FR-003).
- **AC-4**: Invalid override input (unknown workflow, workflow without a budget) is refused with the same error text the CLI shows (covers FR-003).
- **AC-5**: Each of the three parity tests exists and passes: CLI and dashboard produce the same request and the supervisor applies it the same way (covers FR-007).
- **AC-6**: The page shows paused, resumed, or override-in-effect once the supervisor has applied the request, and shows pending while it has not (covers FR-004).
- **AC-7**: A request submitted while the loop is down is applied on the next start with the same outcome as the equivalent CLI request (covers FR-005).
- **AC-8**: A write without a valid guard token is refused, and every write path is covered by the canonical guard; the controls land only after that guard merges (covers FR-006).
- **AC-9**: Both guides document each control beside its CLI equivalent (covers FR-008).

## Edge Cases

- Action on a workflow already in the requested state is a no-op reported as nothing to do.
- Unknown workflow name surfaces the same unknown-workflow error as the CLI.
- Override on a workflow with no budget is refused with the same error as the CLI.
- No supervisor running surfaces the same failure as the CLI rather than a silent success.
- Supervisor slower than the wait window yields a pending indication, then the applied result once applied.
- Concurrent pause and resume requests for the same workflow are applied in submission order with the same outcome from either entry point.
- Double submission of the same form does not produce a different outcome than a single CLI command.

## Out of Scope

- Changing budget configuration (periods, caps, warn levels) in configuration; that belongs to the config-editing items.
- New numeric cap input on override; override only lifts the existing cap for the rest of the period.
- Controls on any page other than the workflow view; project-page controls belong to the possibly-stale sibling item left for a person to unite.
- Changes to the wait duration, polling cadence, or request durability semantics.

## Clarifications

- Q: The item requires the cross-site guard from #122 merged first, but #122 is closed as a duplicate of #118, which is still open. Which guard gates this work? -> A: The canonical guard is the one tracked by #118; these controls land only after it merges. (chosen by agent from repository state)
- Q: Does budget override accept a new cap value from the dashboard? -> A: No; the CLI override takes only the workflow identity and lifts the existing cap for the rest of the period, and the dashboard takes the same inputs. (chosen by agent from the usage guide)
- Q: What happens to a dashboard request made while the loop is down? -> A: It is held and applied on the next start, exactly as a CLI request made at the same time. (chosen by agent from observed CLI behavior)
