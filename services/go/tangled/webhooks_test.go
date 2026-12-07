package tangled

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bluesky-social/indigo/atproto/atclient"
	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/bluesky-social/indigo/atproto/syntax"
)

const spindleDID = "did:web:spindle.example"
const webhookTarget = "https://app.example/webhooks/tangled/our-hook"
const webhookSecret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func webhookManifest(spindle string) []byte {
	return []byte(`{"uri":"at://` + repoDID + `/org.tangled.repo.manifest/self","cid":"bafyreiaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","value":{"$type":"org.tangled.repo.manifest","declaration":{"owner":"` + actorDID + `","name":"repo"},"spindle":"` + spindle + `"}}`)
}

func webhookClient(t *testing.T, handler transportFunc) Client {
	t.Helper()
	issued := map[string][2]string{}
	mints := 0
	c := authenticatedClient(t, func(r *http.Request) (*http.Response, error) {
		method := strings.TrimPrefix(r.URL.Path, "/xrpc/")
		audience := spindleDID
		if method == WebhookManifestMethod {
			audience = bobbinDID
		}
		credential := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		binding, ok := issued[credential]
		if !ok || binding != [2]string{audience, method} {
			t.Fatal("method or audience credential escaped its binding")
		}
		delete(issued, credential)
		if method == WebhookManifestMethod {
			if r.Method != "GET" || r.URL.Host != "bobbin.example" || r.URL.Query().Get("repo") != "at://"+repoDID+"/org.tangled.repo.manifest/self" {
				t.Fatal("manifest identity was not pinned")
			}
			return response(200, webhookManifest(spindleDID)), nil
		}
		if r.URL.Host != "spindle.example" || r.Header.Get("Cookie") != "" {
			t.Fatal("webhook credentials reached another service")
		}
		return handler(r)
	})
	directory := c.Directory.(*identity.MockDirectory)
	directory.Insert(identity.Identity{DID: syntax.DID(spindleDID), Handle: syntax.HandleInvalid, Services: map[string]identity.ServiceEndpoint{"tangled_spindle": {Type: "TangledSpindle", URL: "https://spindle.example"}}})
	c.Tokens = tokenFunc(func(_ context.Context, actor, audience, method string) (string, error) {
		if actor != actorDID || audience != bobbinDID && audience != spindleDID {
			t.Fatal("unexpected actor or audience")
		}
		mints++
		token := fmt.Sprintf("request-token-%d", mints)
		issued[token] = [2]string{audience, method}
		return token, nil
	})
	return c
}
func discoverSpindle(t *testing.T, c Client) WebhookSpindle {
	t.Helper()
	spindle, err := c.DiscoverWebhookSpindle(context.Background(), actorDID, repoDID)
	if err != nil {
		t.Fatal(err)
	}
	return spindle
}

func TestWebhookSpindlePinCannotBeChangedBetweenListAndUpdate(t *testing.T) {
	c := webhookClient(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("modified spindle was contacted")
		return nil, nil
	})
	verified := discoverSpindle(t, c)
	c.Tokens = tokenFunc(func(context.Context, string, string, string) (string, error) {
		t.Fatal("modified spindle minted credential")
		return "", nil
	})
	for _, field := range []string{"origin", "did", "repository", "unresolved"} {
		spindle := verified
		switch field {
		case "origin":
			spindle.Origin = "https://other.example"
		case "did":
			spindle.DID = "did:web:other.example"
		case "repository":
			spindle.RepositoryDID = actorDID
		case "unresolved":
			spindle = WebhookSpindle{DID: spindleDID, Origin: "https://spindle.example", RepositoryDID: repoDID}
		}
		if err := c.UpdateWebhook(context.Background(), actorDID, spindle, "12", webhookTarget, webhookSecret); !errors.Is(err, ErrInvalidRepository) {
			t.Fatal("mutated resolution accepted", err)
		}
	}
}

