package control

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
	"github.com/CountableNewt/my-context-protocol/services/go/security"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func TestProjectSlugUpdatePreservesTenantAndChecksUniqueness(t *testing.T) {
	s, _ := fixture(t)
	path := "/projects/" + projectID
	w := call(t, s, "PATCH", path, ownerCookie, `{"slug":"new-slug"}`, "https://app.example.com")
	expectStatus(t, w, 200)
	got := object(t, w)
	if got["slug"] != "new-slug" || got["name"] != "Owned" || got["subdomain"] != "owned" || got["mcp_url"] != "https://owned.mcp.example.com/mcp" {
		t.Fatal("display slug changed tenant routing", got)
	}
	expectStatus(t, call(t, s, "POST", "/projects", ownerCookie, `{"name":"Other","slug":"taken"}`, "https://app.example.com"), 200)
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, `{"slug":"taken","name":"Must not change"}`, "https://app.example.com"), 409)
	for _, body := range []string{`{}`, `{"slug":"invalid/slug"}`, `{"name":""}`} {
		expectStatus(t, call(t, s, "PATCH", path, ownerCookie, body, "https://app.example.com"), 400)
	}
	expectStatus(t, call(t, s, "PATCH", path, otherCookie, `{"slug":"stolen"}`, "https://app.example.com"), 404)
}

func TestLegacyPlanSuspensionDoesNotRestrictProjectAccess(t *testing.T) {
	s, db := fixture(t)
	seedCanonicalSkill(t, s)
	mustExec(t, s, "UPDATE projects SET suspended_at=123 WHERE id=?", projectID)
	mustExec(t, s, "INSERT INTO api_keys(id,project_id,key_prefix,key_hash,status) VALUES('legacy-key',?,'key',?,'active')", projectID, security.HashToken("legacy-key"))
	store := mcp.SQLStore{DB: db}
	project, err := store.HostProject(context.Background(), "owned.mcp.example.com", "mcp.example.com")
	if err != nil || project == nil {
		t.Fatal("retired plan suspension gated tenant routing", project, err)
	}
	if _, err := store.Authenticate(context.Background(), "legacy-key", false, s.now()); err != nil {
		t.Fatal("retired plan suspension gated credentials", err)
	}
	if _, err := store.Snapshot(context.Background(), projectID); err != nil {
		t.Fatal("retired plan suspension gated the runtime snapshot", err)
	}
	project, err = store.ProjectByID(context.Background(), projectID)
	if err != nil || project == nil {
		t.Fatal("retired plan suspension gated OAuth routing", project, err)
	}
	w := call(t, s, "GET", "/projects/"+projectID, ownerCookie, "", "")
	expectStatus(t, w, 200)
	if object(t, w)["suspended_at"] != nil {
		t.Fatal("retired plan suspension appeared as a user archive", w.Body.String())
	}
	// An explicit user archive remains enforceable independently of legacy data.
	expectStatus(t, call(t, s, "POST", "/projects/"+projectID+"/archive", ownerCookie, "", "https://app.example.com"), 200)
	if project, err := store.ProjectByID(context.Background(), projectID); err != nil || project != nil {
		t.Fatal("explicit user archive was ignored", project, err)
	}
}

