package control

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CountableNewt/my-context-protocol/services/go/identity"
	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

// Deletion retains the project identity and source releases so that it can be
// restored without claiming public replicated records have been recalled.
const LifecycleMigrationSQL = mcp.LifecycleMigrationSQL + `
CREATE TABLE project_deletions(project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,deleted_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sync_project_locks(project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,job_id TEXT NOT NULL,lease_until INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS github_operation_locks(project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,operation_id TEXT NOT NULL,lease_until INTEGER NOT NULL);
`

func (s *Service) updateProject(r *http.Request, project row) (any, int, error) {
	var body struct {
		Name *string `json:"name"`
		Slug *string `json:"slug"`
	}
	if err := decode(r, &body); err != nil {
		return nil, 0, err
	}
	if body.Name == nil && body.Slug == nil {
		return nil, 0, bad("Supply name or slug to update the project")
	}
	name, slug := str(project["name"]), str(project["slug"])
	if body.Name != nil {
		name = strings.TrimSpace(*body.Name)
		if name == "" || utf8.RuneCountInString(name) > 256 {
			return nil, 0, bad("Name must contain 1–256 characters")
		}
	}
	if body.Slug != nil {
		slug = strings.TrimSpace(*body.Slug)
		if len(slug) > 128 || !slugPattern.MatchString(slug) {
			return nil, 0, bad("Invalid slug")
		}
	}
	pid, account := str(project["id"]), str(project["account_id"])
	var namePatch, slugPatch any
	if body.Name != nil {
		namePatch = name
	}
	if body.Slug != nil {
		slugPatch = slug
	}
	result, err := s.exec(r.Context(), "UPDATE projects SET name=COALESCE(?,name),slug=COALESCE(?,slug) WHERE id=? AND account_id=? AND NOT EXISTS(SELECT 1 FROM project_deletions d WHERE d.project_id=projects.id) AND NOT EXISTS(SELECT 1 FROM projects other WHERE other.account_id=? AND other.slug=COALESCE(?,projects.slug) AND other.id<>?)", namePatch, slugPatch, pid, account, account, slugPatch, pid)
	if err != nil {
		return nil, 0, err
	}
	if result.AffectedRowCount == 0 {
		return nil, 0, apiError{409, "Project was deleted or the slug is already in use; fetch the current project"}
	}
	updated, err := s.one(r.Context(), projectSelect+" WHERE p.id=? AND p.account_id=?", pid, account)
	if err != nil {
		return nil, 0, err
	}
	// Tenant subdomains are stable routing identities, independent of display slug.
	return s.projectResponse(updated), 200, nil
}

