# Checklist: dismiss a dashboard alert for the occurrence shown (#83)

- [x] CHK001 Is every AC measurable with a named test or check? (AC-1..AC-11
  map to T002/T004/T009/T011/T012/T013; AC-12 to docs diff; AC-13 to gate.)
- [x] CHK002 Does every FR have a task? (FR-001..FR-012 map to T005..T015;
  FR-009 to the byte-identical case in T013; FR-010 to T003/T011.)
- [x] CHK003 Does every task name an AC or a polish purpose? (All tasks carry
  an AC tag; T001 is setup confirmation feeding AC-6.)
- [x] CHK004 Is the streak occurrence the decided one (start of streak, not
  newest failure)? (Yes, per owner answer to q-streak-occurrence; T006.)
- [x] CHK005 Does dismissal key on occurrence, never kind alone? (Yes:
  `(key, occurrence)` exact match; T013 proves no cross-hiding.)
- [x] CHK006 Can a stale tab pre-hide a future occurrence? (No: unknown pairs
  refused, T011/AC-8.)
- [x] CHK007 Does any task write loop DBs, status documents, or the tracker?
  (No: T005/T008/T011 are history.db-only; T013 asserts byte-identical.)
- [x] CHK008 Is the no-store case a refused dismissal, not a crash? (Yes,
  T004/AC-11.)
- [x] CHK009 Do docs cover the narrowed read-only claim, scope, and caveat?
  (Yes, T014/T015/AC-12.)
- [x] CHK010 Are route/test couplings named (`routeTable`, `HidesLink`,
  `readonly_test`)? (Yes, plan risks + T003/T011.)
- [x] CHK011 Is the quality gate the repo's own (`AGENTS.md`/`Makefile`/CI)?
  (Yes: gofmt, vet, test, build; no invented tooling, no acceptance run.)
- [x] CHK012 Are new files/paths either confirmed or marked new? (Existing
  paths confirmed via `ls`/`grep`; `alerts.go` store/handler/observer files
  marked `(new)`.)
