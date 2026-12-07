package control

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/syncservice"
)

func TestXRPCSyncFailureRetainsSafeCorrelatedDiagnostic(t *testing.T) {
	for _, tc := range []struct {
		cause  error
		status int
		code   string
	}{{syncservice.ErrInvalid, 400, "InvalidRequest"}, {errors.New("private-token https://private.invalid"), 503, "ServiceUnavailable"}} {
		t.Run(tc.code, func(t *testing.T) {
			p := principalFor(ownerID, false, "repository.syncRepository")
			s := xrpcFixture(t, &p)
			mustExec(t, s, "CREATE TABLE mcp_rate_limits(bucket_key TEXT NOT NULL,window_start INTEGER NOT NULL,count INTEGER NOT NULL,PRIMARY KEY(bucket_key,window_start))")
			s.cfg.Sync = func(context.Context, string) (map[string]any, error) {
				return nil, &syncservice.FailureError{Cause: tc.cause, Job: syncservice.Job{ID: "job", ProjectID: projectID, ReleaseID: "release", Diagnostic: &syncservice.FailureDiagnostic{Phase: "revision_resolution", ReasonCode: "ImmutableRevisionUnresolved"}}}
			}
			got := apiCall(t, s, "POST", "repository.syncRepository", `{"project_id":"`+projectID+`"}`)
			if got.Code != tc.status || !strings.Contains(got.Body.String(), tc.code) || !strings.Contains(got.Body.String(), `"release_id":"release"`) || !strings.Contains(got.Body.String(), "ImmutableRevisionUnresolved") || strings.Contains(got.Body.String(), "private-token") || strings.Contains(got.Body.String(), "private.invalid") {
				t.Fatalf("lost safe diagnostic: %d %s", got.Code, got.Body.String())
			}
		})
	}
}
