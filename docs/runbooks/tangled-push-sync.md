# Tangled push synchronization

Tangled sends signed `push` deliveries to the web service at
`/webhooks/tangled/{hook_id}`. The receiver verifies a per-project encrypted
signing secret and the bound repository and branch, persists a private receipt,
and awaits durable Vercel Queue publication before acknowledging the spindle.
The consumer resumes native Go sync/publication through bounded internal calls.
No detached goroutine or browser session is used as a scheduler.

## Deployment and schema

Apply explicit migration `021_tangled_webhook_dispatch` using `cmd/migrate`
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

The repository must already be connected to the intended project and have a
spindle selected in Tangled. Setup does not grant new spindle-management OAuth
permissions or silently create an external hook.

1. Run `myctx repos webhook setup --id <project-id> --json` with an authorized
   owner session. Existing CLIs can use
   `myctx api POST /projects/<project-id>/tangled-webhook --json`.
2. Keep the returned `secret` private. It is returned only when creating a new
   binding. Repeating setup returns the existing status without revealing or
   rotating its secret.
3. In the connected Tangled repository, open **Settings → Hooks → New webhook**.
   Set **Payload URL** to the returned `url`, **Secret** to the returned secret,
   select **Push events**, and leave **Active** enabled. If Tangled asks to
   authorize webhook permissions, complete that owner authorization explicitly.
4. Push through the repository's normal feature-branch/review flow to its
   configured branch. Other branches, tags and branch deletions are ignored.
5. Inspect Tangled's delivery status and
   `myctx repos webhook get --id <project-id> --json`. Its `latest_event` shows
   the commit, durable status and eventual job/release IDs without exposing
   signing material. Verify the ready release and active revision independently.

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
  new hook identity and secret. Update the Tangled URL and secret; old hook URLs
  and their pending receipts are revoked.
- `myctx repos webhook disable --id <project-id> --json` disables the receiver.
  Pause or delete the external Tangled hook as well. Project archive, deletion,
  disconnect and linked-actor changes prevent pending events from running.
- Daily authenticated reconciliation remains a fallback for missed events.
  Its bounded daily schedule is not the immediate trigger or a guarantee of
  instant recovery after a prolonged queue/provider outage. Webhook payloads
  never advance the authenticated reconciliation checkpoint themselves.

References: [Tangled webhook delivery](https://tangled.org/docs/spindles/webhooks/),
[Vercel Queues](https://vercel.com/docs/queues/concepts).
