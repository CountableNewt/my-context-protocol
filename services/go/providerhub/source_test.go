package providerhub

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/CountableNewt/my-context-protocol/services/go/tangled"
)

func (f *fakeTangled) WriteAuthenticatedSourceBranch(ctx context.Context, c tangled.MetadataChange) (tangled.MetadataBranch, error) {
	return f.WriteMetadataBranch(ctx, c)
}
func TestSourceProposalDispatchAndReceipt(t *testing.T) {
	h, db, fake := fixture(t)
	connect(t, h)
	for _, query := range strings.Split(sourceproposal.MigrationSQL, ";") {
		if strings.TrimSpace(query) != "" {
			if _, err := db.Execute(context.Background(), statement(query)); err != nil {
				t.Fatal(err)
			}
		}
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
