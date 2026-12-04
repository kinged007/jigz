# Tasks: agent timing parameters in config.yaml (#107)

Placement: per work entry only (owner answer). Phase sizes: Setup+tests 3, Implementation 4, Polish 3.

## Setup and tests first

- [x] T001 [P] [AC-1, AC-4, AC-5] internal/config/work_keys_test.go — add load tests: all five keys accepted, zero/negative/non-integer fail naming the key, misspelled timing-like key fails as unknown key
- [x] T002 [P] [AC-2, AC-3] internal/gen/optional_keys_test.go — add render tests: unset keys render today's five values byte-identically, custom values render verbatim in every split loop
- [x] T003 [AC-6] internal/gen/gen_test.go — confirm custom-value document passes existing engine/profile validation path used by TestGoldenVariants

## Implementation

- [x] T004 [AC-1, AC-4, AC-5] internal/config/work.go — add five yaml-tagged ints on Work/workFile, copy in resolve(), carry via Resolved/Resolve(), reject <= 0 in validateWorkEntry()/resolve() naming the key; wrap the YAML decode error so a non-integer value names the key
- [x] T005 [AC-2, AC-3] internal/gen/render.go — add five fields to data plus defaulting helpers (polling/maxTurns pattern), fill in Render()
- [x] T006 [AC-2, AC-3] internal/gen/skeleton.tmpl — replace five hardcoded numbers with template variables, same layout
- [x] T007 [AC-2] internal/gen/testdata/golden/* — run go test ./internal/gen/ -update, expect no diff for unconfigured entries, review any diff

## Polish

- [x] T008 [AC-7] docs/configuration.md — add five rows to work.<slug> keys table (units, defaults) plus one line in the keys-next-to-budget paragraph
- [ ] T009 [Polish] smoke test — run go build ./... && go test ./internal/config/... ./internal/gen/... then make verify
- [ ] T010 [Polish] checklist — mark each CHK item, fix plan/tasks where one fails
