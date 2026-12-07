# MyContextCLI

MyContextCLI (`myctx`) is the Go CLI for MyContextProtocol. It exposes every current account,
project, and administrator management route to people and agents. Success output
is JSON on stdout; errors are readable text on stderr by default. Add `--json`
for structured errors in agent scripts. It uses Go and the pinned Indigo SDK for ATProto OAuth and service authorization.

## Install

The Homebrew formula lives in this monorepo:

```sh
brew tap mycontextprotocol/tap https://tangled.org/samclemente.me/my-context-protocol
brew install mycontextprotocol/tap/myctx
brew upgrade mycontextprotocol/tap/myctx
```

Versioned binaries for Apple Silicon/Intel macOS and arm64/amd64 Linux are served
through `/cli/download/vVERSION/OS/ARCH` on `https://mycontextprotocol.dev`.
`https://mycontextprotocol.dev/cli/latest` returns the current release manifest.
Homebrew pins each archive's SHA-256; downloads redirect directly to the public
release store. The tap uses this repository's root `Formula/` directory.

An earlier source install in `~/.local/bin` can precede Homebrew on `PATH`.
Preserve that executable as a backup before switching it to Homebrew's stable
`opt/myctx/bin/myctx` path; do not link to a versioned Cellar directory.

For a local source build:

Requires Go 1.26 or newer to build on macOS or Linux. Tests also require Python 3. From this repository:

```sh
cd apps/context
make install                     # installs ~/.local/bin/myctx (must be on PATH)
# Or: make build                 # produces bin/myctx
myctx version
```

