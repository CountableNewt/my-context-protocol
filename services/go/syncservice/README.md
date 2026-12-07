# Go sync service

`Service.SyncProject(ctx, projectID)` implements the control API adapter. The HTTP
service additionally exposes authenticated `POST /internal/sync`, internal job
status reads, and raw-body-signed `POST /webhooks/github` push handling. Internal
requests require `INTERNAL_SERVICE_TOKEN`; webhooks use the configured App secret
or the matching repository connection's webhook secret. Events for other branches
are verified and ignored. No payment tier is consulted.

Work runs **inline** under a 70-second context deadline. There is no detached
background goroutine or pretend queue acknowledgement. `sync_jobs` persists
idempotency and outcome; `sync_project_locks` prevents overlapping project syncs.
Expired 120-second leases allow redelivery to reclaim failed/interrupted jobs
with a new release. An in-progress duplicate returns HTTP 202 with its running
state; completed duplicates do not fetch or compile again. Multiple target
projects share the webhook request deadline; a timeout fails the request and a
redelivery skips already completed projects. This is bounded synchronous work,
not a durable queue or scheduler.

Apply `MigrationSQL` using the migration runner before starting the service. It
adds job/lock state and catalog revisions without rewriting the Swift schema.
Staged packages, ancillary files, compiled skills, canonical documents, routing
and capabilities are unreachable until the publication transaction changes
`projects.active_release_id`. That transaction compares the prior release,
checks the current lease and increments `mcp_catalog_revisions`. Failed stages
leave failed/inactive releases, preserving the previous active catalog.

Compilation includes YAML front matter (official yaml.v3), portable metadata,
source policies with checksum staleness, repository/project-scoped runtime
overrides, validation reports, resource/tool/prompt schemas, recursive package
files, and prior-release dashboard metadata carry-forward. Bodies remain fresh;
bounded line diffs and body-change counts record changes. Source policy and
runtime activation lists default to empty when omitted, while front-matter
activation intents can inherit `use_when`, matching the Swift distinction.
A 16 MiB retained compiled-content budget prevents unbounded catalog assembly;
archive, individual skill and ancillary package limits remain separately enforced.

Explicit remaining gaps:

- GitHub App installation tokens require `Config.InstallationToken`; absent
  providers fail with HTTP 501. The standalone entrypoint wires `githubapp.Service`
  using App credentials; missing App credentials never downgrade installation auth.
- If both the archive-directory SHA and GitHub commit-API fallback are unresolved,
  the revision is explicitly recorded as `unknown`.
- GitHub installation/connect/webhook provisioning and metadata writeback/draft
  PR creation are provided by the separate `githubapp` package. Repository
  disconnect is not yet implemented.
- Runtime clarification question wording/options are generic; canonical missing
  fields and conservative activation remain present.
- No automatic scheduler resumes abandoned work; GitHub redelivery or an explicit
  retry is required after lease expiry. Orphaned failed/staged releases are
  retained for diagnostics and need the normal retention process.

Tests use actual Swift baseline schema through Python SQLite and in-memory HTTP
fixtures, covering signatures, idempotency, leases, transactional publication,
metadata carry-forward, package blobs and override precedence. No tests require
external network access.

## Repository providers

`Connection.Provider` selects a `Config.Providers` adapter before a sync job is
claimed. Empty provider values preserve legacy GitHub behavior. Unknown providers
fail closed with `unsupported_provider`; they never use the GitHub fetcher or
credential fallback. Native adapters implement `FetchRepository`, receive only
their connection credentials, and must return an immutable revision (or implement
`RepositoryCommitResolver`). GitHub webhooks only select GitHub connections.

The default GitHub path retains existing archive-host and credential protections.
Registering a provider does not imply repository discovery or writeback parity;
those capabilities must be implemented before exposing that provider in clients.

## Canonical publication continuation

For migrated projects the SQL projection bridge enables private durable sync
plans. Apply `PublicationMigrationSQL` explicitly before enabling this path.
Compilation pins every row ID, revision, timestamp, blob and statement before
public publication begins; the complete plan is staged privately with checksums.
Each request advances at most one chunk (32 product statements plus private
transaction guards). The chunk and its cursor commit together only after the
canonical PDS mutation is confirmed. Status `publishing` and `ErrPending` preserve
the original job/release and lease; subsequent requests resume without fetching or
compiling again. The dashboard can pause or continue these bounded requests.

A release becomes ready and active only in the last transaction, which checks
the previous active release and current owner lease. Incomplete private staging
fails explicitly after the original lease expires, preserving the active release.
Corrupt plans are rejected. Maintenance must retain jobs and project locks for
active `staging`/`publishing` plans. Legacy projects retain the existing synchronous
publication path; canonical publication introduces no perpetual hosted worker.

Sync failures include a safe `diagnostic` with the execution phase and reviewed
reason code, together with project, job and release IDs. Provider response bodies,
credential-bearing URLs and arbitrary error strings are never returned. Failures
before compilation/publication create a validation report when no compiler report
exists; later failure handling preserves existing compiler errors. Native revision
resolution failures use `ImmutableRevisionUnresolved`, distinct from source
validation failures. A failed sync does not activate the failed release.

Tangled branch updates are reconciled by bounded control maintenance, rather than
an installed push webhook. The configured Vercel Hobby cron currently invokes
maintenance daily at 05:00 UTC; the five-minute due interval in reconciliation does
not itself schedule requests.

Publication chunks are stored as BLOBs. libSQL's Hrana serializer uses unpadded
standard base64 (`libsql-hrana/src/proto.rs`, `bytes_as_base64` in the upstream
[tursodatabase/libsql source](https://github.com/tursodatabase/libsql/blob/main/libsql-hrana/src/proto.rs)).
The Turso transport normalizes response BLOBs to padded base64 before recovery,
without changing bytes or numeric value handling. Publication still checks chunk
size, SHA-256, JSON structure and the SQL allowlist before executing a chunk.
