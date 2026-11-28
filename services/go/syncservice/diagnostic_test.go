package syncservice

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CountableNewt/my-context-protocol/services/go/compiler"
	"github.com/CountableNewt/my-context-protocol/services/go/domainrecords"
	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
)

func TestCanonicalFailureStatusSurvivesSyncWrapping(t *testing.T) {
	for _, tc := range []struct {
		cause  error
		status int
		reason string
	}{
		{domainrecords.ErrConsent, 409, "PublicationConsentRequired"},
		{domainrecords.ErrChanged, 409, "CanonicalProjectChanged"},
		{domainrecords.ErrNotMigrated, 409, "CanonicalMigrationRequired"},
		{domainrecords.ErrPending, 409, "CanonicalPublicationPending"},
		{domainrecords.ErrAuditInvalid, 503, "CanonicalRecordsInvalid"},
	} {
		s, _, _ := setup(t)
		d := s.failureDiagnostic("project_context", tc.cause)
		e := &FailureError{Cause: tc.cause, Job: Job{Diagnostic: &d}}
		if e.HTTPStatus() != tc.status || d.ReasonCode != tc.reason {
			t.Fatalf("cause=%v status=%d diagnostic=%+v", tc.cause, e.HTTPStatus(), d)
		}
	}
}

func TestSyncFailureDiagnosticCorrelatesWithoutLeakingCause(t *testing.T) {
	service, store, fetcher := setup(t)
	fetcher.err = errors.New("secret-token https://credential:password@example.invalid/private")
	job, err := service.Run(context.Background(), "project", "")
	var failure *FailureError
	if !errors.As(err, &failure) || job.Diagnostic == nil || job.Diagnostic.Phase != "repository_fetch" || job.Diagnostic.ReasonCode != "SyncFailure" || store.failed != 1 {
		t.Fatalf("job=%+v err=%v", job, err)
	}
	raw, _ := json.Marshal(failure.HTTPPayload())
	for _, secret := range []string{"secret-token", "password", "example.invalid"} {
		if strings.Contains(string(raw), secret) || strings.Contains(err.Error(), secret) {
			t.Fatalf("leaked cause: %s", raw)
		}
	}
	if !strings.Contains(string(raw), `"job_id":"job"`) || !strings.Contains(string(raw), `"release_id":"release"`) {
		t.Fatalf("missing correlation: %s", raw)
	}
}

func TestMissingRevisionDiagnosticIsDistinctFromCompilerValidation(t *testing.T) {
	service, store, github := setup(t)
	store.connection.Provider = "tangled"
	service.config.Providers = map[string]RepositoryProvider{"tangled": &nativeProvider{fetcher: &fakeFetcher{root: github.root}, unresolved: true}}
	job, err := service.Run(context.Background(), "project", "")
	if !errors.Is(err, ErrUnresolvedRevision) || job.Diagnostic == nil || job.Diagnostic.Phase != "revision_resolution" || job.Diagnostic.ReasonCode != "ImmutableRevisionUnresolved" || store.published != 0 {
		t.Fatalf("job=%+v err=%v", job, err)
	}
}

func TestSQLFailureReportPersistsSafeDiagnosticAndPreservesCompilerReport(t *testing.T) {
	for _, compiled := range []bool{false, true} {
		t.Run(map[bool]string{false: "prepublication", true: "compiler"}[compiled], func(t *testing.T) {
			ctx := context.Background()
			db := sqlitetest.New(t, migrations.BaselineSQL+MigrationSQL+seedSQL)
			store := SQLStore{DB: db}
			c, _ := store.Connection(ctx, "project")
			now := time.Now()
			job, _, err := store.Claim(ctx, c, "delivery", now)
			if err != nil {
				t.Fatal(err)
			}
			if compiled {
				if err = store.Publish(ctx, c, job, strings.Repeat("a", 40), nil, compiler.Report{Valid: false, Errors: []compiler.Issue{{Path: "a/SKILL.md", Message: "missing description"}}}, now); err != nil {
					t.Fatal(err)
				}
			}
			job.Diagnostic = &FailureDiagnostic{Phase: "revision_resolution", ReasonCode: "ImmutableRevisionUnresolved"}
			if err = store.Fail(ctx, job, "validation_failed", now); err != nil {
				t.Fatal(err)
			}
			r, err := db.Execute(ctx, stmt("SELECT r.error_summary,v.report_json FROM releases r JOIN validation_reports v ON v.release_id=r.id WHERE r.id=?", nullableString(job.ReleaseID)))
			if err != nil || len(r.Rows) != 1 {
				t.Fatalf("rows=%+v err=%v", r, err)
			}
			if compiled {
				if !strings.Contains(value(r.Rows[0], 0), "missing description") || !strings.Contains(value(r.Rows[0], 1), "missing description") {
					t.Fatal(r.Rows)
				}
			} else if !strings.Contains(value(r.Rows[0], 1), "ImmutableRevisionUnresolved") {
				t.Fatal(r.Rows)
			}
		})
	}
}

func TestIdentityFailureBeforeClaimStillHasSafeDiagnostic(t *testing.T) {
	service, store, github := setup(t)
	store.connection.Provider = "tangled"
	service.config.Providers = map[string]RepositoryProvider{"tangled": &stableNativeProvider{nativeProvider: nativeProvider{fetcher: &fakeFetcher{root: github.root}}, identityErr: errors.New("private identity error")}}
	job, err := service.Run(context.Background(), "project", "")
	if err == nil || job.ProjectID != "project" || job.Diagnostic == nil || job.Diagnostic.Phase != "repository_identity" || store.claimCalls != 0 || store.failed != 0 {
		t.Fatalf("job=%+v err=%v", job, err)
	}
}

type providerAuthorizationFailure struct{}

func (providerAuthorizationFailure) Error() string   { return "private authorization context" }
func (providerAuthorizationFailure) HTTPStatus() int { return 409 }

func TestSyncFailurePreservesProviderAuthorizationStatus(t *testing.T) {
	failure := &FailureError{Cause: providerAuthorizationFailure{}}
	if failure.HTTPStatus() != 409 || strings.Contains(failure.Error(), "private") {
		t.Fatal("provider authorization status was lost or its cause exposed")
	}
}
