package tangled

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
)

const (
	WebhookUpstreamCommit = "51c7e35f890f46cef1ee2df99202f894b07ebc1a"
	WebhookManifestMethod = "org.tangled.repo.getRepo"
	WebhookCreateMethod   = "org.tangled.webhook.createWebhook"
	WebhookListMethod     = "org.tangled.webhook.listWebhooks"
	WebhookUpdateMethod   = "org.tangled.webhook.updateWebhook"
	WebhookDeleteMethod   = "org.tangled.webhook.deleteWebhook"
)

var ErrSpindleRequired = errors.New("Tangled repository requires a spindle before webhooks can be registered")
var ErrWebhookResponse = errors.New("invalid Tangled webhook response")

type WebhookSpindle struct {
	DID                                             string `json:"did"`
	Origin                                          string `json:"origin"`
	RepositoryDID                                   string `json:"repository_did"`
	resolvedDID, resolvedOrigin, resolvedRepository string
}

// WebhookAuthorizationError distinguishes credential minting from a spindle's
// repository-settings denial. Its message never renders provider credentials.
type WebhookAuthorizationError struct{ Cause error }

func (e *WebhookAuthorizationError) Error() string {
	return "Renew Tangled webhook authorization before retrying"
}
func (e *WebhookAuthorizationError) Unwrap() error { return e.Cause }

type Webhook struct {
	ID     string   `json:"id"`
	URL    string   `json:"url"`
	Active bool     `json:"active"`
	Events []string `json:"events"`
}

// DiscoverWebhookSpindle reads the exact native manifest through authenticated
// Bobbin access, then resolves its spindle DID's typed service. Neither mutable
// repository names nor caller-supplied origins select the credential recipient.
func (c Client) DiscoverWebhookSpindle(ctx context.Context, actor, repoDID string) (WebhookSpindle, error) {
	if _, err := syntax.ParseDID(actor); err != nil {
		return WebhookSpindle{}, ErrInvalidRepository
	}
	if _, err := syntax.ParseDID(repoDID); err != nil {
		return WebhookSpindle{}, ErrInvalidRepository
	}
	uri := "at://" + repoDID + "/org.tangled.repo.manifest/self"
	authorization, err := c.authorizeRead(ctx, actor, WebhookManifestMethod)
	if err != nil {
		return WebhookSpindle{}, &WebhookAuthorizationError{Cause: err}
	}
	response, err := c.authorizedServiceRequest(ctx, authorization, url.Values{"repo": {uri}})
	if err != nil {
		return WebhookSpindle{}, err
	}
	var manifest manifestResponse
	if err = decodeResponse(response, WebhookManifestMethod, &manifest); err != nil {
		return WebhookSpindle{}, err
	}
	view, err := manifestView(manifest, manifest.Value.Declaration.Owner, "")
	if err != nil || view.RepositoryDID != repoDID {
		return WebhookSpindle{}, ErrInvalidRepository
	}
	if _, err := syntax.ParseDID(view.OwnerDID); err != nil {
		return WebhookSpindle{}, ErrInvalidRepository
	}
	if view.SpindleDID == "" {
		return WebhookSpindle{}, ErrSpindleRequired
	}
	did, err := syntax.ParseDID(view.SpindleDID)
	if err != nil {
		return WebhookSpindle{}, ErrInvalidRepository
	}
	directory := c.Directory
	if directory == nil {
		client := c.httpClient()
		directory = &identity.BaseDirectory{PLCURL: "https://plc.directory", HTTPClient: *client, PLCClient: client, UserAgent: "MyContextProtocol/tangled"}
	}
	ident, err := directory.LookupDID(ctx, did)
	if err != nil {
		return WebhookSpindle{}, err
	}
	if ident == nil || ident.DID != did {
		return WebhookSpindle{}, ErrInvalidRepository
	}
	service := ident.Services["tangled_spindle"]
	if service.Type != "TangledSpindle" {
		return WebhookSpindle{}, ErrInvalidRepository
	}
	endpoint, err := validateURL(service.URL, true)
	if err != nil {
		return WebhookSpindle{}, err
	}
	origin := strings.TrimSuffix(endpoint.String(), "/")
	return WebhookSpindle{DID: did.String(), Origin: origin, RepositoryDID: repoDID, resolvedDID: did.String(), resolvedOrigin: origin, resolvedRepository: repoDID}, nil
}

