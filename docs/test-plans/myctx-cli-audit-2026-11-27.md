# myctx project-control audit — 2026-11-27

## Verdict and scope

The CLI broadly represents existing account/dashboard management operations, but
does not yet provide complete project lifecycle control or a closed guideline
improvement loop. This is a source audit of the current checkout, including CLI
authentication/configuration, REST/XRPC dispatch, control APIs, tenant MCP,
repository writeback, synchronization, and existing test coverage. It is not a
claim of authenticated production acceptance. No production records were changed.

## Findings

### P1: A successful skill-body edit leaves canonical served instructions stale

`services/go/control/compiled.go:99-107` changes `skill_body`. The write at line 198
preserves `canonical_json` unless another operation changes it; body edits do not
rewrite its instructions or establish a new content version/checksum.
`services/go/mcp/store.go:251-252` loads that canonical document separately.
`services/go/mcp/tools.go:229` returns `doc.Instructions` for `get_skill`.
Consequently CLI readback can show a correction while the recommended agent
retrieval path still serves the original instructions.

Acceptance: update a ready skill through myctx, fetch it through the actual tenant
`get_skill` path, and assert consistent instructions and content identity. Define
whether edits create a candidate release or intentionally affect an active release;
test the chosen semantics and stale-version protection.

### P1 capability gap: Writeback cannot persist guideline content

`services/go/githubapp/writeback.go:17,119-146` only writes
`.mycontext/skills.yaml`; the generated PR explicitly leaves authored `SKILL.md`
untouched. Tangled uses a metadata branch too
(`services/go/providerhub/writeback.go:97`). Sync retains freshly compiled source
bodies (`services/go/syncservice/store.go:202`), so deployment body edits do not
become durable authored corrections through this workflow. Metadata-only writeback
is deliberate existing behavior, but insufficient for the requested CLI loop.

Acceptance: propose an explicit source diff with expected source revision/checksum,
preserve frontmatter and supporting files, expose reviewable proposal identity,
then sync a merged correction and verify the served instructions. Support guideline
creation and deletion as explicit source changes. Do not silently broaden the
existing metadata-writeback command's side effects.

### P1 capability gap: Feedback has no management inbox or resolution lifecycle

`services/go/mcp/reports.go:100-115` persists feedback and returns an issue draft.
There is no corresponding account management read/list/triage API or CLI command.
`create_issue=true` can authorize the harness to create an external issue; it does
not create one. An agent cannot retrieve accumulated feedback or link resolution
to a correction and verified release.

Acceptance: project-scoped paginated feedback list/get and triage commands with
version, evidence, suggested correction, status, and links to source proposal and
verified release. Preserve explicit external issue-creation semantics. Test tenant
isolation, pagination, and repeated submission/resolution behavior.

### P2: Raw XRPC discovery excludes agent methods

`apps/context/internal/cli/runner.go:499-504` only recognizes `xrpc NSID` when its
NSID exists in `Operations`. Tenant methods such as `agent.resolveContext`,
`agent.getSkill`, `agent.reportFeedback`, and `agent.reportUsage` are absent.
`runner_test.go:73` explicitly excludes `.agent.` methods from parity requirements.
Raw `api POST /xrpc/...` can address a path, but account authentication does not
establish tenant authorization. There is no first-class tenant credential/host
workflow for these commands.

Acceptance: expose discoverable tenant resolve/read/feedback/usage operations with
explicit tenant-host and credential handling, without mixing account and tenant
credentials. Test named and raw dispatch, structured errors, and exact versions.
Internal sync-job endpoints should remain internal.

### P2: Validation can assert success without a validation report

`services/go/control/projects.go:245-258` returns `is_valid:true` when there is no
stored report and the release is not failed. Missing evidence, including for an
incomplete release, is therefore indistinguishable from successful validation.
Activation has independent readiness checks, so this does not prove an activation
bypass.

Acceptance: return an explicit pending/unavailable validation state; require a
completed report for an agent's positive validation gate. Test missing, pending,
failed, malformed, and completed report cases.

### P2: Targeted logout under REST revokes the current session instead

`apps/context/internal/cli/runner.go:467` skips normal local logout cleanup when
`--session-id` is supplied. That identifier is serialized only in the XRPC branch
at line 628. REST still sends ordinary `POST /auth/logout`, which targets the
current browser cookie (`services/go/identity/xrpc.go:58-60`), leaving its saved
credential after revocation and ignoring the requested target.

Acceptance: reject targeted logout under REST before sending any request, or
implement a supported owned-session revocation route. Verify the current session
is preserved when a different session is targeted.

### P2: ATProto profiles cannot initiate GitHub installation

`apps/context/internal/cli/runner.go:527-531` permits the native GitHub installation
route while selecting XRPC authentication and removing the API prefix.
`client.go:80-98` sends neither cookie nor bearer credentials on that route with an
OAuth/token profile. `services/go/githubapp/http.go:51-70` requires a session cookie.
A separate REST login is required, and the hosted native-route path also differs
from the configured unified API base.

Acceptance: provide a supported installation handoff or clearly reject the
unsupported authentication combination before sending a request. Test hosted
`/api` routing as well as self-hosted origins.

## Remaining lifecycle coverage

Existing commands cover project creation/name updates, repository connection/sync,
release listing/activation, catalog/runtime settings, compiled-skill editing,
keys, analytics/logs, domains, and publication/conflict operations. Reviewed
management routes do not offer project archive/delete, slug changes, repository
disconnect, domain removal, or authored skill create/delete. These require backend
product contracts as well as CLI commands; matching the dashboard is insufficient
for “everything about a project.” Public replicated records require explicit
deletion semantics and cannot promise recall of remote copies.

## Implementation sequence and acceptance scenario

1. Fix served-content consistency, truthful validation, and targeted logout.
2. Add feedback inbox/triage and explicit tenant CLI operations.
3. Add version-bound source proposals and resolution links.
4. Fill lifecycle gaps with defined dependency and deletion behavior.
5. Test the whole loop: record user correction → retrieve feedback → read exact
   served skill → propose source diff → validate candidate → merge/sync → activate
   → retrieve served instructions → resolve feedback against that release → inspect
   subsequent usage. Include stale edits, retries, tenant isolation, and rollback.

Existing registry and mock-server tests are useful transport checks but do not
establish this cross-service acceptance scenario. Live validation must use the
actual tenant host. Use Chrome for any browser-dependent login/installation checks.

## Audit constraints

Validation: `make -C apps/context check test build` passed with Command Line Tools
selected and a writable temporary Go cache: formatting, vet, Go race tests, all 23
Python executable integration tests, and build. Loopback tests required execution
outside the socket-restricted sandbox. The built binary directly reproduced the
unknown-command error for `xrpc dev.mycontextprotocol.agent.getSkill` without a
network request. `git diff --check` passed. The full monorepo CI suite was not run
for this documentation-only audit; the cross-service findings remain source-backed
and need dedicated regression tests during remediation.

The connected MyContextProtocol skills endpoint returned HTTP 503, “Tenant routing
unavailable,” during task bootstrap. No Linear connector tools were available, so
findings are recorded here rather than claiming issue creation. No browser
acceptance or authenticated hosted mutation was performed.
