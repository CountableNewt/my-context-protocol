# Private Spaces replacement

The owner selected private ATProto Spaces as the replacement for public product
records on 2026-12-04. Public project publication is no longer a product option.
Public Lexicon schema publication and Tangled repository operations are separate
protocol functions and remain available.

## Destination and data

Use one owner-controlled personal Space per project, of type
`dev.mycontextprotocol.space.project`. Derive its stable key from the project ID.
Bind review digests and consent to the exact Space URI and linked owner DID.
Existing public-publication consent must not authorize private migration.

Move the typed project/skill metadata allowlist and opted-in runtime events,
usage reports, feedback, and bounded request-history metadata. Keep source bodies
in Git and preserve the existing verified source hydration path. Credentials,
OAuth sessions, API-key proofs, domain proofs, secrets, leases, rate limits,
publication journals, and command queues remain in the private operational store.
Telemetry collection consent remains independent of storage visibility.

## Concurrency and recovery

Spaces create-record is create-only, but put-record and apply-writes do not expose
the public repository's compare-and-swap fields. Do not emulate conditional writes
with a read followed by an unconditional write.

Publish immutable entity versions and reference shards, then a create-only commit.
Derive the initial commit key from the project and each successor key from the
previous commit CID. Concurrent writers contend for the same successor slot;
only one can create it. Include the predecessor and durable operation ID in the
commit, preventing repeated content from reusing a prior transition. Traverse
successors with bounded resumable checkpoints. Verify the exact destination,
owner, typed content, references, and CIDs before changing the SQL projection.
Never fall back to public records if a Space or its permissions are unavailable.

Retain commit-chain ancestors. Payload deletion requires a separately verified
retention strategy; do not pretend that an unconditional Space delete supports
the old repository-CAS garbage collector.

## Rollout

Apply an explicit additive migration; preserve prior migration checksums and all
existing local data. Renew OAuth with owner-only Space grants. Create/verify a
personal Space only during an explicitly authorized migration, not during a
review or verification read. Retain Turso projections until independent typed-row
verification and recovery rehearsal pass. An existing public record cannot be
made private by copying it: previous replicas remain public. Removing old public
records is a separate, bounded cleanup after the private destination is verified.

Hosted migration and deployment require actual PDS support, renewed authorization,
and Chrome/CLI acceptance. Local tests are not evidence of a live migration.

## Protocol references

- [Spaces data guide](https://atproto.com/guides/spaces-data)
- [Current proposal source](https://raw.githubusercontent.com/bluesky-social/proposals/main/0016-permissioned-data/README.md)
- [Create-only record API](https://github.com/bluesky-social/atproto/blob/main/lexicons/com/atproto/space/createRecord.json)
- [Space transaction API](https://github.com/bluesky-social/atproto/blob/main/lexicons/com/atproto/space/applyWrites.json)

The protocol is evolving. Pin and validate the wire contract against current
upstream schemas, including owner OAuth reads, Space policy, and URI syntax.
