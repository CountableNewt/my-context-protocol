# Tangled push sync verification — 2026-11-27

Issue: https://tangled.org/samclemente.me/my-context-protocol/issues/43

## Implementation

Implementation waypoint `d304ee3` is pushed to the existing feature branch on
canonical Tangled. Native Go handles private encrypted signing configuration,
signed receipt acceptance and bounded processing; the web service awaits Vercel
Queue publication before acknowledging a push. Queue messages contain only event
IDs. Provider locking, lifecycle and current actor/repository/branch checks
prevent stale hooks from operating after reconnection or revocation.

The initial owner API/CLI supported manual configuration. The follow-up below
replaces manual registration with automatic owner-authorized provisioning. Operational instructions
are in [the runbook](../runbooks/tangled-push-sync.md).

## Migration and deployment

- Production project: `prj_jC1eRUJ0CHZvHp7Eej3AUAS4yUq7`.
- Explicit additive migration: `021_tangled_webhook_dispatch`.
- Isolated operator deployment: `dpl_FZx7A6SCQUS5hFRqKpSeJee7uE5i`.
- Its build printed `Schema migration complete. No account data was replaced.`
  The operator deployment was not promoted. Credentials were not extracted.
- Application deployment: `dpl_6fiQSWKwW3yYabEJABbKNitZZpHJ`, promoted to
  production after checks passed.
- Queue consumer is deployed in `iad1`, timeout 120 seconds, with the configured
  `queue/v2beta` trigger and 16,384-delivery budget. A direct consumer request
  returned 404 even with deployment-protection bypass; it is not a public API.
- A first operator attempt using `--local-config` built the normal application;
  no migration success was assumed from it. The successful operator used an
  isolated committed-source copy with the operator config as its root file.

## Controlled hosted acceptance

An owner-authorized hook configuration was created for My Skills project
`270904D0-0F54-43B8-882A-7287CA61FA90`, repository
`did:plc:q22mwin7t5blmxvh4ssmftfp`, branch `main`. Signing material is encrypted
in private storage and was not printed or committed.

A controlled signed POST to the production public receiver returned 202 in
2.07 seconds. The durable queue completed publication without manual sync calls:

- Receipt: `de71c882cd2b59d31c057d80b0d0bfb9bb75d5132e503921989077df403ced43`.
- Job: `4E5BBFF6-890B-49AA-B4B0-F48FA8DF1508`.
- Release: `B6B7D4DC-B35E-4BB7-B470-38168EE65638`.
- Source revision: `479c7cebcde70922655aa38804952a94f01030db`.
- Receipt reached `ready`; the release is active and validation reports zero
  errors and zero warnings.

Hosted rejection/replay checks:

| Case | Result |
| --- | --- |
| Missing or incorrect signature | 401 |
| Valid signature, another branch | 200, ignored |
| Valid signature, wrong repository | 400 |
| Repeat the same commit notification | 202, same ready receipt/job/release |

Owner status reads briefly returned the expected 409 account-session contention
while publication ran; retrying reads succeeded. No failed status read was
reported as a failed sync.

## Checks and remaining acceptance

Final full `scripts/ci.sh` passed: Go format/vet/race/build, 38 CLI Python tests,
323 frontend tests across 49 files, frontend typecheck/lint/production build,
115 schemas/79 operation mappings, and six generator tests. Two pre-existing
frontend navigation lint warnings remain. The queue SDK region warning found
during the first build was fixed with an explicitly shared `iad1` client.

Independent review found no code blockers. Tests include raw-body signature
verification, owner/scope isolation, secret non-disclosure, commit deduplication,
enqueue uncertainty, queue retries, publication provenance across rapid pushes,
rotation/revocation, lifecycle changes and repository-lock contention.

Chrome confirmed an authenticated owner session can open the skills repository's
New webhook form; its spindle is already `did:web:spindle.tangled.network`.
External hook registration and an actual spindle-originated push delivery remain
pending. The controlled signed POST proves the receiver/queue/publication path,
not that Tangled has registered or delivered the hook. Keep issue 43 open until
that final integration step is observed.

## Automatic provisioning follow-up

Repository connection now provisions the push-only hook using the linked owner's
method-bound service authorization. Repository identity and spindle origin are
resolved through authenticated Tangled metadata; redirects and arbitrary callback
origins are rejected. Project creation also retains setup intent across pending
connection hydration. Existing projects can enable automatic sync from repository
settings. Existing sessions may need one normal OAuth renewal; new authorizations
include the five exact reviewed Tangled methods when the feature is enabled.

Migration `022_tangled_webhook_registration` adds private registration state and
remote hook identity without modifying migration 021 or replacing signing data.
An uncertain create is recovered by the exact unique callback URL. Local
revocation precedes upstream cleanup; cleanup verifies both the stored remote ID
and callback URL before deleting a hook. No signing secret is returned by the
automatic setup response.

Automatic provisioning waypoints `7ba36d3` and `a19ec45` are on canonical Tangled.
Frontend checks pass with 338 tests across 50 files, typecheck, lint and production
build. The two existing navigation lint warnings remain.

Migration 022 completed in unaliased operator deployment
`dpl_2uV5RyzXUV4CPJXFPkqmeLffB5dG`; its log confirms no account data was replaced.
The full suite caught that snapshot tooling originally recognized only CREATE
statements in shipped additive migrations. Waypoint `5f4204e` fixes recovery tooling to recognize only exact completed
shipped ADD COLUMN schemas while preserving typed-row and foreign-key validation
and older backups. New pre/post-022 snapshot round trips preserve ciphertext and
registration state; partial migrations and unknown columns are rejected.

Final full `scripts/ci.sh` passed, including all Go race tests/builds, 38 CLI
Python tests, 338 frontend tests, typecheck/lint/build and generated contracts.
Application deployment `dpl_EQzhaecNgFW8JxB85ZcFfY8saghS` was promoted after
these checks. Staged public OAuth metadata includes all five exact methods.

An owner-authorized setup call for the existing My Skills project returned
`registration_state=authorization_required` and
`registration_error=WebhookAuthorizationRequired`, with `enabled=true` and no
secret, remote hook ID or spindle ID. Its older OAuth session needs renewal via
**Authorize Automatic Sync** in project Repository settings. Registration resumes
after that normal owner consent. No external hook registration or actual
spindle-originated push is claimed yet; issue 43 remains open for that acceptance.