func TestProjectArchiveDeleteAndRestoreAreRecoverableAndRevokeCredentials(t *testing.T) {
	s, db := fixture(t)
	seedCanonicalSkill(t, s)
	path := "/projects/" + projectID
	mustExec(t, s, "INSERT INTO api_keys(id,project_id,key_prefix,key_hash,status) VALUES('key',?,'key',?,'active')", projectID, security.HashToken("old-key"))
	mustExec(t, s, "INSERT INTO mcp_oauth_clients(id,public_client_id,is_confidential,redirect_uris_json,allowed_grants,status,project_id) VALUES('client','public',0,'[]','authorization_code','active',?)", projectID)
	mustExec(t, s, "INSERT INTO mcp_oauth_access_tokens(id,token_hash,project_id,mcp_oauth_client_id,subject_type,scope,expires_at) VALUES('token','hash',?,'client','service','mcp:invoke',9999999999)", projectID)
	mustExec(t, s, "INSERT INTO mcp_oauth_authorization_codes(id,code_hash,project_id,mcp_oauth_client_id,account_id,redirect_uri,scope,code_challenge,code_challenge_method,expires_at) VALUES('code','code-hash',?,'client',?,'https://app.example.com/callback','mcp:invoke','challenge','S256',9999999999)", projectID, ownerID)
	mustExec(t, s, "INSERT INTO mcp_oauth_pending_authorizations(id,project_id,mcp_oauth_client_id,redirect_uri,state,scope,code_challenge,code_challenge_method,expires_at) VALUES('pending',?,'client','https://app.example.com/callback','state','mcp:invoke','challenge','S256',9999999999)", projectID)
	store := mcp.SQLStore{DB: db}
	assertServing := func(want bool) {
		t.Helper()
		p, err := store.HostProject(context.Background(), "owned.mcp.example.com", "mcp.example.com")
		if err != nil || (p != nil) != want {
			t.Fatalf("tenant routing serving=%v want %v: %v", p != nil, want, err)
		}
		_, authErr := store.Authenticate(context.Background(), "old-key", false, s.now())
		if (authErr == nil) != want {
			t.Fatalf("tenant credential serving=%v want %v: %v", authErr == nil, want, authErr)
		}
		_, snapshotErr := store.Snapshot(context.Background(), projectID)
		if (snapshotErr == nil) != want {
			t.Fatalf("tenant snapshot serving=%v want %v: %v", snapshotErr == nil, want, snapshotErr)
		}
		p, err = store.ProjectByID(context.Background(), projectID)
		if err != nil || (p != nil) != want {
			t.Fatalf("tenant ID routing serving=%v want %v: %v", p != nil, want, err)
		}
	}
	assertServing(true)
	w := call(t, s, "POST", path+"/archive", ownerCookie, "", "https://app.example.com")
	expectStatus(t, w, 200)
	if object(t, w)["suspended_at"] == nil {
		t.Fatal("archive did not expose suspended state")
	}
	assertServing(false)
	expectStatus(t, call(t, s, "POST", path+"/restore", ownerCookie, "", "https://app.example.com"), 200)
	assertServing(true)
	expectStatus(t, call(t, s, "DELETE", path, otherCookie, "", "https://app.example.com"), 404)
	w = call(t, s, "DELETE", path, ownerCookie, "", "https://app.example.com")
	expectStatus(t, w, 200)
	got := object(t, w)
	if got["deleted"] != true || got["deletion_mode"] != "recoverable" || got["credentials_revoked"] != true {
		t.Fatal(got)
	}
	assertServing(false)
	for _, query := range []struct {
		sql  string
		want int64
	}{
		{"SELECT COUNT(*) AS count FROM releases", 1},
		{"SELECT COUNT(*) AS count FROM project_deletions", 1},
		{"SELECT COUNT(*) AS count FROM api_keys WHERE status='active'", 0},
		{"SELECT COUNT(*) AS count FROM mcp_oauth_access_tokens WHERE revoked_at IS NULL", 0},
		{"SELECT COUNT(*) AS count FROM mcp_oauth_authorization_codes", 0},
		{"SELECT COUNT(*) AS count FROM mcp_oauth_pending_authorizations", 0},
	} {
		value, err := s.one(context.Background(), query.sql)
		if err != nil || num(value["count"]) != float64(query.want) {
			t.Fatal(query.sql, value, err)
		}
	}
	list := call(t, s, "GET", "/projects", ownerCookie, "", "")
	var projects []map[string]any
	if json.Unmarshal(list.Body.Bytes(), &projects) != nil || len(projects) != 0 {
		t.Fatal("deleted project remained in ordinary list", list.Body.String())
	}
	list = call(t, s, "GET", "/projects?include_deleted=true", ownerCookie, "", "")
	if json.Unmarshal(list.Body.Bytes(), &projects) != nil || len(projects) != 1 {
		t.Fatal("deleted project not discoverable for restoration", list.Body.String())
	}
	expectStatus(t, call(t, s, "PATCH", path, ownerCookie, `{"name":"Should reject"}`, "https://app.example.com"), 409)
	expectStatus(t, call(t, s, "POST", path+"/restore", ownerCookie, "", "https://app.example.com"), 200)
	if _, err := store.Authenticate(context.Background(), "old-key", false, s.now()); err == nil {
		t.Fatal("restoration resurrected revoked credentials")
	}
	project, err := store.ProjectByID(context.Background(), projectID)
	if err != nil || project == nil {
		t.Fatal("restore failed to reopen tenant routing", project, err)
	}
}

