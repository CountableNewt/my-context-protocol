package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tenantRun(t *testing.T, args []string, env map[string]string) (int, string, string) {
	t.Helper()
	var out, diag bytes.Buffer
	code := Run(context.Background(), args, env, strings.NewReader(""), &out, &diag, "test")
	return code, out.String(), diag.String()
}

func TestTenantDiscoveryAndTransportIsolation(t *testing.T) {
	methods := map[string]bool{}
	for _, op := range discoverOperations() {
		methods[op.NSID] = true
	}
	for _, method := range tenantMethods {
		if !methods["dev.mycontextprotocol.agent."+method.nsid] {
			t.Fatal("missing discovery", method.nsid)
		}
	}
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "xrpc", true: "api-key"}[native], func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
					t.Error("account credentials leaked")
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if native {
					if r.URL.Path != "/mcp" || r.Header.Get("X-API-Key") != "tenant-key" || r.Header.Get("Authorization") != "" || r.Header.Get("MCP-Protocol-Version") != "2025-11-25" {
						t.Error("wrong native transport", r.URL, r.Header)
					}
					params := body["params"].(map[string]any)
					if params["name"] != "get_skill" || params["arguments"].(map[string]any)["skill_id"] != "guide" {
						t.Error(body)
					}
					w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"structuredContent":{"instructions":"exact"}}}`))
				} else {
					if r.URL.Path != "/xrpc/dev.mycontextprotocol.agent.getSkill" || r.Header.Get("Authorization") != "Bearer tenant-token" || r.Header.Get("X-API-Key") != "" {
						t.Error("wrong xrpc transport", r.URL, r.Header)
					}
					if body["skill_id"] != "guide" {
						t.Error(body)
					}
					w.Write([]byte(`{"instructions":"exact"}`))
				}
			}))
			defer server.Close()
			config := filepath.Join(t.TempDir(), "config.json")
			// A broken account profile must not prevent explicitly scoped tenant access.
			os.WriteFile(config, []byte("invalid"), 0600)
			env := map[string]string{"MYCTX_CONFIG": config, "MYCTX_SESSION": "account-cookie", "MYCTX_TOKEN": "account-token", "MYCTX_URL": "https://account.example/api", "MYCTX_WEB_URL": "https://account.example", "MYCTX_PROJECT": "account-project"}
			args := []string{"tenant", "get-skill", "--tenant-url", server.URL, "--data", `{"skill_id":"guide"}`}
			if native {
				env["MYCTX_TENANT_KEY"] = "tenant-key"
			} else {
				env["MYCTX_TENANT_TOKEN"] = "tenant-token"
			}
			code, out, diag := tenantRun(t, args, env)
			if code != 0 || !strings.Contains(out, `"exact"`) || calls != 1 {
				t.Fatal(code, out, diag, calls)
			}
		})
	}
}

func TestTenantInvalidInputDoesNotRequest(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.Write([]byte(`{}`)) }))
	defer server.Close()
	base := []string{"tenant", "get-skill", "--tenant-url", server.URL, "--tenant-token", "tenant-token"}
	for _, extra := range [][]string{{"--tenant-key", "key"}, {"--url", server.URL}, {"--token", "account"}, {"--data", "null"}, {"--query", "skill_id=guide", "--query", "skill_id=other"}, {"--data", `{"skill_id":"guide"}`, "--query", "skill_id=other"}} {
		args := append(append([]string{}, base...), extra...)
		code, _, diag := tenantRun(t, args, nil)
		if code != 2 {
			t.Fatal(args, code, diag)
		}
	}
	for _, args := range [][]string{{"tenant", "get-skill"}, {"xrpc", "dev.mycontextprotocol.agent.getSkill"}, {"api", "GET", "/xrpc/dev.mycontextprotocol.agent.getSkill", "--tenant-url", server.URL, "--tenant-token", "x"}, {"projects", "list", "--tenant-url", server.URL, "--tenant-token", "x"}} {
		code, _, diag := tenantRun(t, args, nil)
		if code != 2 {
			t.Fatal(args, code, diag)
		}
	}
	if calls != 0 {
		t.Fatal("sent invalid requests", calls)
	}
}

func TestTenantRawXRPCAndNativeErrors(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if strings.HasPrefix(r.URL.Path, "/xrpc/") {
			w.Write([]byte(`{"ok":true}`))
			return
		}
		w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[{"type":"text","text":"stale version"}]}}`))
	}))
	defer server.Close()
	for _, args := range [][]string{{"xrpc", "dev.mycontextprotocol.agent.getSkill"}, {"api", "POST", "/xrpc/dev.mycontextprotocol.agent.getSkill"}} {
		args = append(args, "--tenant-url", server.URL, "--tenant-token", "token", "--data", `{"skill_id":"guide"}`)
		code, out, diag := tenantRun(t, args, nil)
		if code != 0 || !strings.Contains(out, "true") {
			t.Fatal(code, out, diag)
		}
	}
	code, out, diag := tenantRun(t, []string{"tenant", "get-skill", "--tenant-url", server.URL, "--tenant-key", "key", "--json"}, nil)
	if code != 1 || out != "" || !strings.Contains(diag, "stale version") {
		t.Fatal(code, out, diag)
	}
	if calls != 3 {
		t.Fatal(calls)
	}
}