func TestWebhookManagementUsesPinnedSpindleAndFreshMethodTokens(t *testing.T) {
	methods := []string{}
	c := webhookClient(t, func(r *http.Request) (*http.Response, error) {
		method := strings.TrimPrefix(r.URL.Path, "/xrpc/")
		methods = append(methods, method)
		if method == WebhookListMethod {
			if r.Method != "GET" || r.URL.Query().Get("repo") != repoDID {
				t.Fatal("list did not bind repository")
			}
			return response(200, []byte(`{"webhooks":[{"id":"12","url":"`+webhookTarget+`","active":true,"events":["push"]}]}`)), nil
		}
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Fatal("wrong procedure transport")
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil || body["repo"] != repoDID {
			t.Fatal("procedure omitted native repository identity")
		}
		if method == WebhookCreateMethod || method == WebhookUpdateMethod {
			if body["url"] != webhookTarget || body["secret"] != webhookSecret || body["active"] != true {
				t.Fatal("hook was not signed and active at the intended endpoint")
			}
			events := body["events"].([]any)
			if len(events) != 1 || events[0] != "push" {
				t.Fatal("hook subscription expanded")
			}
		}
		if method == WebhookCreateMethod {
			return response(200, []byte(`{"id":"12"}`)), nil
		}
		if body["webhook"] != "12" {
			t.Fatal("wrong webhook identifier")
		}
		return response(200, nil), nil
	})
	spindle, err := c.DiscoverWebhookSpindle(context.Background(), actorDID, repoDID)
	if err != nil || spindle.DID != spindleDID || spindle.Origin != "https://spindle.example" || spindle.RepositoryDID != repoDID {
		t.Fatalf("discovery %+v %v", spindle, err)
	}
	id, err := c.CreateWebhook(context.Background(), actorDID, spindle, webhookTarget, webhookSecret)
	if err != nil || id != "12" {
		t.Fatal(id, err)
	}
	hooks, err := c.ListWebhooks(context.Background(), actorDID, spindle)
	if err != nil || len(hooks) != 1 || hooks[0].ID != "12" || !hooks[0].Active {
		t.Fatal(hooks, err)
	}
	if err := c.UpdateWebhook(context.Background(), actorDID, spindle, id, webhookTarget, webhookSecret); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteWebhook(context.Background(), actorDID, spindle, id); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != strings.Join([]string{WebhookCreateMethod, WebhookListMethod, WebhookUpdateMethod, WebhookDeleteMethod}, ",") {
		t.Fatal("unexpected operations", methods)
	}
}

func TestWebhookDiscoveryRejectsUntrustedOrMissingSpindle(t *testing.T) {
	for _, test := range []struct{ name, spindle, serviceType, origin string }{
		{"missing", "", "TangledSpindle", "https://spindle.example"},
		{"bad DID", "not-a-did", "TangledSpindle", "https://spindle.example"},
		{"wrong service", spindleDID, "TangledKnot", "https://spindle.example"},
		{"private IP", spindleDID, "TangledSpindle", "https://127.0.0.1"},
		{"plain HTTP", spindleDID, "TangledSpindle", "http://spindle.example"},
		{"service path", spindleDID, "TangledSpindle", "https://spindle.example/other"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := authenticatedClient(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "bobbin.example" {
					t.Fatal("untrusted spindle was contacted")
				}
				return response(200, webhookManifest(test.spindle)), nil
			})
			if test.spindle == spindleDID {
				c.Directory.(*identity.MockDirectory).Insert(identity.Identity{DID: syntax.DID(spindleDID), Handle: syntax.HandleInvalid, Services: map[string]identity.ServiceEndpoint{"tangled_spindle": {Type: test.serviceType, URL: test.origin}}})
			}
			_, err := c.DiscoverWebhookSpindle(context.Background(), actorDID, repoDID)
			if err == nil || test.name == "missing" && !errors.Is(err, ErrSpindleRequired) {
				t.Fatal("untrusted/missing spindle accepted", err)
			}
		})
	}
}

