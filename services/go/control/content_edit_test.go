package control

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
	skillruntime "github.com/CountableNewt/my-context-protocol/services/go/runtime"
	"github.com/CountableNewt/my-context-protocol/services/go/security"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func seedCanonicalSkill(t *testing.T, s *Service) skillruntime.Document {
	t.Helper()
	seedRelease(t, s)
	doc := skillruntime.Document{SchemaVersion: 1, ID: "guide", Name: "guide", Description: "Useful guide", Kind: "operating", Scope: "global", Activation: skillruntime.Activation{Mode: "always", Intents: []string{}, Events: []string{}, Tags: []string{}, Examples: []string{}}, Enforcement: "advisory", Priority: 50, Requires: []skillruntime.Requirement{}, ConflictsWith: []string{}, Instructions: "# Guide", Source: skillruntime.Source{Path: "guide/SKILL.md", Checksum: strings.Repeat("a", 64)}, Version: "v1", Validation: skillruntime.Validation{MissingFields: []string{}, Warnings: []string{}}}
	mustExec(t, s, "UPDATE compiled_skills SET canonical_json=?,version=?,source_checksum=? WHERE id=?", encode(doc), doc.Version, doc.Source.Checksum, skillID)
	mustExec(t, s, "UPDATE projects SET active_release_id=? WHERE id=?", releaseID, projectID)
	return doc
}

