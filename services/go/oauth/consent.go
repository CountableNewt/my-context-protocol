package oauth

// The tenant-hosted page is self-contained; only this nonce-bearing style is allowed.
const consentPage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>Authorize MCP Client · MyContextProtocol</title>
<style nonce="%s">
:root{color-scheme:light dark;--bg:#fafafa;--fg:#171717;--muted:#646464;--card:rgba(255,255,255,.82);--border:rgba(0,0,0,.1);--primary:#262626;--on-primary:#fafafa}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;min-height:100svh;display:grid;place-items:center;padding:32px 20px;background:radial-gradient(ellipse at top,rgba(120,120,120,.09),transparent 65vh),var(--bg);color:var(--fg);font:14px/1.6 ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,"Liberation Mono","Courier New",monospace}
main{width:100%%;max-width:480px}
.brand{display:flex;align-items:center;gap:12px;margin-bottom:28px;font-weight:600;letter-spacing:-.04em}
.mark{display:grid;place-items:center;width:36px;height:36px;border:1px solid var(--border);border-radius:10px;background:var(--card);font-size:15px}
.card{padding:32px;border:1px solid var(--border);border-radius:18px;background:var(--card);box-shadow:0 12px 48px rgba(0,0,0,.05);backdrop-filter:blur(20px)}
.eyebrow{margin:0 0 12px;color:var(--muted);font-size:11px;letter-spacing:.1em;text-transform:uppercase}
h1{margin:0 0 12px;font-size:24px;line-height:1.3;letter-spacing:-.06em}
.intro{margin:0;color:var(--muted)}
dl{margin:28px 0;border:1px solid var(--border);border-radius:10px}
dl div{padding:14px 16px}
dl div+div{border-top:1px solid var(--border)}
dt{margin-bottom:4px;font-size:11px;color:var(--muted)}
dd{margin:0;overflow-wrap:anywhere;font-weight:500}
code{font:inherit}
.notice{margin:0 0 24px;color:var(--muted);font-size:12px}
.actions{display:flex;gap:10px}
button{font:inherit;font-weight:600;border:1px solid var(--border);border-radius:8px;padding:11px 16px;cursor:pointer;min-height:44px}
button[value=approve]{flex:1;background:var(--primary);color:var(--on-primary)}
button[value=deny]{background:transparent;color:var(--fg)}
button:hover{filter:brightness(.9)}
button:focus-visible{outline:2px solid var(--fg);outline-offset:4px}
footer{margin-top:20px;text-align:center;color:var(--muted);font-size:11px}
@media(prefers-color-scheme:dark){:root{--bg:#171717;--fg:#fafafa;--muted:#aaa;--card:rgba(38,38,38,.82);--border:rgba(255,255,255,.12);--primary:#ebebeb;--on-primary:#262626}}
@media(max-width:400px){body{padding:24px 16px}.card{padding:24px}h1{font-size:22px}.actions{flex-direction:column}button{width:100%%}}
@media(prefers-reduced-transparency:reduce){.card{backdrop-filter:none;background:var(--bg)}}
</style></head><body><main>
<div class="brand"><span class="mark" aria-hidden="true">&gt;_</span>MyContextProtocol</div>
<section class="card" aria-labelledby="consent-title">
<p class="eyebrow">Connection request</p><h1 id="consent-title">Authorize MCP Client</h1>
<p class="intro">An MCP client is requesting access to your project. Review the permissions before continuing.</p>
<dl><div><dt>Project</dt><dd>%s</dd></div><div><dt>Permissions</dt><dd><code>%s</code></dd></div></dl>
<p class="notice">Only approve if you started this connection and trust the client requesting access.</p>
<form method="post" action="/oauth/consent">
<input type="hidden" name="pending" value="%s">
<input type="hidden" name="consent_token" value="%s">
<div class="actions"><button name="decision" value="approve">Approve</button><button name="decision" value="deny">Deny</button></div>
</form></section><footer>Review access. Stay in control.</footer>
</main></body></html>`