func TestWebhookRejectsUnsafeTargetBeforeCredentialMinting(t *testing.T) {
	for _, target := range []string{"http://app.example/hook", "https://127.0.0.1/hook", "https://user:password@app.example/hook", "https://app.example/hook?secret=value", "https://app.example/hook#fragment"} {
		c := webhookClient(t, func(*http.Request) (*http.Response, error) { t.Fatal("unsafe target reached spindle"); return nil, nil })
		spindle := discoverSpindle(t, c)
		c.Tokens = tokenFunc(func(context.Context, string, string, string) (string, error) {
			t.Fatal("unsafe target minted credentials")
			return "", nil
		})
		if _, err := c.CreateWebhook(context.Background(), actorDID, spindle, target, webhookSecret); err == nil {
			t.Fatal("accepted unsafe target")
		}
	}
}

func TestWebhookRedirectNeverForwardsCredentials(t *testing.T) {
	calls := 0
	c := webhookClient(t, func(*http.Request) (*http.Response, error) {
		calls++
		r := response(302, nil)
		r.Header.Set("Location", "https://attacker.example/webhook")
		return r, nil
	})
	if _, err := c.CreateWebhook(context.Background(), actorDID, discoverSpindle(t, c), webhookTarget, webhookSecret); err == nil || calls != 1 {
		t.Fatal("redirect was followed")
	}
}

func TestWebhookErrorsPreserveAuthorizationClassificationWithoutProviderBody(t *testing.T) {
	c := webhookClient(t, func(*http.Request) (*http.Response, error) { return response(403, []byte("PRIVATE_SECRET")), nil })
	_, err := c.CreateWebhook(context.Background(), actorDID, discoverSpindle(t, c), webhookTarget, webhookSecret)
	var status *StatusError
	if !errors.As(err, &status) || status.Status != 403 || status.Method != WebhookCreateMethod || strings.Contains(err.Error(), "PRIVATE_SECRET") {
		t.Fatal("provider failure lost safe classification", err)
	}
	original := &atclient.APIError{StatusCode: 403, Name: "InsufficientScope", Message: "PRIVATE_SECRET"}
	base := c.Tokens
	c.Tokens = tokenFunc(func(ctx context.Context, actor, audience, method string) (string, error) {
		if audience == spindleDID {
			return "", original
		}
		return base.Token(ctx, actor, audience, method)
	})
	_, err = c.CreateWebhook(context.Background(), actorDID, discoverSpindle(t, c), webhookTarget, webhookSecret)
	if !errors.Is(err, original) {
		t.Fatal("OAuth scope error lost its identity")
	}
	var authorization *WebhookAuthorizationError
	if !errors.As(err, &authorization) || strings.Contains(err.Error(), "PRIVATE_SECRET") {
		t.Fatal("credential failure lacked safe authorization wrapper")
	}
}

func TestWebhookResponseBoundsAndIdentifiers(t *testing.T) {
	for _, body := range []string{`{"id":""}`, `{"id":"-1"}`, `{"id":"9223372036854775808"}`, `not JSON`, strings.Repeat("x", (1<<20)+1)} {
		c := webhookClient(t, func(*http.Request) (*http.Response, error) { return response(200, []byte(body)), nil })
		if _, err := c.CreateWebhook(context.Background(), actorDID, discoverSpindle(t, c), webhookTarget, webhookSecret); !errors.Is(err, ErrWebhookResponse) {
			t.Fatal("invalid response accepted", err)
		}
	}
	for _, body := range []string{`{}`, `{"webhooks":[{"id":"0"}]}`, `{"webhooks":[{"id":"3","events":["` + strings.Repeat("x", 129) + `"]}]}`} {
		c := webhookClient(t, func(*http.Request) (*http.Response, error) { return response(200, []byte(body)), nil })
		if _, err := c.ListWebhooks(context.Background(), actorDID, discoverSpindle(t, c)); !errors.Is(err, ErrWebhookResponse) {
			t.Fatal("invalid list accepted", err)
		}
	}
}
