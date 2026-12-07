package recordservice

import (
	"context"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/domainrecords"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/requestlog"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func privateFixture(t *testing.T, telemetry bool) (*sqlFixture, context.Context) {
	t.Helper()
	f := fixtureSQL(t, false)
	commands, err := migrations.SplitSQL(requestlog.MigrationSQL)
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range commands {
		if _, err := f.db.Execute(context.Background(), turso.Statement{SQL: command}); err != nil {
			t.Fatal(err)
		}
	}
	space := ProjectSpace(testOwner, "project")
	f.engine.Space = &space
	review, err := f.engine.PublicationReview(context.Background(), "account", testOwner, "project", telemetry)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.engine.Publish(context.Background(), "account", review, domainrecords.Consent{ReviewDigest: review.Digest, Private: true, SpaceURI: space.URI(), Telemetry: telemetry})
	if err != nil {
		t.Fatal(err)
	}
	ctx := f.ctx(t)
	sc := ctx.Value(scopeKey{}).(scope)
	sc.space = &space
	sc.telemetry = telemetry
	return f, context.WithValue(ctx, scopeKey{}, sc)
}

func TestPrivateSpaceNativeChangesUseDestinationBoundDigest(t *testing.T) {
	f, ctx := privateFixture(t, false)
	_, err := f.bridge.Execute(ctx, turso.Statement{SQL: "UPDATE projects SET name=? WHERE id=?", Args: []turso.Value{turso.Text("Private project"), turso.Text("project")}})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.value(t, "SELECT name FROM projects WHERE id='project'"); got != "Private project" {
		t.Fatal(got)
	}
	if _, err := f.engine.Verify(context.Background(), "account", testOwner, "project"); err != nil {
		t.Fatal(err)
	}
	canonical, err := f.service.IsCanonical(context.Background(), "account", "project")
	if err != nil || !canonical {
		t.Fatalf("private receipt not recognized: %v %v", canonical, err)
	}
}

func TestPrivateSpaceRequestHistoryRespectsTelemetryConsent(t *testing.T) {
	for _, telemetry := range []bool{false, true} {
		t.Run(map[bool]string{false: "local only", true: "private canonical"}[telemetry], func(t *testing.T) {
			f, ctx := privateFixture(t, telemetry)
			puts := f.pds.puts
			_, err := f.bridge.Execute(ctx, turso.Statement{SQL: "INSERT INTO private_request_logs(id,project_id,method,status,error_message) VALUES(?,'project','tools/list','200',?)", Args: []turso.Value{turso.Text("private-event"), turso.Text("raw diagnostic secret")}})
			if err != nil {
				t.Fatal(err)
			}
			if got := f.value(t, "SELECT error_message FROM private_request_logs WHERE id='private-event'"); got != "raw diagnostic secret" {
				t.Fatal(got)
			}
			if !telemetry && f.pds.puts != puts {
				t.Fatal("metadata-only logging wrote remote telemetry")
			}
			found := false
			for uri, record := range f.pds.records {
				if strings.Contains(string(record.Value), "raw diagnostic secret") {
					t.Fatal("raw diagnostic escaped operational store")
				}
				if strings.Contains(uri, "/dev.mycontextprotocol.data.privateRequestLog/") {
					found = true
				}
			}
			if found != telemetry {
				t.Fatalf("canonical log=%v consent=%v", found, telemetry)
			}
		})
	}
}
