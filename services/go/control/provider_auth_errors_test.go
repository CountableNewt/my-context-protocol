package control

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
)

type stagedProviderError struct{ cause error }

func (e *stagedProviderError) Error() string    { return "Inspect the source operation" }
func (e *stagedProviderError) Unwrap() error    { return e.cause }
func (e *stagedProviderError) HTTPStatus() int  { return 409 }
func (e *stagedProviderError) HTTPPayload() any { return map[string]any{"phase": "git_branch"} }

func TestRecordErrorPreservesSafeOperationDiagnostics(t *testing.T) {
	for _, cause := range []error{ataccount.ErrBusy, ataccount.ErrReconnect} {
		original := &stagedProviderError{cause: cause}
		if got := recordError(original); got != original {
			t.Fatalf("operation diagnostics were replaced: %v", got)
		}
		if got := recordError(fmt.Errorf("private context: %w", original)); got != original {
			t.Fatalf("wrapped operation diagnostics were lost: %v", got)
		}
	}
}

func TestLinkedProviderErrorsRemainActionableWithoutDisclosingCredentials(t *testing.T) {
	for _, test := range []struct {
		cause   error
		message string
	}{
		{ataccount.ErrBusy, "inspect the operation receipt"},
		{ataccount.ErrReconnect, "Renew the linked ATProto authorization"},
	} {
		err := recordError(fmt.Errorf("private provider context: %w", test.cause))
		var public apiError
		if !errors.As(err, &public) || public.status != 409 || !strings.Contains(public.message, test.message) || strings.Contains(public.message, "private provider context") {
			t.Fatalf("provider error was not safely actionable: %v", err)
		}
		view := (controlXRPCInvoker{}).applicationError(err)
		if !strings.Contains(view.Error(), test.message) {
			t.Fatalf("XRPC lost actionable provider guidance: %v", view)
		}
	}
}
