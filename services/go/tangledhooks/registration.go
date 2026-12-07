package tangledhooks

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"sort"
	"strings"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/tangled"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
	"github.com/bluesky-social/indigo/atproto/atclient"
)

// RegistrationMigrationSQL extends the already-shipped private receipt schema.
// It must be applied explicitly, never by a service constructor or startup hook.
const RegistrationMigrationSQL = `
ALTER TABLE tangled_webhooks ADD COLUMN registration_state TEXT NOT NULL DEFAULT 'unregistered' CHECK(registration_state IN ('unregistered','pending','registered','authorization_required','spindle_required','permission_denied','failed','disabled'));
ALTER TABLE tangled_webhooks ADD COLUMN registration_error TEXT NOT NULL DEFAULT '';
ALTER TABLE tangled_webhooks ADD COLUMN remote_hook_id TEXT NOT NULL DEFAULT '';
ALTER TABLE tangled_webhooks ADD COLUMN spindle_did TEXT NOT NULL DEFAULT '';
`

type WebhookProvisioner interface {
	DiscoverWebhookSpindle(context.Context, string, string) (tangled.WebhookSpindle, error)
	ListWebhooks(context.Context, string, tangled.WebhookSpindle) ([]tangled.Webhook, error)
	CreateWebhook(context.Context, string, tangled.WebhookSpindle, string, string) (string, error)
	UpdateWebhook(context.Context, string, tangled.WebhookSpindle, string, string, string) error
	DeleteWebhook(context.Context, string, tangled.WebhookSpindle, string) error
}

// WithAutomaticRegistration runs only after repository connection has returned,
// so the provider's connection lease has been released before setup takes it.
func (s *Service) WithAutomaticRegistration(connect func(context.Context, string, string, map[string]json.RawMessage) (map[string]any, error)) func(context.Context, string, string, map[string]json.RawMessage) (map[string]any, error) {
	return func(ctx context.Context, account, project string, input map[string]json.RawMessage) (map[string]any, error) {
		result, err := connect(ctx, account, project, input)
		if err != nil || result == nil || result["provider"] != "tangled" {
			return result, err
		}
		status, err := s.EnsureRegistered(ctx, account, project)
		if err != nil {
			state, reason := registrationFailure(err)
			status = Status{ProjectID: project, RegistrationState: state, RegistrationError: reason}
		}
		result["webhook"] = status
		return result, nil
	}
}

func (s *Service) registrationStatus(ctx context.Context, status *Status) error {
	rows, err := s.query(ctx, "SELECT registration_state,registration_error,remote_hook_id,spindle_did FROM tangled_webhooks WHERE id=?", turso.Text(status.HookID))
	if err != nil {
		return err
	}
	if len(rows) != 1 || len(rows[0]) != 4 {
		return errors.New("Webhook registration state is unavailable")
	}
	status.RegistrationState, status.RegistrationError = scalar(rows[0], 0), scalar(rows[0], 1)
	status.RemoteHookID, status.SpindleDID = scalar(rows[0], 2), scalar(rows[0], 3)
	if !status.Enabled {
		status.RegistrationState = "disabled"
	}
	return nil
}

func (s *Service) recordRegistration(ctx context.Context, hookID, state, reason, remoteID, spindle string) error {
	_, err := s.cfg.DB.Execute(ctx, stmt("UPDATE tangled_webhooks SET registration_state=?,registration_error=?,remote_hook_id=?,spindle_did=? WHERE id=? AND enabled=1", turso.Text(state), turso.Text(reason), turso.Text(remoteID), turso.Text(spindle), turso.Text(hookID)))
	return err
}

