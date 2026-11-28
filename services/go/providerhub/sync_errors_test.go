package providerhub

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/tangled"
	"github.com/bluesky-social/indigo/atproto/atclient"
)

func TestSyncProviderDiagnosticsAreSafeAndActionable(t *testing.T) {
	for _, test := range []struct {
		cause  error
		reason string
		status int
	}{
		{errors.New("private-token https://private.example"), "ProviderFailure", 0},
		{&atclient.APIError{StatusCode: 403, Name: "InsufficientScope", Message: "private-token"}, "ATProtoInsufficientScope", 403},
		{&tangled.StatusError{Status: 401, Method: "private-token"}, "TangledHTTPFailure", 401},
	} {
		d := SyncFailureDiagnostic(test.cause)
		raw, err := json.Marshal(d)
		if err != nil || d.ReasonCode != test.reason || d.ProviderStatus != test.status || strings.Contains(string(raw), "private-token") {
			t.Fatalf("unsafe or incorrect sync diagnostic: %s", raw)
		}
	}
}
