package control

import (
	"context"
	"encoding/json"
	"github.com/CountableNewt/my-context-protocol/services/go/xrpc"
	"net/http"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	skillruntime "github.com/CountableNewt/my-context-protocol/services/go/runtime"
	"github.com/CountableNewt/my-context-protocol/services/go/security"
	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
	"net/http/httptest"
	"strings"
)

const feedbackID = "11111111-1111-4111-8111-111111111111"

func feedbackFixture(t *testing.T) *Service {
	t.Helper()
	s, _ := fixture(t)
	seedRelease(t, s)
	for _, script := range []string{sourceproposal.MigrationSQL, FeedbackMigrationSQL} {
		statements, err := migrations.SplitSQL(script)
		if err != nil {
			t.Fatal(err)
		}
		for _, sql := range statements {
			if _, err := s.exec(context.Background(), sql); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, stmt := range []turso.Statement{
		{SQL: `INSERT INTO skill_feedback(id,project_id,skill_id,skill_version,source_path,category,summary,evidence,issue_draft_json,created_at) VALUES(?,?,'guide','v1','guide/SKILL.md','incorrect_instruction','Wrong command','reproduction','{}',1)`, Args: values(feedbackID, projectID)},
		{SQL: `UPDATE projects SET active_release_id=? WHERE id=?`, Args: values(releaseID, projectID)},
		{SQL: `UPDATE compiled_skills SET version='v2' WHERE id=?`, Args: values(skillID)},
		{SQL: `INSERT INTO validation_reports(id,release_id,report_json,created_at) VALUES('valid',?,'{"is_valid":true,"errors":[],"warnings":[]}',1)`, Args: values(releaseID)},
	} {
		if _, err := s.db.Execute(context.Background(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestFeedbackInboxIsolationPaginationAndTriage(t *testing.T) {
	s := feedbackFixture(t)
	path := "/projects/" + projectID + "/feedback"
	for _, suffix := range []string{"", "/" + feedbackID} {
		expectStatus(t, call(t, s, "GET", path+suffix, otherCookie, "", ""), 404)
	}
	list := call(t, s, "GET", path+"?limit=1&offset=0&status=open", ownerCookie, "", "")
	expectStatus(t, list, 200)
	view := object(t, list)
	if view["total"] != float64(1) || len(view["feedback"].([]any)) != 1 {
		t.Fatal(view)
	}
	for _, query := range []string{"?limit=0", "?limit=101", "?offset=-1", "?status=invalid"} {
		expectStatus(t, call(t, s, "GET", path+query, ownerCookie, "", ""), 400)
	}
	item := path + "/" + feedbackID
	expectStatus(t, call(t, s, "PATCH", item, ownerCookie, `{"status":"acknowledged","expected_revision":0}`, "https://evil.example"), 403)
	updated := call(t, s, "PATCH", item, ownerCookie, `{"status":"acknowledged","expected_revision":0}`, "https://app.example.com")
	expectStatus(t, updated, 200)
	if object(t, updated)["revision"] != float64(1) {
		t.Fatal(updated.Body)
	}
	expectStatus(t, call(t, s, "PATCH", item, ownerCookie, `{"status":"open","expected_revision":0}`, "https://app.example.com"), 409)
	expectStatus(t, call(t, s, "PATCH", item, ownerCookie, `{"status":"dismissed","expected_revision":1}`, "https://app.example.com"), 400)
	resolve := `{"status":"resolved","expected_revision":1,"resolution":"Corrected command and checked served instructions","resolved_release_id":"` + releaseID + `","resolved_version":"v2"}`
	expectStatus(t, call(t, s, "PATCH", item, ownerCookie, resolve, "https://app.example.com"), 200)
	got := object(t, call(t, s, "GET", item, ownerCookie, "", ""))
	if got["status"] != "resolved" || got["resolved_version"] != "v2" || got["revision"] != float64(2) {
		t.Fatal(got)
	}
	list = call(t, s, "GET", path+"?status=open", ownerCookie, "", "")
	if object(t, list)["total"] != float64(0) {
		t.Fatal(list.Body)
	}
}

func TestFeedbackResolutionRequiresActiveCorrectedOwnedSkill(t *testing.T) {
	s := feedbackFixture(t)
	path := "/projects/" + projectID + "/feedback/" + feedbackID
	for _, body := range []string{
		`{"status":"resolved","expected_revision":0}`,
		`{"status":"resolved","expected_revision":0,"resolution":"fixed","resolved_release_id":"` + releaseID + `","resolved_version":"v1"}`,
		`{"status":"acknowledged","expected_revision":0,"source_proposal_id":"missing"}`,
	} {
		expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 400)
	}
	body := `{"status":"resolved","expected_revision":0,"resolution":"fixed","resolved_release_id":"` + releaseID + `","resolved_version":"missing"}`
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 409)
	if _, err := s.exec(context.Background(), "UPDATE projects SET active_release_id=NULL WHERE id=?", projectID); err != nil {
		t.Fatal(err)
	}
	body = `{"status":"resolved","expected_revision":0,"resolution":"fixed","resolved_release_id":"` + releaseID + `","resolved_version":"v2"}`
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 409)
}

func TestFeedbackXRPCContractsAndRevisionGuard(t *testing.T) {
	base := feedbackFixture(t)
	p := principalFor(ownerID, false, "feedback.listFeedback", "feedback.getFeedback", "feedback.updateFeedback")
	cfg := base.cfg
	cfg.XRPCVerifier = apiVerifier(func(context.Context, *http.Request) (xrpc.Principal, error) { return p, nil })
	s, err := New(base.db, base.auth, cfg)
	if err != nil {
		t.Fatal(err)
	}
	expectStatus(t, apiCall(t, s, "GET", "feedback.listFeedback?project_id="+projectID, ""), 200)
	expectStatus(t, apiCall(t, s, "GET", "feedback.getFeedback?project_id="+projectID+"&feedback_id="+feedbackID, ""), 200)
	body, _ := json.Marshal(row{"project_id": projectID, "feedback_id": feedbackID, "status": "acknowledged", "expected_revision": 0})
	expectStatus(t, apiCall(t, s, "POST", "feedback.updateFeedback", string(body)), 200)
	expectStatus(t, apiCall(t, s, "POST", "feedback.updateFeedback", string(body)), 409)
}

func TestUserFeedbackCorrectionAndServedVerificationLoop(t *testing.T) {
	s := feedbackFixture(t)
	// Retired plan suspension must not block user feedback or tenant verification.
	mustExec(t, s, "UPDATE projects SET suspended_at=123 WHERE id=?", projectID)
	doc := skillruntime.Document{SchemaVersion: 1, ID: "guide", Name: "guide", Description: "Useful guide", Kind: "operating", Scope: "global", Activation: skillruntime.Activation{Mode: "always", Intents: []string{}, Events: []string{}, Tags: []string{}, Examples: []string{}}, Enforcement: "advisory", Priority: 50, Requires: []skillruntime.Requirement{}, ConflictsWith: []string{}, Instructions: "# Guide", Source: skillruntime.Source{Path: "guide/SKILL.md", Checksum: strings.Repeat("a", 64)}, Version: "v1", Validation: skillruntime.Validation{MissingFields: []string{}, Warnings: []string{}}}
	mustExec(t, s, "UPDATE compiled_skills SET canonical_json=?,version='v1',source_checksum=? WHERE id=?", encode(doc), doc.Source.Checksum, skillID)
	path := "/projects/" + projectID + "/feedback"
	reported := call(t, s, "POST", path, ownerCookie, `{"skill_id":"guide","version":"v1","category":"incorrect_instruction","summary":"Use the user's preferred command","evidence":"User explicitly corrected the command","suggested_change":"Use the corrected command"}`, "https://app.example.com")
	expectStatus(t, reported, 200)
	receipt := object(t, reported)
	id := str(receipt["feedbackId"])
	if id == "" || receipt["effectStatus"] != "draft" || receipt["creationAuthorized"] != false {
		t.Fatal(receipt)
	}
	inbox := call(t, s, "GET", path+"?status=open", ownerCookie, "", "")
	expectStatus(t, inbox, 200)
	if object(t, inbox)["total"] != float64(2) {
		t.Fatal(inbox.Body)
	}
	edited := call(t, s, "PATCH", "/projects/"+projectID+"/releases/"+releaseID+"/compiled-skills/"+skillID, ownerCookie, encode(row{"skill_body": "# Guide\nUse the corrected command.", "expected_version": "v1"}), "https://app.example.com")
	expectStatus(t, edited, 200)
	version := str(object(t, edited)["version"])
	mustExec(t, s, "INSERT INTO api_keys(id,project_id,key_prefix,key_hash,status) VALUES('loop-key',?,'test',?,'active')", projectID, security.HashToken("loop-key"))
	tenant, err := mcp.New(mcp.Config{Path: "/mcp", BaseDomain: "mcp.example.com", RequireTenantHost: true}, mcp.SQLStore{DB: s.db})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "https://owned.mcp.example.com/mcp", strings.NewReader(encode(row{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": row{"name": "get_skill", "arguments": row{"skill_id": "guide", "version": version}}})))
	request.Header.Set("X-API-Key", "loop-key")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("MCP-Protocol-Version", "2025-11-25")
	request.Header.Set("Accept", "application/json, text/event-stream")
	served := httptest.NewRecorder()
	tenant.ServeHTTP(served, request)
	expectStatus(t, served, 200)
	var rpc struct {
		Result struct {
			Structured row `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(served.Body.Bytes(), &rpc); err != nil {
		t.Fatal(err)
	}
	if rpc.Result.Structured["instructions"] != "# Guide\nUse the corrected command." || rpc.Result.Structured["version"] != version {
		t.Fatal(served.Body)
	}
	resolved := call(t, s, "PATCH", path+"/"+id, ownerCookie, encode(row{"status": "resolved", "expected_revision": 0, "resolution": "Verified corrected instructions through tenant get_skill", "resolved_release_id": releaseID, "resolved_version": version}), "https://app.example.com")
	expectStatus(t, resolved, 200)
	if object(t, resolved)["status"] != "resolved" {
		t.Fatal(resolved.Body)
	}
}

func TestFeedbackResolutionSupportsGuidelineRemoval(t *testing.T) {
	s := feedbackFixture(t)
	path := "/projects/" + projectID + "/feedback/" + feedbackID
	body := `{"status":"resolved","expected_revision":0,"resolution_kind":"removed","resolution":"Obsolete guideline removed; confirmed active catalog no longer serves it","resolved_release_id":"` + releaseID + `"}`
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 409)
	if _, err := s.exec(context.Background(), "DELETE FROM compiled_skills WHERE id=?", skillID); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 200)
	got := object(t, call(t, s, "GET", path, ownerCookie, "", ""))
	if got["resolution_kind"] != "removed" || got["resolved_version"] != nil || got["status"] != "resolved" || got["revision"] != float64(1) {
		t.Fatal(got)
	}
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 409)
	// Reopening clears resolution identity; it does not keep a stale removal link.
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, `{"status":"open","expected_revision":1}`, "https://app.example.com"), 200)
	got = object(t, call(t, s, "GET", path, ownerCookie, "", ""))
	if got["resolution_kind"] != nil || got["resolved_release_id"] != nil {
		t.Fatal(got)
	}
}

func TestFeedbackResolutionKindValidation(t *testing.T) {
	s := feedbackFixture(t)
	path := "/projects/" + projectID + "/feedback/" + feedbackID
	for _, body := range []string{
		`{"status":"resolved","expected_revision":0,"resolution_kind":"removed","resolution":"obsolete","resolved_release_id":"` + releaseID + `","resolved_version":"v2"}`,
		`{"status":"resolved","expected_revision":0,"resolution_kind":"removed","resolved_release_id":"` + releaseID + `"}`,
		`{"status":"resolved","expected_revision":0,"resolution_kind":"invalid","resolution":"obsolete","resolved_release_id":"` + releaseID + `"}`,
		`{"status":"resolved","expected_revision":0,"resolution_kind":"updated","resolution":"corrected","resolved_release_id":"` + releaseID + `"}`,
		`{"status":"acknowledged","expected_revision":0,"resolution_kind":"removed"}`,
	} {
		expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 400)
	}
	body := `{"status":"resolved","expected_revision":0,"resolution":"corrected","resolved_release_id":"` + releaseID + `","resolved_version":"v2"}`
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 200)
	got := object(t, call(t, s, "GET", path, ownerCookie, "", ""))
	if got["resolution_kind"] != "updated" {
		t.Fatal(got)
	}
}

func TestFeedbackResolutionRequiresAvailableValidatedRelease(t *testing.T) {
	for _, kind := range []string{"updated", "removed"} {
		for _, scenario := range []string{"archived", "missing-report", "failed-report", "malformed-report", "numeric-report", "latest-invalid-report", "pending-release"} {
			t.Run(kind+"/"+scenario, func(t *testing.T) {
				s := feedbackFixture(t)
				if kind == "removed" {
					if _, err := s.exec(context.Background(), "DELETE FROM compiled_skills WHERE id=?", skillID); err != nil {
						t.Fatal(err)
					}
				}
				var sql string
				switch scenario {
				case "archived":
					sql = "INSERT INTO project_archives(project_id,archived_at) VALUES(?,123)"
				case "missing-report":
					sql = "DELETE FROM validation_reports WHERE release_id=?"
				case "failed-report":
					sql = `UPDATE validation_reports SET report_json='{"is_valid":false}' WHERE release_id=?`
				case "malformed-report":
					sql = `UPDATE validation_reports SET report_json='invalid' WHERE release_id=?`
				case "numeric-report":
					sql = `UPDATE validation_reports SET report_json='{"is_valid":1}' WHERE release_id=?`
				case "latest-invalid-report":
					sql = `INSERT INTO validation_reports(id,release_id,report_json,created_at) VALUES('latest',?,'{"is_valid":false}',2)`
				case "pending-release":
					sql = "UPDATE releases SET status='queued' WHERE id=?"
				}
				id := releaseID
				if scenario == "archived" {
					id = projectID
				}
				if _, err := s.exec(context.Background(), sql, id); err != nil {
					t.Fatal(err)
				}
				body := row{"status": "resolved", "expected_revision": 0, "resolution_kind": kind, "resolution": "verified guideline correction", "resolved_release_id": releaseID}
				if kind == "updated" {
					body["resolved_version"] = "v2"
				}
				encoded, _ := json.Marshal(body)
				path := "/projects/" + projectID + "/feedback/" + feedbackID
				expectStatus(t, call(t, s, "PATCH", path, ownerCookie, string(encoded), "https://app.example.com"), 409)
				got := object(t, call(t, s, "GET", path, ownerCookie, "", ""))
				if got["status"] != "open" || got["revision"] != float64(0) {
					t.Fatal(got)
				}
			})
		}
	}
}

func TestFeedbackLegacyPlanSuspensionDoesNotBlockResolution(t *testing.T) {
	s := feedbackFixture(t)
	mustExec(t, s, "UPDATE projects SET suspended_at=123 WHERE id=?", projectID)
	path := "/projects/" + projectID + "/feedback/" + feedbackID
	body := `{"status":"resolved","expected_revision":0,"resolution":"Verified corrected source despite obsolete plan metadata","resolved_release_id":"` + releaseID + `","resolved_version":"v2"}`
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 200)
}

func TestFeedbackReportingRequiresUnarchivedActiveReadyProject(t *testing.T) {
	for _, scenario := range []string{"archived", "no-active-release", "pending-release", "foreign-active-release"} {
		t.Run(scenario, func(t *testing.T) {
			s := feedbackFixture(t)
			switch scenario {
			case "archived":
				mustExec(t, s, "INSERT INTO project_archives(project_id,archived_at) VALUES(?,123)", projectID)
			case "no-active-release":
				mustExec(t, s, "UPDATE projects SET active_release_id=NULL WHERE id=?", projectID)
			case "pending-release":
				mustExec(t, s, "UPDATE releases SET status='queued' WHERE id=?", releaseID)
			case "foreign-active-release":
				mustExec(t, s, "INSERT INTO projects(id,account_id,name,slug) VALUES('FOREIGN',?,'Foreign','foreign')", otherID)
				mustExec(t, s, "UPDATE releases SET project_id='FOREIGN' WHERE id=?", releaseID)
			}
			path := "/projects/" + projectID + "/feedback"
			body := `{"skill_id":"guide","version":"v2","category":"incorrect_instruction","summary":"wrong command","evidence":"user correction"}`
			result := call(t, s, "POST", path, ownerCookie, body, "https://app.example.com")
			expectStatus(t, result, 409)
			if !strings.Contains(result.Body.String(), "active ready release") {
				t.Fatal(result.Body)
			}
		})
	}
}
