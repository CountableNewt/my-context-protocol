package appschema_test

import (
	"context"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/appschema"
	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func TestGuidelineWorkflowUpgradePreservesExistingDataAndIsRepeatable(t *testing.T) {
	db := sqlitetest.New(t, "")
	ctx := context.Background()
	all := appschema.Registry()
	workflowStart := -1
	for index, migration := range all {
		if migration.Version == "017_guideline_source_proposals" {
			workflowStart = index
			break
		}
	}
	if workflowStart < 0 {
		t.Fatal("workflow migration is missing")
	}
	if err := migrations.Apply(ctx, db, migrations.Options{Initialize: true, Additions: all[:workflowStart]}); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO accounts(id,login) VALUES('account','owner')`,
		`INSERT INTO projects(id,account_id,name,slug,suspended_at) VALUES('project','account','Project','project',123)`,
		`INSERT INTO skill_feedback(id,project_id,skill_id,skill_version,source_path,category,summary,issue_draft_json) VALUES('feedback','project','guide','v1','guide/SKILL.md','other','Existing feedback','{}')`,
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
	for _, table := range []string{"source_proposals", "feedback_triage", "project_deletions", "project_archives"} {
		if _, err := db.Execute(ctx, turso.Statement{SQL: "SELECT * FROM " + table, WantRows: true}); err != nil {
			t.Fatalf("missing workflow schema %s: %v", table, err)
		}
	}
	for _, query := range []string{
		`SELECT id FROM projects WHERE id='project' AND suspended_at=123`,
		`SELECT id FROM skill_feedback WHERE id='feedback' AND summary='Existing feedback'`,
		`SELECT id FROM projects p WHERE p.id='project' AND NOT EXISTS(SELECT 1 FROM project_archives a WHERE a.project_id=p.id)`,
	} {
		result, err := db.Execute(ctx, turso.Statement{SQL: query, WantRows: true})
		if err != nil || len(result.Rows) != 1 {
			t.Fatal("upgrade lost data or converted a legacy suspension to an explicit archive", query, result, err)
		}
	}
}
