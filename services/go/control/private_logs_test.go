package control

import (
	"context"
	"encoding/json"
	"testing"
)

func TestPrivateRequestLogsJoinLegacyHistoryWithoutCrossOwnerAccess(t *testing.T) {
	s, _ := fixture(t)
	now := s.now().Unix()
	mustExec(t, s, "INSERT INTO projects(id,account_id,name,slug) VALUES('other-project',?,'Other project','other-project')", otherID)
	mustExec(t, s, "INSERT INTO api_keys(id,project_id,key_prefix,key_hash,status,name) VALUES('desktop-key',?,'prefix','hash','active','Codex Desktop')", projectID)
	mustExec(t, s, "INSERT INTO request_logs(id,project_id,timestamp,client_id,method,status,latency_ms) VALUES('legacy',?,?,'oauth:legacy','tools/list','200',10)", projectID, now-100)
	mustExec(t, s, "INSERT INTO private_request_logs(id,project_id,timestamp,client_id,method,status,latency_ms) VALUES('private',?,?,'apikey:desktop-key','tools/call','200',20),('foreign','other-project',?,'apikey:foreign','tools/call','200',30)", projectID, now-50, now-10)

	logs := call(t, s, "GET", "/projects/"+projectID+"/request-logs", ownerCookie, "", "")
	expectStatus(t, logs, 200)
	var entries []map[string]any
	if err := json.Unmarshal(logs.Body.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0]["id"] != "private" || entries[0]["client_id"] != "Codex Desktop" || entries[1]["id"] != "legacy" {
		t.Fatal("private and legacy logs were not combined, labeled and ordered", entries)
	}
	expectStatus(t, call(t, s, "GET", "/projects/"+projectID+"/request-logs", otherCookie, "", ""), 404)
	for cookie, want := range map[string]float64{ownerCookie: 2, otherCookie: 1} {
		summary := call(t, s, "GET", "/dashboard/summary", cookie, "", "")
		expectStatus(t, summary, 200)
		if got := object(t, summary)["total_requests"]; got != want {
			t.Fatalf("account log total = %v, want %v", got, want)
		}
	}
	series := call(t, s, "GET", "/projects/"+projectID+"/dashboard/timeseries?range=1h", ownerCookie, "", "")
	expectStatus(t, series, 200)
	requests := float64(0)
	for _, raw := range object(t, series)["buckets"].([]any) {
		requests += raw.(map[string]any)["request_count"].(float64)
	}
	if requests != 2 {
		t.Fatalf("project timeseries omitted private or legacy logs: %v", requests)
	}

	mustExec(t, s, "UPDATE accounts SET is_admin=1 WHERE id=?", ownerID)
	metrics := call(t, s, "GET", "/admin/metrics", ownerCookie, "", "")
	expectStatus(t, metrics, 200)
	if object(t, metrics)["total_mcp_calls"] != float64(3) {
		t.Fatal("admin metrics omitted private logs", metrics.Body.String())
	}
	if err := s.refreshRollup(context.Background()); err != nil {
		t.Fatal(err)
	}
	rollup, err := s.one(context.Background(), "SELECT SUM(request_count) AS count FROM admin_analytics_hourly")
	if err != nil || num(rollup["count"]) != 3 {
		t.Fatal("admin rollup omitted private logs", rollup, err)
	}
}
