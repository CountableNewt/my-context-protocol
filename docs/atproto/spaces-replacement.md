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

Retain commit-chain ancestors and pin the original root CID. Every payload key
binds its unique successor slot; later valid generations cannot revive retired
keys. Physical collection checks this identity and current receipts before deleting
unreachable payloads. This deliberately writes a complete snapshot per transition,
which increases remote writes and needs hosted latency acceptance. Unconditional
Space deletion is never presented as repository compare-and-swap.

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

### Schema authority and permission retirement

The new `dev.mycontextprotocol.space` namespace requires its own
`_lexicon.space.mycontextprotocol.dev` TXT delegation to the reviewed schema
authority DID. There is no parent delegation fallback. Use `cmd/lexicon --dry-run`
to review the complete DNS manifest, then publish and independently verify the
Space declaration, private request-history schema, and private permission set.

`dev.mycontextprotocol.data.authRecords` remains resolvable but grants no
permissions. Updating an already-published copy requires the narrowly scoped
revoke-all retirement supported by the schema publisher. This exception applies
only to that exact prior public product permission set; it cannot add grants or
change unrelated permissions. The new `dev.mycontextprotocol.space.authRecords`
set grants owner-only `read_self`, immutable record creation/deletion, and personal
Space creation. Previously issued sessions need renewed Spaces authorization;
retiring a schema does not retroactively revoke a still-valid OAuth access token.

## Protocol references

- [Spaces data guide](https://atproto.com/guides/spaces-data)
- [Reviewed proposal source](https://github.com/bluesky-social/proposals/blob/9624615ac48b9c77ee1a37967e3dc8c13865dfc9/0016-permissioned-data/README.md)
- [Create-only record API](https://github.com/bluesky-social/atproto/blob/25646b66e8589f8b39b9e03bb2bd03143132a44d/lexicons/com/atproto/space/createRecord.json)
- [Space transaction API](https://github.com/bluesky-social/atproto/blob/25646b66e8589f8b39b9e03bb2bd03143132a44d/lexicons/com/atproto/space/applyWrites.json)

The protocol is evolving. Pin and validate the wire contract against current
upstream schemas, including owner OAuth reads, Space policy, and URI syntax.
