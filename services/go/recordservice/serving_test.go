package recordservice

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/atproto"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func servingFixture(t *testing.T, reconcile func() error) *sqlFixture {
	t.Helper()
	f := fixtureSQL(t, false)
	if _, err := f.db.Execute(context.Background(), turso.Statement{SQL: "UPDATE domain_canonical_projects SET private_consent=1,space_uri=?,hydrated=1 WHERE project_id='project'", Args: []turso.Value{turso.Text(ProjectSpace(testOwner, "project").URI())}}); err != nil {
		t.Fatal(err)
	}
	f.service.reconcile = func(context.Context, string, string) error { return reconcile() }
	return f
}

func TestServingScopeReadsLastProjectionWhenOwnerPDSUnavailable(t *testing.T) {
	f := servingFixture(t, func() error { return &atproto.XRPCError{Status: 503, Code: "Unavailable"} })
	if _, err := f.service.Scope(context.Background(), "account", "project"); err == nil {
		t.Fatal("writer scope accepted an unreconciled owner")
	}
	ctx, err := f.service.ScopeServing(context.Background(), "account", "project")
	if err != nil {
		t.Fatal(err)
	}
	puts := f.pds.puts
	if !f.bridge.CanonicalScope(ctx) {
		t.Fatal("stale serving scope dropped canonical routing; writes would bypass the owner")
	}
	if r, err := f.bridge.Execute(ctx, turso.Statement{SQL: `SELECT repo_name FROM repo_connections WHERE id='repo'`, WantRows: true}); err != nil || cell(r.Rows[0][0]) != "repo" {
		t.Fatalf("stale scope could not read projection: %v", err)
	}
	if _, err = f.bridge.Execute(ctx, turso.Statement{SQL: `UPDATE repo_connections SET repo_name='renamed' WHERE id='repo'`}); !errors.Is(err, ErrStaleProjection) {
		t.Fatalf("canonical write during owner outage: %v", err)
	}
	if f.value(t, `SELECT repo_name FROM repo_connections WHERE id='repo'`) != "repo" || f.pds.puts != puts {
		t.Fatal("stale scope changed public state")
	}
	if _, err = f.bridge.Execute(ctx, turso.Statement{SQL: `UPDATE private_switch SET value=2 WHERE id='guard'`}); err != nil {
		t.Fatalf("private write rejected: %v", err)
	}
}

func TestServingScopeNeverDowngradesOwnerActionableFailures(t *testing.T) {
	for _, cause := range []error{ataccount.ErrReconnect, atproto.ErrConflict, &atproto.XRPCError{Status: 400, Code: "InvalidRequest"}, context.Canceled} {
		f := servingFixture(t, func() error { return cause })
		if _, err := f.service.ScopeServing(context.Background(), "account", "project"); !errors.Is(err, cause) {
			t.Fatalf("%v was downgraded: %v", cause, err)
		}
	}
}

func TestServingScopeWaitsForBusyOwnerSession(t *testing.T) {
	calls := 0
	f := servingFixture(t, func() error {
		calls++
		if calls < 3 {
			return ataccount.ErrBusy
		}
		return nil
	})
	ctx, err := f.service.ScopeServing(context.Background(), "account", "project")
	if err != nil || calls != 3 {
		t.Fatalf("busy session was not awaited: calls=%d err=%v", calls, err)
	}
	if ctx.Value(scopeKey{}).(scope).stale {
		t.Fatal("reconciled scope marked stale")
	}
	calls = 0
	if _, err = f.service.Scope(context.Background(), "account", "project"); !errors.Is(err, ataccount.ErrBusy) || calls != 1 {
		t.Fatalf("writer scope retried busy session: calls=%d err=%v", calls, err)
	}
}

func TestServingScopeFallsBackAfterBoundedBusyWait(t *testing.T) {
	previous := ownerSessionWait
	ownerSessionWait = 50 * time.Millisecond
	t.Cleanup(func() { ownerSessionWait = previous })
	f := servingFixture(t, func() error { return ataccount.ErrBusy })
	ctx, err := f.service.ScopeServing(context.Background(), "account", "project")
	if err != nil || !ctx.Value(scopeKey{}).(scope).stale {
		t.Fatalf("held session did not fall back to read-only projection: %v", err)
	}
}
