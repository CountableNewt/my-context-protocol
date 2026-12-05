package domainrecords

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/atproto"
	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/requestlog"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func spaceFixture(t *testing.T) (Engine, *sqlitetest.DB, *memoryRecords) {
	t.Helper()
	e, db, records := fixture(t)
	commands, err := migrations.SplitSQL(SpaceMigrationSQL + requestlog.MigrationSQL)
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range commands {
		if _, err = db.Execute(context.Background(), statement(sql)); err != nil {
			t.Fatal(err)
		}
	}
	e.Space = &atproto.Space{Authority: owner, Type: "dev.mycontextprotocol.space.project", Key: "project"}
	return e, db, records
}
func spaceConsent(r Review, telemetry bool) Consent {
	return Consent{ReviewDigest: r.Digest, Private: true, SpaceURI: r.SpaceURI, Telemetry: telemetry}
}
func spacePublish(t *testing.T, e Engine, telemetry bool) atproto.Reference {
	t.Helper()
	r, err := e.PublicationReview(context.Background(), account, owner, "project", telemetry)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := e.Publish(context.Background(), account, r, spaceConsent(r, telemetry))
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
func TestSpacePublicationRequiresDestinationBoundPrivateConsent(t *testing.T) {
	e, _, records := spaceFixture(t)
	ctx := context.Background()
	r, err := e.PublicationReview(ctx, account, owner, "project", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []Consent{
		approved(r),
		{ReviewDigest: r.Digest, Private: true},
		{ReviewDigest: r.Digest, Private: true, SpaceURI: r.SpaceURI + "other"},
		{ReviewDigest: r.Digest, Private: true, Public: true, SpaceURI: r.SpaceURI},
	} {
		if _, err = e.Publish(ctx, account, r, c); !errors.Is(err, ErrConsent) {
			t.Fatalf("unbound consent accepted: %v", err)
		}
	}
	if records.puts != 0 {
		t.Fatal("failed consent published records")
	}
	e2 := e
	other := *e.Space
	other.Key = "other"
	e2.Space = &other
	r2, err := e2.PublicationReview(ctx, account, owner, "project", false)
	if err != nil || r.Digest == r2.Digest {
		t.Fatal("review digest did not bind the private destination", err)
	}
}
func TestSpaceSuccessorCommitsPreserveCanonicalUpdatesAndVerification(t *testing.T) {
	e, db, records := spaceFixture(t)
	ctx := context.Background()
	first := spacePublish(t, e, false)
	for _, title := range []string{"Renamed", "Project", "Again"} {
		ref, err := e.Update(ctx, account, owner, "project", []Change{{Table: "projects", ID: "project", Values: map[string]turso.Value{"name": turso.Text(title)}}})
		if err != nil {
			t.Fatal(err)
		}
		if ref.URI == first.URI || ref.CID == first.CID {
			t.Fatal("manifest overwrote an immutable successor")
		}
		if name(t, db) != title {
			t.Fatal("private generation was not projected")
		}
		if _, err = e.Verify(ctx, account, owner, "project"); err != nil {
			t.Fatal(err)
		}
	}
	for uri := range records.values {
		if !strings.HasPrefix(uri, e.spaceURI()+"/"+owner+"/") {
			t.Fatal("write escaped private destination", uri)
		}
	}
	if got := publicationScalar(t, db, "SELECT private_consent FROM domain_canonical_projects"); got != "1" {
		t.Fatal("private receipt missing")
	}
}
func TestSpaceSuccessorSlotRejectsCompetingWriters(t *testing.T) {
	e, _, records := spaceFixture(t)
	ctx := context.Background()
	prior := spacePublish(t, e, false)
	review, err := e.PublicationReview(ctx, account, owner, "project", false)
	if err != nil {
		t.Fatal(err)
	}
	left := e.manifestMutation(review, progress{RunID: "left", Prior: prior, Shards: []atproto.Reference{}})
	right := e.manifestMutation(review, progress{RunID: "right", Prior: prior, Shards: []atproto.Reference{}})
	if left.URI() != right.URI() || left.ExpectedCID != nil || right.ExpectedCID != nil {
		t.Fatal("successors are not create-only competitors")
	}
	if _, err = records.Put(ctx, left); err != nil {
		t.Fatal(err)
	}
	if _, err = records.Put(ctx, right); !errors.Is(err, atproto.ErrConflict) {
		t.Fatal("competing successor overwrote the winning commit", err)
	}
}
func TestSpaceRequestHistoryRequiresSeparateOptInAndOmitsDiagnostics(t *testing.T) {
	e, db, records := spaceFixture(t)
	ctx := context.Background()
	_, err := db.Execute(ctx, statement("INSERT INTO private_request_logs(id,project_id,method,status,error_message,client_id) VALUES('private-log','project','tools/call','200','sensitive diagnostic','client')"))
	if err != nil {
		t.Fatal(err)
	}
	review, err := e.PublicationReview(ctx, account, owner, "project", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range review.Entries {
		if entry.Table == "private_request_logs" {
			t.Fatal("request history migrated without consent")
		}
	}
	spacePublish(t, e, true)
	found := false
	for _, record := range records.values {
		if strings.Contains(string(record.Value), "sensitive diagnostic") {
			t.Fatal("private diagnostic included in portable history")
		}
		var value map[string]any
		_ = json.Unmarshal(record.Value, &value)
		if value["$type"] == Namespace+"privateRequestLog" {
			found = true
		}
	}
	if !found {
		t.Fatal("consented request history was omitted")
	}
	if _, err = e.Verify(ctx, account, owner, "project"); err != nil {
		t.Fatal(err)
	}
	if got := publicationScalar(t, db, "SELECT error_message FROM private_request_logs WHERE id='private-log'"); got != "sensitive diagnostic" {
		t.Fatal("local diagnostic was lost")
	}
}
func TestSpaceMigrationDoesNotReusePublicReceiptsOrVersionCache(t *testing.T) {
	e, _, records := spaceFixture(t)
	ctx := context.Background()
	public := e
	public.Space = nil
	review, err := public.PublicationReview(ctx, account, owner, "project", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = public.Publish(ctx, account, review, Consent{ReviewDigest: review.Digest, Public: true}); err != nil {
		t.Fatal(err)
	}
	before := records.puts
	consent, ref, err := e.state(ctx, account, "project")
	if err != nil || e.authorized(consent) || ref.CID != "" {
		t.Fatal("public receipt authorized private destination", err)
	}
	privateRef := spacePublish(t, e, false)
	if records.puts <= before || !strings.HasPrefix(privateRef.URI, e.spaceURI()+"/") {
		t.Fatal("private migration reused public generation")
	}
	if _, err = e.Verify(ctx, account, owner, "project"); err != nil {
		t.Fatal(err)
	}
}
func TestSpaceColdTraversalIsBoundedResumableAndVerificationReadOnly(t *testing.T) {
	e, db, _ := spaceFixture(t)
	ctx := context.Background()
	spacePublish(t, e, false)
	for _, title := range []string{"One", "Two", "Three", "Four"} {
		if _, err := e.Update(ctx, account, owner, "project", []Change{{Table: "projects", ID: "project", Values: map[string]turso.Value{"name": turso.Text(title)}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Execute(ctx, statement("DELETE FROM domain_space_heads WHERE purpose='read'")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Execute(ctx, statement("DELETE FROM domain_canonical_projects")); err != nil {
		t.Fatal(err)
	}
	e.WorkLimit = 1
	if _, err := e.Verify(ctx, account, owner, "project"); err != nil {
		t.Fatal("read-only verification inherited mutation work limit", err)
	}
	if got := publicationScalar(t, db, "SELECT COUNT(*) FROM domain_space_heads"); got != "1" {
		t.Fatal("read-only verification wrote traversal checkpoint")
	}
	done := false
	for i := 0; i < 6; i++ {
		_, _, err := e.readManifest(ctx, owner, "project")
		if err == nil {
			done = true
			break
		}
		if !errors.Is(err, ErrPending) {
			t.Fatal(err)
		}
	}
	if !done {
		t.Fatal("bounded traversal did not resume")
	}
}

func TestSpaceWarmVerificationAndAuditDetectDeletedAncestor(t *testing.T) {
	e, _, records := spaceFixture(t)
	ctx := context.Background()
	root := spacePublish(t, e, false)
	if _, err := e.Update(ctx, account, owner, "project", []Change{{Table: "projects", ID: "project", Values: map[string]turso.Value{"name": turso.Text("New")}}}); err != nil {
		t.Fatal(err)
	}
	records.mu.Lock()
	delete(records.values, root.URI)
	records.mu.Unlock()
	if _, err := e.Verify(ctx, account, owner, "project"); !errors.Is(err, atproto.ErrNotFound) {
		t.Fatal("warm verification trusted a missing ancestor", err)
	}
	if err := e.Audit(ctx, account, owner, "project"); !errors.Is(err, ErrAuditInvalid) {
		t.Fatal("warm audit trusted a missing ancestor", err)
	}
}

type spaceDeletingRecords struct{ *memoryRecords }

func (r spaceDeletingRecords) DeleteImmutable(_ context.Context, m atproto.Mutation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.values[m.URI()]
	if !ok {
		return nil
	}
	if m.ExpectedCID == nil || current.CID != *m.ExpectedCID {
		return atproto.ErrConflict
	}
	delete(r.values, m.URI())
	return nil
}
func TestSpaceRetentionCollectsOnlyRetiredGenerationPayloads(t *testing.T) {
	e, db, records := spaceFixture(t)
	ctx := context.Background()
	deleting := spaceDeletingRecords{records}
	e.Records = deleting
	e.Publisher.Records = deleting
	root := spacePublish(t, e, false)
	old := map[string]bool{}
	for uri := range records.values {
		if uri != root.URI {
			old[uri] = true
		}
	}
	if _, err := e.Update(ctx, account, owner, "project", []Change{{Table: "projects", ID: "project", Values: map[string]turso.Value{"name": turso.Text("Renamed")}}}); err != nil {
		t.Fatal(err)
	}
	report, err := e.Collect(ctx, account, owner, "project", 100)
	if err != nil || report.Deleted != len(old) {
		t.Fatalf("retired payloads were not physically collected: %+v %v old=%d", report, err, len(old))
	}
	for uri := range old {
		if _, ok := records.values[uri]; ok {
			t.Fatal("retired payload remains", uri)
		}
	}
	if _, ok := records.values[root.URI]; !ok {
		t.Fatal("commit-chain ancestor was collected")
	}
	// A return to the original snapshot gets different physical keys, so deletion
	// never races with a later generation reviving a retired immutable payload.
	if _, err = e.Update(ctx, account, owner, "project", []Change{{Table: "projects", ID: "project", Values: map[string]turso.Value{"name": turso.Text("Project")}}}); err != nil {
		t.Fatal(err)
	}
	for uri := range old {
		if _, ok := records.values[uri]; ok {
			t.Fatal("later generation revived retired payload", uri)
		}
	}
	if _, err = e.Verify(ctx, account, owner, "project"); err != nil {
		t.Fatal(err)
	}
	if got := name(t, db); got != "Project" {
		t.Fatal("return transition not projected")
	}
}
func TestPublicReviewRejectsPrivateRequestHistoryChanges(t *testing.T) {
	e, _, _ := fixture(t)
	ctx := context.Background()
	review, err := e.Inventory(ctx, account, owner, "project")
	if err != nil {
		t.Fatal(err)
	}
	_, err = ApplyChanges(review, []Change{{Table: "private_request_logs", ID: "private", Values: map[string]turso.Value{"method": turso.Text("tools/call"), "status": turso.Text("200")}}}, true)
	if err == nil {
		t.Fatal("private request history accepted in a public review")
	}
}

func TestSpacePinnedRootRejectsValidLookingReplacement(t *testing.T) {
	e, _, records := spaceFixture(t)
	ctx := context.Background()
	root := spacePublish(t, e, false)
	if _, err := e.Update(ctx, account, owner, "project", []Change{{Table: "projects", ID: "project", Values: map[string]turso.Value{"name": turso.Text("New")}}}); err != nil {
		t.Fatal(err)
	}
	record := records.values[root.URI]
	var value manifest
	if err := json.Unmarshal(record.Value, &value); err != nil {
		t.Fatal(err)
	}
	value.RunID = "externally-replaced-root"
	raw, _ := json.Marshal(value)
	mutation := e.recordMutation(owner, Namespace+"manifest", e.manifestKey("project", ""), raw)
	mutation.ExpectedCID = &root.CID
	if _, err := records.Put(ctx, mutation); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Verify(ctx, account, owner, "project"); !errors.Is(err, ErrInvalidCanonical) {
		t.Fatal("replaced root accepted by verification", err)
	}
	if err := e.Audit(ctx, account, owner, "project"); !errors.Is(err, ErrAuditInvalid) {
		t.Fatal("replaced root accepted by audit", err)
	}
}

func TestSpaceImportAndExternalReconciliationKeepPinnedRoot(t *testing.T) {
	source, _, records := spaceFixture(t)
	ctx := context.Background()
	spacePublish(t, source, false)
	review, err := source.PublicationReview(ctx, account, owner, "project", false)
	if err != nil {
		t.Fatal(err)
	}
	target, db, _ := spaceFixture(t)
	target.Records = records
	target.Publisher.Records = records
	if err = target.Import(ctx, account, owner, "project", spaceConsent(review, false)); err != nil {
		t.Fatal(err)
	}
	pin, err := target.rootPin(ctx, owner, "project")
	if err != nil || pin.CID == "" {
		t.Fatal("import did not pin verified root", err)
	}
	if _, err = source.Update(ctx, account, owner, "project", []Change{{Table: "projects", ID: "project", Values: map[string]turso.Value{"name": turso.Text("External")}}}); err != nil {
		t.Fatal(err)
	}
	if err = target.Reconcile(ctx, account, owner, "project"); err != nil {
		t.Fatal(err)
	}
	if got := name(t, db); got != "External" {
		t.Fatal("external private generation was not reconciled")
	}
	after, err := target.rootPin(ctx, owner, "project")
	if err != nil || after != pin {
		t.Fatal("reconciliation changed pinned root", err)
	}
	if _, err = target.Verify(ctx, account, owner, "project"); err != nil {
		t.Fatal(err)
	}
}
