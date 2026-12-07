package tangledhooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/tangled"
	"github.com/bluesky-social/indigo/atproto/atclient"
)

const registrationOrigin = "https://app.example"

type fakeProvisioner struct {
	discovered, listed, created, updated, deleted         int
	spindle                                               tangled.WebhookSpindle
	hooks                                                 []tangled.Webhook
	discoverErr, listErr, createErr, updateErr, deleteErr error
	lastSecret, lastTarget                                string
	lostCreateAck                                         bool
	onCreate                                              func()
}

func (p *fakeProvisioner) DiscoverWebhookSpindle(_ context.Context, actor, repo string) (tangled.WebhookSpindle, error) {
	p.discovered++
	if actor != actorDID || repo != repoDID {
		return tangled.WebhookSpindle{}, errors.New("unexpected actor or repository")
	}
	return p.spindle, p.discoverErr
}
func (p *fakeProvisioner) ListWebhooks(_ context.Context, actor string, spindle tangled.WebhookSpindle) ([]tangled.Webhook, error) {
	p.listed++
	if actor != actorDID || spindle != p.spindle {
		return nil, errors.New("spindle pin changed")
	}
	return append([]tangled.Webhook(nil), p.hooks...), p.listErr
}
func (p *fakeProvisioner) CreateWebhook(_ context.Context, actor string, spindle tangled.WebhookSpindle, target, secret string) (string, error) {
	p.created++
	if actor != actorDID || spindle != p.spindle {
		return "", errors.New("spindle pin changed")
	}
	p.lastTarget, p.lastSecret = target, secret
	if p.createErr != nil {
		return "", p.createErr
	}
	nativeID := fmt.Sprint(11 + p.created)
	p.hooks = append(p.hooks, tangled.Webhook{ID: nativeID, URL: target, Active: true, Events: []string{"push"}})
	if p.onCreate != nil {
		p.onCreate()
	}
	if p.lostCreateAck {
		p.lostCreateAck = false
		return "", errors.New("uncertain create PRIVATE_SECRET")
	}
	return nativeID, nil
}
func (p *fakeProvisioner) UpdateWebhook(_ context.Context, actor string, spindle tangled.WebhookSpindle, id, target, secret string) error {
	p.updated++
	if actor != actorDID || spindle != p.spindle {
		return errors.New("spindle pin changed")
	}
	p.lastTarget, p.lastSecret = target, secret
	if p.updateErr != nil {
		return p.updateErr
	}
	for i := range p.hooks {
		if p.hooks[i].ID == id {
			p.hooks[i] = tangled.Webhook{ID: id, URL: target, Active: true, Events: []string{"push"}}
			return nil
		}
	}
	return errors.New("webhook absent")
}
func (p *fakeProvisioner) DeleteWebhook(_ context.Context, actor string, spindle tangled.WebhookSpindle, id string) error {
	p.deleted++
	if actor != actorDID || spindle != p.spindle {
		return errors.New("spindle pin changed")
	}
	if p.deleteErr != nil {
		return p.deleteErr
	}
	for i := range p.hooks {
		if p.hooks[i].ID == id {
			p.hooks = append(p.hooks[:i], p.hooks[i+1:]...)
			return nil
		}
	}
	return nil
}
func registrationFixture(t *testing.T) (*fixture, *fakeProvisioner) {
	t.Helper()
	f := setup(t)
	p := &fakeProvisioner{spindle: tangled.WebhookSpindle{DID: "did:web:spindle.example", Origin: "https://spindle.example", RepositoryDID: repoDID}}
	f.s.cfg.Provisioner = p
	f.s.cfg.WebhookOrigin = registrationOrigin
	return f, p
}
func ensure(t *testing.T, f *fixture) Status {
	t.Helper()
	s, err := f.s.EnsureRegistered(context.Background(), "owner", "project")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAutomaticRegistrationKeepsSecretsPrivateAndReusesHook(t *testing.T) {
	f, p := registrationFixture(t)
	s := ensure(t, f)
	if s.RegistrationState != "registered" || s.RemoteHookID != "12" || s.SpindleDID != p.spindle.DID || p.created != 1 || p.updated != 0 {
		t.Fatalf("registration %+v", s)
	}
	if p.lastTarget != registrationOrigin+"/webhooks/tangled/"+s.HookID || len(p.lastSecret) != 64 {
		t.Fatal("provider did not receive the exact signed endpoint")
	}
	stored := value(t, f.db, "SELECT secret_encrypted FROM tangled_webhooks")
	if stored == p.lastSecret || strings.Contains(stored, p.lastSecret) {
		t.Fatal("secret was not encrypted")
	}
	raw, _ := json.Marshal(s)
	if strings.Contains(string(raw), p.lastSecret) || strings.Contains(string(raw), "secret") {
		t.Fatal("automatic result exposed signing material")
	}
	secret := p.lastSecret
	again := ensure(t, f)
	if again.HookID != s.HookID || p.created != 1 || p.updated != 1 || p.lastSecret != secret {
		t.Fatal("repeat registration created another hook or rotated credentials")
	}
}

func TestAutomaticRegistrationReconcilesUncertainCreateByExactURL(t *testing.T) {
	f, p := registrationFixture(t)
	p.lostCreateAck = true
	first := ensure(t, f)
	if first.RegistrationState == "registered" || len(p.hooks) != 1 || p.created != 1 {
		t.Fatal("uncertain create claimed successful registration")
	}
	secret := p.lastSecret
	recovered := ensure(t, f)
	if recovered.RegistrationState != "registered" || recovered.RemoteHookID != "12" || p.created != 1 || p.updated != 1 || p.lastSecret != secret {
		t.Fatal("uncertain create was duplicated instead of reconciled")
	}
	raw, _ := json.Marshal(first)
	if strings.Contains(string(raw), "PRIVATE_SECRET") {
		t.Fatal("provider cause leaked into durable status")
	}
}

func TestAutomaticRegistrationReportsActionableFailuresWithoutLosingConnection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cause error
		state string
	}{
		{"spindle", tangled.ErrSpindleRequired, "spindle_required"},
		{"grant", &tangled.WebhookAuthorizationError{Cause: &atclient.APIError{StatusCode: 403, Name: "InsufficientScope", Message: "PRIVATE_SECRET"}}, "authorization_required"},
		{"grant500", &tangled.WebhookAuthorizationError{Cause: &atclient.APIError{StatusCode: 500, Name: "InternalServerError", Message: "PRIVATE_SECRET"}}, "pending"},
		{"grant429", &tangled.WebhookAuthorizationError{Cause: &atclient.APIError{StatusCode: 429, Name: "RateLimitExceeded", Message: "PRIVATE_SECRET"}}, "pending"},
		{"permission", &tangled.StatusError{Status: 403, Method: tangled.WebhookCreateMethod}, "permission_denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, p := registrationFixture(t)
			if tc.name == "spindle" || strings.HasPrefix(tc.name, "grant") {
				p.discoverErr = tc.cause
			} else {
				p.createErr = tc.cause
			}
			s := ensure(t, f)
			if s.RegistrationState != tc.state || s.RegistrationError == "" || !s.Enabled || value(t, f.db, "SELECT provider FROM repo_connections") != "tangled" {
				t.Fatalf("registration failure lost source: %+v", s)
			}
			raw, _ := json.Marshal(s)
			if strings.Contains(string(raw), "PRIVATE_SECRET") {
				t.Fatal("private authorization cause leaked")
			}
		})
	}
}

