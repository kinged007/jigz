# Checklist: agent timing parameters in config.yaml (#107)

- [x] CHK001 Is the placement unambiguous (per work entry only, no agent-level keys, no precedence rule)?
- [x] CHK002 Does every AC (AC-1..AC-7) appear in at least one task?
- [x] CHK003 Does every task name an AC or a polish purpose, with no task beyond AC/polish scope?
- [x] CHK004 Are defaults (3600000/120000/300000/5000/120000) stated and is byte-identical default generation tested (AC-2)?
- [x] CHK005 Is AC-4 measurable (zero/negative/non-integer each fail naming the key)?
- [x] CHK006 Does the plan keep the strict-key check intact for misspellings (AC-5)?
- [x] CHK007 Is engine validation of custom-value documents covered without needing an engine binary (AC-6)?
- [x] CHK008 Are all named files/functions confirmed (work.go, render.go, skeleton.tmpl, work_keys_test.go, optional_keys_test.go, docs/configuration.md, golden dir)?
- [x] CHK009 Is the unmanaged-entry behavior decided in one line (accepted and ignored)?
- [x] CHK010 Is the smoke test the smallest real run the repo documents (build + focused config/gen tests, full gate via make verify)?
- [x] CHK011 Are risks (wrong defaults, golden churn, non-integer error naming) and rollback (revert + regenerate goldens) stated?
