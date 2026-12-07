package providerhub

import (
	"context"
	"encoding/json"
	"time"

	"github.com/CountableNewt/my-context-protocol/services/go/repomigration"
	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/CountableNewt/my-context-protocol/services/go/tangled"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

type sourceWriter interface {
	WriteAuthenticatedSourceBranch(context.Context, tangled.MetadataChange) (tangled.MetadataBranch, error)
}

// ProposeSource dispatches an explicitly authored source change using only the
// connected provider's credentials. It never merges or activates the proposal.
func (h *Hub) ProposeSource(ctx context.Context, account, project string, input map[string]json.RawMessage) (map[string]any, error) {
	r, err := sourceproposal.Parse(input)
	if err != nil {
		return nil, err
	}
	if err = h.owned(ctx, account, project); err != nil {
		return nil, err
	}
	connections, err := h.query(ctx, "SELECT id,provider,repo_owner,repo_name FROM repo_connections WHERE project_id=? ORDER BY id", turso.Text(project))
	if err != nil {
		return nil, err
	}
	if len(connections) != 1 {
		return nil, problem(409, "A single repository connection is required")
	}
	connection := connections[0]
	provider := scalar(connection, 1)
	if provider == "" || provider == "github" {
		if h.cfg.GitHubSource == nil {
			return nil, problem(501, "GitHub authored source proposals are not configured")
		}
		return h.cfg.GitHubSource(ctx, account, project, input)
	}
	writer, ok := h.cfg.Tangled.(sourceWriter)
	if provider != "tangled" || !ok {
		return nil, problem(501, "Authored source proposals are not configured for this provider")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	unlock, err := h.lock(ctx, project)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if receipt, found, err := sourceproposal.Existing(ctx, h.cfg.DB, project, r); err != nil || found {
		return receipt, err
	}
	// Share the sync lease held by lifecycle and repository migration operations.
	lifecycleUnlock, err := repomigration.Acquire(ctx, h.cfg.DB, project, nil)
	if err != nil {
		return nil, err
	}
	defer lifecycleUnlock()
	active, err := h.query(ctx, "SELECT id FROM projects WHERE id=? AND account_id=? AND NOT EXISTS(SELECT 1 FROM project_archives WHERE project_archives.project_id=projects.id)", turso.Text(project), turso.Text(account))
	if err != nil {
		return nil, err
	}
	if len(active) != 1 {
		return nil, problem(409, "Restore the project before proposing source changes")
	}

	binding, err := h.ResolveTangledConnection(ctx, scalar(connection, 0))
	if err != nil {
		return nil, err
	}
	if h.cfg.Attestor == nil {
		return nil, problem(409, "ATProto author attestation is not configured")
	}
	attestor, err := h.cfg.Attestor(ctx, account)
	if err != nil {
		return nil, err
	}
	if attestor == nil {
		return nil, problem(409, "ATProto author attestation is not configured")
	}
	head, err := h.cfg.Tangled.ResolveAuthenticatedBranch(ctx, binding.ActorDID, binding.RepositoryDID, binding.Branch)
	if err != nil {
		return nil, err
	}
	if head != r.ExpectedRevision {
		return nil, problem(409, "Repository revision changed; review the current source")
	}
	reader, ok := h.cfg.Tangled.(sourceReader)
	if !ok {
		return nil, problem(501, "Authenticated source reads are not configured")
	}
	original, err := reader.ReadAuthenticatedSource(ctx, binding.ActorDID, binding.RepositoryDID, binding.Branch, r.Path, r.ExpectedRevision)
	if err != nil {
		return nil, err
	}
	if original["revision"] != r.ExpectedRevision {
		return nil, problem(409, "Source revision identity was not confirmed")
	}
	exists, _ := original["exists"].(bool)
	content, _ := original["source"].(string)
	if err = r.CheckOriginal([]byte(content), exists); err != nil {
		return nil, err
	}
	if r.Source != nil && exists && content == *r.Source {
		return nil, problem(409, "Source already matches the proposed content")
	}
	if err = sourceproposal.Begin(ctx, h.cfg.DB, project, r); err != nil {
		return nil, err
	}
	branch, err := writer.WriteAuthenticatedSourceBranch(ctx, tangled.MetadataChange{ActorDID: binding.ActorDID, RepositoryDID: binding.RepositoryDID, BaseBranch: binding.Branch, Branch: r.Branch(), ExpectedBase: r.ExpectedRevision, CommitTime: h.now(), Source: &r})
	if err != nil {
		return nil, h.sourceFailure(ctx, project, r, "git_branch", err)
	}
	if branch.Base != r.ExpectedRevision || branch.Branch != r.Branch() || branch.SourceRepositoryDID != binding.RepositoryDID || branch.Head == "" {
		return nil, h.sourceFailure(ctx, project, r, "git_branch", problem(502, "Source branch identity was not confirmed"))
	}
	proposal := tangled.PatchProposal{ActorDID: binding.ActorDID, RepositoryDID: binding.RepositoryDID, SourceRepositoryDID: binding.RepositoryDID, Base: branch.Base, Head: branch.Head, SourceBranch: branch.Branch, TargetBranch: binding.Branch, Title: r.ProposalTitle(), Body: "Explicit authored guideline " + r.Action + ". Source bytes are preserved.\n\nMyContextProtocol operation: " + r.OperationID}
	ref, err := h.cfg.Tangled.CreateProposal(ctx, proposal)
	if err != nil {
		return nil, h.sourceFailure(ctx, project, r, "proposal", err)
	}
	if ref.TicketURI == "" || ref.PatchURI == "" {
		return nil, h.sourceFailure(ctx, project, r, "proposal", problem(502, "Source proposal references were not confirmed"))
	}
	if err = tangled.AttestProposal(ctx, attestor, binding.ActorDID, ref); err != nil {
		return nil, h.sourceFailure(ctx, project, r, "attestation", err)
	}
	receipt := map[string]any{"operation_id": r.OperationID, "provider": "tangled", "status": "proposed", "ticket_uri": ref.TicketURI, "patch_uri": ref.PatchURI, "branch": branch.Branch, "head_revision": branch.Head, "expected_revision": branch.Base, "source_path": r.Path, "action": r.Action}
	if r.Source != nil {
		receipt["source_checksum"] = sourceproposal.Checksum([]byte(*r.Source))
	}
	if err = sourceproposal.Complete(ctx, h.cfg.DB, project, r, receipt); err != nil {
		return nil, h.sourceFailure(ctx, project, r, "persist", err)
	}
	return receipt, nil
}

type sourceReader interface {
	ReadAuthenticatedSource(context.Context, string, string, string, string, string) (map[string]any, error)
}

func (h *Hub) ReadSource(ctx context.Context, account, project, path, revision string) (map[string]any, error) {
	if err := sourceproposal.ValidateRead(path, revision); err != nil {
		return nil, err
	}
	if err := h.owned(ctx, account, project); err != nil {
		return nil, err
	}
	rows, err := h.query(ctx, "SELECT id,provider FROM repo_connections WHERE project_id=? ORDER BY id", turso.Text(project))
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 {
		return nil, problem(409, "A single repository connection is required")
	}
	provider := scalar(rows[0], 1)
	if provider == "" || provider == "github" {
		if h.cfg.GitHubReadSource == nil {
			return nil, problem(501, "GitHub source reads are not configured")
		}
		return h.cfg.GitHubReadSource(ctx, account, project, path, revision)
	}
	reader, ok := h.cfg.Tangled.(sourceReader)
	if provider != "tangled" || !ok {
		return nil, problem(501, "Source reads are not configured for this provider")
	}
	binding, err := h.ResolveTangledConnection(ctx, scalar(rows[0], 0))
	if err != nil {
		return nil, err
	}
	return reader.ReadAuthenticatedSource(ctx, binding.ActorDID, binding.RepositoryDID, binding.Branch, path, revision)
}
