package control

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
)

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