func TestConnectionWrapperRegistersAfterSuccessAndPreservesPartialFailure(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "registered", true: "authorization"}[fail], func(t *testing.T) {
			f, p := registrationFixture(t)
			if fail {
				p.discoverErr = &tangled.WebhookAuthorizationError{Cause: errors.New("PRIVATE_SECRET")}
			}
			connected := false
			wrapped := f.s.WithAutomaticRegistration(func(context.Context, string, string, map[string]json.RawMessage) (map[string]any, error) {
				connected = true
				return map[string]any{"provider": "tangled", "connection_id": "connection"}, nil
			})
			result, err := wrapped(context.Background(), "owner", "project", nil)
			if err != nil || !connected || result["connection_id"] != "connection" {
				t.Fatal("registration erased successful repository connection")
			}
			status, ok := result["webhook"].(Status)
			if !ok || fail && status.RegistrationState != "authorization_required" || !fail && status.RegistrationState != "registered" {
				t.Fatal("connection response omitted automatic outcome")
			}
			raw, _ := json.Marshal(result)
			if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "PRIVATE_SECRET") {
				t.Fatal("connect returned signing material")
			}
		})
	}
}

func TestConnectionWrapperDoesNotProvisionFailedOrOtherProviderConnections(t *testing.T) {
	for _, provider := range []string{"github", "failed"} {
		t.Run(provider, func(t *testing.T) {
			f, p := registrationFixture(t)
			original := errors.New("connection failed")
			wrapped := f.s.WithAutomaticRegistration(func(context.Context, string, string, map[string]json.RawMessage) (map[string]any, error) {
				if provider == "failed" {
					return nil, original
				}
				return map[string]any{"provider": provider}, nil
			})
			result, err := wrapped(context.Background(), "owner", "project", nil)
			if provider == "failed" && !errors.Is(err, original) || provider != "failed" && (err != nil || result["provider"] != provider) || p.discovered != 0 {
				t.Fatal("wrapper changed unrelated connection semantics")
			}
		})
	}
}

