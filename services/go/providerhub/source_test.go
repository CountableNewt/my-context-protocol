package providerhub

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/CountableNewt/my-context-protocol/services/go/tangled"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func (f *fakeTangled) WriteAuthenticatedSourceBranch(ctx context.Context, c tangled.MetadataChange) (tangled.MetadataBranch, error) {
	return f.WriteMetadataBranch(ctx, c)
}
func TestSourceProposalDispatchAndReceipt(t *testing.T) {
	h, db, fake := fixture(t)
	connect(t, h)
	for _, query := range strings.Split(sourceproposal.MigrationSQL+mcp.LifecycleMigrationSQL, ";") {
		if strings.TrimSpace(query) != "" {
			if _, err := db.Execute(context.Background(), statement(query)); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Old billing suspension timestamps must not gate full-feature accounts.
	if _, err := db.Execute(context.Background(), statement("UPDATE projects SET suspended_at=1 WHERE id='project'")); err != nil {
		t.Fatal(err)
	}
	source := "---\nname: Guide\n---\nChanged\n"
	request := sourceproposal.Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: "update", Path: "SKILL.md", ExpectedRevision: fake.head, ExpectedChecksum: sourceproposal.Checksum([]byte("original")), Source: &source}
	encoded, _ := json.Marshal(request)
	var input map[string]json.RawMessage
	json.Unmarshal(encoded, &input)
	receipt, err := h.ProposeSource(context.Background(), "account", "project", input)
	if err != nil || receipt["provider"] != "tangled" || receipt["status"] != "proposed" || fake.writes != 1 || fake.proposals != 1 {
		t.Fatal(receipt, err)
	}
	if fake.change.Source == nil || *fake.change.Source.Source != source || fake.change.ExpectedBase != request.ExpectedRevision {
		t.Fatal("source dispatch lost intent")
	}
	_, err = h.ProposeSource(context.Background(), "account", "project", input)
	if err != nil || fake.writes != 1 || fake.proposals != 1 {
		t.Fatal("receipt replay duplicated native proposal", err)
	}
	if _, err = h.ProposeSource(context.Background(), "other", "project", input); err == nil {
		t.Fatal("cross-owner source proposal")
	}
}

func (f *fakeTangled) ReadAuthenticatedSource(_ context.Context, actor, repository, branch, path, revision string) (map[string]any, error) {
	return map[string]any{"revision": revision, "exists": true, "source": "original", "checksum": sourceproposal.Checksum([]byte("original"))}, nil
}
func TestTangledSourcePreflightDoesNotReserveInvalidIntent(t *testing.T) {
	for _, mode := range []string{"checksum", "noop"} {
		t.Run(mode, func(t *testing.T) {
			h, db, fake := fixture(t)
			connect(t, h)
			for _, query := range strings.Split(sourceproposal.MigrationSQL+mcp.LifecycleMigrationSQL, ";") {
				if strings.TrimSpace(query) != "" {
					if _, err := db.Execute(context.Background(), statement(query)); err != nil {
						t.Fatal(err)
					}
				}
			}
			source := "changed"
			checksum := strings.Repeat("b", 64)
			if mode == "noop" {
				source = "original"
				checksum = sourceproposal.Checksum([]byte("original"))
			}
			request := sourceproposal.Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: "update", Path: "SKILL.md", ExpectedRevision: fake.head, ExpectedChecksum: checksum, Source: &source}
			encoded, _ := json.Marshal(request)
			var input map[string]json.RawMessage
			json.Unmarshal(encoded, &input)
			if _, err := h.ProposeSource(context.Background(), "account", "project", input); err == nil {
				t.Fatal("invalid intent accepted")
			}
			rows, err := h.query(context.Background(), "SELECT operation_id FROM source_proposals")
			if err != nil || len(rows) != 0 || fake.writes != 0 || fake.proposals != 0 {
				t.Fatal("preflight reserved an operation or wrote external state", rows, err)
			}
		})
	}
}

type sourceRaceDB struct {
	Database
	beforeLock func()
}

func (d *sourceRaceDB) Execute(ctx context.Context, statement turso.Statement) (*turso.Result, error) {
	if d.beforeLock != nil && strings.HasPrefix(statement.SQL, "INSERT INTO sync_project_locks") {
		callback := d.beforeLock
		d.beforeLock = nil
		callback()
	}
	return d.Database.Execute(ctx, statement)
}
func TestTangledSourceRechecksSuspensionUnderLifecycleLease(t *testing.T) {
	h, db, fake := fixture(t)
	connect(t, h)
	for _, query := range strings.Split(sourceproposal.MigrationSQL+mcp.LifecycleMigrationSQL, ";") {
		if strings.TrimSpace(query) != "" {
			if _, err := db.Execute(context.Background(), statement(query)); err != nil {
				t.Fatal(err)
			}
		}
	}
	h.cfg.DB = &sourceRaceDB{Database: db, beforeLock: func() {
		if _, err := db.Execute(context.Background(), statement("INSERT INTO project_archives(project_id,archived_at) VALUES('project',1)")); err != nil {
			t.Fatal(err)
		}
	}}
	source := "changed"
	request := sourceproposal.Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: "update", Path: "SKILL.md", ExpectedRevision: fake.head, ExpectedChecksum: sourceproposal.Checksum([]byte("original")), Source: &source}
	encoded, _ := json.Marshal(request)
	var input map[string]json.RawMessage
	json.Unmarshal(encoded, &input)
	if _, err := h.ProposeSource(context.Background(), "account", "project", input); err == nil {
		t.Fatal("stale preauthorized source mutation succeeded")
	}
	rows, err := h.query(context.Background(), "SELECT operation_id FROM source_proposals")
	if err != nil || len(rows) != 0 || fake.writes != 0 || fake.proposals != 0 {
		t.Fatal("suspended project wrote source", rows, err)
	}
}
