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
