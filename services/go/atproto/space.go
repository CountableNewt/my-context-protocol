package atproto

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/bluesky-social/indigo/atproto/syntax"
)

// Spaces protocol references (reviewed 2026-12-04, ATProto revision
// 25646b66e8589f8b39b9e03bb2bd03143132a44d):
// https://github.com/bluesky-social/proposals/blob/9624615ac48b9c77ee1a37967e3dc8c13865dfc9/0016-permissioned-data/README.md
// https://github.com/bluesky-social/atproto/tree/25646b66e8589f8b39b9e03bb2bd03143132a44d/lexicons/com/atproto/space
// Owner OAuth read_self is sufficient for owner reads. The space-credential MAC
// exchange is for cross-repository sync and is deliberately not implemented here.

const personalSpacePolicy = "com.atproto.personalspace.policy"

var ErrSpaceCASUnsupported = errors.New("Spaces does not support conditional record replacement")
var ErrSpaceNotFound = errors.New("private Space does not exist")

// Space is the complete private repository namespace. Its authority and author
// must both be the authenticated owner for this application's personal spaces.
type Space struct {
	Authority string `json:"authority"`
	Type      string `json:"type"`
	Key       string `json:"key"`
}

func (s Space) Validate() error {
	if _, err := syntax.ParseDID(s.Authority); err != nil {
		return errors.New("invalid Space authority")
	}
	if _, err := syntax.ParseNSID(s.Type); err != nil {
		return errors.New("invalid Space type")
	}
	if _, err := syntax.ParseRecordKey(s.Key); err != nil {
		return errors.New("invalid Space key")
	}
	return nil
}

func (s Space) URI() string { return "at:space/" + s.Authority + "/" + s.Type + "/" + s.Key }

func (s Space) RecordURI(repo, collection, key string) string {
	return s.URI() + "/" + repo + "/" + collection + "/" + key
}

// SpaceClient only writes immutable records. It never translates a conditional
// public write into an unconditional private replacement, or falls back to the
// public repository when a host does not support Spaces.
type SpaceClient struct {
	client *Client
	owner  string
	space  Space
}

func NewSpaceClient(client *Client, owner string, space Space) (*SpaceClient, error) {
	if client == nil || space.Validate() != nil || owner != space.Authority {
		return nil, errors.New("owner-bound client and personal Space are required")
	}
	return &SpaceClient{client: client, owner: owner, space: space}, nil
}

func (c *SpaceClient) validate(m Mutation) error {
	if err := m.Validate(); err != nil {
		return err
	}
	if m.Repo != c.owner || m.Space == nil || *m.Space != c.space {
		return errors.New("record does not belong to the bound owner and Space")
	}
	return nil
}

func (c *SpaceClient) Get(ctx context.Context, m Mutation) (Record, error) {
	if err := c.validate(m); err != nil {
		return Record{}, err
	}
	query := url.Values{"space": {c.space.URI()}, "repo": {c.owner}, "collection": {m.Collection}, "rkey": {m.RKey}}
	var record Record
	if err := c.client.request(ctx, http.MethodGet, "com.atproto.space.getRecord", c.owner, query, nil, &record); err != nil {
		if spaceError(err, "SpaceNotFound") {
			return Record{}, errors.Join(ErrNotFound, ErrSpaceNotFound, err)
		}
		return Record{}, err
	}
	if record.URI != m.URI() || !validCID(record.CID) {
		return Record{}, fmt.Errorf("%w: invalid Space record reference", ErrInvalidResponse)
	}
	value := m
	value.Record = record.Value
	if err := value.Validate(); err != nil {
		return Record{}, fmt.Errorf("%w: invalid Space record value", ErrInvalidResponse)
	}
	return record, nil
}