func TestBodyEditChangesActualServedSkillAndRejectsStaleVersion(t *testing.T) {
	s, db := fixture(t)
	original := seedCanonicalSkill(t, s)
	path := "/projects/" + projectID + "/releases/" + releaseID + "/compiled-skills/" + skillID
	body := encode(row{"skill_body": "# Corrected\nUse the user's input.", "expected_version": original.Version, "expected_source_checksum": original.Source.Checksum})
	w := call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com")
	expectStatus(t, w, 200)
	edited := object(t, w)
	version := str(edited["version"])
	if version == original.Version || !strings.HasPrefix(version, "edit-") {
		t.Fatal("edited instructions retained their old identity", edited)
	}
	mustExec(t, s, "INSERT INTO api_keys(id,project_id,key_prefix,key_hash,status) VALUES('key',?,'test',?,'active')", projectID, security.HashToken("test-key"))
	// Exercise the actual tenant endpoint rather than merely reading the row back.
	tenant, err := mcp.New(mcp.Config{Path: "/mcp", BaseDomain: "mcp.example.com", RequireTenantHost: true, AllowedOrigins: []string{"https://app.example.com"}, FrontendOrigin: "https://app.example.com"}, mcp.SQLStore{DB: db})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "https://owned.mcp.example.com/mcp", strings.NewReader(encode(row{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": row{"name": "get_skill", "arguments": row{"skill_id": "guide", "version": version}}})))
	request.Header.Set("X-API-Key", "test-key")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("MCP-Protocol-Version", "2025-11-25")
	request.Header.Set("Accept", "application/json, text/event-stream")
	response := httptest.NewRecorder()
	tenant.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("tenant response %d: %s", response.Code, response.Body)
	}
	var rpc struct {
		Result struct {
			Structured map[string]any `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &rpc); err != nil {
		t.Fatal(err, response.Body.String())
	}
	served := rpc.Result.Structured
	if served["instructions"] != "# Corrected\nUse the user's input." || served["version"] != version || served["checksum"] != original.Source.Checksum {
		t.Fatal("tenant instructions or authored provenance diverged", response.Body.String())
	}
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 409)
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, encode(row{"skill_body": "stale", "expected_source_checksum": "wrong"}), "https://app.example.com"), 409)
	// An identical retry with the current version does not mint another version.
	w = call(t, s, "PATCH", path, ownerCookie, encode(row{"skill_body": "# Corrected\nUse the user's input.", "expected_version": version}), "https://app.example.com")
	expectStatus(t, w, 200)
	if object(t, w)["version"] != version {
		t.Fatal("unchanged content minted a new identity")
	}
}

type canonicalEditController struct{ recordController }

func (*canonicalEditController) IsCanonical(context.Context, string, string) (bool, error) {
	return true, nil
}

func TestCanonicalBodyEditRequiresAuthoredSourceProposal(t *testing.T) {
	s, _ := fixture(t)
	seedCanonicalSkill(t, s)
	s.cfg.Records = &canonicalEditController{}
	// Invoke the owned mutation directly: the publication scope is tested elsewhere.
	request := httptest.NewRequest("PATCH", "/", strings.NewReader(`{"skill_body":"Changed"}`))
	_, _, err := s.patchCompiled(request, row{"id": projectID, "account_id": ownerID}, row{"id": releaseID}, skillID)
	if failure, ok := err.(apiError); !ok || failure.status != 409 || !strings.Contains(failure.message, "source proposal") {
		t.Fatalf("canonical source provenance was not protected: %v", err)
	}
	saved, err := s.one(context.Background(), "SELECT skill_body FROM compiled_skills WHERE id=?", skillID)
	if err != nil || saved["skill_body"] != "# Guide" {
		t.Fatal("canonical rejection modified content", saved, err)
	}
}

type concurrentContentEditDB struct {
	DB
	beforeBatch func()
}

func (db *concurrentContentEditDB) Batch(ctx context.Context, statements []turso.Statement) ([]turso.Result, error) {
	if db.beforeBatch != nil {
		apply := db.beforeBatch
		db.beforeBatch = nil
		apply()
	}
	return db.DB.Batch(ctx, statements)
}

func TestConcurrentBodyEditRollsBackAllDependentChanges(t *testing.T) {
	s, db := fixture(t)
	seedCanonicalSkill(t, s)
	s.db = &concurrentContentEditDB{DB: db, beforeBatch: func() {
		if _, err := db.Execute(context.Background(), turso.Statement{SQL: "UPDATE compiled_skills SET skill_body='Concurrent correction' WHERE id=?", Args: values(skillID)}); err != nil {
			t.Fatal(err)
		}
	}}
	path := "/projects/" + projectID + "/releases/" + releaseID + "/compiled-skills/" + skillID
	w := call(t, s, "PATCH", path, ownerCookie, `{"skill_body":"Stale correction","summary":"Stale summary","routing":{"use_when":["stale"]}}`, "https://app.example.com")
	expectStatus(t, w, 409)
	saved, err := s.one(context.Background(), "SELECT skill_body,summary FROM compiled_skills WHERE id=?", skillID)
	if err != nil || saved["skill_body"] != "Concurrent correction" || saved["summary"] != "Useful guide" {
		t.Fatal("stale patch partially persisted", saved, err)
	}
	rules, err := s.query(context.Background(), "SELECT id FROM routing_rules WHERE compiled_skill_id=?", skillID)
	if err != nil || len(rules) != 0 {
		t.Fatal("stale routing partially persisted", rules, err)
	}
}

func TestReleaseValidationRequiresStoredEvidence(t *testing.T) {
	s, _ := fixture(t)
	seedRelease(t, s)
	path := "/projects/" + projectID + "/releases/" + releaseID + "/validation"
	for _, test := range []struct{ release, status string }{{"ready", "unavailable"}, {"running", "pending"}, {"queued", "pending"}, {"failed", "failed"}} {
		mustExec(t, s, "UPDATE releases SET status=? WHERE id=?", test.release, releaseID)
		w := call(t, s, "GET", path, ownerCookie, "", "")
		expectStatus(t, w, 200)
		got := object(t, w)
		if got["is_valid"] != false || got["status"] != test.status {
			t.Fatal("missing evidence reported success", got)
		}
	}
	mustExec(t, s, "INSERT INTO validation_reports(id,release_id,report_json) VALUES('report',?,'broken')", releaseID)
	if got := object(t, call(t, s, "GET", path, ownerCookie, "", "")); got["is_valid"] != false || got["status"] != "invalid_report" {
		t.Fatal(got)
	}
	for _, valid := range []bool{false, true} {
		mustExec(t, s, "UPDATE validation_reports SET report_json=? WHERE id='report'", encode(row{"is_valid": valid, "errors": []any{}, "warnings": []any{}}))
		got := object(t, call(t, s, "GET", path, ownerCookie, "", ""))
		if got["is_valid"] != valid || got["status"] != "completed" {
			t.Fatal(got)
		}
	}
}
