package sourceproposal

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"

	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

// FailureDiagnostic contains only reviewed stage identifiers, never an error's
// message, URL, response body or credentials. It does not authorize a retry.
type FailureDiagnostic struct {
	Phase          string
	ReasonCode     string
	ProviderMethod string
	ProviderStatus int
}

var diagnosticCode = regexp.MustCompile(`^[A-Z][A-Za-z0-9]{0,63}$`)

func (d FailureDiagnostic) Payload(operationID string) map[string]any {
	value := map[string]any{"operation_id": operationID, "phase": d.Phase, "reason_code": d.ReasonCode, "outcome": "uncertain"}
	if d.ProviderMethod != "" {
		value["provider_method"] = d.ProviderMethod
	}
	if d.ProviderStatus >= 400 && d.ProviderStatus <= 599 {
		value["provider_status"] = d.ProviderStatus
	}
	return value
}

// RecordFailure annotates only the same still-started intent. A delayed failure
// must never overwrite a completed receipt or another project's operation.
func RecordFailure(ctx context.Context, db Database, project string, r Request, diagnostic FailureDiagnostic) error {
	if !diagnosticCode.MatchString(diagnostic.ReasonCode) || !validDiagnosticPhase(diagnostic.Phase) {
		return errors.New("invalid source proposal diagnostic")
	}
	payload, err := json.Marshal(diagnostic.Payload(r.OperationID))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	result, err := db.Execute(ctx, statement("UPDATE source_proposals SET receipt_json=? WHERE operation_id=? AND project_id=? AND request_hash=? AND status='started' RETURNING operation_id", turso.Text(string(payload)), turso.Text(r.OperationID), turso.Text(project), turso.Text(Checksum(raw))))
	if err != nil {
		return err
	}
	if result == nil || len(result.Rows) != 1 {
		return errors.New("source proposal diagnostic was not persisted")
	}
	return nil
}

func validDiagnosticPhase(phase string) bool {
	switch phase {
	case "git_branch", "proposal", "attestation", "persist":
		return true
	default:
		return false
	}
}
