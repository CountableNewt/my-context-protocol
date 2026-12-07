package sourceproposal

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func TestFailureDiagnosticCannotOverwriteAnotherIntentOrCompletedReceipt(t *testing.T) {
	db := sqlitetest.New(t, migrations.BaselineSQL+MigrationSQL+`INSERT INTO accounts(id,github_id,login) VALUES('a',1,'owner');INSERT INTO projects(id,account_id,name,slug) VALUES('p','a','Project','project'),('q','a','Other','other');`)
	ctx := context.Background()
	r := request()
	if err := Begin(ctx, db, "p", r); err != nil {
		t.Fatal(err)
	}
	diagnostic := FailureDiagnostic{Phase: "git_branch", ReasonCode: "SourceTreeEntryMismatch"}
	if err := RecordFailure(ctx, db, "p", r, diagnostic); err != nil {
		t.Fatal(err)
	}
	rows, err := db.Execute(ctx, statement("SELECT status,receipt_json FROM source_proposals WHERE operation_id=?", turso.Text(r.OperationID)))
	if err != nil || len(rows.Rows) != 1 || rows.Rows[0][0].Value != "started" {
		t.Fatal("diagnosis changed operation status", err)
	}
	var stored map[string]any
	if json.Unmarshal([]byte(rows.Rows[0][1].Value.(string)), &stored) != nil || stored["reason_code"] != "SourceTreeEntryMismatch" {
		t.Fatal("diagnosis missing")
	}
	if _, found, err := Existing(ctx, db, "p", r); err == nil || !found {
		t.Fatal("diagnosis permitted an uncertain retry")
	}
	if err := RecordFailure(ctx, db, "q", r, diagnostic); err == nil {
		t.Fatal("cross-project diagnosis write")
	}
	changed := r
	changed.Title = "changed"
	if err := RecordFailure(ctx, db, "p", changed, diagnostic); err == nil {
		t.Fatal("changed-request diagnosis write")
	}
	if err := Complete(ctx, db, "p", r, map[string]any{"status": "proposed"}); err != nil {
		t.Fatal(err)
	}
	if err := RecordFailure(ctx, db, "p", r, diagnostic); err == nil {
		t.Fatal("late failure overwrote completed receipt")
	}
	receipt, found, err := Existing(ctx, db, "p", r)
	if err != nil || !found || receipt["status"] != "proposed" {
		t.Fatal("completed receipt changed", err)
	}
}
