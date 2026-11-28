package ataccount

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/CountableNewt/my-context-protocol/services/go/atidentity"
	"github.com/CountableNewt/my-context-protocol/services/go/identity"
	"github.com/CountableNewt/my-context-protocol/services/go/security"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
	"github.com/bluesky-social/indigo/atproto/atcrypto"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
)

type FullDatabase interface {
	Database
	Batch(context.Context, []turso.Statement) ([]turso.Result, error)
}

// FromEnvironment uses the same client metadata and encrypted OAuth store as
// identity. No sessions or schema are created during service startup.
func FromEnvironment(db FullDatabase, getenv func(string) string) (*Manager, *oauth.ClientApp, error) {
	if !strings.EqualFold(getenv("ATPROTO_ENABLED"), "true") && getenv("ATPROTO_ENABLED") != "1" {
		return nil, nil, nil
	}
	cipher, err := security.NewTokenCipher(getenv("ENCRYPTION_KEY"))
	if err != nil {
		return nil, nil, err
	}
	key, err := atcrypto.ParsePrivateMultibase(getenv("ATPROTO_OAUTH_PRIVATE_KEY"))
	if err != nil {
		return nil, nil, errors.New("invalid ATProto OAuth assertion key")
	}
	collections := []string{}
	for _, v := range strings.Split(getenv("ATPROTO_RECORD_COLLECTIONS"), ",") {
		if v = strings.TrimSpace(v); v != "" {
			collections = append(collections, v)
		}
	}
	permissions, err := ServicePermissionsFromEnvironment(getenv)
	if err != nil {
		return nil, nil, err
	}
	store := &atidentity.Store{DB: db, Cipher: cipher}
	app, _, err := atidentity.NewClient(atidentity.ClientConfig{ClientID: getenv("ATPROTO_CLIENT_ID"), CallbackURL: getenv("ATPROTO_CALLBACK_URL"), Collections: collections, PrivateKey: key, KeyID: getenv("ATPROTO_OAUTH_KEY_ID"), ServiceAuth: permissions}, store)
	if err != nil {
		return nil, nil, err
	}
	return &Manager{DB: db, Identities: identity.ATProtoSQLStore{DB: db, Cipher: cipher}, Sessions: app, Store: store, Directory: app.Dir}, app, nil
}

// ServicePermissionsFromEnvironment keeps hosted login metadata and resumed
// service sessions on the same reviewed grant set. Existing sessions still need
// normal OAuth authorization before newly declared methods can be used.
func ServicePermissionsFromEnvironment(getenv func(string) string) ([]atidentity.ServicePermission, error) {
	var configured []atidentity.ServicePermission
	if raw := strings.TrimSpace(getenv("ATPROTO_SERVICE_PERMISSIONS")); raw != "" {
		if json.Unmarshal([]byte(raw), &configured) != nil {
			return nil, errors.New("invalid ATProto service permissions")
		}
	}
	if getenv("TANGLED_ENABLED") == "1" || strings.EqualFold(getenv("TANGLED_ENABLED"), "true") {
		for _, method := range []string{
			"org.tangled.repo.getRepo",
			"org.tangled.webhook.createWebhook",
			"org.tangled.webhook.listWebhooks",
			"org.tangled.webhook.updateWebhook",
			"org.tangled.webhook.deleteWebhook",
		} {
			configured = append(configured, atidentity.ServicePermission{Audience: "*", Method: method})
		}
	}
	result := make([]atidentity.ServicePermission, 0, len(configured))
	seen := map[atidentity.ServicePermission]bool{}
	for _, permission := range configured {
		if !seen[permission] {
			seen[permission] = true
			result = append(result, permission)
		}
	}
	return result, nil
}
