package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/domainrecords"
	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
)

func TestHostedIngressRejectsUnroutedCustomMCPPath(t *testing.T) {
	if err := validateHostedMCPPath("/mcp", true); err != nil {
		t.Fatal(err)
	}
	if err := validateHostedMCPPath("/custom/mcp", true); err == nil {
		t.Fatal("hosted custom path would be advertised without a Vercel route")
	}
	if err := validateHostedMCPPath("/custom/mcp", false); err != nil {
		t.Fatal("self-hosted custom paths must remain supported")
	}
}

func TestExplainProjectContextKeepsCauseAndClassifiesErrors(t *testing.T) {
	if explainProjectContext(nil) != nil {
		t.Fatal("success became an error")
	}
	for _, cause := range []error{
		ataccount.ErrReconnect,
		ataccount.ErrBusy,
		domainrecords.ErrAuditInvalid,
		domainrecords.ErrHydrationRequired,
		domainrecords.ErrConsent,
	} {
		wrapped := fmt.Errorf("context: %w", cause)
		var known *mcp.ProjectContextError
		if err := explainProjectContext(wrapped); !errors.As(err, &known) || !errors.Is(err, cause) || known.Message == "" {
			t.Fatalf("%v was not explained: %v", cause, err)
		}
	}
	unknown := errors.New("unclassified")
	if err := explainProjectContext(unknown); err != unknown {
		t.Fatalf("unclassified cause was rewritten: %v", err)
	}
}

type failingRateLimitStore struct {
	mcp.Store
	err error
}

func (s failingRateLimitStore) RateLimit(context.Context, string, int, time.Time) (bool, error) {
	return false, s.err
}

func TestOAuthIngressRateLimitFailureLogsWithoutSecrets(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	handler, err := mcp.New(mcp.Config{Path: "/mcp", RateLimitPerMinute: 60}, failingRateLimitStore{err: errors.New("turso busy")})
	if err != nil {
		t.Fatal(err)
	}
	oauthCalled := false
	public := newPublicHandler(handler, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		oauthCalled = true
		w.WriteHeader(200)
	}))
	req := httptest.NewRequest("POST", "https://tenant.mcp.example.com/token?code=secret-oauth-code", strings.NewReader("grant_type=authorization_code"))
	req.Header.Set("Authorization", "Bearer secret-oauth-bearer")
	w := httptest.NewRecorder()
	public.ServeHTTP(w, req)

	if w.Code != 503 || oauthCalled {
		t.Fatalf("expected 503 without invoking OAuth handler, got %d called=%t", w.Code, oauthCalled)
	}
	logged := logs.String()
	if !strings.Contains(logged, `"level":"ERROR"`) || !strings.Contains(logged, "turso busy") || !strings.Contains(logged, `"/token"`) {
		t.Fatalf("missing structured error log for OAuth ingress 503: %s", logged)
	}
	if strings.Contains(logged, "secret-oauth-code") || strings.Contains(logged, "secret-oauth-bearer") {
		t.Fatalf("secret leaked into OAuth ingress logs: %s", logged)
	}
}
