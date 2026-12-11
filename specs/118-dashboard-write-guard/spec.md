# Feature Specification: Guarded dashboard writes

**Issue**: #118  **Status**: Draft  **Areas**: area:dashboard, area:docs

## User Scenarios and Testing

### User Story 1 - Bind the dashboard safely (Priority: P1)

An operator starts the dashboard and reaches it from a browser. By default it
is reachable only from the same machine. Binding a private-network address
works as today. Binding a public or wildcard address refuses to start unless
the operator explicitly opts into public exposure, and the refusal tells the
operator which option to set.

**Independent test**: start the dashboard with no bind option, with a
private-network address, and with a public/wildcard address with and without
the opt-in option; check which starts and what the refusal message says.

**Acceptance scenarios**:

1. Given no bind option, When the dashboard starts, Then it listens on
   loopback only.
2. Given a private-network bind address, When the dashboard starts, Then it
   starts as it does today.
3. Given a public or wildcard bind address without the opt-in option, When the
   dashboard starts, Then it refuses to start and the error names the option.
4. Given a public or wildcard bind address with the opt-in option, When the
   dashboard starts, Then it starts.

### User Story 2 - State changes resist cross-site forgery (Priority: P1)

An operator clicks a dashboard button that changes state. Every such action
carries a per-process token issued with the page. A state-changing request
with a missing or wrong token is rejected, no matter what `Origin` header it
carries, so a page on another site cannot trigger dashboard actions through
the operator's browser.

**Independent test**: send state-changing requests with no token, a wrong
token, and the right token, each with and without a foreign `Origin` header;
only the right-token requests are handled.

**Acceptance scenarios**:

1. Given a dashboard page that renders a state-changing form, When the page is
   served, Then the form carries the process token.
2. Given a state-changing request with a missing or wrong token, When it
   arrives with any `Origin` header (including none), Then it is rejected
   with 403.
3. Given a state-changing request with the right token from the dashboard's
   own pages, When it arrives, Then it is handled normally.

### User Story 3 - Existing actions keep working (Priority: P1)

An operator restarts a run from its run page and dismisses (or restores) an
alert from the dashboard. Both buttons send the token and behave as before.

**Independent test**: click through restart, dismiss, and restore against a
running dashboard and confirm the same outcomes as before this change.

**Acceptance scenarios**:

1. Given a run page, When the operator triggers restart, Then the restart
   runs and the page shows the result as before.
2. Given a visible alert, When the operator dismisses it and later restores
   it, Then both operations behave as before.

### User Story 4 - New write routes cannot skip the guard (Priority: P2)

A contributor adds a new state-changing dashboard route. One shared guard
wraps every write handler (POST-only plus the token check), so the new route
is protected by construction, and a test walks the route table to prove no
write route is unguarded.

**Independent test**: add a probe write route through the normal registration
path and confirm the route-table test covers it; register one bypassing the
guard and confirm the test fails.

**Acceptance scenarios**:

1. Given the full route table, When the guard-coverage test runs, Then every
   state-changing route passes through the shared guard.
2. Given a new write route added later, When it is registered normally, Then
   it is guarded without extra effort.

### User Story 5 - Deploy safely behind a network boundary (Priority: P2)

An operator who needs the dashboard beyond one machine follows the docs to
serve it on a private network or behind a reverse proxy that adds
authentication.

**Independent test**: follow the docs steps for private-network setup and for
a reverse-proxy setup; the dashboard is reachable as documented and every
write still requires the token.

**Acceptance scenarios**:

1. Given the deployment docs, When an operator serves the dashboard on a
   private network, Then the documented steps produce a working setup.
2. Given the deployment docs, When an operator puts the dashboard behind a
   reverse proxy with authentication, Then the documented steps produce a
   working setup.

## Requirements

- **FR-001**: The system MUST bind the dashboard to loopback by default.
  (covers AC-1)
- **FR-002**: The system MUST refuse at startup to bind a public or wildcard
  address unless an explicit public-bind opt-in option
  [NEEDS CLARIFICATION: option name — suggested `--dashboard-public`] is set,
  and the refusal error MUST name that option. (covers AC-1)
- **FR-003**: The system MUST keep starting as today when bound to a
  private-network address (loopback, RFC 1918, link-local, or Tailscale CGNAT
  range). (covers AC-1)
- **FR-004**: The system MUST issue a per-process token and include it in
  every page that renders a state-changing form. (covers AC-2)
- **FR-005**: The system MUST reject every non-GET request that carries a
  missing or wrong token with 403, regardless of the `Origin` header.
  (covers AC-2)
- **FR-006**: The system MUST keep the run-restart and alert
  dismiss/restore actions working by sending the token with them.
  (covers AC-3)
- **FR-007**: The system MUST provide one shared guard that enforces
  POST-only plus the token check for every write handler, so a new write
  route cannot skip the guard by mistake. (covers AC-4)
- **FR-008**: The system MUST include a test that walks the route table and
  proves every write route passes through the shared guard. (covers AC-4)
- **FR-009**: The system MUST document the localhost default, the
  private-network setup, and running behind a reverse proxy that adds
  authentication. (covers AC-5)
- **FR-010**: The system MUST NOT render a token, key, or prompt file content
  in any page or JSON endpoint, and a test MUST check this. (covers AC-6)
- **FR-011**: The system MUST replace the old read-only rule (which forbade
  all writes) with the guarded-write rule: guarded writes exist and
  unguarded ones do not. (covers AC-3, AC-4)

## Acceptance Criteria

- **AC-1**: Default bind is loopback; a private-interface bind starts as
  today; a public or wildcard bind without the opt-in option is refused at
  startup and the error names the option. (covers FR-001, FR-002, FR-003)
- **AC-2**: Every page rendering a write form carries the per-process token,
  and every non-GET route rejects a missing or wrong token with 403 whatever
  the `Origin` header says. (covers FR-004, FR-005)
- **AC-3**: The restart button and alert dismissal send the token and keep
  working; their existing tests pass (updated only where the old read-only
  rule conflicts). (covers FR-006, FR-011)
- **AC-4**: One shared helper wraps write handlers (POST-only plus token
  check); a test walks the route table and proves a new write route cannot
  skip the guard by mistake. (covers FR-007, FR-008, FR-011)
- **AC-5**: The docs explain the localhost default, the private-network
  setup, and running behind a reverse proxy that adds authentication.
  (covers FR-009)
- **AC-6**: No page or JSON endpoint exposes a token, key, or prompt file
  content, and a test checks this. (covers FR-010)

## Edge Cases

- A bind value that is a hostname rather than an address literal: the refusal
  decision applies to the address actually bound, so a name that resolves to
  a public address is treated as public.
- IPv6 spellings of wildcard and loopback (including bracketed literals) are
  classified the same as their IPv4 counterparts.
- The token is per-process: restarting the dashboard invalidates tokens in
  already-open pages; a fresh page load after restart issues the current
  token, so normal use is unaffected.
- Safe methods (GET, HEAD, OPTIONS) never require the token.
- JSON write endpoints, if any, enforce the same token check as form posts.
- A wildcard bind with the opt-in option still limits accepted `Host` values
  as today and keeps the existing startup notice about exposure.

## Out of Scope

- Adding a login or any other authentication to the dashboard.
- Adding new dashboard actions; this change only guards the existing ones.
- Per-user or persistent tokens; the token is per-process by design.
- TLS termination; that remains the reverse proxy's job.

## Clarifications

- Q: What is the exact name of the explicit public-bind opt-in option?
  -> A: Awaiting answer (blocking question asked on the issue; suggested
  answer below is assumed until answered).
