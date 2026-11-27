package tangled

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const scopedRepositoryEndpoint = "https://knot.example/repo/6fsyucgyitqeptzh2l665dyqwy"

func TestScopedRepositoryLocatorUsesOriginForNativeReads(t *testing.T) {
	sha := strings.Repeat("a", 40)
	for _, endpoint := range []string{"https://knot.example", "https://knot.example/", scopedRepositoryEndpoint} {
		t.Run(endpoint, func(t *testing.T) {
			calls := 0
			c := clientForEndpoint(t, endpoint, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Host != "knot.example" || r.URL.Path != "/xrpc/"+branchMethod || r.URL.Query().Get("repo") != repoDID {
					t.Fatalf("repository locator changed native destination: %s", r.URL)
				}
				return response(200, []byte(`{"name":"main","hash":"`+sha+`"}`)), nil
			})
			repo, err := c.ResolveRepository(context.Background(), repoDID)
			if err != nil || repo.KnotURL != "https://knot.example" {
				t.Fatal("knot was not normalized to verified origin", repo, err)
			}
			head, err := c.ResolveBranch(context.Background(), repoDID, "main")
			if err != nil || head != sha || calls != 1 {
				t.Fatal(head, calls, err)
			}
		})
	}
}

func TestScopedRepositoryNativeProcedureUsesVerifiedOrigin(t *testing.T) {
	calls := 0
	c := clientForEndpoint(t, scopedRepositoryEndpoint, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.Host != "knot.example" || r.URL.Path != "/xrpc/org.tangled.track.createTicket" || r.Header.Get("Authorization") != "Bearer fixture-jwt" {
			t.Fatal("native procedure inherited repository locator path", r.URL)
		}
		return response(200, []byte(`{}`)), nil
	})
	c.Tokens = tokenFunc(func(_ context.Context, actor, audience, method string) (string, error) {
		if actor != actorDID || audience != repoDID || method != "org.tangled.track.createTicket" {
			t.Fatal("wrong procedure authorization", actor, audience, method)
		}
		return "fixture-jwt", nil
	})
	repo, err := c.ResolveRepository(context.Background(), repoDID)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.postRepo(context.Background(), actorDID, repo, "org.tangled.track.createTicket", map[string]string{"title": "test"}, &map[string]any{}); err != nil || calls != 1 {
		t.Fatal(calls, err)
	}
}

func TestRepositoryLocatorDoesNotRelaxOriginConfigurationOrFollowRedirects(t *testing.T) {
	if _, err := validateURL(scopedRepositoryEndpoint, true); err == nil {
		t.Fatal("repository locator was accepted as an operator-configured origin")
	}
	calls := 0
	c := clientForEndpoint(t, scopedRepositoryEndpoint, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "knot.example" || calls > 1 {
			t.Fatal("repository redirect was followed", r.URL)
		}
		res := response(302, nil)
		res.Header.Set("Location", "https://evil.example/xrpc/"+branchMethod)
		return res, nil
	})
	if _, err := c.ResolveBranch(context.Background(), repoDID, "main"); err == nil || calls != 1 {
		t.Fatal("repository redirect did not fail closed", calls, err)
	}
	// A caller-provided scoped URL is not a normalized Repository origin and
	// cannot bypass resolution merely by calling the procedure helper directly.
	c.Tokens = tokenFunc(func(context.Context, string, string, string) (string, error) {
		t.Fatal("unnormalized origin reached token acquisition")
		return "", nil
	})
	if err := c.postRepo(context.Background(), actorDID, Repository{DID: repoDID, KnotURL: scopedRepositoryEndpoint}, "org.tangled.track.createTicket", nil, nil); !errors.Is(err, ErrInvalidRepository) {
		t.Fatal("unnormalized native origin accepted", err)
	}
}