func TestDisconnectPreservesReleaseAndRejectsConcurrentRepositoryWork(t *testing.T) {
	s, _ := fixture(t)
	seedRelease(t, s)
	mustExec(t, s, "INSERT INTO repo_connections(id,project_id,provider,repo_owner,repo_name,default_branch,auth_type,token_encrypted) VALUES('repo',?,'github','owner','skills','main','oauth','secret')", projectID)
	mustExec(t, s, "INSERT INTO sync_project_locks(project_id,job_id,lease_until) VALUES(?,'running',?)", projectID, s.now().Unix()+60)
	path := "/projects/" + projectID + "/repo-connection"
	expectStatus(t, call(t, s, "DELETE", path, ownerCookie, "", "https://app.example.com"), 409)
	mustExec(t, s, "DELETE FROM sync_project_locks WHERE project_id=?", projectID)
	mustExec(t, s, "INSERT INTO github_operation_locks(project_id,operation_id,lease_until) VALUES(?,'running',?)", projectID, s.now().Unix()+60)
	expectStatus(t, call(t, s, "DELETE", path, ownerCookie, "", "https://app.example.com"), 409)
	mustExec(t, s, "DELETE FROM github_operation_locks WHERE project_id=?", projectID)
	expectStatus(t, call(t, s, "DELETE", path, otherCookie, "", "https://app.example.com"), 404)
	w := call(t, s, "DELETE", path, ownerCookie, "", "https://app.example.com")
	expectStatus(t, w, 200)
	if object(t, w)["releases_preserved"] != true {
		t.Fatal(w.Body.String())
	}
	for _, test := range []struct {
		table string
		count int64
	}{{"repo_connections", 0}, {"releases", 1}, {"compiled_skills", 1}, {"sync_project_locks", 0}, {"github_operation_locks", 0}} {
		got, err := s.one(context.Background(), "SELECT COUNT(*) AS count FROM "+test.table)
		if err != nil || num(got["count"]) != float64(test.count) {
			t.Fatal(test.table, got, err)
		}
	}
	// Disconnect retries are safe and do not remove already served content.
	expectStatus(t, call(t, s, "DELETE", path, ownerCookie, "", "https://app.example.com"), 200)
}

type beforeLifecycleExecuteDB struct {
	DB
	before func(turso.Statement)
}

func (db *beforeLifecycleExecuteDB) Execute(ctx context.Context, statement turso.Statement) (*turso.Result, error) {
	if db.before != nil {
		db.before(statement)
	}
	return db.DB.Execute(ctx, statement)
}

