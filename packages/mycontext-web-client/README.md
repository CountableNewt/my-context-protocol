# `@samclemente/mycontext-web-client`

Typed XRPC client for [MyContextProtocol](https://tangled.org/samclemente.me/my-context-protocol),
the service that turns a repository of `SKILL.md` files into an MCP endpoint with
webhooks and custom domains. Every method's input and output is typed from the
service's lexicons, and the client refuses non-HTTPS origins (except loopback for
local development).

## Install

From npm (also browsable on [npmx](https://npmx.dev/package/@samclemente/mycontext-web-client)):

```bash
npm install @samclemente/mycontext-web-client
# or: bun add / pnpm add / yarn add
```

From [ATPkgs](https://atpkgs.easrng.net/), the AT Protocol package registry:

```bash
npx atpkgs add @samclemente.me/mycontext-web-client
```

ATPkgs adds the dependency as `@samclemente.me/mycontext-web-client` (an npm alias backed by its registry), so
import from that name when installing this way.

## Usage

```ts
import { XRPCClient, XRPCError, XRPC_SERVICES } from "@samclemente/mycontext-web-client";

// The transport adds method-scoped service authorization for the service DID.
// PDS OAuth access tokens belong at the PDS, never at these endpoints.
const client = new XRPCClient("https://mycontext.example", {
  fetch: (request) => fetch(request, { headers: { authorization: `Bearer ${token}` } }),
});

try {
  const { projects } = await client.call("dev.mycontextprotocol.project.listProjects", {});
} catch (error) {
  if (error instanceof XRPCError) console.error(error.status, error.message);
}
```

Types are also available on their own from `@samclemente/mycontext-web-client/types`, and the client from
`@samclemente/mycontext-web-client/xrpc`. The package ships ESM with TypeScript declarations and has no runtime
dependencies.

## Versioning

Releases follow [Semantic Versioning](https://semver.org/) and are recorded in
[CHANGELOG.md](./CHANGELOG.md). Each release is tagged `web-client-vX.Y.Z` on
[Tangled](https://tangled.org/samclemente.me/my-context-protocol/tags) and published to npm as
`@samclemente/mycontext-web-client` and to ATPkgs as `@samclemente.me/mycontext-web-client`:

```bash
cd packages/mycontext-web-client
npm publish        # prepack builds dist/
npx atpkgs publish
git tag -a web-client-vX.Y.Z -m "@samclemente/mycontext-web-client X.Y.Z" && git push origin web-client-vX.Y.Z
```

## License

MIT © [Sam Clemente](https://samclemente.me). See [LICENSE](./LICENSE).
