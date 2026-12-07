package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Tenant operations require explicit host and credentials, never account defaults.
var tenantMethods = []struct{ command, nsid, method, native, description string }{
	{"resolve", "resolveContext", "tools/call", "resolve_context", "Resolve guidelines for a task on the tenant host"},
	{"get-skill", "getSkill", "tools/call", "get_skill", "Read exact served skill instructions and supporting files"},
	{"feedback", "reportFeedback", "tools/call", "report_skill_feedback", "Record version-specific guideline feedback"},
	{"usage", "reportUsage", "tools/call", "report_skill_usage", "Report actual task-end guideline usage"},
	{"discover", "discoverSkills", "tools/call", "discover_skills", "Discover relevant tenant guidelines"},
	{"capabilities", "listCapabilities", "tools/call", "list_capabilities", "List tenant capabilities"},
	{"catalog", "getCatalog", "tools/call", "mycontext_catalog", "Read the tenant catalog"},
	{"tools", "listTools", "tools/list", "", "List tenant MCP tools"},
	{"resources", "listResources", "resources/list", "", "List tenant resources"},
	{"prompts", "listPrompts", "prompts/list", "", "List tenant prompts"},
	{"read-resource", "readResource", "resources/read", "", "Read a tenant resource"},
	{"get-prompt", "getPrompt", "prompts/get", "", "Read a tenant prompt"},
	{"subscribe", "subscribeResource", "resources/subscribe", "", "Subscribe to a tenant resource"},
	{"unsubscribe", "unsubscribeResource", "resources/unsubscribe", "", "Unsubscribe from a tenant resource"},
}

func discoverOperations() []Operation {
	out := append([]Operation(nil), Operations...)
	for _, method := range tenantMethods {
		nsid := "dev.mycontextprotocol.agent." + method.nsid
		out = append(out, Operation{Name: "tenant " + method.command, Method: "POST", Path: "/xrpc/" + nsid, NSID: nsid, Description: method.description})
	}
	return out
}

