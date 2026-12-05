package domainrecords

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/CountableNewt/my-context-protocol/services/go/atproto"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

// SpaceMigrationSQL is explicit and additive. Legacy public receipts remain
// distinguishable and never authorize writes to the private destination.
const SpaceMigrationSQL = `
ALTER TABLE domain_canonical_projects ADD COLUMN private_consent INTEGER NOT NULL DEFAULT 0 CHECK(private_consent IN(0,1));
ALTER TABLE domain_canonical_projects ADD COLUMN space_uri TEXT;
CREATE TABLE domain_space_heads(project_id TEXT NOT NULL,space_uri TEXT NOT NULL,owner_did TEXT NOT NULL,manifest_uri TEXT NOT NULL,manifest_cid TEXT NOT NULL,purpose TEXT NOT NULL DEFAULT 'read',PRIMARY KEY(project_id,space_uri,owner_did,purpose));
`

func (e Engine) spaceURI() string {
	if e.Space == nil {
		return ""
	}
	return e.Space.URI()
}
func (e Engine) authorized(c Consent) bool {
	if e.Space == nil {
		return c.Public && !c.Private
	}
	return c.Private && !c.Public && c.SpaceURI == e.spaceURI()
}
func (e Engine) recordPrefix(owner string) string {
	if e.Space != nil {
		return e.Space.URI() + "/" + owner + "/"
	}
	return "at://" + owner + "/"
}
func (e Engine) recordURI(owner, collection, key string) string {
	return e.recordPrefix(owner) + collection + "/" + key
}
func (e Engine) mutation(owner, collection, key string) atproto.Mutation {
	m := placeholder(owner, collection, key)
	m.Space = e.Space
	return m
}
func (e Engine) recordMutation(owner, collection, key string, raw json.RawMessage) atproto.Mutation {
	m := e.mutation(owner, collection, key)
	m.Record = raw
	return m
}
func (e Engine) encode(project string, entry Entry) (encodedEntity, error) {
	item, err := encode(project, entry)
	if err == nil && e.Space != nil {
		item.Key = atproto.StableKey(item.Collection, e.spaceURI()+"\x00"+e.Generation+"\x00"+item.Key)
	}
	return item, err
}
func (e Engine) shardKey(kind string, raw []byte) string {
	identity := digest(raw)
	if e.Space != nil {
		identity = e.spaceURI() + "\x00" + e.Generation + "\x00" + identity
	}
	return atproto.StableKey(kind, identity)
}
func (e Engine) manifestKey(project, priorCID string) string {
	if e.Space == nil {
		return atproto.StableKey(Namespace+"manifest", project)
	}
	return atproto.StableKey(Namespace+"manifest", e.spaceURI()+"\x00"+project+"\x00"+priorCID)
}
func (e Engine) manifestMutation(review Review, p progress) atproto.Mutation {
	value := manifest{Type: Namespace + "manifest", ProjectID: review.ProjectID, Digest: review.Digest, Refs: p.Shards}
	if e.Space != nil {
		value.RunID = p.RunID
		if p.Prior.CID != "" {
			prior := p.Prior
			value.Previous = &prior
		}
	}
	raw, _ := json.Marshal(value)
	m := e.recordMutation(review.OwnerDID, value.Type, e.manifestKey(review.ProjectID, p.Prior.CID), raw)
	// Space manifests are create-only successor slots. Competing writers to the
	// same predecessor race on one immutable key, rather than an unsafe update.
	if e.Space == nil && p.Prior.CID != "" {
		m.ExpectedCID = &p.Prior.CID
	}
	return m
}
func (e Engine) manifestRecord(ctx context.Context, owner, project, key string) (manifest, atproto.Reference, error) {
	m := e.mutation(owner, Namespace+"manifest", key)
	record, err := e.Records.Get(ctx, m)
	if err != nil {
		return manifest{}, atproto.Reference{}, err
	}
	var value manifest
	if record.URI != m.URI() || record.CID == "" || json.Unmarshal(record.Value, &value) != nil || value.Type != m.Collection || value.ProjectID != project || value.Digest == "" || len(value.Refs) > 1000 || value.RunID == "" {
		return manifest{}, atproto.Reference{}, fmt.Errorf("%w: invalid private project manifest", ErrInvalidCanonical)
	}
	priorCID := ""
	if value.Previous != nil {
		if value.Previous.CID == "" || !strings.HasPrefix(value.Previous.URI, e.recordPrefix(owner)+Namespace+"manifest/") {
			return manifest{}, atproto.Reference{}, ErrInvalidCanonical
		}
		priorCID = value.Previous.CID
	}
	if key != e.manifestKey(project, priorCID) {
		return manifest{}, atproto.Reference{}, fmt.Errorf("%w: invalid private successor slot", ErrInvalidCanonical)
	}
	return value, record.Reference, nil
}
func (e Engine) readSpaceManifest(ctx context.Context, owner, project string) (manifest, atproto.Reference, error) {
	if err := e.Space.Validate(); err != nil {
		return manifest{}, atproto.Reference{}, err
	}
	if e.Space.Authority != owner {
		return manifest{}, atproto.Reference{}, errors.New("private Space authority must match linked owner")
	}
	key := e.manifestKey(project, "")
	purpose := "read"
	if e.AncestorAudit {
		purpose = "audit"
	}
	pinned, err := e.rootPin(ctx, owner, project)
	if err != nil {
		return manifest{}, atproto.Reference{}, err
	}
	root := pinned
	// Only receipts from this exact private destination can accelerate traversal.
	rows, err := e.DB.Execute(ctx, statement(`SELECT manifest_uri,manifest_cid FROM domain_space_heads WHERE project_id=? AND space_uri=? AND owner_did=? AND purpose=? UNION ALL SELECT manifest_uri,manifest_cid FROM domain_canonical_projects WHERE project_id=? AND owner_did=? AND private_consent=1 AND space_uri=? AND ?=0 LIMIT 1`, turso.Text(project), turso.Text(e.spaceURI()), turso.Text(owner), turso.Text(purpose), turso.Text(project), turso.Text(owner), turso.Text(e.spaceURI()), turso.Integer(boolFlag(e.AncestorAudit || e.ReadOnly))))
	if err != nil {
		return manifest{}, atproto.Reference{}, err
	}
	var trusted *atproto.Reference
	if len(rows.Rows) > 0 && !e.ReadOnly {
		if len(rows.Rows[0]) != 2 {
			return manifest{}, atproto.Reference{}, ErrInvalidCanonical
		}
		ref := atproto.Reference{URI: fmt.Sprint(rows.Rows[0][0].Value), CID: fmt.Sprint(rows.Rows[0][1].Value)}
		prefix := e.recordPrefix(owner) + Namespace + "manifest/"
		if !strings.HasPrefix(ref.URI, prefix) || strings.Contains(strings.TrimPrefix(ref.URI, prefix), "/") {
			return manifest{}, atproto.Reference{}, ErrInvalidCanonical
		}
		key = strings.TrimPrefix(ref.URI, prefix)
		trusted = &ref
	}
	if root.CID == "" && key != e.manifestKey(project, "") {
		_, candidate, rootErr := e.manifestRecord(ctx, owner, project, e.manifestKey(project, ""))
		if rootErr != nil {
			return manifest{}, atproto.Reference{}, rootErr
		}
		root = candidate
		old, loadErr := e.DB.Execute(ctx, statement("SELECT manifest_uri,manifest_cid FROM domain_space_heads WHERE project_id=? AND space_uri=? AND owner_did=? AND purpose=?", turso.Text(project), turso.Text(e.spaceURI()), turso.Text(owner), turso.Text("candidate-"+purpose)))
		if loadErr != nil {
			return manifest{}, atproto.Reference{}, loadErr
		}
		if len(old.Rows) != 1 || len(old.Rows[0]) != 2 || fmt.Sprint(old.Rows[0][0].Value) != root.URI || fmt.Sprint(old.Rows[0][1].Value) != root.CID {
			return manifest{}, atproto.Reference{}, fmt.Errorf("%w: private root changed during traversal", ErrInvalidCanonical)
		}
	}
	value, ref, err := e.manifestRecord(ctx, owner, project, key)
	if err != nil {
		if trusted != nil && errors.Is(err, atproto.ErrSpaceNotFound) {
			return manifest{}, atproto.Reference{}, atproto.ErrSpaceNotFound
		}
		return manifest{}, atproto.Reference{}, err
	}
	if key == e.manifestKey(project, "") {
		if pinned.CID != "" && ref != pinned {
			return manifest{}, atproto.Reference{}, fmt.Errorf("%w: private root was replaced", ErrInvalidCanonical)
		}
		root = ref
	}
	if trusted != nil && ref != *trusted {
		return manifest{}, atproto.Reference{}, atproto.ErrConflict
	}
	limit := e.WorkLimit
	if limit <= 0 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}
	if e.ReadOnly {
		limit = MaxEntries
	}
	visited := map[string]bool{ref.URI + "\x00" + ref.CID: true}
	for step := 0; step < limit; step++ {
		if err := ctx.Err(); err != nil {
			return manifest{}, atproto.Reference{}, err
		}
		next, nextRef, readErr := e.manifestRecord(ctx, owner, project, e.manifestKey(project, ref.CID))
		if errors.Is(readErr, atproto.ErrSpaceNotFound) {
			return manifest{}, atproto.Reference{}, atproto.ErrSpaceNotFound
		}
		if errors.Is(readErr, atproto.ErrNotFound) {
			if e.AncestorAudit && !e.ReadOnly {
				_, err = e.DB.Execute(ctx, statement("DELETE FROM domain_space_heads WHERE project_id=? AND space_uri=? AND owner_did=? AND purpose='audit'", turso.Text(project), turso.Text(e.spaceURI()), turso.Text(owner)))
				if err != nil {
					return manifest{}, atproto.Reference{}, err
				}
			}
			value.rootReference = root
			return value, ref, nil
		}
		if readErr != nil {
			return manifest{}, atproto.Reference{}, readErr
		}
		if next.Previous == nil || *next.Previous != ref {
			return manifest{}, atproto.Reference{}, fmt.Errorf("%w: successor predecessor mismatch", ErrInvalidCanonical)
		}
		identity := nextRef.URI + "\x00" + nextRef.CID
		if visited[identity] {
			return manifest{}, atproto.Reference{}, fmt.Errorf("%w: cyclic private commit chain", ErrInvalidCanonical)
		}
		visited[identity] = true
		value, ref = next, nextRef
	}
	if !e.ReadOnly {
		_, err = e.DB.Batch(ctx, []turso.Statement{
			statement(`INSERT INTO domain_space_heads(project_id,space_uri,owner_did,manifest_uri,manifest_cid,purpose) VALUES(?,?,?,?,?,?) ON CONFLICT(project_id,space_uri,owner_did,purpose) DO UPDATE SET manifest_uri=excluded.manifest_uri,manifest_cid=excluded.manifest_cid`, turso.Text(project), turso.Text(e.spaceURI()), turso.Text(owner), turso.Text(ref.URI), turso.Text(ref.CID), turso.Text(purpose)),
			statement(`INSERT INTO domain_space_heads(project_id,space_uri,owner_did,manifest_uri,manifest_cid,purpose) VALUES(?,?,?,?,?,?) ON CONFLICT(project_id,space_uri,owner_did,purpose) DO NOTHING`, turso.Text(project), turso.Text(e.spaceURI()), turso.Text(owner), turso.Text(root.URI), turso.Text(root.CID), turso.Text("candidate-"+purpose)),
		})
		if err != nil {
			return manifest{}, atproto.Reference{}, err
		}
	}
	return manifest{}, atproto.Reference{}, &PendingError{Digest: value.Digest}
}

