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
	start := -1
	for i, m := range all {
		if m.Version == "021_tangled_webhook_dispatch" {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatal("unexpected migration order")
	}
	if err := migrations.Apply(ctx, db, migrations.Options{Initialize: true, Additions: all[:start]}); err != nil {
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

func TestRegistrationUpgradePreservesExistingSigningMaterialAndReceipts(t *testing.T) {
	ctx := context.Background()
	db := sqlitetest.New(t, "")
	all := appschema.Registry()
	start := -1
	for i, migration := range all {
		if migration.Version == "022_tangled_webhook_registration" {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatal("registration migration missing")
	}
	if err := migrations.Apply(ctx, db, migrations.Options{Initialize: true, Additions: all[:start]}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO accounts(id,login) VALUES('owner','owner')`,
		`INSERT INTO projects(id,account_id,name,slug) VALUES('project','owner','Project','project')`,
		`INSERT INTO repo_connections(id,project_id,provider,repo_owner,repo_name,default_branch,auth_type) VALUES('connection','project','tangled','actor','repo','main','atproto')`,
		`INSERT INTO tangled_webhooks(id,project_id,connection_id,repository_did,actor_did,branch,full_name,secret_encrypted,enabled,created_at) VALUES('hook','project','connection','repository','actor','main','actor/repo','retained-ciphertext',1,1)`,
		`INSERT INTO tangled_webhook_events(id,hook_id,revision,status,created_at,updated_at) VALUES('receipt','hook','revision','ready',1,1)`,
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
	r, err := db.Execute(ctx, turso.Statement{SQL: `SELECT h.secret_encrypted,h.enabled,h.registration_state,e.status FROM tangled_webhooks h JOIN tangled_webhook_events e ON e.hook_id=h.id`, WantRows: true})
	if err != nil || len(r.Rows) != 1 || r.Rows[0][0].Value != "retained-ciphertext" || r.Rows[0][1].Value != "1" || r.Rows[0][2].Value != "unregistered" || r.Rows[0][3].Value != "ready" {
		t.Fatalf("existing webhook changed: %+v %v", r, err)
	}
}
