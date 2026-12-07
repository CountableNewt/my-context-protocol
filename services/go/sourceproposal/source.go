// Package sourceproposal validates explicit authored-file changes and persists
// their receipts. It never reconstructs Markdown from compiled instructions.
package sourceproposal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

const MigrationSQL = `CREATE TABLE source_proposals(operation_id TEXT PRIMARY KEY,project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,request_hash TEXT NOT NULL,status TEXT NOT NULL CHECK(status IN ('started','complete')),receipt_json TEXT,created_at INTEGER NOT NULL);CREATE INDEX source_proposals_project ON source_proposals(project_id,created_at);`

type Request struct {
	OperationID      string  `json:"operation_id"`
	Action           string  `json:"action"`
	Path             string  `json:"path"`
	ExpectedRevision string  `json:"expected_revision"`
	ExpectedChecksum string  `json:"expected_checksum,omitempty"`
	Source           *string `json:"source,omitempty"`
	Title            string  `json:"title,omitempty"`
}

var oid = regexp.MustCompile(`^[0-9a-f]{40}$`)
var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func Parse(input map[string]json.RawMessage) (Request, error) {
	b, err := json.Marshal(input)
	if err != nil {
		return Request{}, err
	}
	var r Request
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if err = d.Decode(&r); err != nil {
		return r, problem(400, "Invalid source proposal fields")
	}
	return r, r.Validate()
}
func (r Request) Validate() error {
	if !uuid.MatchString(r.OperationID) {
		return problem(400, "operation_id must be a lowercase UUID")
	}
	if r.Action != "create" && r.Action != "update" && r.Action != "delete" {
		return problem(400, "action must be create, update or delete")
	}
	if r.Path == "" || len(r.Path) > 1024 || !utf8.ValidString(r.Path) || strings.ContainsAny(r.Path, "\\\x00\r\n") || strings.HasPrefix(r.Path, "/") || path.Clean(r.Path) != r.Path || path.Base(r.Path) != "SKILL.md" {
		return problem(400, "path must be a normalized repository-relative SKILL.md path")
	}
	for _, part := range strings.Split(r.Path, "/") {
		if strings.EqualFold(part, ".git") || part == "." || part == ".." {
			return problem(400, "Git internals and parent source paths are not supported")
		}
	}
	if !oid.MatchString(r.ExpectedRevision) {
		return problem(400, "expected_revision must be an exact lowercase Git commit SHA")
	}
	if r.Action == "create" {
		if r.ExpectedChecksum != "" {
			return problem(400, "create requires an absent file, not expected_checksum")
		}
	} else {
		b, e := hex.DecodeString(r.ExpectedChecksum)
		if e != nil || len(b) != 32 || r.ExpectedChecksum != strings.ToLower(r.ExpectedChecksum) {
			return problem(400, "expected_checksum must be the original source SHA256")
		}
	}
	if r.Action == "delete" {
		if r.Source != nil {
			return problem(400, "delete does not accept source")
		}
	} else if r.Source == nil || len(*r.Source) == 0 || len(*r.Source) > 512<<10 || !utf8.ValidString(*r.Source) || strings.ContainsRune(*r.Source, 0) {
		return problem(400, "source must contain the complete UTF-8 authored file, at most 512 KiB")
	}
	if len(r.Title) > 200 || strings.ContainsAny(r.Title, "\r\n\x00") || !utf8.ValidString(r.Title) {
		return problem(400, "invalid proposal title")
	}
	return nil
}
func Checksum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func (r Request) CheckOriginal(content []byte, exists bool) error {
	if r.Action == "create" {
		if exists {
			return problem(409, "Source already exists")
		}
		return nil
	}
	if !exists {
		return problem(409, "Source no longer exists")
	}
	if Checksum(content) != r.ExpectedChecksum {
		return problem(409, "Source checksum changed; review the current authored file")
	}
	return nil
}
func (r Request) ProposalTitle() string {
	if r.Title != "" {
		return r.Title
	}
	return "Guideline source: " + r.Action + " " + r.Path
}
func (r Request) Branch() string { return "mycontext/source/" + r.OperationID }

type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string                 { return e.Message }
func (e *Error) HTTPStatus() int               { return e.Status }
func problem(status int, message string) error { return &Error{status, message} }

type Database interface {
	Execute(context.Context, turso.Statement) (*turso.Result, error)
}

func statement(query string, args ...turso.Value) turso.Statement {
	return turso.Statement{SQL: query, Args: args, WantRows: true}
}

// Existing checks an operation receipt before contacting a provider. Started
// means an external outcome may be uncertain: never duplicate that operation.
func Existing(ctx context.Context, db Database, project string, r Request) (map[string]any, bool, error) {
	b, _ := json.Marshal(r)
	hash := Checksum(b)
	rows, err := db.Execute(ctx, statement("SELECT project_id,request_hash,status,receipt_json FROM source_proposals WHERE operation_id=?", turso.Text(r.OperationID)))
	if err != nil {
		return nil, false, err
	}
	if rows == nil {
		return nil, false, errors.New("invalid proposal database response")
	}
	if len(rows.Rows) == 0 {
		return nil, false, nil
	}
	row := rows.Rows[0]
	if len(row) != 4 {
		return nil, false, errors.New("invalid proposal receipt")
	}
	if row[0].Value != project || row[1].Value != hash {
		return nil, true, problem(409, "operation_id belongs to a different source proposal")
	}
	if row[2].Value != "complete" {
		return nil, true, problem(409, "Source proposal outcome is uncertain; inspect branch "+r.Branch()+" before creating another operation")
	}
	var receipt map[string]any
	raw, ok := row[3].Value.(string)
	if !ok || json.Unmarshal([]byte(raw), &receipt) != nil || receipt == nil {
		return nil, true, errors.New("invalid source proposal receipt")
	}
	return receipt, true, nil
}
func Begin(ctx context.Context, db Database, project string, r Request) error {
	b, _ := json.Marshal(r)
	result, err := db.Execute(ctx, statement("INSERT INTO source_proposals(operation_id,project_id,request_hash,status,created_at) VALUES(?,?,?,'started',?) ON CONFLICT(operation_id) DO NOTHING RETURNING operation_id", turso.Text(r.OperationID), turso.Text(project), turso.Text(Checksum(b)), turso.Integer(time.Now().Unix())))
	if err != nil {
		return err
	}
	if result == nil || len(result.Rows) != 1 {
		return problem(409, "Source proposal operation is already reserved; retry the same request to inspect its receipt")
	}
	return nil
}
func Complete(ctx context.Context, db Database, project string, r Request, receipt map[string]any) error {
	b, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	result, err := db.Execute(ctx, statement("UPDATE source_proposals SET status='complete',receipt_json=? WHERE operation_id=? AND project_id=? AND status='started' RETURNING operation_id", turso.Text(string(b)), turso.Text(r.OperationID), turso.Text(project)))
	if err != nil {
		return err
	}
	if result == nil || len(result.Rows) != 1 {
		return errors.New("source proposal receipt was not persisted")
	}
	return nil
}

// ValidateRead accepts a pinned revision or an empty revision meaning the current
// connected branch. Responses always return an exact commit identity.
func ValidateRead(sourcePath, revision string) error {
	source := "read validation"
	r := Request{OperationID: "00000000-0000-4000-8000-000000000000", Action: "create", Path: sourcePath, ExpectedRevision: revision, Source: &source}
	if revision == "" {
		r.ExpectedRevision = strings.Repeat("0", 40)
	}
	return r.Validate()
}
