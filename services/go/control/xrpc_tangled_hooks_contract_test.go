package control

import (
	"context"
	"strings"
	"testing"
)

func TestXRPCTangledHookManagementRequiresExactScopeAndOwnership(t *testing.T) {
	for _, tc := range []struct{ method, name, action string }{
		{"GET", "getTangledWebhook", "get"},
		{"POST", "setupTangledWebhook", "setup"},
		{"POST", "rotateTangledWebhook", "rotate"},
		{"POST", "disableTangledWebhook", "disable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := principalFor(ownerID, false)
			s := xrpcFixture(t, &p)
			calls := 0
			s.cfg.ManageTangledHook = func(_ context.Context, account, project, action string) (any, error) {
				calls++
				if account != ownerID || project != projectID || action != tc.action {
					t.Fatal("lost management ownership or action")
				}
				return map[string]any{"project_id": projectID, "hook_id": "hook", "enabled": true, "secret": "one-use-secret", "secret_encrypted": "never-export", "latest_event": map[string]any{"event_id": "event", "revision": "revision", "status": "ready", "updated_at": "123"}}, nil
			}
			name, body := "repository."+tc.name, `{"project_id":"`+projectID+`"}`
			if tc.method == "GET" {
				name += "?project_id=" + projectID
				body = ""
			}
			expectStatus(t, apiCall(t, s, tc.method, name, body), 403)
			if calls != 0 {
				t.Fatal("missing permission invoked management")
			}
			p = principalFor(otherID, false, "repository."+tc.name)
			expectStatus(t, apiCall(t, s, tc.method, name, body), 404)
			if calls != 0 {
				t.Fatal("cross-account request invoked management")
			}
			p.AccountID = ownerID
			response := apiCall(t, s, tc.method, name, body)
			expectStatus(t, response, 200)
			if !strings.Contains(response.Body.String(), `"event_id":"event"`) || strings.Contains(response.Body.String(), "never-export") {
				t.Fatal(response.Body.String())
			}
			secretReturned := strings.Contains(response.Body.String(), "one-use-secret")
			if secretReturned != (tc.action == "setup" || tc.action == "rotate") {
				t.Fatal("secret escaped status-only contract", response.Body.String())
			}
		})
	}
}
