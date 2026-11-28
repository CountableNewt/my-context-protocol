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