func (s *Service) lifecycle(r *http.Request, project row, action string) (any, int, error) {
	ctx, pid, account := r.Context(), str(project["id"]), str(project["account_id"])
	unlock, err := s.lockLifecycle(ctx, pid)
	if err != nil {
		return nil, 0, err
	}
	defer unlock()
	// Authorization precedes provider-lease acquisition. Recheck state after the
	// lease so a request admitted before deletion cannot revive or mutate it.
	current, err := s.one(ctx, projectSelect+" WHERE p.id=? AND p.account_id=?", pid, account)
	if err != nil {
		return nil, 0, err
	}
	if current == nil {
		return nil, 0, missing("Project not found")
	}
	if action != "delete" && (current["deleted_at"] != project["deleted_at"] || current["archived_at"] != project["archived_at"]) {
		return nil, 0, apiError{409, "Project lifecycle changed; fetch its current state before retrying"}
	}
	if current["deleted_at"] != nil && action != "delete" && action != "restore" {
		return nil, 0, apiError{409, "Project is deleted; restore it before changing it"}
	}
	now := s.now().Unix()
	var statements []turso.Statement
	switch action {
	case "archive":
		statements = []turso.Statement{
			{SQL: "UPDATE projects SET suspended_at=? WHERE id=? AND account_id=?", Args: values(now, pid, account)},
			{SQL: "INSERT INTO project_archives(project_id,archived_at) VALUES(?,?) ON CONFLICT(project_id) DO NOTHING", Args: values(pid, now)},
		}
	case "restore":
		statements = []turso.Statement{
			{SQL: "DELETE FROM project_deletions WHERE project_id=?", Args: values(pid)},
			{SQL: "DELETE FROM project_archives WHERE project_id=?", Args: values(pid)},
			{SQL: "UPDATE projects SET suspended_at=NULL WHERE id=? AND account_id=?", Args: values(pid, account)},
		}
	case "delete":
		statements = []turso.Statement{
			{SQL: "UPDATE projects SET suspended_at=? WHERE id=? AND account_id=?", Args: values(now, pid, account)},
			{SQL: "INSERT INTO project_deletions(project_id,deleted_at) VALUES(?,?) ON CONFLICT(project_id) DO NOTHING", Args: values(pid, now)},
			{SQL: "INSERT INTO project_archives(project_id,archived_at) VALUES(?,?) ON CONFLICT(project_id) DO NOTHING", Args: values(pid, now)},
			{SQL: "UPDATE api_keys SET status='revoked' WHERE project_id=?", Args: values(pid)},
			{SQL: "UPDATE mcp_oauth_access_tokens SET revoked_at=COALESCE(revoked_at,?) WHERE project_id=?", Args: values(now, pid)},
			{SQL: "DELETE FROM mcp_oauth_authorization_codes WHERE project_id=?", Args: values(pid)},
			{SQL: "DELETE FROM mcp_oauth_pending_authorizations WHERE project_id=?", Args: values(pid)},
		}
	case "disconnect":
		// Release content remains usable. Repository-scoped assignments and runtime
		// overrides are removed by their existing connection foreign-key cascades.
		statements = []turso.Statement{
			{SQL: "DELETE FROM repo_connections WHERE project_id=?", Args: values(pid)},
		}
	default:
		return nil, 0, missing("Not found")
	}
	statements = append(statements, revisionStatement(pid))
	if _, err := s.db.Batch(ctx, statements); err != nil {
		return nil, 0, err
	}
	if action == "disconnect" {
		return row{"ok": true, "project_id": pid, "disconnected": true, "releases_preserved": true, "repository_scoped_policy_removed": true}, 200, nil
	}
	updated, err := s.one(ctx, projectSelect+" WHERE p.id=? AND p.account_id=?", pid, account)
	if err != nil {
		return nil, 0, err
	}
	response := s.projectResponse(updated)
	response["archived"] = updated["archived_at"] != nil
	if action == "delete" {
		response["deleted"] = true
		response["deletion_mode"] = "recoverable"
		response["credentials_revoked"] = true
	}
	return response, 200, nil
}

// Use the same leases as provider changes and sync so lifecycle operations cannot
// detach credentials while another operation still owns the connected repository.
func (s *Service) lockLifecycle(ctx context.Context, project string) (func(), error) {
	id, err := identity.UUID()
	if err != nil {
		return nil, err
	}
	now := s.now().Unix()
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = s.db.Batch(cleanupCtx, []turso.Statement{
			{SQL: "DELETE FROM github_operation_locks WHERE project_id=? AND operation_id=?", Args: values(project, id)},
			{SQL: "DELETE FROM sync_project_locks WHERE project_id=? AND job_id=?", Args: values(project, id)},
		})
	}
	for _, statement := range []turso.Statement{
		{SQL: "INSERT INTO github_operation_locks(project_id,operation_id,lease_until) VALUES(?,?,?) ON CONFLICT(project_id) DO UPDATE SET operation_id=excluded.operation_id,lease_until=excluded.lease_until WHERE github_operation_locks.lease_until<=? RETURNING operation_id", Args: values(project, id, now+120, now), WantRows: true},
		{SQL: "INSERT INTO sync_project_locks(project_id,job_id,lease_until) VALUES(?,?,?) ON CONFLICT(project_id) DO UPDATE SET job_id=excluded.job_id,lease_until=excluded.lease_until WHERE sync_project_locks.lease_until<=? RETURNING job_id", Args: values(project, id, now+120, now), WantRows: true},
	} {
		result, err := s.db.Execute(ctx, statement)
		if err != nil {
			cleanup()
			return nil, err
		}
		if len(result.Rows) != 1 {
			cleanup()
			return nil, apiError{409, "Repository operation is in progress; retry after it completes"}
		}
	}
	return cleanup, nil
}
