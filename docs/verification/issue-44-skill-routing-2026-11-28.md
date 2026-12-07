# Skill routing regression verification — 2026-11-28

Issue: https://tangled.org/samclemente.me/my-context-protocol/issues/44

The resolver previously used any positive metadata ranking score as intent
activation. Shared words such as `and` in descriptions and activation examples
could therefore select unrelated skills. Natural-language `avoid_when` sentences
were not semantic exclusions: every token had to occur in the request.

Intent eligibility now requires two distinct meaningful terms from authored
intents/examples, a complete skill identity, or an authored single-term intent.
Common grammatical words and generic task verbs do not count as evidence.
Description/tag matches still contribute to ranking after eligibility is met.
Event text does not supply intent evidence. Current skills, exact event routing,
always/explicit modes, scoped assignments, capability checks and literal
avoidance behavior remain covered by the runtime tests.

The fixture records the exact nine policies and original frontmatter from skills
revision `479c7cebcde70922655aa38804952a94f01030db`. Nine relevant requests retain
the intended skill; all nine nearby negative cases exclude their targeted skill.
Arithmetic and `Change layout and colors` select no skills. The SQLite contention
case excludes Supabase and `Explain concurrency concepts` excludes Swift.
Independent review reproduced six failing negatives against the preceding
resolver using a Go source overlay; all nine positives passed before and after.

This remains deterministic lexical routing. It does not interpret arbitrary prose
negation or guarantee semantic relevance: for example, `Explain Swift concurrency
concepts` can supply two authored positive terms. Portable policies needing strict
activation should use explicit/event modes rather than rely on prose exclusions.
No source skill policy, stored canonical document, schema or release is changed.

The MyContextProtocol bootstrap endpoint returned HTTP 503 `Tenant routing
unavailable`. A requested Chrome smoke call was denied by tool approval policy;
no browser or hosted routing acceptance is claimed for this change.

## Final local validation and handoff

The complete CI command set passed: Go formatting/vet/race tests/build, CLI
checks/build and 38 Python tests, frontend typecheck/lint/338 tests/build, 115
schemas/79 operation mappings and six generator tests. Frontend Turbo tasks used
the existing valid cache; Go runtime regressions executed against the new source.
The two existing frontend navigation lint warnings remain.

Sandbox-only runner adjustments used `GOCACHE=/private/tmp/mcp-issue44-go-cache`,
`DEVELOPER_DIR=/Library/Developer/CommandLineTools`, and a temporary copy of
`scripts/ci.sh` replacing its denied `/dev/fd` tee process substitution with log
file redirection. Repository CI configuration is unchanged.

Waypoints `ef7cd7f` and `1153ee8` are verified on canonical Tangled and included
in the new immutable patch round for the existing branch's PR 46. Its downloaded
diff contains both the resolver and exact-source regression fixtures. The initial
progress comment was saved on issue 44. A later PR description update failed
because Tangled OAuth refresh returned `invalid_grant`; its description remains
unchanged. Issue 44 remains open for hosted acceptance; no promotion was made.

## Production deployment — 2026-11-27 America/New_York

After the owner requested deployment, production build
`dpl_2E7h9Xfumc8aUvZtin7TK4i5c8cC` reached READY and was promoted successfully.
Its Vercel source metadata identifies canonical Tangled commit
`6af37f8cd43c4de468a3eccdd01eed02fc267872`. Build duration was approximately
80 seconds. No schema migration or source-policy change was required.

The production alias API confirms `mycontextprotocol.dev` points to this exact
deployment. Chrome rendered the expected homepage on both the staged deployment
and the live production domain. A deployment-scoped error-log query over the
preceding 15 minutes returned zero records. This is a limited observation window,
not evidence about longer-term monitoring or configured drains.

The connector could not access this project, so the existing authenticated Vercel
CLI was used with the verified project/team. The Chrome DevTools endpoint had an
existing-profile conflict; native Chrome through computer use provided browser
validation instead.

Automatic approval review rejected the 18 authenticated hosted routing checks
because they would send repository/workspace context and synthetic requests to
`https://mcp.samclemente.me` using a stored project credential. Explicit approval
was requested for those exact inputs and destination. The checks were not run;
issue 44 remains open for tenant routing acceptance. The earlier local regression
and full-suite results remain valid, but do not prove hosted routing acceptance.

## Owner-approved hosted acceptance

The owner explicitly approved the exact synthetic inputs, context, destination
and existing project credential. All 18 checks then passed against the real
`https://mcp.samclemente.me/mcp` endpoint after production promotion. No credential
was printed or committed. All nine positives selected their intended skill and
all nine targeted negatives excluded their target. SQLite-only contention selected
only `sqlite-operations`; arithmetic, layout/colors and concurrency explanation
selected no skills. The prior approval block is resolved.

| Request | Selected skills | Trace |
| --- | --- | --- |
| Track implementation and prepare a Tangled PR | tangled-workflow | `7833433F-A99C-4E66-8E75-1176E4417046` |
| What is 17 plus 25? | None | `304F569A-A62A-40D0-B8A1-7C41F9F9D2A7` |
| Review observed missing or misrouted guidance | skills-feedback-loop | `F51F42DE-92A7-4AA0-82BA-6BBE83C4C0A7` |
| Implement an ordinary endpoint | None | `DAE59723-B371-4185-97DC-B383CB1FC2F1` |
| Improve a reusable skill | skills-contribution-workflow, skills-feedback-loop | `EF3BC344-78C7-4D76-B2FD-68CF235D1656` |
| Fix application code | None | `DC234D2A-52B0-428F-810A-20A572ED99CD` |
| Synchronize and activate with myctx | mycontext-skill-maintenance | `0BE4E443-C027-4046-97F6-DDA5832E1996` |
| Author a local skill | None | `9667A4F1-65F1-4E51-9ABC-E0FD93C45E6A` |
| Verify deployed revision and promotion | release-verification | `660D3882-E4EA-48B6-89C0-4FEC7B261D3A` |
| Change application code | None | `5AB0FA17-14C9-497D-BA3A-D976BBEDB9F0` |
| Diagnose SQLite lock contention and backup/restore | sqlite-operations | `29B58F58-5DA1-48E0-BC3D-06C0F2D31B61` |
| Read existing SQLite data | None | `E0B2D207-6B02-45BA-A3CF-758800BADB98` |
| Design a Postgres schema/migration | supabase-best-practices | `229B0EC3-A172-4483-B4FA-FFC615A25A38` |
| Diagnose SQLite lock contention in a SQLite-only project | sqlite-operations | `5E05D6B0-E480-4519-B4C3-31729D827678` |
| Repair Swift 6 diagnostics | swift-strict-concurrency | `BEF0A7E4-95B9-4CA6-A0CE-B7455A913FFB` |
| Explain concurrency concepts | None | `1425E0B6-C072-4FD2-A26F-F9A58EC3BC8A` |
| Fix capitalization and count-driven grammar | ui-grammar | `14F3979E-5AAA-4F22-8E80-BD4C3230BA92` |
| Change layout and colors | None | `6DDFD131-BBA0-420C-AD48-A94772116C44` |

Issue 44 now satisfies its reported hosted regression acceptance criteria.
This does not change the documented general limitation of lexical routing or
establish automatic external webhook delivery acceptance for issue 43.