After a successful install, `myctx` is available from any working directory.
The installer checks that its destination is on `PATH` before building. If needed,
run `export PATH="$HOME/.local/bin:$PATH"`, add that line to `~/.zshrc` (or your
shell's startup file), and rerun `make install`. No shell configuration is edited
automatically. A custom destination is supported with `make install BINDIR=/path/on/PATH`
or `PREFIX=/prefix` (installs into `/prefix/bin`); use an absolute destination
whose exact spelling appears as a `PATH` entry.

Build a versioned binary with `make build VERSION=0.1.0`. The installed executable needs no additional runtime. Cross-compile with Go’s `GOOS` and `GOARCH` environment variables; release builds disable CGO.

## Authenticate

Authentication selects the API transport. GitHub browser login and imported cookie
sessions use REST. ATProto OAuth and explicitly supplied service tokens use XRPC;
the CLI never retries a failed command using another transport.

For ATProto, first link the identity to your MyContextProtocol account, then run:

```sh
myctx auth login --provider atproto --handle YOUR_HANDLE --service-did did:web:mycontextprotocol.dev#mycontextprotocol
myctx projects list
```

Use the exact service DID reference configured by your deployment. ATProto login
uses a local OAuth callback with PKCE and DPoP. Subsequent commands obtain a fresh,
short-lived service token bound to the requested NSID. OAuth refresh credentials
are stored privately in the selected profile; `MYCTX_SERVICE_DID` can provide the
audience. Existing cookie profiles remain compatible with REST. Signing in switches the selected
profile to the chosen authentication method. `auth logout` revokes the PDS OAuth
credentials for ATProto login or the account session for REST login before clearing
the saved credential.

For a single command, `MYCTX_TOKEN` supplies an externally obtained method-bound
service token and selects XRPC. The token must target that command’s NSID and the
deployment’s service audience; mutations consume their token once. This is separate
from `MYCTX_SESSION`, which selects REST. An explicit token takes precedence over
a session; an explicit environment session overrides a saved OAuth profile.


MyContextCLI uses the hosted account API at `https://mycontextprotocol.dev/api`
by default. Start with:

```sh
myctx auth login
myctx auth status
```

For a Vercel branch preview, set `--url https://YOUR_PREVIEW.vercel.app/api`,
`MYCTX_URL`, or a saved profile URL. The `/api` suffix explicitly selects the
unified application API; it is preserved for login, handoff confirmation and all
management requests. Plain origins such as `http://localhost:8080` keep the legacy
gateway routing contract for self-hosting and existing Railway profiles. No API
prefix is inferred from a hostname and requests are never retried against a second
path. Personal tenant MCP endpoints do not provide the management API.

To move a saved hosted profile after the Vercel cutover:

```sh
myctx config set --url https://mycontextprotocol.dev/api
myctx auth login
```

Changing the API base clears its stored credential and project selection. Existing
root-only profiles continue to work with gateways that still expose root API routes.

Login opens GitHub in your browser. MyContextCLI binds an ephemeral port on
`127.0.0.1`, validates a random callback nonce, exchanges the single-use handoff,
and stores the account session in your local config file. `--no-browser` prints
the login URL for manual opening on the same machine. Login expires after five
minutes; Ctrl-C cancels. Browser login requires the gateway's `/auth/cli/github`
route included in this change. The CLI checks that the gateway supports CLI
authentication before opening a browser, so a missing route produces an immediate
error. Hosted browser login still requires deployment of the accompanying gateway
changes. Until those changes are deployed, use session import instead.

The gateway supplies its configured frontend origin during login so subsequent
mutations satisfy the existing CSRF policy. Older gateways/session imports need
`--web-url https://YOUR_DASHBOARD_ORIGIN` or `MYCTX_WEB_URL`.

For an existing account session:

```sh
# Pipe the raw vapor-session cookie value from a secure credential source:
credential-source | myctx auth login --session-stdin --web-url https://YOUR_DASHBOARD_ORIGIN
```

For ephemeral agent/CI authentication, inject `MYCTX_SESSION` and, when required,
`MYCTX_WEB_URL` from a secret manager. Set `MYCTX_URL` when overriding the hosted
account API. A project MCP API key is not an
account administration credential. MyContextCLI does not read stdin unless explicitly
requested with `--session-stdin` or `--data -`. It never asks interactive questions.
`auth logout` revokes the active session and removes the stored credential;
unset `MYCTX_SESSION` (and legacy `CONTEXT_SESSION`, if set) separately if you
provided it through the environment.

Config lives at the platform user-config directory under `myctx/config.json`
(macOS: `~/Library/Application Support/myctx/config.json`). `--config FILE` or
`MYCTX_CONFIG` overrides it (the flag takes precedence). New directories use mode 0700 and files mode 0600
on Unix. If the new default file does not exist and the old
`context/config.json` file does, MyContextCLI transparently continues using the old
file, preserving saved sessions and profiles. Explicit config paths bypass this
default-path fallback. Sessions are plaintext in this private file; use environment injection
when persistence is undesirable. Config writes are atomic. Concurrent writes to
the same config file are not supported.

Environment variables use the `MYCTX_*` prefix: `MYCTX_URL`, `MYCTX_WEB_URL`,
`MYCTX_SESSION`, `MYCTX_PROFILE`, `MYCTX_PROJECT`, and `MYCTX_CONFIG`. The previous
`CONTEXT_*` names remain supported as fallbacks when their corresponding
`MYCTX_*` variable is unset or empty. In particular, `MYCTX_CONFIG` takes priority
over `CONTEXT_CONFIG`. The repository folder and Go module remain `apps/context`;
the executable is `myctx`.

## Profiles and defaults

```sh
myctx --profile development config set --url http://localhost:8080 --web-url http://localhost:3000
myctx --profile development auth login
myctx --profile development config set --project PROJECT_UUID
myctx --profile development projects get
myctx config show
```

Flags take precedence over environment variables, which take precedence over the
selected profile, then the hosted API default `https://mycontextprotocol.dev/api`.
An existing profile with an explicit URL keeps that URL. Profile defaults to
`default` (`MYCTX_PROFILE` overrides it).
`--id` overrides `--project`, then `MYCTX_PROJECT`, then the stored project.
Credentials and project defaults are scoped to the complete API base URL, including `/api` when present. Changing a
profile's URL clears its stored session and project. `config show` reports whether
a credential is present without exposing its value.

## Agent discovery and requests

Help follows the command arguments: `myctx` lists top-level categories, `myctx
auth` lists only authentication commands, and `myctx auth me --help` describes
that command. `myctx help auth` and `myctx auth --help` show the same scoped help.
Help works offline without a configured profile. Use `myctx commands` for the
complete machine-readable operation registry.

```sh
myctx help
myctx projects --help
myctx commands                  # JSON XRPC and REST operation registry
myctx api operations            # same registry
myctx projects list --compact
myctx projects create --data '{"name":"My Skills","slug":"my-skills"}'
myctx projects update --id PROJECT_UUID --set 'name="Shared Skills"'
myctx repos connect --id PROJECT_UUID --data '{"owner":"example","repo":"skills","branch":"main"}'
myctx projects sync --id PROJECT_UUID
myctx releases list --id PROJECT_UUID
myctx releases validation --id PROJECT_UUID --release-id RELEASE_UUID
myctx releases activate --id PROJECT_UUID --release-id RELEASE_UUID
myctx skills list --id PROJECT_UUID --release-id RELEASE_UUID
myctx runtime update --id PROJECT_UUID --data @runtime-settings.json
myctx logs list --id PROJECT_UUID --query limit=100 --query offset=0
myctx skills usage --id PROJECT_UUID --query page=1 --query page_size=100
```

Flags can appear before or after command words. All response fields and server
validation error details are available with `--json`, including exact JSON integers. Empty successful
responses emit `{"ok":true}`. Non-JSON responses become `{"result":"..."}`.
There are no automatic retries: mutations run once. Set `--timeout 60s` to override
the default 30-second HTTP timeout. Responses are bounded to 32 MiB and request
files/stdin to 8 MiB. Lists follow server pagination: logs use `limit` and `offset`;
skill usage uses `page` and `page_size`. The CLI returns one page per invocation.

Use `--data` for a JSON literal, `--data @file.json` for a file, or `--data -` for
stdin. Repeated `--set field=JSON` merges top-level fields into an object; strings
must be JSON-quoted. Repeated `--query key=value` adds query parameters. Existing
backend schemas govern payload validation; complex runtime/skill payloads can be
passed unchanged from files. No private fields are removed from successful API
responses: API-key creation intentionally returns the secret once.

| Group | Commands |
| --- | --- |
| `auth` | `login`, `status`, `me`, `logout` |
| `dashboard` | `summary`, `timeseries` |
| `projects` | `list`, `create`, `get`, `update`, `set-active`, `summary`, `timeseries`, `sync` |
| `catalog` | `get`, `update` |
| `repos` | `connection`, `connect` |
| `releases` | `list`, `activate`, `validation` |
| `skills` | `list`, `update`, `writeback`, `usage` |
| `runtime` | `get`, `update` |
| `keys` | `list`, `create`, `update`, `revoke` |
| `logs` | `list` |
| `domains` | `get`, `set`, `verify` |
| `github` | `repos`, `install` |
| `admin` | `metrics`, `timeseries`, `rollup-refresh`, `lookup`, `privileged-accounts`, `account-flags` |

Project commands use `--id` (or default project). Release commands additionally
use `--release-id`; skill modifications use `--compiled-skill-id`; key update and
revoke use `--key-id`. GitHub App installation uses `--query project_id=PROJECT_UUID`.
Administrator operations retain the server's privilege checks.

Common payloads:

| Operation | JSON body |
| --- | --- |
| `projects create` | `{"name":"Skills","slug":"skills"}` |
| `projects update` | `{"name":"New Name"}` |
| `catalog update` | `{"markdown":"# Skills"}` (empty markdown resets) |
| `repos connect` | `{"owner":"org","repo":"skills","branch":"main"}` |
| `keys create` / `keys update` | `{"name":"Agent"}` |
| `domains set` | `{"hostname":"context.example.com"}` |
| `admin lookup` | `{"github_login":"example"}` (also `github_id` or `email`) |
| `admin account-flags` | `{"account_id":"UUID","is_admin":false}` |

`skills writeback` creates an external branch and draft pull request; invoking
that command authorizes that action. GitHub installation returns its browser URL. HTTP
redirects are never followed with account credentials.

For API operations beyond the named registry:

```sh
myctx api GET /projects
myctx api PATCH /projects/PROJECT_UUID --data @project.json
```

With ATProto authentication, named commands use `/xrpc/<NSID>` on the configured
origin (the legacy `/api` suffix is removed). Queries use GET; procedures use POST,
with identifiers such as `project_id` in their declared query or JSON fields. Raw
XRPC calls are also available:

```sh
myctx xrpc dev.mycontextprotocol.project.listProjects
myctx api GET /xrpc/dev.mycontextprotocol.project.getProject --query project_id=PROJECT_UUID
```

`commands` includes `nsid`, XRPC `method`/`path`, and `rest_method`/`rest_path`
for discovery. Provider installation and health checks retain their native routes.

REST raw requests stay on the configured API base URL; operation paths such as `/projects` are relative to its optional `/api` prefix. This is an application control
CLI; tenant MCP protocol calls, inbound webhooks, internal infrastructure routes,
and browser callback endpoints are not named management commands. Agent shells
can run this CLI directly; it does not require a model-provider account.

Exit codes: `0` success, `1` transport/server error, `2` invalid arguments,
`3` HTTP 401, `4` HTTP 403, `130` interrupted. Default errors include a message,
HTTP status when available, useful server detail, and a next-step hint. Use the
global `--json` flag anywhere among command arguments to retain machine-readable
errors with `code`, `error`, and, for HTTP errors, `status` and original JSON
`details`. Successful output stays JSON with either format. For example:

```sh
myctx --json projects list
```

## Development

### Publishing a CLI release

Run the existing CI checks first, select an exact committed CLI source revision,
and supply the dedicated release-store `BLOB_READ_WRITE_TOKEN` from the release
publisher's secret store. Do not pull unrelated production environment secrets.

```sh
make -C apps/context release VERSION=0.2.0 RELEASE_SOURCE=FULL_GIT_COMMIT_SHA
```

This builds all four CGO-disabled binaries from that Git revision, packages the
executable and MIT notice with normalized archive metadata, checks every size and
digest, publishes immutable objects, then generates `Formula/myctx.rb`. Each
upload is checked through its public URL before the manifest is published last.
An existing object is accepted only if its exact bytes match; releases are never
overwritten. After reviewing the generated formula, commit it on the feature
branch and merge through Tangled. Tag the exact source with `myctx-vVERSION`.

For interrupted publication, reuse the complete local `.releases/VERSION`
directory with `release-publish`; it verifies matching remote files and does not
rebuild or replace existing artifacts. `release-formula` can regenerate a formula
from the verified local manifest without publishing.

Set production `CLI_RELEASE_BASE_URL` to the public Blob store origin and
`CLI_RELEASE_VERSION` to the newly verified version, then stage and promote the
application. The download routes need only this public configuration; they never
use upload credentials. Verify `/cli/latest`, all archive digests, `brew install`
and `brew test` before considering the release complete. Publishing remains an
explicit operator action and can run from an authenticated CI job using the same
commands; commits to application code do not automatically publish a CLI release.

The first public release is `0.1.0`, built from the exact CLI source tagged
`myctx-v0.1.0`. Full monorepo CI passed. Public manifest and archive checksums were
verified for all four platforms; Homebrew tapped this Tangled monorepo, installed
the Apple Silicon package and passed `brew test`. Linux and Intel archives were
cross-compiled and their hosted bytes verified, without claiming native runtime
acceptance on those platforms.

```sh
make check
make test
make build
```

The registry coverage tests read `lexicons/operations.json` and verify that every
account/admin XRPC operation has a CLI alias and the correct request shape. Tests therefore
run from the monorepo checkout. The CLI checks run Go formatting, vet, race tests,
and executable integration tests against isolated loopback HTTP servers. The latter cover
browser authentication, session storage, credential isolation, redirects, JSON precision,
request handling and error output. `make build VERSION=...` embeds the version into the
standalone executable. Build metadata is injected with Go linker flags without modifying source files.

### Tangled and owner records

The existing `repos connect` and `skills writeback` commands dispatch through the
connected provider. Named Tangled commands preserve its native owner DID:

```sh
myctx tangled repos --query cursor=NEXT_CURSOR
myctx tangled connect --project PROJECT_ID --data '{"repo_owner":"did:plc:OWNER","repo_name":"skills","branch":"main","is_private":true}'
```

`tangled connect` pins `provider=tangled`; a contradictory provider is rejected
before sending a request. Link the ATProto identity before connecting a repository.
Private repository access is verified by the service. Migrating project metadata
to a private Space requires a separate destination review.

Review every inventory page and the exact private Space destination before migrating:

```sh
myctx publication review --project PROJECT_ID --query limit=25
myctx publication review --project PROJECT_ID --query cursor=25 --query limit=25
myctx publication publish --project PROJECT_ID --data '{"review_digest":"EXACT_REVIEWED_DIGEST","public":false,"private":true,"space_uri":"EXACT_REVIEWED_SPACE_URI","telemetry":false}'
myctx publication verify --project PROJECT_ID --timeout 60s
myctx publication reconcile --project PROJECT_ID
myctx publication conflict --project PROJECT_ID
```

Public publishing is unavailable. `private=true` authorizes only the reviewed
Space URI and digest. Existing telemetry and request history require separate
`telemetry=true` consent; prior opt-in is insufficient. Credentials and operational
state remain in the application’s private database. A changed digest requires a fresh review. A pending response is
incomplete; repeat the exact request to continue its durable bounded work.
Reconciliation also supports bounded retries.

Discard a superseded mutation only after inspecting its current conflict:

```sh
myctx publication discard --project PROJECT_ID --data '{"intent_id":"REVIEWED_INTENT","expected_current_cid":"REVIEWED_CURRENT_CID","action":"discard"}'
```

No command discards conflicts automatically. Resumable mutations should continue
through their original operation. The operator-only Go `cmd/records` tool provides
independent reconstruction verification and environment-bound migration inventories.

### Tenant runtime and guideline feedback

Account management credentials and tenant runtime credentials are separate. Tenant
commands require the project's actual mapped MCP origin, supplied explicitly with
`--tenant-url` or `MYCTX_TENANT_URL`. They never read account profile credentials,
`MYCTX_SESSION`, `MYCTX_TOKEN`, `MYCTX_URL`, or the account's default project. The
origin has no `/api` or `/mcp` suffix. HTTPS is required except for loopback tests.

Inject a project API key through `MYCTX_TENANT_KEY` to use native MCP at `/mcp`:

```sh
myctx tenant resolve --tenant-url https://YOUR_PROJECT_HOST --data '{"request":"Improve our deployment guidelines from user feedback"}'
myctx tenant get-skill --tenant-url https://YOUR_PROJECT_HOST --data '{"skill_id":"deployment-guide","version":"EXACT_OBSERVED_VERSION"}'
myctx tenant feedback --tenant-url https://YOUR_PROJECT_HOST --data @feedback.json
myctx tenant usage --tenant-url https://YOUR_PROJECT_HOST --data @usage.json
```

Alternatively inject `MYCTX_TENANT_TOKEN` with an externally obtained service
bearer token bound to the exact agent NSID and service audience. This uses tenant
XRPC. `--tenant-key` and `--tenant-token` are explicit command-line equivalents;
provide exactly one credential kind. Credentials are never stored by these
commands. A saved account OAuth profile is deliberately not reused for another
host. `myctx xrpc dev.mycontextprotocol.agent.getSkill --tenant-url ... --data ...`
and `myctx api POST /xrpc/dev.mycontextprotocol.agent.getSkill --tenant-url ...`
use the same explicit tenant credential handling. Named commands appear in
`myctx commands` and `myctx help tenant`.

The tenant group also includes `discover`, `capabilities`, `catalog`, `tools`,
`resources`, `prompts`, `read-resource`, `get-prompt`, `subscribe`, and `unsubscribe`.
Use `--data` or repeated `--query key=value` for arguments; procedure fields cannot
be repeated. Native tool results emit their structured content as JSON. MCP error
results fail the command, including errors returned with HTTP 200. Mutations run
once; usage retries require the original stable `report_id`. Feedback returns a
stored draft, not a claim that an external issue was created.

`auth logout --session-id ...` requires XRPC authentication. REST targeted logout
is rejected before sending a request so it cannot revoke the wrong current session.
GitHub App installation requires a REST session; use a separate GitHub login profile
when account management otherwise uses ATProto authentication.

### Complete a guideline improvement from user feedback

Use account authentication for the inbox and repository changes; tenant operations
above verify what agents actually receive. Account feedback reporting also accepts
the same observed skill/version evidence payload as `tenant feedback`:

```sh
myctx feedback report --id PROJECT_UUID --data @feedback.json
myctx feedback list --id PROJECT_UUID --query status=open --query limit=25 --query offset=0
myctx feedback get --id PROJECT_UUID --feedback-id FEEDBACK_UUID
myctx feedback update --id PROJECT_UUID --feedback-id FEEDBACK_UUID --data '{"status":"acknowledged","expected_revision":0}'
myctx skills source --id PROJECT_UUID --query path=guidelines/deploy/SKILL.md > source.json
```

Inbox entries include the observed version, evidence, current triage status, and
revision. Read that revision before each update. A stale `expected_revision` fails
with a conflict instead of overwriting another agent's or user's triage. A
resolved entry requires a nonempty explanation and a corrected version in the
project's active ready release; a completed same-project source proposal may be
linked with `source_proposal_id`. Resolution defaults to `resolution_kind=updated`.
When the correction removes an obsolete guideline, set `resolution_kind=removed`
and omit `resolved_version`; the active ready validated release must no longer
contain a ready skill with the observed skill ID. Both resolution kinds reject
archived projects and absent, malformed, or failed latest validation reports.

`skills source` returns the exact authored file in `source` plus its Git `revision`
and SHA256 `checksum`. To prepare a reviewable source change, save the returned
source, edit that whole file while preserving its frontmatter, and construct the
proposal from the original guards:

```sh
python3 - <<'PY'
import json
from pathlib import Path
original = json.loads(Path("source.json").read_text())
Path("SKILL.md").write_text(original["source"])
PY
# Edit SKILL.md using the user's requested correction, preserving frontmatter.
python3 - <<'PY'
import json
import uuid
from pathlib import Path
original = json.loads(Path("source.json").read_text())
proposal = {
    "operation_id": str(uuid.uuid4()),
    "action": "update",
    "path": original["path"],
    "expected_revision": original["revision"],
    "expected_checksum": original["checksum"],
    "source": Path("SKILL.md").read_text(),
    "title": "Correct deployment guidance from user feedback",
}
Path("proposal.json").write_text(json.dumps(proposal))
PY
myctx skills propose-source --id PROJECT_UUID --data @proposal.json --timeout 90s
myctx skills proposals --id PROJECT_UUID --query operation_id=OPERATION_UUID
```

The `source` field is the complete authored UTF-8 file, including frontmatter.
Do not use compiled `skill_body` as a replacement for the original source. An
update or delete requires the exact original checksum and connected-branch commit
revision. A create uses `action=create`, a new normalized `SKILL.md` path, full
`source`, and the current exact branch revision; omit `expected_checksum`. A delete
uses `action=delete` and both guards, with no `source`. Source changes create an
external review proposal; they do not automatically merge it. Metadata-only
`skills writeback` retains its existing behavior.

Keep `proposal.json` and its operation UUID stable for retries. A completed
operation returns its saved receipt. An uncertain started operation fails rather
than creating a duplicate proposal; inspect its recorded status and the returned
branch identity before taking recovery action. Do not generate another UUID as an
automatic retry. Pagination for `skills proposals` uses `limit` and `offset`.

After the source proposal is reviewed and merged through the repository provider,
sync and verify the resulting ready release:

```sh
myctx projects sync --id PROJECT_UUID --timeout 90s
myctx releases list --id PROJECT_UUID
myctx releases validation --id PROJECT_UUID --release-id RELEASE_UUID
myctx releases activate --id PROJECT_UUID --release-id RELEASE_UUID
myctx tenant get-skill --tenant-url https://YOUR_PROJECT_HOST --data '{"skill_id":"deployment-guide","version":"CORRECTED_VERSION"}'
myctx feedback update --id PROJECT_UUID --feedback-id FEEDBACK_UUID --data '{"status":"resolved","expected_revision":1,"resolution":"Corrected source, validated release, and checked tenant-served instructions","source_proposal_id":"OPERATION_UUID","resolved_release_id":"RELEASE_UUID","resolved_version":"CORRECTED_VERSION"}'
```

Treat validation's pending/unavailable state as incomplete. Inspect the exact
served instructions before closing feedback; the resolution must identify a
corrected version, not the original observed version. Report subsequent actual
usage through `tenant usage` when project telemetry is enabled.

### Project lifecycle controls

```sh
myctx projects set-slug --id PROJECT_UUID --set 'slug="new-project-slug"'
myctx projects archive --id PROJECT_UUID
myctx projects restore --id PROJECT_UUID
myctx projects delete --id PROJECT_UUID
myctx repos disconnect --id PROJECT_UUID
myctx domains remove --id PROJECT_UUID
```

Archiving disables tenant serving and preserves history. Deletion is recoverable:
it disables serving, revokes project credentials, and retains source releases and
project identity. Restore re-enables the project; revoked credentials remain
revoked and need replacement. Deletion does not claim to recall replicated public
records. Repository disconnect preserves releases while removing repository
credentials and connection-scoped policy. A display slug change preserves the
stable tenant routing identity. Custom-domain removal detaches project routing
and verification state without deleting the domain's registration or DNS records.
