package providerhub

import (
	"context"
	"errors"
	"time"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/CountableNewt/my-context-protocol/services/go/tangled"
	"github.com/bluesky-social/indigo/atproto/atclient"
)

// SourceStageError preserves the cause for internal classification without
// rendering it in public errors or durable receipts. Upstream error text can
// contain credential-bearing URLs, response bodies or tokens.
type SourceStageError struct {
	operationID string
	diagnostic  sourceproposal.FailureDiagnostic
	cause       error
	persisted   bool
}

func (e *SourceStageError) Error() string {
	return "Source proposal did not complete; inspect the recorded operation before retrying"
}
func (e *SourceStageError) Unwrap() error   { return e.cause }
func (e *SourceStageError) HTTPStatus() int { return 409 }
func (e *SourceStageError) HTTPPayload() any {
	value := e.diagnostic.Payload(e.operationID)
	value["error"] = e.Error()
	value["diagnostic_persisted"] = e.persisted
	return value
}

func (h *Hub) sourceFailure(ctx context.Context, project string, r sourceproposal.Request, phase string, cause error) error {
	diagnostic := sourceFailureDiagnostic(phase, cause)
	// The operation's deadline may have caused the failure. Give this bounded,
	// private annotation its own deadline without retrying any provider action.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := sourceproposal.RecordFailure(cleanup, h.cfg.DB, project, r, diagnostic)
	return &SourceStageError{operationID: r.OperationID, diagnostic: diagnostic, cause: cause, persisted: err == nil}
}

func sourceFailureDiagnostic(phase string, cause error) sourceproposal.FailureDiagnostic {
	diagnostic := sourceproposal.FailureDiagnostic{Phase: phase, ReasonCode: "ProviderFailure"}
	switch {
	case errors.Is(cause, ataccount.ErrBusy):
		diagnostic.ReasonCode = "ATProtoSessionBusy"
		return diagnostic
	case errors.Is(cause, ataccount.ErrReconnect):
		diagnostic.ReasonCode = "ATProtoReconnectRequired"
		return diagnostic
	case errors.Is(cause, context.DeadlineExceeded):
		diagnostic.ReasonCode = "ProviderTimeout"
		return diagnostic
	case errors.Is(cause, context.Canceled):
		diagnostic.ReasonCode = "ProviderCanceled"
		return diagnostic
	case errors.Is(cause, tangled.ErrInvalidRepository):
		diagnostic.ReasonCode = "InvalidRepositoryIdentity"
		return diagnostic
	case errors.Is(cause, tangled.ErrInvalidRevision):
		diagnostic.ReasonCode = "InvalidGitRevision"
		return diagnostic
	}
	var status *tangled.StatusError
	if errors.As(cause, &status) {
		diagnostic.ReasonCode = "TangledHTTPFailure"
		diagnostic.ProviderStatus = status.Status
		// Only known method names may be rendered; a malformed StatusError's
		// Method string is not trusted as diagnostic text.
		if safeSourceMethod(status.Method) {
			diagnostic.ProviderMethod = status.Method
		}
		return diagnostic
	}
	var api *atclient.APIError
	if errors.As(cause, &api) {
		diagnostic.ReasonCode = "ATProtoRequestFailed"
		diagnostic.ProviderStatus = api.StatusCode
		switch api.Name {
		case "InsufficientScope":
			diagnostic.ReasonCode = "ATProtoInsufficientScope"
		case "ExpiredToken":
			diagnostic.ReasonCode = "ATProtoTokenExpired"
		case "InvalidToken":
			diagnostic.ReasonCode = "ATProtoTokenInvalid"
		case "AuthRequired", "AuthenticationRequired":
			diagnostic.ReasonCode = "ATProtoAuthenticationRequired"
		case "Forbidden", "AccessDenied":
			diagnostic.ReasonCode = "ATProtoPermissionDenied"
		case "RateLimitExceeded":
			diagnostic.ReasonCode = "ATProtoRateLimited"
		}
		return diagnostic
	}
	// Match complete reviewed static errors only. Never return cause.Error(),
	// include an arbitrary suffix, or surface a wrapped provider payload.
	for current := cause; current != nil; current = errors.Unwrap(current) {
		if code, ok := sourceStaticReasons[current.Error()]; ok {
			diagnostic.ReasonCode = code
			break
		}
	}
	return diagnostic
}

func safeSourceMethod(method string) bool {
	switch method {
	case "org.tangled.temp.git.getBranch", "org.tangled.temp.git.listBranches", "org.tangled.temp.git.listCommits", "org.tangled.temp.git.getTree", "org.tangled.temp.git.getEntry", "org.tangled.temp.git.getBlob", "org.tangled.git.receivePack", "org.tangled.review.submitPatch", "com.atproto.repo.createRecord":
		return true
	default:
		return false
	}
}