// EnsureRegistered never returns signing material. A failed registration is
// independent of the repository connection, which remains usable for manual sync.
func (s *Service) EnsureRegistered(ctx context.Context, account, project string) (Status, error) {
	// Preserve the private ownership boundary before translating external scope
	// or setup failures into actionable registration status.
	if err := s.owned(ctx, account, project); err != nil {
		return Status{}, err
	}
	baseCtx := ctx
	unavailable := func(cause error) (Status, error) {
		state, reason := registrationFailure(cause)
		status, err := s.Get(baseCtx, account, project)
		if err != nil {
			status = Status{ProjectID: project}
		}
		status.RegistrationState, status.RegistrationError = state, reason
		if status.HookID != "" && status.Enabled {
			_ = s.recordRegistration(baseCtx, status.HookID, state, reason, status.RemoteHookID, status.SpindleDID)
		}
		return status, nil
	}
	configured, err := s.Setup(ctx, account, project)
	if err != nil {
		return unavailable(err)
	}
	ctx, err = s.cfg.ScopeProject(ctx, project)
	if err != nil {
		return unavailable(err)
	}
	unlock, err := s.lock(ctx, project)
	if err != nil {
		return Status{}, err
	}
	defer unlock()
	status, err := s.Get(ctx, account, project)
	if err != nil {
		return Status{}, err
	}
	if status.HookID != configured.HookID || !status.Enabled {
		return status, problem(409, "Webhook configuration changed; fetch its current status")
	}
	rows, err := s.query(ctx, "SELECT "+hookColumns+" FROM tangled_webhooks h WHERE id=?", turso.Text(status.HookID))
	if err != nil || len(rows) != 1 {
		return Status{}, errors.New("Webhook configuration is unavailable")
	}
	h, err := decodeHook(rows[0])
	if err != nil {
		return Status{}, err
	}
	live, err := s.live(ctx, h)
	if err != nil {
		return Status{}, err
	}
	if !live {
		return s.Get(ctx, account, project)
	}
	fail := func(cause error) (Status, error) {
		state, reason := registrationFailure(cause)
		if err := s.recordRegistration(ctx, h.HookID, state, reason, status.RemoteHookID, status.SpindleDID); err != nil {
			return Status{}, err
		}
		return s.Get(ctx, account, project)
	}
	base, err := url.Parse(s.cfg.WebhookOrigin)
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") || s.cfg.Provisioner == nil {
		return fail(errors.New("webhook provisioning is not configured"))
	}
	target := strings.TrimRight(base.String(), "/") + "/webhooks/tangled/" + url.PathEscape(h.HookID)
	spindle, err := s.cfg.Provisioner.DiscoverWebhookSpindle(ctx, h.ActorDID, h.RepositoryDID)
	if err != nil {
		return fail(err)
	}
	if status.SpindleDID != spindle.DID {
		status.RemoteHookID = ""
	}
	status.SpindleDID = spindle.DID
	// Record intent before a provider mutation. An uncertain create is recovered
	// by listing this exact, unique callback URL, then reapplying our stored secret.
	if err = s.recordRegistration(ctx, h.HookID, "pending", "", status.RemoteHookID, spindle.DID); err != nil {
		return Status{}, err
	}
	secret, err := s.cfg.Decrypt(h.encrypted)
	if err != nil {
		return fail(err)
	}
	listed, err := s.cfg.Provisioner.ListWebhooks(ctx, h.ActorDID, spindle)
	if err != nil {
		return fail(err)
	}
	matches := []tangled.Webhook{}
	for _, candidate := range listed {
		if candidate.URL == target {
			matches = append(matches, candidate)
		}
	}
	sort.Slice(matches, func(i, j int) bool { return matches[i].ID < matches[j].ID })
	id := ""
	for _, candidate := range matches {
		if candidate.ID == status.RemoteHookID {
			id = candidate.ID
			break
		}
	}
	if id == "" && len(matches) > 0 {
		id = matches[0].ID
	}
	if id == "" {
		id, err = s.cfg.Provisioner.CreateWebhook(ctx, h.ActorDID, spindle, target, secret)
	} else {
		err = s.cfg.Provisioner.UpdateWebhook(ctx, h.ActorDID, spindle, id, target, secret)
	}
	if err != nil {
		return fail(err)
	}
	if id == "" {
		return fail(errors.New("provider did not confirm webhook identity"))
	}
	status.RemoteHookID = id
	if live, err = s.live(ctx, h); err != nil {
		return fail(err)
	} else if !live {
		// The project can be archived independently of the provider lease.
		remoteID, reason := "", ""
		if cleanupErr := s.cfg.Provisioner.DeleteWebhook(ctx, h.ActorDID, spindle, id); cleanupErr != nil {
			remoteID, reason = id, "ExternalHookCleanupRequired"
		}
		if _, err = s.cfg.DB.Execute(ctx, stmt("UPDATE tangled_webhooks SET registration_state='disabled',registration_error=?,remote_hook_id=?,spindle_did=? WHERE id=? AND enabled=0", turso.Text(reason), turso.Text(remoteID), turso.Text(spindle.DID), turso.Text(h.HookID))); err != nil {
			return Status{}, err
		}
		return s.Get(ctx, account, project)
	}
	if err = s.recordRegistration(ctx, h.HookID, "registered", "", id, spindle.DID); err != nil {
		return Status{}, err
	}
	return s.Get(ctx, account, project)
}

