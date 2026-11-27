# CLI guideline workflow rollout

The CLI supports owner feedback reporting and triage, explicit tenant resolve/read/
feedback/usage operations, authored-source reads and review proposals, and project
lifecycle management. See `apps/context/README.md` for commands and payloads.

## Schema and deployment order

This change adds three explicit application migrations:

- `017_guideline_source_proposals`: private source operation receipts.
- `018_feedback_triage`: private feedback status, revision and resolution links.
- `019_project_lifecycle`: explicit user archive markers and recoverable deletion
  tombstones. Legacy payment-era `suspended_at` values do not disable projects.

Use the existing environment-specific migration command against a verified backup
before deploying services that query the new tables:

```sh
# Inject the selected environment's TURSO_DATABASE_URL and TURSO_AUTH_TOKEN.
cd services/go
go run ./cmd/migrate
```

Do not use `--initialize` or `--adopt-legacy` for an already migrated application.
Services do not apply migrations at startup. Ordinary previews must use isolated
preview data and credentials. The migration registry and snapshot exporter include
the new private tables; restoring a current snapshot preserves workflow receipts,
triage and lifecycle markers.

Deploy the backend, generated XRPC contracts and CLI together. Existing OAuth
profiles may need a fresh `myctx auth login --provider atproto ...` to grant the
new account operation scopes. Tenant operations require the actual tenant origin
and a separately supplied tenant API key or method-bound service token. They never
reuse account cookies or OAuth credentials.

## End-to-end acceptance

1. Read exact served instructions and their version with `myctx tenant get-skill`.
2. Record user evidence with `myctx feedback report` or `myctx tenant feedback`.
3. Retrieve and acknowledge the item through `feedback list/get/update`. Use its
   current numeric revision to prevent overwriting concurrent triage.
4. Read the exact authored file and branch revision with `skills source`.
5. Submit the whole edited source with `skills propose-source`, retaining the
   original revision/checksum and a stable operation UUID. Create and delete are
   explicit actions too; metadata-only writeback remains separate.
6. Review and merge the returned GitHub draft PR or Tangled proposal using the
   forge's review workflow. Proposal creation does not imply merge or deployment.
7. Sync with a sufficiently long timeout, inspect release validation, activate the
   ready release, and retrieve the corrected tenant-served instructions.
8. Resolve feedback against the active validated corrected skill version. For
   removal, use `resolution_kind=removed` and the validated active release where
   that ready skill is absent. The server checks release evidence and lifecycle
   state; the operator still verifies the actual served content before closing.
9. Report subsequent actual usage only when telemetry is enabled.

In-place compiled body edits remain available for private legacy projects and
create a distinct edit version while preserving authored-source provenance.
Canonical published projects require source proposals because their instructions
are reconstructed from authored Git content. Pending/unavailable validation is
incomplete, never affirmative validation.

## Recovery and lifecycle semantics

Completed source operations replay their saved receipt. An uncertain started
operation never automatically creates another branch or proposal. Inspect
`skills proposals` and the deterministic branch before manual recovery; retain the
operation UUID and original request. A new UUID is a new operation, not a retry.

Archive disables serving until restore. Delete is explicitly recoverable, hides
the project from the ordinary list, and revokes credentials. List with
`--query include_deleted=true` to find deleted projects. Restore does not reactivate
revoked keys or tokens. Neither command promises recall of replicated public data.

Repository disconnect retains releases but removes connection credentials and
connection-scoped assignments/overrides. Slug changes preserve the tenant routing
identity. Custom-domain removal checks the Vercel project association, detaches
its route, and clears verification; it does not delete the registration or DNS.

Domain and lifecycle mutations share repository/sync leases. An in-progress
operation produces a conflict; retry after inspecting its outcome. REST targeted
logout is rejected before it can revoke the wrong cookie session. GitHub App
installation requires the supported REST browser session; ATProto-only profiles
receive an explicit actionable error.

## Validation boundaries

