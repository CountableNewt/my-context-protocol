# Tangled sync publication verification — 2026-11-27

Issue: https://tangled.org/samclemente.me/my-context-protocol/issues/41

## Cause and fix

Sync reached publication after authenticated repository fetch, revision resolution,
and compilation. Hrana returns BLOBs using unpadded standard base64; recovery
decoded padded base64 only, so a valid staged chunk could be rejected as corrupt.
The generic deferred failure handler then replaced its useful reason with
`validation_failed`, leaving the release SHA as `pending`.

The Turso response decoder now normalizes only BLOB representations, preserving
their bytes and existing integer/float handling. Recovery still verifies size,
SHA-256, JSON and the SQL statement allowlist. Safe failure diagnostics carry
phase/reason and job/project/release correlation through REST and XRPC. Failures
before publication get validation reports; existing compiler reports survive.

Waypoints: `776be86`, `b46610d`, `43288e2` on the existing issue branch, pushed to
canonical Tangled. The final deployed implementation is `43288e2`.
Deployment: `dpl_8QuWVmnGBmB8pAXXwYikUvTLECQd` (production).

## Hosted publication

- Project: `270904D0-0F54-43B8-882A-7287CA61FA90` (My Skills).
- Job: `BE840A02-22CF-472D-AFC2-63EDFAD736C4`.
- Release: `7A4AA720-318D-490E-B01E-3D5C720BB78F`.
- Exact source revision: `479c7cebcde70922655aa38804952a94f01030db`.
- Sync completed through bounded continuation requests. Its normal final
  transaction activated the ready release; no failed release was activated.
- Release validation: valid, zero errors, zero warnings. All nine skills ready;
  metadata blocking/warning counts both zero.
- All nine compiled source checksums match SHA-256 of the exact committed
  `SKILL.md` files. Version-pinned `get_skill` readbacks through the connected
  tenant MCP endpoint report the same release, revision and checksums.
- `linear-workflow` and `notion-project-documentation` are absent from compiled
  and served selections. Earlier failed releases remain inactive.

## Runtime decisions

Requests used repository `samclemente.me/skills`, workspace `Stygian Tech`, a task
matching the request, and available `source.read`/`command.execute` capabilities.
All nine relevant scenarios selected their intended skill. Targeted exclusion
results below are separate from the publication result.

| Skill | Relevant request | Nearby negative request | Exclusion |
| --- | --- | --- | --- |
| tangled-workflow | Track implementation and prepare a Tangled PR | Self-contained arithmetic | Passed |
| skills-feedback-loop | Review observed missing or misrouted guidance | Implement an ordinary endpoint | Passed |
| skills-contribution-workflow | Improve a reusable skill | Fix application code | Passed |
| mycontext-skill-maintenance | Synchronize and activate with myctx | Author a local skill | Failed |
| release-verification | Verify deployed revision and promotion | Change application code | Failed |
| sqlite-operations | Diagnose lock contention and backup/restore | Read existing SQLite data | Failed |
| supabase-best-practices | Design a Postgres schema/migration | Diagnose SQLite-only contention | Failed |
| swift-strict-concurrency | Repair Swift 6 diagnostics | Explain concurrency concepts | Failed |
| ui-grammar | Fix capitalization/count grammar | Change layout and colors | Failed |

Arithmetic selected no skills; its resolution trace excluded all nine with
`no_activation_match`. Other negative cases revealed independent
overselection. In particular, “Change layout and colors” selected all nine
(trace `EF95EFE0-F2BF-4F1C-9D2E-175E4AEC3822`); SQLite-only contention selected
Supabase (`5296AAC1-74CB-4527-9E23-8A44BFF52D8E`). These failures are tracked in
[issue 44](https://tangled.org/samclemente.me/my-context-protocol/issues/44).
No selection algorithm or skills source changed in this fix.

## Checks and limits

Passed: full Go format/vet/race/build gate (`scripts/check-go.sh`), Go CLI
checks/build and 37 Python CLI tests, contract checks and six generator tests,
frontend typecheck/lint/test/build (unchanged frontend used Turbo cache).
Frontend lint retains two existing navigation warnings in `error.tsx` and
`auth-guard.tsx`. Snapshot tests confirm exact typed-row handling is preserved.
Chrome landing-page smoke passed; authenticated sync and tenant acceptance used
the authorized CLI/MCP sessions, not a signed-in browser session.

Tangled currently uses bounded branch polling, invoked by the configured daily
05:00 UTC maintenance cron with a two-binding budget. A five-minute due interval
does not itself schedule requests. Timely triggering is tracked separately in
[issue 43](https://tangled.org/samclemente.me/my-context-protocol/issues/43).
Successful production cron invocation was not established by this work.
