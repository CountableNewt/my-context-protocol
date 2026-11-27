package githubapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
	"github.com/go-git/go-git/v5/plumbing"
)

func TestAuthoredSourceProposalsPreserveExactBytesAndReplayReceipt(t *testing.T) {
	for _, action := range []string{"create", "update", "delete"} {
		t.Run(action, func(t *testing.T) {
			s, db := setup(t)
			for _, query := range strings.Split(sourceproposal.MigrationSQL+mcp.LifecycleMigrationSQL, ";") {
				if strings.TrimSpace(query) != "" {
					if _, err := db.Execute(context.Background(), sql(query)); err != nil {
						t.Fatal(err)
					}
				}
			}
			// Historical billing suspension is not an explicit project archive.
			if _, err := db.Execute(context.Background(), sql("UPDATE projects SET suspended_at=1 WHERE id='project'")); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Execute(context.Background(), sql(`INSERT INTO repo_connections(id,project_id,provider,repo_owner,repo_name,default_branch,auth_type) VALUES('conn','project','github','owner','repo','main','oauth')`)); err != nil {
				t.Fatal(err)
			}
			original := "---\r\nname: Guide\r\n---\r\nOriginal\r\n"
			source := "---\r\nname: Guide\r\n---\r\nUpdated exact bytes\r\n"
			revision := strings.Repeat("a", 40)
			r := sourceproposal.Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: action, Path: "guides/SKILL.md", ExpectedRevision: revision}
			if action != "create" {
				r.ExpectedChecksum = sourceproposal.Checksum([]byte(original))
			}
			if action != "delete" {
				r.Source = &source
			}
			writes := 0
			reads := 0
			s.config.Client.HTTP = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				if req.Header.Get("Authorization") != "Bearer oauth" {
					t.Fatal("missing provider credential")
				}
				if req.Method == "GET" {
					reads++
					switch {
					case strings.Contains(req.URL.Path, "/git/ref/heads/"):
						return reply(200, `{"object":{"sha":"`+revision+`"}}`), nil
					case strings.Contains(req.URL.Path, "/contents/"):
						if req.URL.Query().Get("ref") != revision {
							t.Fatal("source read not pinned")
						}
						if action == "create" {
							return reply(404, `{}`), nil
						}
						b, _ := json.Marshal(map[string]any{"sha": plumbing.ComputeHash(plumbing.BlobObject, []byte(original)).String(), "encoding": "base64", "type": "file", "content": base64.StdEncoding.EncodeToString([]byte(original))})
						return reply(200, string(b)), nil
					}
				}
				writes++
				raw, _ := io.ReadAll(req.Body)
				var body map[string]any
				json.Unmarshal(raw, &body)
				switch {
				case strings.HasSuffix(req.URL.Path, "/git/refs"):
					if body["sha"] != revision || body["ref"] != "refs/heads/"+r.Branch() {
						t.Fatal(body)
					}
					return reply(201, `{}`), nil
				case strings.Contains(req.URL.Path, "/contents/"):
					if body["branch"] != r.Branch() {
						t.Fatal(body)
					}
					if action == "delete" {
						if req.Method != "DELETE" || body["content"] != nil {
							t.Fatal("bad deletion", body)
						}
					} else {
						content, err := base64.StdEncoding.DecodeString(body["content"].(string))
						if err != nil || string(content) != source {
							t.Fatal("source bytes changed", string(content))
						}
					}
					return reply(200, `{}`), nil
				case strings.HasSuffix(req.URL.Path, "/pulls"):
					if body["draft"] != true || body["base"] != "main" {
						t.Fatal(body)
					}
					return reply(201, `{"html_url":"https://github.com/owner/repo/pull/1"}`), nil
				}
				t.Fatalf("unexpected request %s %s", req.Method, req.URL)
				return nil, nil
			})}
			b, _ := json.Marshal(r)
			var input map[string]json.RawMessage
			json.Unmarshal(b, &input)
			receipt, err := s.ProposeSource(context.Background(), "account", "project", input)
			if err != nil || receipt["pull_request_url"] != "https://github.com/owner/repo/pull/1" || writes != 3 {
				t.Fatal(receipt, writes, err)
			}
			before := reads
			receipt, err = s.ProposeSource(context.Background(), "account", "project", input)
			if err != nil || writes != 3 || reads != before {
				t.Fatal("receipt replay contacted provider", receipt, err)
			}
			if _, err = s.ProposeSource(context.Background(), "other", "project", input); err == nil {
				t.Fatal("cross-owner mutation")
			}
		})
	}
}
func TestSourceReadReturnsFullOriginalAndChecksum(t *testing.T) {
	s, db := setup(t)
	db.Execute(context.Background(), sql(`INSERT INTO repo_connections(id,project_id,provider,repo_owner,repo_name,default_branch,auth_type) VALUES('conn','project','github','owner','repo','main','oauth')`))
	source := "---\nname: Guide\n---\nOriginal\n"
	revision := strings.Repeat("a", 40)
	s.config.Client.HTTP = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if strings.Contains(req.URL.Path, "git/ref") {
			return reply(200, `{"object":{"sha":"`+revision+`"}}`), nil
		}
		b, _ := json.Marshal(map[string]any{"sha": plumbing.ComputeHash(plumbing.BlobObject, []byte(source)).String(), "encoding": "base64", "type": "file", "content": base64.StdEncoding.EncodeToString([]byte(source))})
		return reply(200, string(b)), nil
	})}
	result, err := s.ReadSource(context.Background(), "account", "project", "SKILL.md", "")
	if err != nil || result["source"] != source || result["checksum"] != sourceproposal.Checksum([]byte(source)) || result["revision"] != revision {
		t.Fatal(result, err)
	}
}

