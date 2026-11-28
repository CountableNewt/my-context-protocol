# Tangled push synchronization

Tangled sends signed `push` deliveries to the web service at
`/webhooks/tangled/{hook_id}`. The receiver verifies a per-project encrypted
signing secret and the bound repository and branch, persists a private receipt,
and awaits durable Vercel Queue publication before acknowledging the spindle.
The consumer resumes native Go sync/publication through bounded internal calls.
No detached goroutine or browser session is used as a scheduler.

## Deployment and schema

Apply explicit migrations `021_tangled_webhook_dispatch` and
`022_tangled_webhook_registration` using `cmd/migrate`
before enabling hooks. It adds private `tangled_webhooks` and
`tangled_webhook_events` tables; it does not change existing account, source,
release, OAuth, or signing data. Normal services never migrate at startup.

`scripts/vercel-schema-migrate.sh` is an explicit operator command for the
reviewed production Vercel project and Turso hostname. It can run in an unaliased
operator build with the existing production environment, avoiding credential
extraction. It is not called by a normal build or startup command.

The web service must have its runtime `SYNC_SERVICE_URL` binding and
`INTERNAL_SERVICE_TOKEN`. The Go sync service uses the same internal token and
existing encryption key. `WEBHOOK_BASE_URL` must be the fixed public HTTPS
origin used in generated hook URLs. The specific Tangled route goes to web
before the existing generic webhook rewrite; GitHub handling is unchanged.

Vercel config registers `tangled-repository-sync` as a `queue/v2beta` consumer in
the web service. Messages contain only opaque event IDs. The queue lives in
`iad1`, retains messages for 24 hours, and retries publication continuation at
five-second intervals; transient failures back off up to five minutes. The
delivery budget accommodates the existing 10,000-chunk publication bound.

## Register a repository hook

Connecting a Tangled repository during project creation automatically discovers
its spindle and creates an active, push-only webhook. The signing secret stays
encrypted on the server and is never returned by automatic setup. Connecting the
repository succeeds even when webhook registration requires another action.

Existing projects show **Automatic Sync** in repository settings. Choose **Enable
Automatic Sync** to provision a hook. Existing ATProto sessions may need **Authorize
Automatic Sync** once to grant the reviewed Tangled repository discovery and
webhook-management methods. The normal owner OAuth flow returns to this project
and resumes setup. New authorizations include these methods when Tangled is enabled.
A repository without a spindle needs one selected in Tangled settings first.

The owner CLI provides the same automatic setup:
`myctx repos webhook setup --id <project-id> --json`. Existing CLIs can use
`myctx api POST /projects/<project-id>/tangled-webhook --json`. Repeated setup
lists this project's exact callback URL before creating anything and reapplies
the persisted secret to an existing match. This recovers an uncertain provider
response without creating another hook. Registration status distinguishes
missing authorization, missing spindle, settings permission, retryable pending
work and confirmed registration; raw provider errors are not exposed.

Push through the repository's normal feature-branch/review flow to its configured
branch. Other branches, tags and branch deletions are ignored. Inspect Tangled's
delivery status and `myctx repos webhook get --id <project-id> --json`.
Its `latest_event` shows the commit, durable status and eventual job/release IDs
without exposing signing material. Verify the ready release and active revision
independently.

The current spindle payload uses `repository.full_name` (owner DID/record key).
It is compared with the stored authenticated connection, not interpreted as an
arbitrary repository to fetch. Current actor, repository DID, branch and lifecycle
state are rechecked before execution. Repository replacement shares its lock
with webhook execution. A renamed/reconnected or unauthorized binding fails
closed and needs owner review and setup again.

## Recovery and revocation

- Duplicate deliveries use a stable receipt derived from hook identity,
  repository, branch and commit; Tangled's retry delivery UUID is not the key.
- Queue publication uncertainty returns 503. Retrying the delivery reuses the
  same receipt and queue idempotency key.
- Pending publication is retried by the queue. Permanent source validation
  failures are recorded as terminal; a later push can start a new release.
- Rapid pushes cannot mark a newer receipt ready/failed merely because an older
  publication completed. The job/release must belong to that receipt or commit.
- `myctx repos webhook rotate --id <project-id> --json` explicitly creates a
  new hook identity and secret and provisions the replacement remotely; old hook
  URLs and their pending receipts are revoked.
- `myctx repos webhook disable --id <project-id> --json` revokes the receiver
  locally before attempting external cleanup. A failed cleanup is reported as
  `ExternalHookCleanupRequired`; remove that external hook in Tangled settings. Project archive, deletion,
  disconnect and linked-actor changes prevent pending events from running.
- Daily authenticated reconciliation remains a fallback for missed events.
  Its bounded daily schedule is not the immediate trigger or a guarantee of
  instant recovery after a prolonged queue/provider outage. Webhook payloads
  never advance the authenticated reconciliation checkpoint themselves.

References: [Tangled webhook delivery](https://tangled.org/docs/spindles/webhooks/),
[Vercel Queues](https://vercel.com/docs/queues/concepts).
