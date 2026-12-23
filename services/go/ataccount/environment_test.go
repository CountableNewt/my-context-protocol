package ataccount

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/atidentity"
	"github.com/bluesky-social/indigo/atproto/atcrypto"
	"github.com/bluesky-social/indigo/atproto/auth"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
)

var webhookGrantMethods = []string{
	"org.tangled.repo.getRepo",
	"org.tangled.webhook.createWebhook",
	"org.tangled.webhook.listWebhooks",
	"org.tangled.webhook.updateWebhook",
	"org.tangled.webhook.deleteWebhook",
}

func TestWebhookServicePermissionsRequireTangledAndDeduplicate(t *testing.T) {
	configured := atidentity.ServicePermission{Audience: "did:web:service.example#service", Method: "dev.mycontextprotocol.project.listProjects"}
	for _, enabled := range []string{"", "0", "false"} {
		raw, _ := json.Marshal([]atidentity.ServicePermission{configured})
		values := map[string]string{"ATPROTO_SERVICE_PERMISSIONS": string(raw), "TANGLED_ENABLED": enabled}
		got, err := ServicePermissionsFromEnvironment(func(key string) string { return values[key] })
		if err != nil || !reflect.DeepEqual(got, []atidentity.ServicePermission{configured}) {
			t.Fatalf("feature-off expanded grants: %+v %v", got, err)
		}
	}
	for _, enabled := range []string{"1", "true", "TRUE"} {
		raw, _ := json.Marshal([]atidentity.ServicePermission{configured, {Audience: "*", Method: webhookGrantMethods[1]}, configured})
		values := map[string]string{"ATPROTO_SERVICE_PERMISSIONS": string(raw), "TANGLED_ENABLED": enabled}
		got, err := ServicePermissionsFromEnvironment(func(key string) string { return values[key] })
		if err != nil || len(got) != len(webhookGrantMethods)+1 {
			t.Fatalf("missing or duplicate grants: %+v %v", got, err)
		}
		for _, method := range webhookGrantMethods {
			count := 0
			for _, permission := range got {
				if permission == (atidentity.ServicePermission{Audience: "*", Method: method}) {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("grant %s count=%d", method, count)
			}
		}
	}
	if _, err := ServicePermissionsFromEnvironment(func(string) string { return "{" }); err == nil {
		t.Fatal("invalid configured grants accepted")
	}
}

func TestEnvironmentMetadataDeclaresOnlyReviewedWebhookMethods(t *testing.T) {
	key, err := atcrypto.GeneratePrivateKeyP256()
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{
		"ATPROTO_ENABLED": "true", "TANGLED_ENABLED": "true", "ENCRYPTION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"ATPROTO_OAUTH_PRIVATE_KEY": key.Multibase(), "ATPROTO_OAUTH_KEY_ID": "oauth-1",
		"ATPROTO_CLIENT_ID": "https://mycontextprotocol.dev/oauth-client-metadata.json", "ATPROTO_CALLBACK_URL": "https://mycontextprotocol.dev/auth/atproto/callback",
	}
	_, app, err := FromEnvironment(nil, func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	metadata := app.Config.ClientMetadata()
	if err := metadata.Validate(values["ATPROTO_CLIENT_ID"]); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, scope := range strings.Fields(metadata.Scope) {
		if scope == "atproto" {
			continue
		}
		if strings.HasPrefix(scope, "space:") {
			assertProjectSpaceScope(t, scope)
			continue
		}
		permission, err := auth.ParsePermissionString(scope)
		if err != nil || permission.Resource != "rpc" || permission.Audience != "*" || len(permission.Endpoint) != 1 || permission.Endpoint[0] == "*" {
			t.Fatalf("broad or invalid grant: %s", scope)
		}
		seen[permission.Endpoint[0]] = true
	}
	if len(seen) != len(webhookGrantMethods) {
		t.Fatal(seen)
	}
	for _, method := range webhookGrantMethods {
		if !seen[method] {
			t.Fatalf("metadata omitted %s", method)
		}
	}
	values["TANGLED_ENABLED"] = "false"
	_, app, err = FromEnvironment(nil, func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range strings.Fields(app.Config.ClientMetadata().Scope) {
		if scope == "atproto" {
			continue
		}
		assertProjectSpaceScope(t, scope)
	}
	values["ATPROTO_ENABLED"] = "false"
	manager, disabled, err := FromEnvironment(nil, func(key string) string { return values[key] })
	if err != nil || manager != nil || disabled != nil {
		t.Fatal("disabled ATProto configured client", err)
	}
}

func assertProjectSpaceScope(t *testing.T, scope string) {
	t.Helper()
	kind, raw, ok := strings.Cut(scope, "?")
	query, err := url.ParseQuery(raw)
	if !ok || err != nil || kind != "space:"+atidentity.ProjectSpaceType || query.Get("authority") != "self" || query.Get("manage") != "create" || len(query["action"]) != 3 {
		t.Fatal("unexpected Space permission", scope)
	}
	for _, action := range query["action"] {
		if action != "read_self" && action != "create" && action != "delete" {
			t.Fatal("overbroad Space action", action)
		}
	}
}

func TestLegacyEnvironmentCannotRestorePublicProductGrants(t *testing.T) {
	collections, spaceTypes := RecordPermissionsFromEnvironment(func(key string) string {
		if key == "ATPROTO_RECORD_COLLECTIONS" {
			return "dev.mycontextprotocol.data.project, dev.mycontextprotocol.data.telemetry,com.atproto.lexicon.schema"
		}
		return ""
	})
	key, err := atcrypto.GeneratePrivateKeyP256()
	if err != nil {
		t.Fatal(err)
	}
	_, metadata, err := atidentity.NewClient(atidentity.ClientConfig{ClientID: "https://mycontextprotocol.dev/client-metadata.json", CallbackURL: "https://mycontextprotocol.dev/callback", Collections: collections, SpaceTypes: spaceTypes, PrivateKey: key, KeyID: "key"}, oauth.NewMemStore())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(metadata.Scope, "repo:dev.mycontextprotocol.data.") || !strings.Contains(metadata.Scope, "repo:com.atproto.lexicon.schema?") {
		t.Fatal("wrong public grants", metadata.Scope)
	}
	for _, scope := range strings.Fields(metadata.Scope) {
		if strings.HasPrefix(scope, "space:") {
			assertProjectSpaceScope(t, scope)
		}
	}
}
