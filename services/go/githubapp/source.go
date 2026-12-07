package githubapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/go-git/go-git/v5/plumbing"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

// ProposeSource creates a draft PR for an explicit authored-file change. Its
// receipt is persisted before reporting success; uncertain writes are not retried.
func (s *Service) ProposeSource(ctx context.Context, account, project string, input map[string]json.RawMessage) (map[string]any, error) {
	r, err := sourceproposal.Parse(input)
	if err != nil {
		return nil, err
	}
	if err = s.ownedProject(ctx, account, project); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	unlock, err := s.lock(ctx, project)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if receipt, found, err := sourceproposal.Existing(ctx, s.config.DB, project, r); err != nil || found {
		return receipt, err
	}
	active, err := s.config.DB.Execute(ctx, sql("SELECT id FROM projects WHERE id=? AND account_id=? AND NOT EXISTS(SELECT 1 FROM project_archives WHERE project_archives.project_id=projects.id)", turso.Text(project), turso.Text(account)))
	if err != nil {
		return nil, err
	}
	if len(active.Rows) != 1 {
		return nil, &PublicError{409, "Restore the project before proposing source changes", nil}
	}

	connection, err := s.config.DB.Execute(ctx, sql("SELECT repo_owner,repo_name,default_branch,github_installation_id,token_encrypted FROM repo_connections WHERE project_id=? AND COALESCE(NULLIF(provider,''),'github')='github' ORDER BY id", turso.Text(project)))
	if err != nil {
		return nil, err
	}
	if len(connection.Rows) != 1 {
		return nil, &PublicError{409, "A single GitHub repository connection is required", nil}
	}
	row := connection.Rows[0]
	owner, repo, base := col(row, 0), col(row, 1), col(row, 2)
	api, err := reposURL(owner, repo, base)
	if err != nil {
		return nil, err
	}
	oauth := ""
	if encrypted := col(row, 4); encrypted != "" {
		oauth, err = s.config.Cipher.Decrypt(encrypted)
		if err != nil {
			return nil, err
		}
	}
	if oauth == "" {
		oauth, _, err = s.accountToken(ctx, account)
		if err != nil && col(row, 3) == "" {
			return nil, err
		}
	}
	token := oauth
	if installation := col(row, 3); installation != "" {
		token, err = s.InstallationToken(ctx, installation, oauth)
		if err != nil {
			return nil, err
		}
	}
	if token == "" {
		return nil, &PublicError{401, "Repository write access is not configured", nil}
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err = s.config.Client.api(ctx, "GET", api+"/git/ref/heads/"+url.PathEscape(base), token, "source base lookup", nil, &ref, 200); err != nil {
		return nil, err
	}
	if ref.Object.SHA != r.ExpectedRevision {
		return nil, &PublicError{409, "Repository revision changed; review the current source before proposing", nil}
	}
	// Read at the immutable commit, never a moving branch name.
	filePath := api + "/contents/" + escapedSourcePath(r.Path)
	data, _, status, err := s.config.Client.request(ctx, "GET", filePath+"?ref="+url.QueryEscape(r.ExpectedRevision), token, nil)
	if err != nil {
		return nil, err
	}
	var original []byte
	var sha string
	if status == 200 {
		var file struct{ SHA, Content, Encoding, Type string }
		if json.Unmarshal(data, &file) != nil || file.Type != "file" || file.Encoding != "base64" || file.SHA == "" {
			return nil, errors.New("source is not a regular encoded file")
		}
		original, err = base64.StdEncoding.DecodeString(strings.Join(strings.Fields(file.Content), ""))
		if err != nil || len(original) > 512<<10 {
			return nil, errors.New("source exceeds limit or is invalid base64")
		}
		sha = file.SHA
		if plumbing.ComputeHash(plumbing.BlobObject, original).String() != sha {
			return nil, errors.New("source blob integrity mismatch")
		}
	} else if status != 404 {
		return nil, &APIError{status, "source read"}
	}
	if err = r.CheckOriginal(original, status == 200); err != nil {
		return nil, err
	}
	if r.Source != nil && string(original) == *r.Source {
		return nil, &PublicError{409, "Source already matches the proposed content", nil}
	}
	if err = sourceproposal.Begin(ctx, s.config.DB, project, r); err != nil {
		return nil, err
	}
	if err = s.config.Client.api(ctx, "POST", api+"/git/refs", token, "source proposal branch", map[string]any{"ref": "refs/heads/" + r.Branch(), "sha": r.ExpectedRevision}, nil, 201); err != nil {
		return nil, err
	}
	update := map[string]any{"message": r.ProposalTitle(), "branch": r.Branch()}
	method := "PUT"
	if sha != "" {
		update["sha"] = sha
	}
	if r.Action == "delete" {
		method = "DELETE"
	} else {
		update["content"] = base64.StdEncoding.EncodeToString([]byte(*r.Source))
	}
	if err = s.config.Client.api(ctx, method, filePath, token, "authored source change", update, nil, 200, 201); err != nil {
		return nil, err
	}
	var pull struct {
		URL string `json:"html_url"`
	}
	body := "Explicit authored guideline " + r.Action + ". The supplied source bytes are preserved without reconstruction.\n\nMyContextProtocol operation: " + r.OperationID + "\nExpected source revision: " + r.ExpectedRevision
	if err = s.config.Client.api(ctx, "POST", api+"/pulls", token, "source draft pull request", map[string]any{"title": r.ProposalTitle(), "head": r.Branch(), "base": base, "body": body, "draft": true}, &pull, 201); err != nil {
		return nil, err
	}
	parsed, err := url.Parse(pull.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "github.com" || parsed.User != nil || !strings.HasPrefix(parsed.Path, "/"+owner+"/"+repo+"/pull/") {
		return nil, errors.New("invalid source proposal URL")
	}
	receipt := map[string]any{"operation_id": r.OperationID, "provider": "github", "status": "proposed", "pull_request_url": pull.URL, "branch": r.Branch(), "source_path": r.Path, "action": r.Action, "expected_revision": r.ExpectedRevision}
	if r.Source != nil {
		receipt["source_checksum"] = sourceproposal.Checksum([]byte(*r.Source))
	}
	if err = sourceproposal.Complete(ctx, s.config.DB, project, r, receipt); err != nil {
		return nil, err
	}
	return receipt, nil
}
func escapedSourcePath(path string) string {
	parts := strings.Split(path, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func (s *Service) ReadSource(ctx context.Context, account, project, path, revision string) (map[string]any, error) {
	if err := sourceproposal.ValidateRead(path, revision); err != nil {
		return nil, err
	}
	if err := s.ownedProject(ctx, account, project); err != nil {
		return nil, err
	}
	rows, err := s.config.DB.Execute(ctx, sql("SELECT repo_owner,repo_name,default_branch,github_installation_id,token_encrypted FROM repo_connections WHERE project_id=? AND COALESCE(NULLIF(provider,''),'github')='github' ORDER BY id", turso.Text(project)))
	if err != nil {
		return nil, err
	}
	if len(rows.Rows) != 1 {
		return nil, &PublicError{409, "A single GitHub connection is required", nil}
	}
	row := rows.Rows[0]
	api, err := reposURL(col(row, 0), col(row, 1), col(row, 2))
	if err != nil {
		return nil, err
	}
	oauth := ""
	if col(row, 4) != "" {
		oauth, err = s.config.Cipher.Decrypt(col(row, 4))
		if err != nil {
			return nil, err
		}
	}
	if oauth == "" {
		oauth, _, err = s.accountToken(ctx, account)
		if err != nil && col(row, 3) == "" {
			return nil, err
		}
	}
	token := oauth
	if col(row, 3) != "" {
		token, err = s.InstallationToken(ctx, col(row, 3), oauth)
		if err != nil {
			return nil, err
		}
	}
	if token == "" {
		return nil, &PublicError{401, "Repository read access is not configured", nil}
	}
	if revision == "" {
		var ref struct {
			Object struct {
				SHA string `json:"sha"`
			} `json:"object"`
		}
		if err = s.config.Client.api(ctx, "GET", api+"/git/ref/heads/"+url.PathEscape(col(row, 2)), token, "source revision lookup", nil, &ref, 200); err != nil {
			return nil, err
		}
		revision = ref.Object.SHA
		if err = sourceproposal.ValidateRead(path, revision); err != nil || revision == "" {
			return nil, errors.New("invalid source revision")
		}
	}
	var file struct{ SHA, Content, Encoding, Type string }
	data, _, status, err := s.config.Client.request(ctx, "GET", api+"/contents/"+escapedSourcePath(path)+"?ref="+url.QueryEscape(revision), token, nil)
	if err != nil {
		return nil, err
	}
	if status == 404 {
		return map[string]any{"path": path, "revision": revision, "exists": false, "checksum": nil, "source": nil}, nil
	}
	if status != 200 {
		return nil, &APIError{status, "authored source read"}
	}
	if json.Unmarshal(data, &file) != nil {
		return nil, errors.New("invalid source response")
	}
	if file.Type != "file" || file.Encoding != "base64" {
		return nil, errors.New("source is not a regular encoded file")
	}
	content, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(file.Content), ""))
	if err != nil || len(content) > 512<<10 || !utf8.Valid(content) {
		return nil, errors.New("source exceeds limit or is not UTF-8")
	}
	if plumbing.ComputeHash(plumbing.BlobObject, content).String() != file.SHA {
		return nil, errors.New("source blob integrity mismatch")
	}
	return map[string]any{"path": path, "revision": revision, "exists": true, "checksum": sourceproposal.Checksum(content), "source": string(content)}, nil
}
