package domainrecords

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/requestlog"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func TestOperationalRequestLogsStayPrivateAcrossPublicationAndReconciliation(t *testing.T) {
	for _, telemetry := range []bool{false, true} {
		label := "metadata-only"
		if telemetry {
			label = "telemetry-consented"
		}
		t.Run(label, func(t *testing.T) {
			e, db, records := fixture(t)
			ctx := context.Background()
			statements, err := migrations.SplitSQL(requestlog.MigrationSQL)
			if err != nil {
				t.Fatal(err)
			}
			for _, sql := range statements {
				if _, err = db.Execute(ctx, statement(sql)); err != nil {
					t.Fatal(err)
				}
			}
			before, err := e.PublicationReview(ctx, account, owner, "project", telemetry)
			if err != nil {
				t.Fatal(err)
			}
			const privateClient = "private-client-never-publish"
			insert := "INSERT INTO private_request_logs(id,project_id,client_id,method,status,error_message) VALUES(?,'project',?,'tools/call','200','private diagnostic')"
			if _, err = db.Execute(ctx, statement(insert, turso.Text("private-one"), turso.Text(privateClient))); err != nil {
				t.Fatal(err)
			}
			review, err := e.PublicationReview(ctx, account, owner, "project", telemetry)
			if err != nil || review.Digest != before.Digest {
				t.Fatalf("private request changed publication review: %v", err)
			}
			raw, _ := json.Marshal(review)
			if strings.Contains(string(raw), privateClient) || strings.Contains(string(raw), "private_request_logs") {
				t.Fatal("private operational history entered publication review")
			}
			if _, err = e.Publish(ctx, account, review, Consent{ReviewDigest: review.Digest, Public: true, Telemetry: telemetry}); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Execute(ctx, statement(insert, turso.Text("private-two"), turso.Text(privateClient))); err != nil {
				t.Fatal(err)
			}
			if _, err = e.Update(ctx, account, owner, "project", []Change{{Table: "projects", ID: "project", Values: map[string]turso.Value{"name": turso.Text("Updated")}}}); err != nil {
				t.Fatal(err)
			}
			if _, err = e.Verify(ctx, account, owner, "project"); err != nil {
				t.Fatal(err)
			}
			if got := publicationScalar(t, db, "SELECT COUNT(*) FROM private_request_logs WHERE project_id='project'"); got != "2" {
				t.Fatal("canonical projection pruned private operational logs", got)
			}
			for _, record := range records.values {
				if strings.Contains(string(record.Value), privateClient) || strings.Contains(string(record.Value), "private diagnostic") {
					t.Fatal("private operational log was published after consent")
				}
			}
		})
	}
}