func TestExternalCleanupFailureStillRevokesLocalHook(t *testing.T) {
	f, p := registrationFixture(t)
	registered := ensure(t, f)
	p.deleteErr = &tangled.WebhookAuthorizationError{Cause: errors.New("PRIVATE_SECRET")}
	disabled, err := f.s.DisableRegistered(context.Background(), "owner", "project")
	if err != nil || disabled.Enabled || disabled.RegistrationState != "disabled" || disabled.RegistrationError != "ExternalHookCleanupRequired" || p.deleted != 1 {
		t.Fatal("upstream failure prevented local revocation", err, disabled)
	}
	if value(t, f.db, "SELECT enabled FROM tangled_webhooks WHERE id='"+registered.HookID+"'") != "0" {
		t.Fatal("local hook remained active")
	}
}

func TestRegistrationOwnershipNeverCallsExternalProviderForOtherAccount(t *testing.T) {
	f, p := registrationFixture(t)
	if _, err := f.s.EnsureRegistered(context.Background(), "other", "project"); err == nil {
		t.Fatal("nonowner registered webhook")
	}
	if _, err := f.s.DisableRegistered(context.Background(), "other", "project"); err == nil {
		t.Fatal("nonowner disabled webhook")
	}
	if p.discovered+p.listed+p.created+p.updated+p.deleted != 0 || value(t, f.db, "SELECT COUNT(*) FROM tangled_webhooks") != "0" {
		t.Fatal("nonowner caused provider side effects")
	}
}

func TestSpindleChangeDoesNotUseStoredRemoteIDOnAnotherAuthority(t *testing.T) {
	f, p := registrationFixture(t)
	old := ensure(t, f)
	p.spindle = tangled.WebhookSpindle{DID: "did:web:replacement.example", Origin: "https://replacement.example", RepositoryDID: repoDID}
	p.hooks = []tangled.Webhook{{ID: old.RemoteHookID, URL: "https://unrelated.example/hook", Active: true, Events: []string{"push"}}}
	s := ensure(t, f)
	if s.RegistrationState != "registered" || s.SpindleDID != p.spindle.DID || p.created != 2 || p.updated != 0 || p.deleted != 0 {
		t.Fatal("old authority ID selected an unrelated hook")
	}
}

func TestExistingRegistrationMustMatchExactURLBeforeStoredIDIsUpdated(t *testing.T) {
	f, p := registrationFixture(t)
	s := ensure(t, f)
	p.hooks = []tangled.Webhook{{ID: s.RemoteHookID, URL: "https://unrelated.example/hook", Active: true, Events: []string{"push"}}, {ID: "13", URL: p.lastTarget, Active: false, Events: []string{"pull_request:created"}}}
	updated := ensure(t, f)
	if updated.RemoteHookID != "13" || p.created != 1 || p.updated != 1 || !p.hooks[1].Active || len(p.hooks[1].Events) != 1 || p.hooks[1].Events[0] != "push" {
		t.Fatal("stored ID overrode exact callback URL match")
	}
}