func validWebhookID(id string) bool {
	if id == "" || len(id) > 19 || strings.Trim(id, "0123456789") != "" {
		return false
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}
func validateWebhookTarget(target, secret string) error {
	u, err := validateURL(target, false)
	if err != nil || len(target) > 2048 || u.RawQuery != "" || u.ForceQuery || len(secret) < 32 || len(secret) > 256 || strings.ContainsAny(secret, "\x00\r\n\t ") {
		return errors.New("invalid Tangled webhook target or secret")
	}
	return nil
}

// webhookRequest mints a fresh method-bound service JWT for a verified spindle.
// It never sends a PDS OAuth access token or follows a spindle redirect.
func (c Client) webhookRequest(ctx context.Context, actor string, spindle WebhookSpindle, method string, body any) ([]byte, error) {
	if spindle.resolvedDID == "" || spindle.resolvedDID != spindle.DID || spindle.resolvedOrigin != spindle.Origin || spindle.resolvedRepository != spindle.RepositoryDID {
		return nil, ErrInvalidRepository
	}
	switch method {
	case WebhookCreateMethod, WebhookListMethod, WebhookUpdateMethod, WebhookDeleteMethod:
	default:
		return nil, ErrInvalidRepository
	}
	if c.Tokens == nil {
		return nil, &WebhookAuthorizationError{Cause: errors.New("Tangled webhook service authorization is not configured")}
	}
	if _, err := syntax.ParseDID(actor); err != nil {
		return nil, ErrInvalidRepository
	}
	if _, err := syntax.ParseDID(spindle.DID); err != nil {
		return nil, ErrInvalidRepository
	}
	if _, err := syntax.ParseDID(spindle.RepositoryDID); err != nil {
		return nil, ErrInvalidRepository
	}
	u, err := validateURL(spindle.Origin, true)
	if err != nil {
		return nil, err
	}
	u.Path = "/xrpc/" + method
	verb := http.MethodPost
	var reader io.Reader
	if method == WebhookListMethod {
		verb = http.MethodGet
		u.RawQuery = url.Values{"repo": {spindle.RepositoryDID}}.Encode()
	} else {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		if len(encoded) > 8192 {
			return nil, errors.New("Tangled webhook request exceeds limit")
		}
		reader = bytes.NewReader(encoded)
	}
	token, err := c.Tokens.Token(ctx, actor, spindle.DID, method)
	if err != nil {
		return nil, &WebhookAuthorizationError{Cause: err}
	}
	if token == "" || strings.ContainsAny(token, "\x00\r\n\t ") {
		return nil, errors.New("invalid Tangled webhook service authorization")
	}
	request, err := http.NewRequestWithContext(ctx, verb, u.String(), reader)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("User-Agent", "MyContextProtocol/tangled")
	if verb == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.httpClient().Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, &StatusError{Status: response.StatusCode, Method: method}
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 1<<20 {
		return nil, ErrWebhookResponse
	}
	return raw, nil
}

func (c Client) CreateWebhook(ctx context.Context, actor string, spindle WebhookSpindle, target, secret string) (string, error) {
	if err := validateWebhookTarget(target, secret); err != nil {
		return "", err
	}
	body := struct {
		Repo   string   `json:"repo"`
		URL    string   `json:"url"`
		Secret string   `json:"secret"`
		Events []string `json:"events"`
		Active bool     `json:"active"`
	}{spindle.RepositoryDID, target, secret, []string{"push"}, true}
	raw, err := c.webhookRequest(ctx, actor, spindle, WebhookCreateMethod, body)
	if err != nil {
		return "", err
	}
	var result struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &result) != nil || !validWebhookID(result.ID) {
		return "", ErrWebhookResponse
	}
	return result.ID, nil
}

// ListWebhooks does not expose a signing secret because the upstream API does
// not return one. Recovered creates must be updated with the persisted secret
// before registration is considered complete.
func (c Client) ListWebhooks(ctx context.Context, actor string, spindle WebhookSpindle) ([]Webhook, error) {
	raw, err := c.webhookRequest(ctx, actor, spindle, WebhookListMethod, nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Webhooks []Webhook `json:"webhooks"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Webhooks == nil || len(result.Webhooks) > 1000 {
		return nil, ErrWebhookResponse
	}
	for _, hook := range result.Webhooks {
		if !validWebhookID(hook.ID) || len(hook.URL) > 4096 || len(hook.Events) > 32 {
			return nil, ErrWebhookResponse
		}
		for _, event := range hook.Events {
			if len(event) > 128 {
				return nil, ErrWebhookResponse
			}
		}
	}
	return result.Webhooks, nil
}

// UpdateWebhook reestablishes the exact URL, push subscription, active state and
// secret after a lost create response; it never removes signature verification.
func (c Client) UpdateWebhook(ctx context.Context, actor string, spindle WebhookSpindle, id, target, secret string) error {
	if !validWebhookID(id) {
		return errors.New("invalid Tangled webhook ID")
	}
	if err := validateWebhookTarget(target, secret); err != nil {
		return err
	}
	body := struct {
		Repo    string   `json:"repo"`
		Webhook string   `json:"webhook"`
		URL     string   `json:"url"`
		Secret  string   `json:"secret"`
		Events  []string `json:"events"`
		Active  bool     `json:"active"`
	}{spindle.RepositoryDID, id, target, secret, []string{"push"}, true}
	_, err := c.webhookRequest(ctx, actor, spindle, WebhookUpdateMethod, body)
	return err
}
func (c Client) DeleteWebhook(ctx context.Context, actor string, spindle WebhookSpindle, id string) error {
	if !validWebhookID(id) {
		return errors.New("invalid Tangled webhook ID")
	}
	body := struct {
		Repo    string `json:"repo"`
		Webhook string `json:"webhook"`
	}{spindle.RepositoryDID, id}
	_, err := c.webhookRequest(ctx, actor, spindle, WebhookDeleteMethod, body)
	return err
}
