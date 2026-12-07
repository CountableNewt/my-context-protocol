package snapshotimport

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func TestOwnedColumnAdditionsMatchOnlyCompletedShippedSchemas(t *testing.T) {
	ctx := context.Background()
	all := additiveMigrations()
	registration := -1
	for i, m := range all {
		if m.Version == "022_tangled_webhook_registration" {
			registration = i
		}
	}
	if registration < 0 {
		t.Fatal("registration migration missing")
	}
	db := sqlitetest.New(t, "")
	if err := migrations.Apply(ctx, db, migrations.Options{Initialize: true, Additions: all[:registration]}); err != nil {
		t.Fatal(err)
	}
	before, err := destinationSchema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = checkOwnedSchema(before); err != nil {
		t.Fatal("prior shipped schema rejected", err)
	}
	if err = migrations.Apply(ctx, db, migrations.Options{Additions: all}); err != nil {
		t.Fatal(err)
	}
	after, err := destinationSchema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := ownedSchema()
	if err != nil || normalizedCreate(after["tangled_webhooks"]) != expected["tangled_webhooks"] {
		t.Fatalf("reconstructed DDL differs from SQLite: %v\n%s\n%s", err, after["tangled_webhooks"], expected["tangled_webhooks"])
	}
	if err = checkOwnedSchema(after); err != nil {
		t.Fatal("current shipped schema rejected", err)
	}
	// A partial registration migration is not a completed shipped definition.
	partial := map[string]string{}
	for name, ddl := range before {
		partial[name] = ddl
	}
	statements, err := migrations.SplitSQL(all[registration].SQL)
	if err != nil {
		t.Fatal(err)
	}
	if err = applyOwnedAddColumn(partial, statements[0]); err != nil {
		t.Fatal(err)
	}
	if err = checkOwnedSchema(partial); err == nil {
		t.Fatal("partially altered schema accepted")
	}
	if _, err = db.Execute(ctx, turso.Statement{SQL: "ALTER TABLE tangled_webhooks ADD COLUMN unowned TEXT"}); err != nil {
		t.Fatal(err)
	}
	drift, err := destinationSchema(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = checkOwnedSchema(drift); err == nil {
		t.Fatal("unowned column accepted")
	}
}

func TestRegistrationSchemaSnapshotRoundTripPreservesNewAndHistoricalRows(t *testing.T) {
	for _, current := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-registration", true: "registered"}[current], func(t *testing.T) {
			ctx := context.Background()
			all := additiveMigrations()
			if !current {
				for i, m := range all {
					if m.Version == "022_tangled_webhook_registration" {
						all = all[:i]
						break
					}
				}
			}
			db := sqlitetest.New(t, "")
			if err := migrations.Apply(ctx, db, migrations.Options{Initialize: true, Additions: all}); err != nil {
				t.Fatal(err)
			}
			for _, sql := range []string{
				`INSERT INTO accounts(id,login) VALUES('owner','owner')`,
				`INSERT INTO projects(id,account_id,name,slug) VALUES('project','owner','Project','project')`,
				`INSERT INTO repo_connections(id,project_id,provider,repo_owner,repo_name,default_branch,auth_type) VALUES('connection','project','tangled','did:plc:owner','skills','main','atproto')`,
				`INSERT INTO tangled_webhooks(id,project_id,connection_id,repository_did,actor_did,branch,secret_encrypted,enabled,created_at) VALUES('hook','project','connection','did:plc:repo','did:plc:owner','main','retained-ciphertext',1,123)`,
			} {
				if _, err := db.Execute(ctx, turso.Statement{SQL: sql}); err != nil {
					t.Fatal(err)
				}
			}
			if current {
				if _, err := db.Execute(ctx, turso.Statement{SQL: `UPDATE tangled_webhooks SET registration_state='registered',registration_error='',remote_hook_id='remote',spindle_did='did:web:spindle.example' WHERE id='hook'`}); err != nil {
					t.Fatal(err)
				}
			}
			dir := t.TempDir()
			artifact := filepath.Join(dir, "snapshot.jsonl")
			snapshot, err := ExportRemote(ctx, db, artifact, RemoteExportOptions{WritersPaused: true, CurrentSchema: true})
			if err != nil {
				t.Fatal(err)
			}
			target := sqlitetest.New(t, "")
			if _, err = Transfer(ctx, target, artifact, Options{Initialize: true}); err != nil {
				t.Fatal(err)
			}
			if got := scalar(t, target, "SELECT secret_encrypted FROM tangled_webhooks"); got.Value != "retained-ciphertext" {
				t.Fatal("signing ciphertext changed")
			}
			if current {
				if got := scalar(t, target, "SELECT registration_state||':'||remote_hook_id||':'||spindle_did FROM tangled_webhooks"); got.Value != "registered:remote:did:web:spindle.example" {
					t.Fatal("registration state changed")
				}
			}
			if _, err = Verify(ctx, target, artifact); err != nil {
				t.Fatal(err)
			}
			restored := filepath.Join(dir, "restored.sqlite")
			if _, err = RestoreLocal(ctx, artifact, restored); err != nil {
				t.Fatal(err)
			}
			exported, err := Export(ctx, restored, filepath.Join(dir, "reexport.jsonl"))
			if err != nil || exported.ID != snapshot.ID {
				t.Fatalf("offline round trip changed: %v", err)
			}
		})
	}
}

func TestOwnedColumnParserRejectsOtherSchemaChanges(t *testing.T) {
	for _, sql := range []string{"ALTER TABLE t DROP COLUMN a", "ALTER TABLE t RENAME COLUMN a TO b", "ALTER TABLE absent ADD COLUMN b TEXT", "ALTER TABLE t ADD COLUMN a TEXT", "ALTER TABLE t ADD COLUMN b TEXT, c TEXT"} {
		expected := map[string]string{"t": "CREATE TABLE t(a TEXT)"}
		if err := applyOwnedAddColumn(expected, sql); err == nil {
			t.Fatalf("unsupported change accepted: %s", sql)
		}
		if !strings.Contains(expected["t"], "a TEXT") {
			t.Fatal("rejected change mutated schema")
		}
	}
}