func TestUnsupportedAuthenticationFailsBeforeRequest(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.Write([]byte(`{}`)) }))
	defer server.Close()
	config := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(config, []byte(`{"profiles":{"default":{"url":"`+server.URL+`","session":"keep-me"}}}`), 0600)
	before, _ := os.ReadFile(config)
	for _, args := range [][]string{{"auth", "logout", "--session-id", "other"}, {"auth", "logout", "--data", `{"session_id":"other"}`}} {
		code, _, diag := tenantRun(t, args, map[string]string{"MYCTX_CONFIG": config})
		if code != 2 {
			t.Fatal(code, diag)
		}
	}
	code, _, diag := tenantRun(t, []string{"github", "install", "--url", server.URL}, map[string]string{"MYCTX_CONFIG": config, "MYCTX_TOKEN": "service-token"})
	if code != 2 || !strings.Contains(diag, "REST session") {
		t.Fatal(code, diag)
	}
	after, _ := os.ReadFile(config)
	if !bytes.Equal(before, after) || calls != 0 {
		t.Fatal("revoked or changed active session", calls)
	}
}

func TestTenantRedirectAndProtocolFailures(t *testing.T) {
	destinationCalls := 0
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { destinationCalls++; w.Write([]byte(`{}`)) }))
	defer destination.Close()
	response := `{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"invalid skill version"}}`
	redirect := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if redirect {
			w.Header().Set("Location", destination.URL)
			w.WriteHeader(302)
			return
		}
		w.Write([]byte(response))
	}))
	defer server.Close()
	for _, payload := range []string{response, `{"jsonrpc":"2.0","id":2,"result":{}}`, `{"jsonrpc":"2.0","id":1}`, `not json`, `[]`} {
		response = payload
		code, out, diag := tenantRun(t, []string{"tenant", "get-skill", "--tenant-url", server.URL, "--tenant-key", "secret"}, nil)
		if code != 1 || out != "" || diag == "" {
			t.Fatal(code, out, diag)
		}
	}
	redirect = true
	code, _, diag := tenantRun(t, []string{"tenant", "get-skill", "--tenant-url", server.URL, "--tenant-key", "secret"}, nil)
	if code != 1 || destinationCalls != 0 {
		t.Fatal(code, diag, destinationCalls)
	}
}

func TestTenantNativePromptArguments(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body struct {
			Method string
			Params struct {
				Name      string
				Arguments map[string]string
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Method != "prompts/get" || body.Params.Name != "guide" || body.Params.Arguments["question"] != "deploy?" {
			t.Error(body)
		}
		w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"messages":[]}}`))
	}))
	defer server.Close()
	code, _, diag := tenantRun(t, []string{"tenant", "get-prompt", "--tenant-url", server.URL, "--tenant-key", "key", "--data", `{"name":"guide","arguments":[{"name":"question","value":"deploy?"}]}`}, nil)
	if code != 0 || calls != 1 {
		t.Fatal(code, diag, calls)
	}
	code, _, diag = tenantRun(t, []string{"tenant", "get-prompt", "--tenant-url", server.URL, "--tenant-key", "key", "--data", `{"name":"guide","arguments":[{"name":"question","value":"a"},{"name":"question","value":"b"}]}`}, nil)
	if code != 2 || calls != 1 {
		t.Fatal(code, diag, calls)
	}
}
