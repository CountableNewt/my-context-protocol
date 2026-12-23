package atproto

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

const spaceTestCID = "bafyreiaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func spaceMutation() Mutation {
	m := mutation()
	m.Space = &Space{Authority: m.Repo, Type: "dev.mycontextprotocol.projectSpace", Key: "project-one"}
	return m
}

func spaceTestClient(t *testing.T, send func(*http.Request) (*http.Response, error)) *SpaceClient {
	t.Helper()
	m := spaceMutation()
	client, err := NewClient("https://pds.example", transportFunc(send), authorizerFunc(func(_ context.Context, r *http.Request, owner string) error {
		if owner != m.Repo {
			t.Fatal("request authorized for another owner")
		}
		r.Header.Set("Authorization", "DPoP owner-oauth")
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	bound, err := NewSpaceClient(client, m.Repo, *m.Space)
	if err != nil {
		t.Fatal(err)
	}
	return bound
}

func TestSpaceIdentityAndOwnerIsolation(t *testing.T) {
	m := spaceMutation()
	want := "at:space/did:plc:alice/dev.mycontextprotocol.projectSpace/project-one/did:plc:alice/" + m.Collection + "/" + m.RKey
	if m.Space.Validate() != nil || m.URI() != want {
		t.Fatalf("unexpected Space record address: %s", m.URI())
	}
	for _, s := range []Space{
		{Authority: "alice.example", Type: m.Space.Type, Key: m.Space.Key},
		{Authority: m.Repo, Type: "not-a-type", Key: m.Space.Key},
		{Authority: m.Repo, Type: m.Space.Type, Key: ".."},
		{Authority: m.Repo, Type: m.Space.Type, Key: "one/two"},
	} {
		if s.Validate() == nil {
			t.Fatalf("invalid Space accepted: %+v", s)
		}
	}
	client := spaceTestClient(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid target reached the network")
		return nil, nil
	})
	if _, err := NewSpaceClient(client.client, "did:plc:bob", *m.Space); err == nil {
		t.Fatal("another owner's Space accepted")
	}
	for _, change := range []func(*Mutation){
		func(v *Mutation) { v.Repo = "did:plc:bob" },
		func(v *Mutation) { v.Space = nil },
		func(v *Mutation) { s := *v.Space; s.Key = "another-project"; v.Space = &s },
		func(v *Mutation) { s := *v.Space; s.Authority = "did:plc:bob"; v.Space = &s },
	} {
		v := m
		change(&v)
		if _, err := client.Get(context.Background(), v); err == nil {
			t.Fatal("cross-owner or cross-Space read accepted")
		}
		if _, err := client.Put(context.Background(), v); err == nil {
			t.Fatal("cross-owner or cross-Space write accepted")
		}
	}
}

func TestSpaceCreateOnlyWriteAndOwnerRead(t *testing.T) {
	m := spaceMutation()
	calls := 0
	client := spaceTestClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "DPoP owner-oauth" {
			t.Fatal("owner OAuth missing")
		}
		if r.Method == http.MethodPost {
			if r.URL.Path != "/xrpc/com.atproto.space.createRecord" {
				t.Fatal("write used mutable or public API")
			}
			var body map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if len(body) != 5 || string(body["space"]) != `"`+m.Space.URI()+`"` || string(body["repo"]) != `"`+m.Repo+`"` || string(body["record"]) != string(m.Record) {
				t.Fatalf("incorrect create-only payload: %s", body)
			}
			return response(200, `{"uri":"`+m.URI()+`","cid":"`+spaceTestCID+`"}`), nil
		}
		q := r.URL.Query()
		if r.URL.Path != "/xrpc/com.atproto.space.getRecord" || q.Get("space") != m.Space.URI() || q.Get("repo") != m.Repo || q.Get("collection") != m.Collection || q.Get("rkey") != m.RKey {
			t.Fatal("read escaped Space namespace")
		}
		return response(200, `{"uri":"`+m.URI()+`","cid":"`+spaceTestCID+`","value":`+string(m.Record)+`}`), nil
	})
	if _, err := client.Put(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	m.ExpectedCID = new(string)
	*m.ExpectedCID = spaceTestCID
	if _, err := client.Put(context.Background(), m); !errors.Is(err, ErrSpaceCASUnsupported) || calls != 2 {
		t.Fatalf("conditional replacement reached network: %v, calls=%d", err, calls)
	}
}

func TestSpaceErrorsDoNotFallBackToPublic(t *testing.T) {
	for _, test := range []struct {
		code string
		want error
	}{
		{"RecordAlreadyExists", ErrConflict},
		{"RecordNotFound", ErrNotFound},
		{"SpaceNotFound", nil},
		{"NotAuthorized", nil},
		{"InvalidRequest", nil},
	} {
		t.Run(test.code, func(t *testing.T) {
			calls := 0
			client := spaceTestClient(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path != "/xrpc/com.atproto.space.createRecord" {
					t.Fatal("unexpected fallback request")
				}
				return response(400, `{"error":"`+test.code+`"}`), nil
			})
			_, err := client.Put(context.Background(), spaceMutation())
			if err == nil || calls != 1 || test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("error mapping/fallback: %v calls=%d", err, calls)
			}
		})
	}
}