func (c *SpaceClient) Put(ctx context.Context, m Mutation) (Reference, error) {
	if err := c.validate(m); err != nil {
		return Reference{}, err
	}
	if m.ExpectedCID != nil {
		return Reference{}, ErrSpaceCASUnsupported
	}
	body := struct {
		Space      string          `json:"space"`
		Repo       string          `json:"repo"`
		Collection string          `json:"collection"`
		RKey       string          `json:"rkey"`
		Record     json.RawMessage `json:"record"`
	}{c.space.URI(), c.owner, m.Collection, m.RKey, m.Record}
	var ref Reference
	if err := c.client.request(ctx, http.MethodPost, "com.atproto.space.createRecord", c.owner, nil, body, &ref); err != nil {
		if spaceError(err, "RecordAlreadyExists") {
			return Reference{}, ErrConflict
		}
		return Reference{}, err
	}
	if ref.URI != m.URI() || !validCID(ref.CID) {
		return Reference{}, fmt.Errorf("%w: invalid Space write reference", ErrInvalidResponse)
	}
	return ref, nil
}

// DeleteImmutable removes a payload which the caller has proved unreachable and
// unique to a retired manifest generation. The preliminary CID check detects an
// already changed record; it is NOT server-side compare-and-swap. Callers must
// never use this for a mutable/reusable key. Manifest successor slots are never
// deleted, since they are the create-only concurrency boundary.
func (c *SpaceClient) DeleteImmutable(ctx context.Context, m Mutation) error {
	if err := c.validate(m); err != nil {
		return err
	}
	if m.ExpectedCID == nil {
		return errors.New("immutable Space deletion requires an expected CID")
	}
	if m.Collection == "dev.mycontextprotocol.data.manifest" {
		return errors.New("Space manifest successor slots must not be deleted")
	}
	record, err := c.Get(ctx, m)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if record.CID != *m.ExpectedCID {
		return ErrConflict
	}
	body := struct {
		Space      string `json:"space"`
		Repo       string `json:"repo"`
		Collection string `json:"collection"`
		RKey       string `json:"rkey"`
	}{c.space.URI(), c.owner, m.Collection, m.RKey}
	var result map[string]json.RawMessage
	return c.client.request(ctx, http.MethodPost, "com.atproto.space.deleteRecord", c.owner, nil, body, &result)
}

// GetSpace verifies the actual remote policy. An existing memberspace or managed
// space is never silently adopted even if it currently appears access-restricted.
func (c *SpaceClient) GetSpace(ctx context.Context) error {
	var result struct {
		Space  string                     `json:"space"`
		Policy map[string]json.RawMessage `json:"policy"`
	}
	if err := c.client.request(ctx, http.MethodGet, "com.atproto.space.getSpace", c.owner, url.Values{"space": {c.space.URI()}}, nil, &result); err != nil {
		if spaceError(err, "SpaceNotFound") {
			return errors.Join(ErrSpaceNotFound, err)
		}
		return err
	}
	var kind string
	if result.Space != c.space.URI() || len(result.Policy) != 1 || json.Unmarshal(result.Policy["$type"], &kind) != nil || kind != personalSpacePolicy {
		return fmt.Errorf("%w: Space must retain its personal policy", ErrInvalidResponse)
	}
	return nil
}

func (c *SpaceClient) CreateSpace(ctx context.Context) error {
	body := struct {
		Type   string            `json:"spaceType"`
		Key    string            `json:"skey"`
		Policy map[string]string `json:"policy"`
	}{c.space.Type, c.space.Key, map[string]string{"$type": personalSpacePolicy}}
	var result struct {
		Space string `json:"space"`
	}
	if err := c.client.request(ctx, http.MethodPost, "com.atproto.space.createSpace", c.owner, nil, body, &result); err != nil {
		return err
	}
	if result.Space != c.space.URI() {
		return fmt.Errorf("%w: invalid created Space", ErrInvalidResponse)
	}
	return c.GetSpace(ctx)
}

// EnsureSpace is retry-safe after interrupted creation, but unsupported hosts and
// authorization failures remain errors. Call it only after migration consent;
// read-only operations use GetSpace instead and never create missing spaces.
func (c *SpaceClient) EnsureSpace(ctx context.Context) error {
	err := c.GetSpace(ctx)
	if err == nil || !errors.Is(err, ErrSpaceNotFound) {
		return err
	}
	if err = c.CreateSpace(ctx); spaceError(err, "SpaceAlreadyExists") {
		return c.GetSpace(ctx)
	}
	return err
}

func spaceError(err error, code string) bool {
	var failure *XRPCError
	return errors.As(err, &failure) && failure.Code == code
}
