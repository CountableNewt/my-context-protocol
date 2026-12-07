package mcp

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CountableNewt/my-context-protocol/services/go/security"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

type privateLoggingDB struct{ Database }

func (privateLoggingDB) TelemetryPublicationAllowed(context.Context) bool { return false }

func TestAPIKeyAndOAuthRequestsLogPrivatelyWithTelemetryDisabled(t *testing.T) {
	service, _, db := fixture(t)
	ctx := context.Background()
	_, err := db.Batch(ctx, []turso.Statement{
		{SQL: "UPDATE project_runtime_settings SET telemetry_enabled=0"},
		{SQL: `INSERT INTO mcp_oauth_clients(id,public_client_id,is_confidential,redirect_uris_json,allowed_grants,status,project_id) VALUES('client','public',0,'[]','authorization_code','active',?)`, Args: []turso.Value{turso.Text(projectID)}},
		{SQL: `INSERT INTO mcp_oauth_access_tokens(id,token_hash,project_id,mcp_oauth_client_id,account_id,subject_type,scope,expires_at) VALUES('token',?,?,'client',?,'user','mcp:invoke',?)`, Args: []turso.Value{turso.Text(security.HashToken("mcp_oat_test")), turso.Text(projectID), turso.Text(accountID), turso.Integer(time.Now().Add(time.Hour).Unix())}},
	})
	if err != nil {
		t.Fatal(err)
	}
	service.store = SQLStore{DB: privateLoggingDB{db}}
	for _, credential := range []string{"test-key", "mcp_oat_test"} {
		r := httptest.NewRequest("POST", "https://tenant.mcp.example.com/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"resolve_context","arguments":{"request":"PRIVATE_REQUEST_BODY_MARKER"}}}`))
		r.Header.Set("Authorization", "Bearer "+credential)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		w := httptest.NewRecorder()
		service.ServeHTTP(w, r)
		if w.Code != 200 || w.Header().Get("X-Myctx-Request-Log") != "" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	rows, err := query(ctx, db, "SELECT client_id,method,status,error_message FROM private_request_logs ORDER BY client_id")
	if err != nil || len(rows) != 2 {
		t.Fatal("missing private request logs", err, rows)
	}
	if !strings.HasPrefix(text(rows[0], "client_id"), "apikey:") || !strings.HasPrefix(text(rows[1], "client_id"), "oauth:") {
		t.Fatal("credential identity lost", rows)
	}
	for _, row := range rows {
		if text(row, "method") != "tools/call" || text(row, "status") != "200" || strings.Contains(text(row, "error_message"), "PRIVATE_REQUEST_BODY_MARKER") {
			t.Fatal("unexpected private log metadata", row)
		}
	}
	for _, table := range []string{"request_logs", "skill_runtime_events"} {
		rows, err := query(ctx, db, "SELECT COUNT(*) AS count FROM "+table)
		if err != nil || number(rows[0], "count") != 0 {
			t.Fatal("optional public telemetry changed", table, err)
		}
	}
}

func TestPrivateLogPersistsAfterCallerCancellation(t *testing.T) {
	service, _, db := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !service.logRequest(ctx, RequestLog{ProjectID: projectID, Method: "tools/list", Status: 200}) {
		t.Fatal("caller cancellation discarded operational log")
	}
	rows, err := query(context.Background(), db, "SELECT COUNT(*) AS count FROM private_request_logs")
	if err != nil || number(rows[0], "count") != 1 {
		t.Fatal("log not persisted", err)
	}
}