var sourceStaticReasons = map[string]string{
	"authenticated Tangled metadata access is not configured":        "AuthenticatedSourceUnavailable",
	"authenticated Tangled read service is not configured":           "AuthenticatedSourceUnavailable",
	"invalid metadata branch intent":                                 "InvalidBranchIntent",
	"Tangled base branch changed before metadata proposal":           "BaseBranchChanged",
	"Tangled base branch changed before push":                        "BaseBranchChanged",
	"Tangled base commit identity did not match":                     "BaseCommitIdentityMismatch",
	"policy parent is not a directory":                               "PolicyParentNotDirectory",
	"policy is not a regular file":                                   "PolicyNotRegularFile",
	"policy exceeds size limit":                                      "PolicySizeLimit",
	"Tangled policy blob integrity mismatch":                         "PolicyBlobIntegrityMismatch",
	"policy source tree exceeds entry limit":                         "SourceTreeEntryLimit",
	"invalid Tangled source tree entry":                              "InvalidSourceTreeEntry",
	"Tangled entry does not match its source tree":                   "SourceTreeEntryMismatch",
	"Tangled source tree integrity mismatch":                         "SourceTreeIntegrityMismatch",
	"Tangled Git authorization is not configured":                    "GitAuthorizationUnavailable",
	"Tangled Git read session failed":                                "GitReadSessionFailed",
	"Tangled Git reference lookup failed":                            "GitReferenceLookupFailed",
	"Tangled Git server does not support bounded shallow fetch":      "BoundedGitFetchUnavailable",
	"Tangled Git object fetch failed":                                "GitObjectFetchFailed",
	"Tangled Git pack exceeds limit or was interrupted":              "GitPackLimitOrInterrupted",
	"metadata proposal branch already exists with different content": "SourceBranchContentConflict",
	"could not encode metadata Git objects":                          "GitObjectEncodingFailed",
	"metadata Git pack exceeds limit":                                "GitPackLimit",
	"invalid Tangled Git authorization":                              "InvalidGitAuthorization",
	"Tangled Git write session failed":                               "GitWriteSessionFailed",
	"Tangled Git write access denied":                                "GitWriteAccessDenied",
	"metadata proposal branch changed concurrently":                  "SourceBranchChanged",
	"Tangled Git server cannot confirm push status":                  "GitPushStatusUnavailable",
	"Tangled Git branch push was not confirmed":                      "GitPushUnconfirmed",
	"Tangled Git push reference was not confirmed":                   "GitPushReferenceUnconfirmed",
	"Tangled Git transport destination changed":                      "GitDestinationChanged",
	"Tangled Git response exceeds limit":                             "GitResponseLimit",
	"invalid or oversized Tangled Git object count":                  "GitObjectCountLimit",
	"Tangled Git object exceeds limit":                               "GitObjectSizeLimit",
	"invalid Tangled Git object":                                     "InvalidGitObject",
	"invalid Tangled delta base":                                     "InvalidGitDeltaBase",
	"Tangled delta target exceeds limit":                             "GitDeltaTargetLimit",
	"Tangled Git expansion exceeds limit":                            "GitExpansionLimit",
	"invalid Tangled Git pack integrity":                             "GitPackIntegrityMismatch",
	"Tangled base commit missing":                                    "BaseCommitMissing",
	"source change is required":                                      "SourceChangeRequired",
	"source path exceeds depth limit":                                "SourcePathDepthLimit",
	"source parent is not a directory":                               "SourceParentNotDirectory",
	"source parent does not exist":                                   "SourceParentMissing",
	"source is not a regular file":                                   "SourceNotRegularFile",
	"source exceeds limit or was interrupted":                        "SourceLimitOrInterrupted",
	"source blob integrity mismatch":                                 "SourceBlobIntegrityMismatch",
	"source already matches":                                         "SourceAlreadyMatches",
	"source exceeds limit or is not UTF-8":                           "SourceLimitOrEncoding",
	"Source branch identity was not confirmed":                       "SourceBranchIdentityUnconfirmed",
	"Source proposal references were not confirmed":                  "ProposalReferencesUnconfirmed",
	"source proposal receipt was not persisted":                      "ReceiptPersistenceUnconfirmed",
	"invalid Tangled JSON response":                                  "InvalidProviderJSON",
	"invalid Tangled service authorization":                          "InvalidServiceAuthorization",
	"Tangled read authorization audience changed":                    "ReadAudienceChanged",
	"Tangled read authorization origin changed":                      "ReadOriginChanged",
}