func (e Engine) spaceState(ctx context.Context, account, project string) (Consent, atproto.Reference, error) {
	rows, err := e.DB.Execute(ctx, statement("SELECT review_digest,private_consent,telemetry_consent,manifest_uri,manifest_cid,space_uri FROM domain_canonical_projects WHERE project_id=? AND account_id=?", turso.Text(project), turso.Text(account)))
	if err != nil {
		return Consent{}, atproto.Reference{}, err
	}
	if len(rows.Rows) == 0 {
		return Consent{}, atproto.Reference{}, nil
	}
	row := rows.Rows[0]
	if len(row) != 6 {
		return Consent{}, atproto.Reference{}, errors.New("invalid private canonical project state")
	}
	if fmt.Sprint(row[1].Value) != "1" || fmt.Sprint(row[5].Value) != e.spaceURI() {
		return Consent{}, atproto.Reference{}, nil
	}
	return Consent{ReviewDigest: fmt.Sprint(row[0].Value), Private: true, SpaceURI: e.spaceURI(), Telemetry: fmt.Sprint(row[2].Value) == "1"}, atproto.Reference{URI: fmt.Sprint(row[3].Value), CID: fmt.Sprint(row[4].Value)}, nil
}

func boolFlag(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
func (e Engine) forManifest(m manifest) Engine {
	if e.Space != nil {
		prior := ""
		if m.Previous != nil {
			prior = m.Previous.CID
		}
		e.Generation = e.manifestKey(m.ProjectID, prior)
		e.PublicationRunID = m.RunID
		e.rootReference = m.rootReference
	}
	return e
}
func (e Engine) versionGeneration(review Review) string {
	if e.Space != nil {
		return e.Generation
	}
	return review.Digest
}

func (e Engine) rootPin(ctx context.Context, owner, project string) (atproto.Reference, error) {
	rows, err := e.DB.Execute(ctx, statement("SELECT manifest_uri,manifest_cid FROM domain_space_heads WHERE project_id=? AND space_uri=? AND owner_did=? AND purpose='root'", turso.Text(project), turso.Text(e.spaceURI()), turso.Text(owner)))
	if err != nil {
		return atproto.Reference{}, err
	}
	if len(rows.Rows) == 0 {
		return atproto.Reference{}, nil
	}
	row := rows.Rows[0]
	if len(row) != 2 {
		return atproto.Reference{}, ErrInvalidCanonical
	}
	ref := atproto.Reference{URI: fmt.Sprint(row[0].Value), CID: fmt.Sprint(row[1].Value)}
	if ref.URI != e.recordURI(owner, Namespace+"manifest", e.manifestKey(project, "")) || ref.CID == "" {
		return atproto.Reference{}, ErrInvalidCanonical
	}
	return ref, nil
}
func (e Engine) rootPinStatements(review Review, ref atproto.Reference, token string) ([]turso.Statement, error) {
	root := e.rootReference
	rootURI := e.recordURI(review.OwnerDID, Namespace+"manifest", e.manifestKey(review.ProjectID, ""))
	if ref.URI == rootURI {
		root = ref
	}
	if root.URI != rootURI || root.CID == "" {
		return nil, errors.New("verified private root reference is required")
	}
	return []turso.Statement{
		statement("INSERT INTO domain_space_heads(project_id,space_uri,owner_did,manifest_uri,manifest_cid,purpose) VALUES(?,?,?,?,?,'root') ON CONFLICT(project_id,space_uri,owner_did,purpose) DO NOTHING", turso.Text(review.ProjectID), turso.Text(e.spaceURI()), turso.Text(review.OwnerDID), turso.Text(root.URI), turso.Text(root.CID)),
		statement("INSERT INTO domain_projection_guards(token,valid) SELECT ?,CASE WHEN EXISTS(SELECT 1 FROM domain_space_heads WHERE project_id=? AND space_uri=? AND owner_did=? AND purpose='root' AND manifest_uri=? AND manifest_cid=?) THEN 1 ELSE 0 END", turso.Text(token+":space-root"), turso.Text(review.ProjectID), turso.Text(e.spaceURI()), turso.Text(review.OwnerDID), turso.Text(root.URI), turso.Text(root.CID)),
		statement("INSERT INTO domain_space_heads(project_id,space_uri,owner_did,manifest_uri,manifest_cid,purpose) VALUES(?,?,?,?,?,'read') ON CONFLICT(project_id,space_uri,owner_did,purpose) DO UPDATE SET manifest_uri=excluded.manifest_uri,manifest_cid=excluded.manifest_cid", turso.Text(review.ProjectID), turso.Text(e.spaceURI()), turso.Text(review.OwnerDID), turso.Text(ref.URI), turso.Text(ref.CID)),
	}, nil
}