func (s *Service) RotateRegistered(ctx context.Context, account, project string) (Status, error) {
	if _, err := s.DisableRegistered(ctx, account, project); err != nil {
		return Status{}, err
	}
	if _, err := s.Rotate(ctx, account, project); err != nil {
		return Status{}, err
	}
	return s.EnsureRegistered(ctx, account, project)
}

// Local revocation succeeds even if upstream cleanup needs renewed permission.
func (s *Service) DisableRegistered(ctx context.Context, account, project string) (Status, error) {
	if err := s.owned(ctx, account, project); err != nil {
		return Status{}, err
	}
	unlock, err := s.lock(ctx, project)
	if err != nil {
		return Status{}, err
	}
	defer unlock()
	old, err := s.Get(ctx, account, project)
	if err != nil {
		return Status{}, err
	}
	if _, err = s.Disable(ctx, account, project); err != nil {
		return Status{}, err
	}
	if old.RemoteHookID != "" && s.cfg.Provisioner != nil {
		scoped, e := s.cfg.ScopeProject(ctx, project)
		if e == nil {
			var spindle tangled.WebhookSpindle
			spindle, e = s.cfg.Provisioner.DiscoverWebhookSpindle(scoped, old.ActorDID, old.RepositoryDID)
			if e == nil && spindle.DID != old.SpindleDID {
				e = errors.New("spindle identity changed")
			}
			if e == nil {
				var hooks []tangled.Webhook
				hooks, e = s.cfg.Provisioner.ListWebhooks(scoped, old.ActorDID, spindle)
				target := strings.TrimRight(s.cfg.WebhookOrigin, "/") + "/webhooks/tangled/" + url.PathEscape(old.HookID)
				for _, candidate := range hooks {
					if e == nil && candidate.ID == old.RemoteHookID && candidate.URL == target {
						e = s.cfg.Provisioner.DeleteWebhook(scoped, old.ActorDID, spindle, old.RemoteHookID)
						break
					}
				}
			}
		}
		if e != nil {
			_, err = s.cfg.DB.Execute(ctx, stmt("UPDATE tangled_webhooks SET registration_error='ExternalHookCleanupRequired' WHERE id=?", turso.Text(old.HookID)))
			if err != nil {
				return Status{}, err
			}
		}
	}
	return s.Get(ctx, account, project)
}

func registrationFailure(err error) (string, string) {
	switch {
	case errors.Is(err, ataccount.ErrBusy), errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "pending", "WebhookRegistrationPending"
	case errors.Is(err, ataccount.ErrReconnect):
		return "authorization_required", "ATProtoAuthorizationRequired"
	case errors.Is(err, tangled.ErrSpindleRequired):
		return "spindle_required", "TangledSpindleRequired"
	}
	var network net.Error
	var upstream *atclient.APIError
	if errors.As(err, &network) && network.Timeout() || errors.As(err, &upstream) && (upstream.StatusCode >= 500 || upstream.StatusCode == 429) {
		return "pending", "WebhookRegistrationPending"
	}
	var authorization *tangled.WebhookAuthorizationError
	if errors.As(err, &authorization) {
		return "authorization_required", "WebhookAuthorizationRequired"
	}
	var api *atclient.APIError
	if errors.As(err, &api) {
		switch api.Name {
		case "InsufficientScope", "InvalidScope", "InvalidToken", "ExpiredToken", "AuthRequired":
			return "authorization_required", "WebhookAuthorizationRequired"
		}
	}
	var status *tangled.StatusError
	if errors.As(err, &status) {
		switch {
		case status.Status == 401:
			return "authorization_required", "WebhookAuthorizationRequired"
		case status.Status == 403:
			return "permission_denied", "WebhookSettingsPermissionRequired"
		case status.Status >= 500 || status.Status == 429:
			return "pending", "WebhookRegistrationPending"
		}
	}
	return "failed", "WebhookRegistrationFailed"
}
