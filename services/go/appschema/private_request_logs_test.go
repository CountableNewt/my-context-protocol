package appschema_test

import (
	"context"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/appschema"
	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/requestlog"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func TestPrivateRequestLogUpgradePreservesHistoryAndCombinesOwnerReads(t *testing.T) {
	ctx := context.Background()
	db := sqlitetest.New(t, "")
	all := appschema.Registry()
	start := -1
	for i, migration := range all {
		if migration.Version == "020_private_request_logs" {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatal("test must upgrade from the pre-private-log schema")
	}
	if err := migrations.Apply(ctx, db, migrations.Options{Initialize: true, Additions: all[:start]}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO accounts(id,login) VALUES('owner','owner')`,
		`INSERT INTO projects(id,account_id,name,slug) VALUES('project','owner','Project','project')`,
		`INSERT INTO request_logs(id,project_id,timestamp,client_id,method,status) VALUES('legacy','project',1,'oauth:legacy','tools/list','200')`,
	} {
		if _, err := db.Execute(ctx, turso.Statement{SQL: sql}); err != nil {
			t.Fatal(err)
		}
	}
	for attempt := 0; attempt < 2; attempt++ {
		if err := migrations.Apply(ctx, db, migrations.Options{Additions: all}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Execute(ctx, turso.Statement{SQL: `INSERT INTO private_request_logs(id,project_id,timestamp,client_id,method,status) VALUES('private','project',2,'apikey:key','tools/call','200')`}); err != nil {
		t.Fatal(err)
	}
	result, err := db.Execute(ctx, turso.Statement{SQL: "SELECT id,client_id FROM " + requestlog.Relation + " WHERE project_id='project' ORDER BY timestamp DESC", WantRows: true})
	if err != nil || len(result.Rows) != 2 || result.Rows[0][0].Value != "private" || result.Rows[0][1].Value != "apikey:key" || result.Rows[1][0].Value != "legacy" || result.Rows[1][1].Value != "oauth:legacy" {
		t.Fatalf("upgrade changed or hid operational history: %+v %v", result, err)
	}
	result, err = db.Execute(ctx, turso.Statement{SQL: "SELECT name FROM sqlite_schema WHERE type='index' AND tbl_name='private_request_logs' AND name NOT LIKE 'sqlite_%'", WantRows: true})
	if err != nil || len(result.Rows) != 2 {
		t.Fatal("private log indexes missing", err)
	}
	if _, err = db.Execute(ctx, turso.Statement{SQL: `INSERT INTO private_request_logs(id,project_id,method,status) VALUES('cross-project','missing','tools/list','200')`}); err == nil {
		t.Fatal("private log accepted an unknown project")
	}
}