func runTenant(ctx context.Context, o Options, env map[string]string, input io.Reader, emit func(any)) (bool, error) {
	name := strings.Join(o.Words, " ")
	selected := -1
	for i, method := range tenantMethods {
		nsid := "dev.mycontextprotocol.agent." + method.nsid
		if name == "tenant "+method.command || name == "xrpc "+nsid || len(o.Words) == 3 && o.Words[0] == "api" && strings.SplitN(o.Words[2], "?", 2)[0] == "/xrpc/"+nsid {
			selected = i
			break
		}
	}
	if selected < 0 {
		if strings.HasPrefix(name, "tenant ") || o.Get("tenant-url") != "" || o.Get("tenant-token") != "" || o.Get("tenant-key") != "" {
			return true, Usage("Tenant options require a supported tenant command; run myctx help tenant")
		}
		return false, nil
	}
	if len(o.Words) == 3 && o.Words[0] == "api" && strings.ToUpper(o.Words[1]) != "POST" {
		return true, Usage("Tenant XRPC operations require POST")
	}
	if len(o.Words) == 3 && o.Words[0] == "api" && strings.Contains(o.Words[2], "?") {
		return true, Usage("Use --data or --query for tenant arguments instead of a query in the API path")
	}
	for _, flag := range []string{"url", "web-url", "token", "id", "project", "release-id", "compiled-skill-id", "key-id", "session-id", "feedback-id", "provider", "handle", "service-did"} {
		if o.Get(flag) != "" {
			return true, Usage("Tenant commands do not accept --" + flag + "; select the tenant explicitly with --tenant-url")
		}
	}
	origin := First(o.Get("tenant-url"), env["MYCTX_TENANT_URL"])
	if origin == "" {
		return true, Usage("Tenant commands require --tenant-url or MYCTX_TENANT_URL with the project's actual MCP origin")
	}
	origin, err := ValidateOrigin(origin)
	if err != nil {
		return true, err
	}
	token := First(o.Get("tenant-token"), env["MYCTX_TENANT_TOKEN"])
	key := First(o.Get("tenant-key"), env["MYCTX_TENANT_KEY"])
	if (token == "") == (key == "") {
		return true, Usage("Supply exactly one tenant credential: --tenant-token/MYCTX_TENANT_TOKEN or --tenant-key/MYCTX_TENANT_KEY")
	}
	if strings.ContainsAny(token+key, "\r\n\x00") {
		return true, Usage("Invalid tenant credential")
	}
	timeout, err := duration(First(o.Get("timeout"), "30s"))
	if err != nil {
		return true, err
	}
	body, err := requestBody(o, input)
	if err != nil {
		return true, err
	}
	fields := map[string]any{}
	if body != nil {
		value, e := decodeJSON(body)
		if e != nil {
			return true, e
		}
		var ok bool
		fields, ok = value.(map[string]any)
		if !ok {
			return true, Usage("Tenant operations require an object body")
		}
	}
	for _, query := range o.Flags["query"] {
		pair := strings.SplitN(query, "=", 2)
		if len(pair) != 2 || pair[0] == "" {
			return true, Usage("--query requires key=value")
		}
		if _, exists := fields[pair[0]]; exists {
			return true, Usage("Duplicate procedure field " + pair[0])
		}
		value, e := decodeJSON([]byte(pair[1]))
		if e != nil {
			value = pair[1]
		}
		fields[pair[0]] = value
	}
	method := tenantMethods[selected]
	client := Client{Origin: origin, Timeout: timeout, Token: token, TenantKey: key}
	path := "/xrpc/dev.mycontextprotocol.agent." + method.nsid
	if key != "" {
		path = "/mcp"
		// XRPC represents prompt arguments as typed name/value entries, while
		// native MCP uses a string map. Accept the XRPC form consistently.
		if method.nsid == "getPrompt" {
			if entries, ok := fields["arguments"].([]any); ok {
				arguments := map[string]string{}
				for _, entry := range entries {
					pair, ok := entry.(map[string]any)
					if !ok {
						return true, Usage("Prompt arguments require name/value objects")
					}
					name, nameOK := pair["name"].(string)
					value, valueOK := pair["value"].(string)
					if !nameOK || !valueOK || name == "" {
						return true, Usage("Prompt arguments require string name/value fields")
					}
					if _, exists := arguments[name]; exists {
						return true, Usage("Duplicate prompt argument " + name)
					}
					arguments[name] = value
				}
				fields["arguments"] = arguments
			}
		}
		var params any = fields
		if method.native != "" {
			params = map[string]any{"name": method.native, "arguments": fields}
		}
		body, err = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method.method, "params": params})
	} else {
		body, err = json.Marshal(fields)
	}
	if err != nil {
		return true, err
	}
	if len(body) > 8<<20 {
		return true, Usage("Request exceeds 8 MiB")
	}
	response, _, err := client.Checked(ctx, "POST", path, nil, body)
	if err != nil {
		return true, err
	}
	if key == "" {
		emit(responseJSON(response))
		return true, nil
	}
	value, err := decodeJSON(response)
	if err != nil {
		return true, RequestError("Tenant MCP returned invalid JSON")
	}
	envelope, ok := value.(map[string]any)
	if !ok || envelope["jsonrpc"] != "2.0" || fmt.Sprint(envelope["id"]) != "1" {
		return true, RequestError("Tenant MCP returned an invalid response envelope")
	}
	if failure, exists := envelope["error"]; exists {
		return true, &CLIError{Kind: "api", Message: "Tenant MCP request failed", Status: 400, Payload: failure}
	}
	result, exists := envelope["result"]
	if !exists {
		return true, RequestError("Tenant MCP response omitted its result")
	}
	if object, ok := result.(map[string]any); ok {
		if object["isError"] == true {
			return true, &CLIError{Kind: "api", Message: "Tenant skill operation failed", Status: 400, Payload: object}
		}
		if structured, exists := object["structuredContent"]; exists {
			result = structured
		}
	}
	emit(result)
	return true, nil
}