func TestAutomaticRegistrationRechecksLifecycleBeforeCommittingSuccess(t *testing.T) {
	f, p := registrationFixture(t)
	p.onCreate = func() { execute(t, f.db, "INSERT INTO project_archives VALUES('project',1)") }
	s := ensure(t, f)
	if s.Enabled || s.RegistrationState != "disabled" || p.deleted != 1 {
		t.Fatal("archived project kept a newly provisioned webhook")
	}
}

func TestArchivedRegistrationRetainsUncertainExternalCleanupReceipt(t *testing.T) {
	f, p := registrationFixture(t)
	p.onCreate = func() { execute(t, f.db, "INSERT INTO project_archives VALUES('project',1)") }
	p.deleteErr = errors.New("PRIVATE_SECRET")
	s := ensure(t, f)
	if s.Enabled || s.RegistrationState != "disabled" || s.RegistrationError != "ExternalHookCleanupRequired" || s.RemoteHookID != "12" || s.SpindleDID != p.spindle.DID {
		t.Fatal("uncertain cleanup receipt was lost")
	}
}

func TestDirectRegistrationReturnsSafeStatusForCanonicalAuthorizationFailure(t *testing.T) {
	for _, failAt := range []int{1, 2} {
		t.Run(fmt.Sprint(failAt), func(t *testing.T) {
			f, p := registrationFixture(t)
			calls := 0
			f.s.cfg.ScopeProject = func(ctx context.Context, project string) (context.Context, error) {
				calls++
				if calls == failAt {
					return nil, &tangled.WebhookAuthorizationError{Cause: &atclient.APIError{StatusCode: 403, Name: "InsufficientScope", Message: "PRIVATE_SECRET"}}
				}
				return ctx, nil
			}
			s, err := f.s.EnsureRegistered(context.Background(), "owner", "project")
			if err != nil || s.RegistrationState != "authorization_required" || s.RegistrationError != "WebhookAuthorizationRequired" || p.discovered != 0 {
				t.Fatal("direct registration lost actionable authorization status", err, s)
			}
			raw, _ := json.Marshal(s)
			if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "PRIVATE_SECRET") {
				t.Fatal("scope failure exposed sensitive context")
			}
			if failAt == 2 && value(t, f.db, "SELECT registration_state FROM tangled_webhooks") != "authorization_required" {
				t.Fatal("existing private status was not retained")
			}
		})
	}
}

func TestAutomaticRegistrationUsesCanonicalScopeBeforeDiscovery(t *testing.T) {
	f, p := registrationFixture(t)
	f.s.cfg.ScopeProject = func(ctx context.Context, project string) (context.Context, error) {
		if p.discovered != 0 {
			t.Fatal("provider discovery preceded canonical scope")
		}
		return ctx, nil
	}
	s := ensure(t, f)
	if s.RegistrationState != "registered" {
		t.Fatal("registration failed")
	}
}

func TestDisableRegistrationDoesNotDeleteReusedRemoteIDAtWrongURL(t *testing.T) {
	f, p := registrationFixture(t)
	s := ensure(t, f)
	p.hooks = []tangled.Webhook{{ID: s.RemoteHookID, URL: "https://unrelated.example/hook", Active: true, Events: []string{"push"}}}
	disabled, err := f.s.DisableRegistered(context.Background(), "owner", "project")
	if err != nil || disabled.Enabled {
		t.Fatal("local disable failed")
	}
	if p.deleted != 0 {
		t.Fatal("stored numeric ID deleted another webhook")
	}
}

func TestDisableRegistrationRevokesLocallyWhenCanonicalScopeUnavailable(t *testing.T) {
	f, _ := registrationFixture(t)
	_ = ensure(t, f)
	f.s.cfg.ScopeProject = func(context.Context, string) (context.Context, error) {
		return nil, &tangled.WebhookAuthorizationError{Cause: errors.New("PRIVATE_SECRET")}
	}
	disabled, err := f.s.DisableRegistered(context.Background(), "owner", "project")
	if err != nil || disabled.Enabled || value(t, f.db, "SELECT enabled FROM tangled_webhooks") != "0" {
		t.Fatal("PDS outage prevented local revocation")
	}
}

// Keep this compile-time assertion separate from production implementation.
var _ WebhookProvisioner = (*fakeProvisioner)(nil)
