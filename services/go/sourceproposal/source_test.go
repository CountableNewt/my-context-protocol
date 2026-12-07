package sourceproposal

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
)

func request() Request {
	source := "---\nname: Guide\n---\nKeep exact bytes.\n"
	return Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: "update", Path: "guides/example/SKILL.md", ExpectedRevision: strings.Repeat("a", 40), ExpectedChecksum: Checksum([]byte("original")), Source: &source}
}
func TestExplicitSourceValidation(t *testing.T) {
	r := request()
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../SKILL.md", "/SKILL.md", "a/../SKILL.md", ".git/SKILL.md", "a\\SKILL.md", "a/guide.md", "a//SKILL.md"} {
		r := request()
		r.Path = path
		if r.Validate() == nil {
			t.Fatal("unsafe source path", path)
		}
	}
	for _, mutate := range []func(*Request){func(r *Request) { r.ExpectedChecksum = "" }, func(r *Request) { r.ExpectedRevision = "main" }, func(r *Request) { r.Action = "create" }, func(r *Request) { r.Action = "delete" }, func(r *Request) { r.Source = nil }, func(r *Request) { r.OperationID = "id" }} {
		r := request()
		mutate(&r)
		if r.Validate() == nil {
			t.Fatal("accepted invalid request", r)
		}
	}
	if r.CheckOriginal([]byte("changed"), true) == nil || r.CheckOriginal(nil, false) == nil {
		t.Fatal("accepted stale source")
	}
	if err := r.CheckOriginal([]byte("original"), true); err != nil {
		t.Fatal(err)
	}
	r.Action = "create"
	r.ExpectedChecksum = ""
	if err := r.CheckOriginal(nil, false); err != nil {
		t.Fatal(err)
	}
	if r.CheckOriginal([]byte("existing"), true) == nil {
		t.Fatal("create overwrites existing file")
	}
	b, _ := json.Marshal(r)
	var input map[string]json.RawMessage
	json.Unmarshal(b, &input)
	input["unexpected"] = json.RawMessage(`true`)
	if _, err := Parse(input); err == nil {
		t.Fatal("unknown field accepted")
	}
}
func TestDurableReceiptNeverDuplicatesAnUncertainProposal(t *testing.T) {
	db := sqlitetest.New(t, migrations.BaselineSQL+MigrationSQL+`INSERT INTO accounts(id,github_id,login) VALUES('a',1,'owner');INSERT INTO projects(id,account_id,name,slug) VALUES('p','a','Project','project'),('q','a','Other','other');`)
	ctx := context.Background()
	r := request()
	if _, found, err := Existing(ctx, db, "p", r); err != nil || found {
		t.Fatal(found, err)
	}
	if err := Begin(ctx, db, "p", r); err != nil {
		t.Fatal(err)
	}
	if _, found, err := Existing(ctx, db, "p", r); err == nil || !found {
		t.Fatal("uncertain operation replayed")
	}
	if err := Begin(ctx, db, "p", r); err == nil {
		t.Fatal("duplicate reservation")
	}
	receipt := map[string]any{"pull_request_url": "https://github.com/owner/repo/pull/1"}
	if err := Complete(ctx, db, "p", r, receipt); err != nil {
		t.Fatal(err)
	}
	actual, found, err := Existing(ctx, db, "p", r)
	if err != nil || !found || actual["pull_request_url"] != receipt["pull_request_url"] {
		t.Fatal(actual, found, err)
	}
	if _, _, err = Existing(ctx, db, "q", r); err == nil {
		t.Fatal("cross-project receipt read")
	}
	r.Title = "different"
	if _, _, err = Existing(ctx, db, "p", r); err == nil {
		t.Fatal("reused operation for changed payload")
	}
}
