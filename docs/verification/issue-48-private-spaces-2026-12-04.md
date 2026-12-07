# Issue 48: private ATProto Spaces

Tracking: https://tangled.org/samclemente.me/my-context-protocol/issues/48

## Result and boundary

Hosted project storage now selects owner-only personal Spaces. The public product
publication path and grant are retired. Metadata, separately selected telemetry,
and request-history metadata use destination-bound consent and private receipts.
Git remains authoritative for skill bodies; credentials and raw diagnostics stay
in application storage. This is implementation evidence, not a live migration.

The migration uses immutable successor slots because Spaces has no conditional
replacement API. Root pinning, typed source guards, independent verification,
bounded recovery, and generation-scoped payload collection protect the cutover.
Every new generation writes a complete snapshot, increasing remote write volume.

## Local checks

- Generated contract check, 118 schema checks, and 9 Python schema regressions.
- Frontend: 51 test files / 341 tests; typecheck, lint and production build.
  Lint retains two pre-existing navigation warnings.
- Go CLI: format, vet, race tests, build, and all 38 Python integration/release tests.
- Backend protocol, OAuth, migration, concurrency, recovery, retention, private
  diagnostics, source-race, root replacement, import and reconciliation regressions.
- Full repository CI passed, including backend format/vet/race/build checks.
  The final product-namespace OAuth filter also passed targeted OAuth/platform
  race tests.

The local full-CI command uses the installed compiler tools explicitly:

```sh
DEVELOPER_DIR=/Library/Developer/CommandLineTools \
GOCACHE=/private/tmp/myctx-spaces-go-cache bash scripts/ci.sh
```

The default environment pointed at a missing Xcode path. Earlier full checks
found outdated CLI public-consent fixtures and a maintenance fixture missing new
consent columns; those regressions were fixed and their targeted checks passed.

## Chrome validation

The actual publication component ran in an isolated temporary Bun harness with
synthetic HTTP responses. No test route, production data, or credentials were
added to the repository. Native Chrome control was used because the Chrome
connector profile was already busy. The harness server and test tab were closed.

- Default metadata migration completed and displayed private-record verification.
- Separate history opt-in sent `public:false`, `private:true`, the exact reviewed
  Space URI, and `telemetry:true`.
- Unsupported-host responses displayed an error and retained safe retry state;
  no public request or verification fallback occurred.
- Desktop 1280×900 and mobile 390×844 showed no component clipping or overlap.
- No relevant console errors or framework overlays were observed.

## Hosted acceptance still required

Publish the Space schema and its namespace DNS delegation, renew OAuth, retain a
verified private recovery snapshot, and migrate explicitly reviewed projects.
Verify actual PDS support, typed rows, recovery, retention and latency before
cutover. No hosted migration, deployment, or historical public-record deletion
was performed. Existing public replicas cannot be recalled by private migration.