Automated regression tests cover CLI transport/credential isolation, tenant served
content after edits, feedback triage and verified resolution, source byte/hash
integrity and idempotent receipts, lifecycle authorization, provider failures,
schema upgrades and current-schema snapshots. Browser-dependent live account and
forge acceptance must use Chrome and an actual tenant host. Local tests do not
claim production schema application, deployment, or external proposal acceptance.

## Production verification — 2026-11-27

The workflow implementation and provider corrections are merged in Tangled
proposals #30–33. Production runs the tree at `02505ea`; the installed CLI reports
`git-02505ea`.

Migrations 017–019 were applied explicitly while production writers were paused
and drained. An encrypted snapshot was restored and checked before the apply;
the operator confirmed preservation of existing source rows. The migration
registry advanced from 16 to 19 entries. The temporary operator deployment was
removed and production was unpaused after promotion.

Hosted acceptance used a dedicated project and temporary tenant key. CLI project
creation, Tangled connection, sync, completed validation, release activation,
actual tenant resolve/read, feedback reporting and revision-guarded triage passed.
Authored-source creation produced Tangled proposal #34 with the supplied source
checksum. Repeating the identical operation returned the identical saved receipt.
The proposal was closed without merge, the key was revoked, and the test project
was recoverably deleted. The signed-in internal browser confirmed that only the
existing My Skills project remained and its active release was ready.

The acceptance proposal did not change existing guidelines or test a production
source merge. Corrected/removed feedback resolution gates and release transitions
are covered by automated tests. Hosted GitHub
proposal creation and private Tangled repository access were not exercised by this
acceptance run.

Bobbin metadata reads require a distinct service JWT per request because replay
protection is enabled. The adapter serializes issuance within each bounded tree
batch, then performs HTTP reads concurrently. Knot smart-HTTP push has a separate
reusable-token policy. Post-reservation failures retain safe operation/phase/reason
diagnostics and remain uncertain; they never authorize an automatic retry. Failed
acceptance operations were reconciled against remote branch/proposal absence
before new operation UUIDs were issued.

Validation passed: full monorepo CI for the implementation, followed by complete
backend format/vet/race/build checks after the provider corrections. Production
was healthy with no temporary deployment-protection bypass remaining.

## Private operational request logs

Migration `020_private_request_logs` separates operational request metadata from
optional public skill telemetry. Apply it explicitly before deploying the logging
change. New API-key, OAuth and tenant XRPC request logs use private storage,
including when runtime telemetry is off or public observation publication is
pending. Owner logs and analytics combine those rows with existing history.

Private logs never enter the ATProto record registry or a later telemetry
publication review. Canonical hydration cannot prune them. Bounded maintenance
expires new private rows after 30 days; existing historical rows retain their
prior behavior. Request bodies, tool arguments and credentials are not logged.
Successful persistence finishes before the response. A bounded persistence
failure preserves the tool outcome, emits a safe runtime diagnostic and sets
`X-Myctx-Request-Log: failed`, independently of public telemetry publication.

The earlier period without stored request logs cannot be reconstructed from tool
responses. Enabling public telemetry is not necessary to restore private logs.

### Hosted verification — 2026-11-27

Tangled proposal #36 is merged; production runs the code at `e8bcce8`. Full
monorepo CI passed. After a verified writer drain, an encrypted production backup
was restored and checked. An initial apply transport failure returned an empty
502; a second independently restored snapshot matched the original fingerprint
exactly before a fresh signed apply was permitted. The completed apply confirmed
all prior source rows were preserved, and the migration registry advanced from
19 to 20 entries.

After promotion, this app's existing My Skills MCP connection successfully called
`resolve_context`. The dashboard displayed its new API-key `tools/call` entry at
4:15 PM EST with HTTP 200 and the configured client label. Public telemetry
consent and runtime telemetry remained disabled. Existing historical entries
remained visible. The temporary operator deployment and automation credential
were removed; production was healthy and unpaused with no temporary bypass or
application runtime errors in the post-release scan.