func TestStaleSourceAndUncertainProposalNeverWriteAgain(t *testing.T) {
	for _, mode := range []string{"stale_revision", "stale_checksum", "uncertain_write"} {
		t.Run(mode, func(t *testing.T) {
			s, db := setup(t)
			for _, query := range strings.Split(sourceproposal.MigrationSQL+mcp.LifecycleMigrationSQL, ";") {
				if strings.TrimSpace(query) != "" {
					if _, err := db.Execute(context.Background(), sql(query)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, err := db.Execute(context.Background(), sql(`INSERT INTO repo_connections(id,project_id,provider,repo_owner,repo_name,default_branch,auth_type) VALUES('conn','project','github','owner','repo','main','oauth')`)); err != nil {
				t.Fatal(err)
			}
			revision := strings.Repeat("a", 40)
			source := "changed"
			r := sourceproposal.Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: "update", Path: "SKILL.md", ExpectedRevision: revision, ExpectedChecksum: sourceproposal.Checksum([]byte("original")), Source: &source}
			if mode == "stale_checksum" {
				r.ExpectedChecksum = strings.Repeat("b", 64)
			}
			writes := 0
			s.config.Client.HTTP = &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
				if req.Method == "GET" {
					if strings.Contains(req.URL.Path, "git/ref") {
						head := revision
						if mode == "stale_revision" {
							head = strings.Repeat("b", 40)
						}
						return reply(200, `{"object":{"sha":"`+head+`"}}`), nil
					}
					b, _ := json.Marshal(map[string]any{"sha": plumbing.ComputeHash(plumbing.BlobObject, []byte("original")).String(), "type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte("original"))})
					return reply(200, string(b)), nil
				}
				writes++
				return reply(503, `{}`), nil
			})}
			b, _ := json.Marshal(r)
			var input map[string]json.RawMessage
			json.Unmarshal(b, &input)
			if _, err := s.ProposeSource(context.Background(), "account", "project", input); err == nil {
				t.Fatal("invalid proposal succeeded")
			}
			if mode == "uncertain_write" {
				if writes != 1 {
					t.Fatal(writes)
				}
				if _, err := s.ProposeSource(context.Background(), "account", "project", input); err == nil || writes != 1 {
					t.Fatal("uncertain mutation repeated", writes, err)
				}
			} else if writes != 0 {
				t.Fatal("stale intent created external state")
			}
		})
	}
}

type sourceRaceDB struct {
	Database
	beforeLock func()
}

func (d *sourceRaceDB) Execute(ctx context.Context, statement turso.Statement) (*turso.Result, error) {
	if d.beforeLock != nil && strings.HasPrefix(statement.SQL, "INSERT INTO github_operation_locks") {
		callback := d.beforeLock
		d.beforeLock = nil
		callback()
	}
	return d.Database.Execute(ctx, statement)
}
func TestSourceProposalRechecksSuspensionAfterLease(t *testing.T) {
	s, db := setup(t)
	for _, query := range strings.Split(sourceproposal.MigrationSQL+mcp.LifecycleMigrationSQL, ";") {
		if strings.TrimSpace(query) != "" {
			if _, err := db.Execute(context.Background(), sql(query)); err != nil {
				t.Fatal(err)
			}
		}
	}
	s.config.DB = &sourceRaceDB{Database: db, beforeLock: func() {
		if _, err := db.Execute(context.Background(), sql("INSERT INTO project_archives(project_id,archived_at) VALUES('project',1)")); err != nil {
			t.Fatal(err)
		}
	}}
	s.config.Client.HTTP = &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		t.Fatal("suspended project reached provider")
		return nil, nil
	})}
	source := "changed"
	request := sourceproposal.Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: "create", Path: "SKILL.md", ExpectedRevision: strings.Repeat("a", 40), Source: &source}
	encoded, _ := json.Marshal(request)
	var input map[string]json.RawMessage
	json.Unmarshal(encoded, &input)
	if _, err := s.ProposeSource(context.Background(), "account", "project", input); err == nil {
		t.Fatal("stale preauthorized source mutation succeeded")
	}
	result, err := db.Execute(context.Background(), sql("SELECT operation_id FROM source_proposals"))
	if err != nil || len(result.Rows) != 0 {
		t.Fatal("suspended operation reserved", result, err)
	}
}
