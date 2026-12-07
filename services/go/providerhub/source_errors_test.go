package providerhub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/CountableNewt/my-context-protocol/services/go/tangled"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
	"github.com/bluesky-social/indigo/atproto/atclient"
)

func TestSourceFailureClassificationNeverExposesProviderSecrets(t *testing.T) {
	const secret = "PRIVATE_TOKEN https://private.example/?token=SECRET"
	for _, test := range []struct {
		cause  error
		code   string
		method string
		status int
	}{
		{errors.New(secret), "ProviderFailure", "", 0},
		{fmt.Errorf(secret+": %w", ataccount.ErrBusy), "ATProtoSessionBusy", "", 0},
		{fmt.Errorf(secret+": %w", ataccount.ErrReconnect), "ATProtoReconnectRequired", "", 0},
		{fmt.Errorf(secret+": %w", context.DeadlineExceeded), "ProviderTimeout", "", 0},
		{context.Canceled, "ProviderCanceled", "", 0},
		{&tangled.StatusError{Status: 403, Method: "org.tangled.temp.git.getTree"}, "TangledHTTPFailure", "org.tangled.temp.git.getTree", 403},
		{&tangled.StatusError{Status: 401, Method: secret}, "TangledHTTPFailure", "", 401},
		{&atclient.APIError{StatusCode: 403, Name: "InsufficientScope", Message: secret}, "ATProtoInsufficientScope", "", 403},
		{&atclient.APIError{StatusCode: 500, Name: secret, Message: secret}, "ATProtoRequestFailed", "", 500},
		{fmt.Errorf(secret+": %w", errors.New("Tangled entry does not match its source tree")), "SourceTreeEntryMismatch", "", 0},
		{errors.New("Tangled Git write access denied"), "GitWriteAccessDenied", "", 0},
		{errors.New("Tangled Git write access denied " + secret), "ProviderFailure", "", 0},
	} {
		diagnostic := sourceFailureDiagnostic("git_branch", test.cause)
		if diagnostic.ReasonCode != test.code || diagnostic.ProviderMethod != test.method || diagnostic.ProviderStatus != test.status {
			t.Fatalf("unexpected safe classification: %+v", diagnostic)
		}
		failure := &SourceStageError{operationID: "11111111-1111-4111-8111-111111111111", diagnostic: diagnostic, cause: test.cause, persisted: true}
		raw, err := json.Marshal(failure.HTTPPayload())
		if err != nil || strings.Contains(string(raw), secret) || strings.Contains(failure.Error(), secret) || failure.HTTPStatus() != 409 || !errors.Is(failure, test.cause) {
			t.Fatal("public source diagnostic leaked cause or lost error identity")
		}
	}
}

type diagnosticTangled struct {
	TangledAPI
	writeErr    error
	proposalErr error
}

func (p *diagnosticTangled) WriteAuthenticatedSourceBranch(ctx context.Context, c tangled.MetadataChange) (tangled.MetadataBranch, error) {
	if p.writeErr != nil {
		return tangled.MetadataBranch{}, p.writeErr
	}
	return p.TangledAPI.(sourceWriter).WriteAuthenticatedSourceBranch(ctx, c)
}
func (p *diagnosticTangled) ReadAuthenticatedSource(ctx context.Context, actor, repository, branch, path, revision string) (map[string]any, error) {
	return p.TangledAPI.(sourceReader).ReadAuthenticatedSource(ctx, actor, repository, branch, path, revision)
}
func (p *diagnosticTangled) CreateProposal(ctx context.Context, payload tangled.PatchProposal) (tangled.ProposalReference, error) {
	if p.proposalErr != nil {
		return tangled.ProposalReference{}, p.proposalErr
	}
	return p.TangledAPI.CreateProposal(ctx, payload)
}

type diagnosticDB struct {
	Database
	persistErr error
}

func (d *diagnosticDB) Execute(ctx context.Context, stmt turso.Statement) (*turso.Result, error) {
	if strings.HasPrefix(stmt.SQL, "UPDATE source_proposals SET status='complete'") {
		return nil, d.persistErr
	}
	return d.Database.Execute(ctx, stmt)
}

func TestPostReservationSourceFailuresPersistSafePhaseAndNeverRetry(t *testing.T) {
	for _, phase := range []string{"git_branch", "proposal", "attestation", "persist"} {
		t.Run(phase, func(t *testing.T) {
			h, db, fake := fixture(t)
			connect(t, h)
			for _, sql := range strings.Split(sourceproposal.MigrationSQL+mcp.LifecycleMigrationSQL, ";") {
				if strings.TrimSpace(sql) != "" {
					if _, err := db.Execute(context.Background(), statement(sql)); err != nil {
						t.Fatal(err)
					}
				}
			}
			secret := "INJECTED_PROVIDER_SECRET https://secret.example/?token=PRIVATE"
			cause := errors.New(secret)
			provider := &diagnosticTangled{TangledAPI: fake}
			h.cfg.Tangled = provider
			switch phase {
			case "git_branch":
				provider.writeErr = cause
			case "proposal":
				provider.proposalErr = cause
			case "attestation":
				h.cfg.Attestor = func(context.Context, string) (tangled.Attestor, error) {
					return attestFunc(func(context.Context, string, string, string, string) error { return cause }), nil
				}
			case "persist":
				h.cfg.DB = &diagnosticDB{Database: db, persistErr: cause}
			}
			source := "Changed"
			r := sourceproposal.Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: "update", Path: "SKILL.md", ExpectedRevision: fake.head, ExpectedChecksum: sourceproposal.Checksum([]byte("original")), Source: &source}
			raw, _ := json.Marshal(r)
			var input map[string]json.RawMessage
			json.Unmarshal(raw, &input)
			_, err := h.ProposeSource(context.Background(), "account", "project", input)
			var failure *SourceStageError
			if !errors.As(err, &failure) || !errors.Is(err, cause) || failure.HTTPStatus() != 409 {
				t.Fatal("stage failure did not remain safely actionable")
			}
			payload := failure.HTTPPayload().(map[string]any)
			if payload["operation_id"] != r.OperationID || payload["phase"] != phase || payload["reason_code"] != "ProviderFailure" || payload["outcome"] != "uncertain" || payload["diagnostic_persisted"] != true {
				t.Fatal(payload)
			}
			rows, err := h.query(context.Background(), "SELECT status,receipt_json FROM source_proposals WHERE operation_id=?", turso.Text(r.OperationID))
			if err != nil || len(rows) != 1 || scalar(rows[0], 0) != "started" {
				t.Fatal("failure changed the durable operation state", err)
			}
			stored := scalar(rows[0], 1)
			var diagnostic map[string]any
			if json.Unmarshal([]byte(stored), &diagnostic) != nil || diagnostic["phase"] != phase || diagnostic["reason_code"] != "ProviderFailure" || strings.Contains(stored, secret) {
				t.Fatal("diagnosis was missing or leaked provider data")
			}
			beforeWrites, beforeProposals := fake.writes, fake.proposals
			if _, err := h.ProposeSource(context.Background(), "account", "project", input); err == nil {
				t.Fatal("uncertain source mutation was replayed")
			}
			if beforeWrites != fake.writes || beforeProposals != fake.proposals {
				t.Fatal("diagnostic retry duplicated provider side effects")
			}
		})
	}
}
