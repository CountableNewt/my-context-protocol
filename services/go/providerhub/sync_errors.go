package providerhub

import "github.com/CountableNewt/my-context-protocol/services/go/syncservice"

// SyncFailureDiagnostic shares the reviewed provider classification used by
// source proposals. Raw upstream messages must never become release metadata.
func SyncFailureDiagnostic(cause error) syncservice.FailureDiagnostic {
	d := sourceFailureDiagnostic("", cause)
	return syncservice.FailureDiagnostic{ReasonCode: d.ReasonCode, ProviderStatus: d.ProviderStatus, ProviderMethod: d.ProviderMethod}
}
