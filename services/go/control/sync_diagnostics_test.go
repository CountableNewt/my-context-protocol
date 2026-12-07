package control

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/syncservice"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func TestSyncFailureResponsePreservesCorrelationWithoutRawCause(t *testing.T) {
	for _, cause := range []error{syncservice.ErrInvalid, errors.New("private-provider-token")} {
		s, db := fixture(t)
		if _, err := db.Execute(context.Background(), turso.Statement{SQL: "CREATE TABLE mcp_rate_limits(bucket_key TEXT NOT NULL,window_start INTEGER NOT NULL,count INTEGER NOT NULL,PRIMARY KEY(bucket_key,window_start))"}); err != nil {
			t.Fatal(err)
		}
		failure := &syncservice.FailureError{Cause: cause, Job: syncservice.Job{ID: "job", ProjectID: projectID, ReleaseID: "release", Diagnostic: &syncservice.FailureDiagnostic{Phase: "repository_fetch", ReasonCode: "ProviderFailure"}}}
		s.cfg.Sync = func(context.Context, string) (map[string]any, error) { return nil, failure }
		w := call(t, s, "POST", "/projects/"+projectID+"/sync", ownerCookie, "", "https://app.example.com")
		if w.Code != failure.HTTPStatus() || !strings.Contains(w.Body.String(), "repository_fetch") || !strings.Contains(w.Body.String(), `"release_id":"release"`) || strings.Contains(w.Body.String(), "private-provider-token") {
			t.Fatalf("lost safe sync diagnostic: %d %s", w.Code, w.Body.String())
		}
	}
}