func TestSpaceRejectsUnboundResponse(t *testing.T) {
	m := spaceMutation()
	for _, uri := range []string{
		"at://" + m.Repo + "/" + m.Collection + "/" + m.RKey,
		(Space{Authority: m.Repo, Type: m.Space.Type, Key: "other"}).RecordURI(m.Repo, m.Collection, m.RKey),
		m.Space.RecordURI("did:plc:bob", m.Collection, m.RKey),
	} {
		client := spaceTestClient(t, func(*http.Request) (*http.Response, error) {
			return response(200, `{"uri":"`+uri+`","cid":"`+spaceTestCID+`","value":`+string(m.Record)+`}`), nil
		})
		if _, err := client.Get(context.Background(), m); !errors.Is(err, ErrInvalidResponse) {
			t.Fatal("unbound read receipt accepted", err)
		}
		if _, err := client.Put(context.Background(), m); !errors.Is(err, ErrInvalidResponse) {
			t.Fatal("unbound write receipt accepted", err)
		}
	}
}

func TestSpaceReadRequiresTypedValueAndDistinguishesMissingSpace(t *testing.T) {
	m := spaceMutation()
	for _, value := range []string{`null`, `[]`, `{"$type":"dev.other.record"}`, `{"name":"missing type"}`} {
		client := spaceTestClient(t, func(*http.Request) (*http.Response, error) {
			return response(200, `{"uri":"`+m.URI()+`","cid":"`+spaceTestCID+`","value":`+value+`}`), nil
		})
		if _, err := client.Get(context.Background(), m); !errors.Is(err, ErrInvalidResponse) {
			t.Fatalf("invalid typed value accepted: %s (%v)", value, err)
		}
	}
	client := spaceTestClient(t, func(*http.Request) (*http.Response, error) {
		return response(400, `{"error":"SpaceNotFound"}`), nil
	})
	if _, err := client.Get(context.Background(), m); !errors.Is(err, ErrNotFound) || !errors.Is(err, ErrSpaceNotFound) {
		t.Fatalf("missing Space lost its classification: %v", err)
	}
	if err := client.GetSpace(context.Background()); !errors.Is(err, ErrSpaceNotFound) {
		t.Fatalf("missing Space cannot be distinguished from unsupported API: %v", err)
	}
}

func TestSpaceEnsureCreationAndInterruptedRetry(t *testing.T) {
	m := spaceMutation()
	for _, interrupted := range []bool{false, true} {
		calls := 0
		client := spaceTestClient(t, func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				if r.URL.Path != "/xrpc/com.atproto.space.getSpace" {
					t.Fatal("existing policy was not checked first")
				}
				return response(400, `{"error":"SpaceNotFound"}`), nil
			}
			if calls == 2 {
				if r.URL.Path != "/xrpc/com.atproto.space.createSpace" || r.Method != http.MethodPost {
					t.Fatal("unexpected creation API")
				}
				var body map[string]any
				if json.NewDecoder(r.Body).Decode(&body) != nil || body["spaceType"] != m.Space.Type || body["skey"] != m.Space.Key {
					t.Fatal("creation namespace missing")
				}
				policy, ok := body["policy"].(map[string]any)
				if !ok || len(policy) != 1 || policy["$type"] != personalSpacePolicy {
					t.Fatal("creation did not request personal policy")
				}
				if interrupted {
					return response(400, `{"error":"SpaceAlreadyExists"}`), nil
				}
				return response(200, `{"space":"`+m.Space.URI()+`"}`), nil
			}
			return response(200, `{"space":"`+m.Space.URI()+`","policy":{"$type":"com.atproto.personalspace.policy"}}`), nil
		})
		if err := client.EnsureSpace(context.Background()); err != nil || calls != 3 {
			t.Fatalf("creation/retry did not verify policy: %v calls=%d", err, calls)
		}
	}
}

