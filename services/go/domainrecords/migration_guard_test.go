package domainrecords

import (
	"context"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/atproto"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

type migrationEditRecords struct {
	*memoryRecords
	afterManifest func()
	done          bool
}

func (r *migrationEditRecords) Put(ctx context.Context, m atproto.Mutation) (atproto.Reference, error) {
	ref, err := r.memoryRecords.Put(ctx, m)
	if err == nil && m.Collection == Namespace+"manifest" && !r.done {
		r.done = true
		r.afterManifest()
	}
	return ref, err
}

func TestInitialSpaceMigrationRejectsSourceEditsAfterRemoteCommit(t *testing.T) {
	for _, sql := range []string{
		"UPDATE projects SET name='Concurrent edit' WHERE id='project'",
		"UPDATE projects SET created_at=1234.375 WHERE id='project'",
		"UPDATE projects SET custom_domain='edited.example' WHERE id='project'",
		"DELETE FROM repo_connections WHERE id='repo'",
		"INSERT INTO releases(id,project_id,commit_sha,status) VALUES('new-release','project','new-sha','ready')",
	} {
		t.Run(sql, func(t *testing.T) {
			e, db, records := spaceFixture(t)
			ctx := context.Background()
			review, err := e.PublicationReview(ctx, account, owner, "project", false)
			if err != nil {
				t.Fatal(err)
			}
			raced := &migrationEditRecords{memoryRecords: records, afterManifest: func() {
				if _, err := db.Execute(ctx, statement(sql)); err != nil {
					t.Fatal(err)
				}
			}}
			e.Records, e.Publisher.Records = raced, raced
			if _, err := e.Publish(ctx, account, review, spaceConsent(review, false)); err == nil {
				t.Fatal("migration overwrote a concurrent source edit")
			}
			if !raced.done {
				t.Fatal("test did not reach the remote commit boundary")
			}
			if got := publicationScalar(t, db, "SELECT COUNT(*) FROM domain_canonical_projects"); got != "0" {
				t.Fatal("failed migration installed canonical receipt")
			}
			if strings.Contains(sql, "SET name=") && name(t, db) != "Concurrent edit" {
				t.Fatal("concurrent edit was lost")
			}
			if strings.HasPrefix(sql, "DELETE") && publicationScalar(t, db, "SELECT COUNT(*) FROM repo_connections WHERE id='repo'") != "0" {
				t.Fatal("concurrent deletion was restored")
			}
			if strings.HasPrefix(sql, "INSERT") && publicationScalar(t, db, "SELECT COUNT(*) FROM releases WHERE id='new-release'") != "1" {
				t.Fatal("concurrent insertion was pruned")
			}
		})
	}
}

func TestMigrationSourceGuardPreservesExcludedTelemetryAndPrivateFields(t *testing.T) {
	e, db, records := spaceFixture(t)
	ctx := context.Background()
	review, err := e.PublicationReview(ctx, account, owner, "project", false)
	if err != nil {
		t.Fatal(err)
	}
	raced := &migrationEditRecords{memoryRecords: records, afterManifest: func() {
		if _, err := db.Batch(ctx, []turso.Statement{
			statement("UPDATE repo_connections SET token_encrypted='new-private-token' WHERE id='repo'"),
			statement("INSERT INTO private_request_logs(id,project_id,method,status) VALUES('new-log','project','tools/call','200')"),
		}); err != nil {
			t.Fatal(err)
		}
	}}
	e.Records, e.Publisher.Records = raced, raced
	if _, err := e.Publish(ctx, account, review, spaceConsent(review, false)); err != nil {
		t.Fatal("excluded private changes invalidated metadata migration", err)
	}
	if publicationScalar(t, db, "SELECT token_encrypted FROM repo_connections WHERE id='repo'") != "new-private-token" || publicationScalar(t, db, "SELECT COUNT(*) FROM private_request_logs WHERE id='new-log'") != "1" {
		t.Fatal("private changes did not survive migration")
	}
}

func TestMigrationSourceGuardIncludesConsentedRequestHistory(t *testing.T) {
	e, db, records := spaceFixture(t)
	ctx := context.Background()
	review, err := e.PublicationReview(ctx, account, owner, "project", true)
	if err != nil {
		t.Fatal(err)
	}
	raced := &migrationEditRecords{memoryRecords: records, afterManifest: func() {
		if _, err := db.Execute(ctx, statement("INSERT INTO private_request_logs(id,project_id,method,status) VALUES('new-log','project','tools/call','200')")); err != nil {
			t.Fatal(err)
		}
	}}
	e.Records, e.Publisher.Records = raced, raced
	if _, err := e.Publish(ctx, account, review, spaceConsent(review, true)); err == nil {
		t.Fatal("consented request insertion was overwritten")
	}
	if publicationScalar(t, db, "SELECT COUNT(*) FROM private_request_logs WHERE id='new-log'") != "1" {
		t.Fatal("new request log was lost")
	}
}

func TestMigrationSourceGuardComparesAuthoredCanonicalJSON(t *testing.T) {
	for _, test := range []struct {
		name, after string
		allowed     bool
	}{
		{"format and generated instructions", `{ "instructions":"new generated body", "source": {"revision":"sha","path":"SKILL.md"}, "name":"Skill" }`, true},
		{"authored value", `{"name":"Edited","source":{"revision":"sha","path":"SKILL.md"},"instructions":"body"}`, false},
		{"authored source", `{"name":"Skill","source":{"revision":"other","path":"SKILL.md"},"instructions":"body"}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			e, db, records := spaceFixture(t)
			ctx := context.Background()
			if _, err := db.Batch(ctx, []turso.Statement{
				statement("INSERT INTO releases(id,project_id,commit_sha,status) VALUES('release','project','sha','ready')"),
				statement("INSERT INTO skill_packages(id,release_id,path,name,validation_status) VALUES('package','release','SKILL.md','Skill','valid')"),
				statement("INSERT INTO compiled_skills(id,release_id,skill_package_id,path,name,skill_body,exposure_type,risk_level,repo_specific,status,canonical_json) VALUES('compiled','release','package','SKILL.md','Skill','body','tool','low',0,'ready',?)", turso.Text(`{"name":"Skill","source":{"revision":"sha","path":"SKILL.md"},"instructions":"body"}`)),
			}); err != nil {
				t.Fatal(err)
			}
			review, err := e.PublicationReview(ctx, account, owner, "project", false)
			if err != nil {
				t.Fatal(err)
			}
			raced := &migrationEditRecords{memoryRecords: records, afterManifest: func() {
				if _, err := db.Execute(ctx, statement("UPDATE compiled_skills SET canonical_json=? WHERE id='compiled'", turso.Text(test.after))); err != nil {
					t.Fatal(err)
				}
			}}
			e.Records, e.Publisher.Records = raced, raced
			_, err = e.Publish(ctx, account, review, spaceConsent(review, false))
			if test.allowed && err != nil {
				t.Fatal("non-authored JSON formatting blocked migration", err)
			}
			if !test.allowed && err == nil {
				t.Fatal("migration ignored authored JSON change")
			}
		})
	}
}
