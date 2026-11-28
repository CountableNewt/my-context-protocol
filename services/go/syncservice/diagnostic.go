package syncservice

import (
	"context"
	"errors"

	"github.com/CountableNewt/my-context-protocol/services/go/domainrecords"
)

// PublicationError preserves a reviewed publication failure across Publish,
// whose signature cannot return the aborted job.
type PublicationError struct{ Code, ReasonCode string }

func (e *PublicationError) Error() string { return e.Code }
func (e *PublicationError) Unwrap() error { return ErrInvalid }

var ErrUnresolvedRevision = errors.New("provider did not resolve an immutable revision")

// FailureDiagnostic contains reviewed codes, never arbitrary provider messages.
type FailureDiagnostic struct {
	Phase          string `json:"phase"`
	ReasonCode     string `json:"reason_code"`
	ProviderStatus int    `json:"provider_status,omitempty"`
	ProviderMethod string `json:"provider_method,omitempty"`
}

type FailureError struct {
	Job   Job
	Cause error
}

func (e *FailureError) Error() string {
	return "Repository sync failed; inspect the correlated release diagnostic"
}
func (e *FailureError) Unwrap() error { return e.Cause }
func (e *FailureError) HTTPStatus() int {
	var public interface{ HTTPStatus() int }
	if errors.As(e.Cause, &public) && public.HTTPStatus() >= 400 && public.HTTPStatus() < 500 {
		return public.HTTPStatus()
	}
	if e.Job.Diagnostic != nil {
		switch e.Job.Diagnostic.ReasonCode {
		case "ATProtoSessionBusy", "ATProtoReconnectRequired", "ATProtoInsufficientScope", "ATProtoTokenExpired", "ATProtoTokenInvalid", "ATProtoAuthenticationRequired", "ATProtoPermissionDenied":
			return 409
		}
	}
	switch {
	case errors.Is(e.Cause, domainrecords.ErrAuditInvalid):
		return 503
	case errors.Is(e.Cause, domainrecords.ErrConsent), errors.Is(e.Cause, domainrecords.ErrChanged), errors.Is(e.Cause, domainrecords.ErrNotMigrated), errors.Is(e.Cause, domainrecords.ErrPending):
		return 409
	case errors.Is(e.Cause, ErrBusy), errors.Is(e.Cause, ErrUnsupported):
		return 409
	case errors.Is(e.Cause, ErrNotFound):
		return 404
	case errors.Is(e.Cause, ErrProviderUnsupported):
		return 501
	case errors.Is(e.Cause, ErrInvalid):
		return 422
	case errors.Is(e.Cause, context.DeadlineExceeded), errors.Is(e.Cause, context.Canceled):
		return 504
	default:
		return 500
	}
}
func (e *FailureError) HTTPPayload() any {
	return map[string]any{"error": e.Error(), "job_id": e.Job.ID, "project_id": e.Job.ProjectID, "release_id": e.Job.ReleaseID, "diagnostic": e.Job.Diagnostic}
}
func (s *Service) failureDiagnostic(phase string, cause error) FailureDiagnostic {
	d := FailureDiagnostic{ReasonCode: "SyncFailure"}
	if s.config.DiagnoseFailure != nil {
		d = s.config.DiagnoseFailure(cause)
	}
	if d.ReasonCode == "" {
		d.ReasonCode = "SyncFailure"
	}
	switch {
	case errors.Is(cause, domainrecords.ErrAuditInvalid):
		d.ReasonCode = "CanonicalRecordsInvalid"
	case errors.Is(cause, domainrecords.ErrConsent):
		d.ReasonCode = "PublicationConsentRequired"
	case errors.Is(cause, domainrecords.ErrChanged):
		d.ReasonCode = "CanonicalProjectChanged"
	case errors.Is(cause, domainrecords.ErrNotMigrated):
		d.ReasonCode = "CanonicalMigrationRequired"
	case errors.Is(cause, domainrecords.ErrPending):
		d.ReasonCode = "CanonicalPublicationPending"
	case errors.Is(cause, ErrUnresolvedRevision):
		d.ReasonCode = "ImmutableRevisionUnresolved"
	case errors.Is(cause, ErrBusy):
		d.ReasonCode = "SyncInProgress"
	case errors.Is(cause, ErrNotFound):
		d.ReasonCode = "RepositoryConnectionMissing"
	case errors.Is(cause, ErrProviderUnsupported):
		d.ReasonCode = "RepositoryProviderUnavailable"
	case errors.Is(cause, ErrUnsupported):
		d.ReasonCode = "UnsupportedMetadata"
	case errors.Is(cause, ErrInvalid):
		d.ReasonCode = "ValidationFailed"
	case errors.Is(cause, context.DeadlineExceeded):
		d.ReasonCode = "SyncTimeout"
	case errors.Is(cause, context.Canceled):
		d.ReasonCode = "SyncCanceled"
	}
	var publication *PublicationError
	if errors.As(cause, &publication) {
		d.ReasonCode = publication.ReasonCode
	}
	d.Phase = phase
	return d
}

func publicationReason(code, fallback string) string {
	switch code {
	case "publication_plan_corrupt":
		return "PublicationPlanCorrupt"
	case "active_release_changed":
		return "ActiveReleaseChanged"
	case "publication_staging_interrupted":
		return "PublicationStagingInterrupted"
	case "validation_failed":
		return "ValidationFailed"
	default:
		return fallback
	}
}