func TestSpaceEnsureRejectsPolicyChangeAndUnavailableHost(t *testing.T) {
	m := spaceMutation()
	for _, payload := range []string{
		`{"space":"` + m.Space.URI() + `","policy":{"$type":"com.atproto.memberspace.policy","publicRead":false}}`,
		`{"space":"` + m.Space.URI() + `","policy":{"$type":"com.atproto.managedspace.policy"}}`,
		`{"space":"` + m.Space.URI() + `","policy":{"$type":"com.atproto.personalspace.policy","publicRead":true}}`,
		`{"space":"at:space/did:plc:bob/dev.mycontextprotocol.projectSpace/project-one","policy":{"$type":"com.atproto.personalspace.policy"}}`,
	} {
		calls := 0
		client := spaceTestClient(t, func(*http.Request) (*http.Response, error) {
			calls++
			return response(200, payload), nil
		})
		if err := client.EnsureSpace(context.Background()); !errors.Is(err, ErrInvalidResponse) || calls != 1 {
			t.Fatalf("existing policy overwritten/adopted: %v calls=%d", err, calls)
		}
	}
	for _, code := range []string{"NotAuthorized", "UnsupportedPolicy", "MethodNotFound"} {
		calls := 0
		client := spaceTestClient(t, func(*http.Request) (*http.Response, error) {
			calls++
			return response(400, `{"error":"`+code+`"}`), nil
		})
		if err := client.EnsureSpace(context.Background()); err == nil || calls != 1 {
			t.Fatalf("host failure caused fallback: %v calls=%d", err, calls)
		}
	}
}

func TestSpaceImmutableDeletionStaysBoundToRetiredPayload(t *testing.T) {
	m := spaceMutation()
	m.ExpectedCID = new(string)
	*m.ExpectedCID = spaceTestCID
	calls := 0
	client := spaceTestClient(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method == http.MethodGet {
			if r.URL.Path != "/xrpc/com.atproto.space.getRecord" {
				t.Fatal("unexpected payload verification")
			}
			return response(200, `{"uri":"`+m.URI()+`","cid":"`+spaceTestCID+`","value":`+string(m.Record)+`}`), nil
		}
		var body map[string]string
		if r.URL.Path != "/xrpc/com.atproto.space.deleteRecord" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 4 || body["space"] != m.Space.URI() || body["repo"] != m.Repo || body["collection"] != m.Collection || body["rkey"] != m.RKey {
			t.Fatal("delete escaped namespace or claimed unsupported CAS")
		}
		return response(200, `{}`), nil
	})
	if err := client.DeleteImmutable(context.Background(), m); err != nil || calls != 2 {
		t.Fatalf("immutable deletion: %v calls=%d", err, calls)
	}
	for _, change := range []func(*Mutation){
		func(v *Mutation) { v.ExpectedCID = nil },
		func(v *Mutation) { bad := "invalid-cid"; v.ExpectedCID = &bad },
		func(v *Mutation) { v.Repo = "did:plc:bob" },
		func(v *Mutation) { v.Space = nil },
		func(v *Mutation) {
			v.Collection = "dev.mycontextprotocol.data.manifest"
			v.Record = json.RawMessage(`{"$type":"dev.mycontextprotocol.data.manifest"}`)
		},
	} {
		v := m
		change(&v)
		if err := client.DeleteImmutable(context.Background(), v); err == nil || calls != 2 {
			t.Fatal("unsafe deletion reached network", err)
		}
	}
}

func TestSpaceImmutableDeletionDetectsChangesAndRetriesMissingPayload(t *testing.T) {
	m := spaceMutation()
	m.ExpectedCID = new(string)
	*m.ExpectedCID = "bafyreiaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaab"
	for _, missing := range []bool{false, true} {
		calls := 0
		client := spaceTestClient(t, func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Path != "/xrpc/com.atproto.space.getRecord" {
				t.Fatal("changed or missing record was deleted")
			}
			if missing {
				return response(400, `{"error":"RecordNotFound"}`), nil
			}
			return response(200, `{"uri":"`+m.URI()+`","cid":"`+spaceTestCID+`","value":`+string(m.Record)+`}`), nil
		})
		err := client.DeleteImmutable(context.Background(), m)
		if calls != 1 || missing && err != nil || !missing && !errors.Is(err, ErrConflict) {
			t.Fatalf("deletion retry/change: missing=%t err=%v calls=%d", missing, err, calls)
		}
	}
}
