package appschema_test

import (
	"context"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/appschema"
	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func TestTangledWebhookUpgradePreservesExistingProjectAndCredentials(t *testing.T) {
	ctx := context.Background()
	db := sqlitetest.New(t, "")
	all := appschema.Registry()
	if all[len(all)-1].Version != "021_tangled_webhook_dispatch" {
		t.Fatal("unexpected migration order")
	}
	if err := migrations.Apply(ctx, db, migrations.Options{Initialize: true, Additions: all[:len(all)-1]}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO accounts(id,login,github_token_encrypted) VALUES('owner','owner','retained-encrypted-token')`,
		`INSERT INTO projects(id,account_id,name,slug) VALUES('project','owner','Project','project')`,
	} {
		if _, err := db.Execute(ctx, turso.Statement{SQL: sql}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := migrations.Apply(ctx, db, migrations.Options{Additions: all}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := db.Execute(ctx, turso.Statement{SQL: `SELECT p.name,a.github_token_encrypted FROM projects p JOIN accounts a ON a.id=p.account_id WHERE p.id='project'`, WantRows: true})
	if err != nil || len(r.Rows) != 1 || r.Rows[0][0].Value != "Project" || r.Rows[0][1].Value != "retained-encrypted-token" {
		t.Fatalf("existing data changed: %+v %v", r, err)
	}
	r, err = db.Execute(ctx, turso.Statement{SQL: `SELECT name FROM sqlite_schema WHERE type='table' AND name IN ('tangled_webhooks','tangled_webhook_events')`, WantRows: true})
	if err != nil || len(r.Rows) != 2 {
		t.Fatalf("private webhook tables missing: %+v %v", r, err)
	}
}