func TestPreauthorizedLifecycleRequestCannotResurrectConcurrentDeletion(t *testing.T) {
	for _, action := range []string{"restore", "archive", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			s, raw := fixture(t)
			var injected bool
			s.db = &beforeLifecycleExecuteDB{DB: raw, before: func(statement turso.Statement) {
				if injected || !strings.HasPrefix(statement.SQL, "INSERT INTO github_operation_locks") {
					return
				}
				injected = true
				if _, err := raw.Batch(context.Background(), []turso.Statement{
					{SQL: "UPDATE projects SET suspended_at=? WHERE id=?", Args: values(s.now().Unix(), projectID)},
					{SQL: "INSERT INTO project_deletions(project_id,deleted_at) VALUES(?,?)", Args: values(projectID, s.now().Unix())},
				}); err != nil {
					t.Fatal(err)
				}
			}}
			method, path := "POST", "/projects/"+projectID+"/"+action
			if action == "disconnect" {
				method, path = "DELETE", "/projects/"+projectID+"/repo-connection"
			}
			expectStatus(t, call(t, s, method, path, ownerCookie, "", "https://app.example.com"), 409)
			got, err := s.one(context.Background(), "SELECT suspended_at,(SELECT COUNT(*) FROM project_deletions WHERE project_id=projects.id) AS deleted FROM projects WHERE id=?", projectID)
			if err != nil || got["suspended_at"] == nil || num(got["deleted"]) != 1 {
				t.Fatal("stale lifecycle request resurrected deleted project", got, err)
			}
		})
	}
}

func TestProjectPatchPreservesConcurrentUnspecifiedFieldAndRejectsDeletion(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		s, raw := fixture(t)
		injected := false
		s.db = &beforeLifecycleExecuteDB{DB: raw, before: func(statement turso.Statement) {
			if injected || !strings.HasPrefix(statement.SQL, "UPDATE projects SET name=COALESCE") {
				return
			}
			injected = true
			if _, err := raw.Execute(context.Background(), turso.Statement{SQL: "UPDATE projects SET slug='concurrent-slug' WHERE id=?", Args: values(projectID)}); err != nil {
				t.Fatal(err)
			}
			if deleted {
				if _, err := raw.Execute(context.Background(), turso.Statement{SQL: "INSERT INTO project_deletions(project_id,deleted_at) VALUES(?,?)", Args: values(projectID, s.now().Unix())}); err != nil {
					t.Fatal(err)
				}
			}
		}}
		w := call(t, s, "PATCH", "/projects/"+projectID, ownerCookie, `{"name":"Requested name"}`, "https://app.example.com")
		status := 200
		if deleted {
			status = 409
		}
		expectStatus(t, w, status)
		got, err := s.one(context.Background(), "SELECT name,slug FROM projects WHERE id=?", projectID)
		wantName := "Requested name"
		if deleted {
			wantName = "Owned"
		}
		if err != nil || got["name"] != wantName || got["slug"] != "concurrent-slug" {
			t.Fatal("project PATCH overwrote unspecified concurrent field or deleted project", got, err)
		}
	}
}

func TestPreauthorizedKeyCreationCannotOutliveDeletionRevocation(t *testing.T) {
	s, raw := fixture(t)
	injected := false
	s.db = &beforeLifecycleExecuteDB{DB: raw, before: func(statement turso.Statement) {
		if injected || !strings.HasPrefix(statement.SQL, "INSERT INTO api_keys") {
			return
		}
		injected = true
		if _, err := raw.Execute(context.Background(), turso.Statement{SQL: "INSERT INTO project_deletions(project_id,deleted_at) VALUES(?,?)", Args: values(projectID, s.now().Unix())}); err != nil {
			t.Fatal(err)
		}
	}}
	w := call(t, s, "POST", "/projects/"+projectID+"/api-keys", ownerCookie, `{"name":"Stale request"}`, "https://app.example.com")
	expectStatus(t, w, 409)
	if strings.Contains(w.Body.String(), "mcp_") {
		t.Fatal("failed key creation exposed a secret", w.Body.String())
	}
	count, err := s.one(context.Background(), "SELECT COUNT(*) AS count FROM api_keys WHERE project_id=?", projectID)
	if err != nil || num(count["count"]) != 0 {
		t.Fatal("deleted project gained a credential after revocation", count, err)
	}
}
