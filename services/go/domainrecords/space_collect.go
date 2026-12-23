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

type immutableSpaceDeleter interface {
	DeleteImmutable(context.Context, atproto.Mutation) error
}

// collectSpace deletes only generation-scoped payload records. Every valid
// successor derives its payload keys from its unique predecessor slot, so later
// generations cannot revive these keys. The immutable commit chain is retained.
func (e Engine) collectSpace(ctx context.Context, account, owner, project string, limit int) (CollectionReport, error) {
	report := CollectionReport{}
	if limit < 1 || limit > 100 {
		return report, errors.New("record collection limit must be between 1 and 100")
	}
	if err := e.owner(ctx, account, owner); err != nil {
		return report, err
	}
	deleter, ok := e.Records.(immutableSpaceDeleter)
	if !ok {
		return report, errors.New("private Space immutable deletion is required")
	}
	journal, ok := e.Publisher.Journal.(atproto.RetirableJournal)
	if !ok {
		return report, errors.New("retirable publication journal is required")
	}
	consent, current, err := e.state(ctx, account, project)
	if err != nil {
		return report, err
	}
	if !e.authorized(consent) {
		return report, ErrNotMigrated
	}
	state, err := e.DB.Execute(ctx, statement("SELECT hydrated FROM domain_canonical_projects WHERE project_id=? AND account_id=?", turso.Text(project), turso.Text(account)))
	if err != nil {
		return report, err
	}
	if len(state.Rows) != 1 || fmt.Sprint(state.Rows[0][0].Value) != "1" {
		return report, ErrHydrationRequired
	}
	pinned, pinErr := e.rootPin(ctx, owner, project)
	if pinErr != nil {
		return report, pinErr
	}
	_, actualRoot, rootErr := e.manifestRecord(ctx, owner, project, e.manifestKey(project, ""))
	if rootErr != nil {
		return report, rootErr
	}
	if pinned.CID == "" || actualRoot != pinned {
		return report, ErrInvalidCanonical
	}
	remote, ref, err := e.readManifest(ctx, owner, project)
	if err != nil {
		return report, err
	}
	if ref != current {
		return report, atproto.ErrConflict
	}
	e = e.forManifest(remote)
	rows, err := e.DB.Execute(ctx, statement(`SELECT x.collection,x.rkey,x.uri,x.cid,v.generation FROM domain_record_retirements x JOIN domain_record_versions v ON v.owner_did=x.owner_did AND v.collection=x.collection AND v.rkey=x.rkey WHERE x.owner_did=? AND x.project_id=? AND v.generation<>? AND x.uri LIKE ? AND NOT EXISTS(SELECT 1 FROM domain_publication_runs p WHERE p.project_id=x.project_id AND p.owner_did=x.owner_did AND p.completed=0) ORDER BY x.retired_at,x.rkey LIMIT ?`, turso.Text(owner), turso.Text(project), turso.Text(e.Generation), turso.Text(e.recordPrefix(owner)+"%"), turso.Integer(int64(limit+1))))
	if err != nil {
		return report, err
	}
	report.More = len(rows.Rows) > limit
	for _, row := range rows.Rows[:min(limit, len(rows.Rows))] {
		if len(row) != 5 {
			return report, errors.New("invalid private retirement row")
		}
		collection, key, uri, cid, generation := fmt.Sprint(row[0].Value), fmt.Sprint(row[1].Value), fmt.Sprint(row[2].Value), fmt.Sprint(row[3].Value), fmt.Sprint(row[4].Value)
		if collection == Namespace+"manifest" || uri != e.recordURI(owner, collection, key) || generation == "" || generation == e.Generation {
			return report, errors.New("invalid private retired record identity")
		}
		if collection != Namespace+"manifestShard" {
			if _, err = byCollection(collection); err != nil {
				return report, err
			}
		}
		mutation := e.mutation(owner, collection, key)
		record, readErr := e.Records.Get(ctx, mutation)
		if readErr != nil && !errors.Is(readErr, atproto.ErrNotFound) {
			return report, readErr
		}
		if readErr == nil {
			if record.URI != uri || record.CID != cid {
				return report, atproto.ErrConflict
			}
			retired := e
			retired.Generation = generation
			if err = retired.validatePayloadKey(project, collection, key, record.Value); err != nil {
				return report, err
			}
			mutation.Record = record.Value
		}
		if _, err = e.DB.Execute(ctx, statement("UPDATE domain_record_retirements SET deleting=1 WHERE owner_did=? AND collection=? AND rkey=? AND cid=?", turso.Text(owner), turso.Text(collection), turso.Text(key), turso.Text(cid))); err != nil {
			return report, err
		}
		if err = journal.Retire(ctx, owner, atproto.Reference{URI: uri, CID: cid}); err != nil {
			return report, err
		}
		if readErr == nil {
			mutation.ExpectedCID = &cid
			if err = deleter.DeleteImmutable(ctx, mutation); err != nil && !errors.Is(err, atproto.ErrNotFound) {
				return report, err
			}
		}
		if _, err = e.DB.Batch(ctx, []turso.Statement{
			statement("DELETE FROM domain_record_retirements WHERE owner_did=? AND collection=? AND rkey=? AND cid=?", turso.Text(owner), turso.Text(collection), turso.Text(key), turso.Text(cid)),
			statement("DELETE FROM domain_record_versions WHERE owner_did=? AND collection=? AND rkey=? AND cid=? AND generation<>?", turso.Text(owner), turso.Text(collection), turso.Text(key), turso.Text(cid), turso.Text(e.Generation)),
		}); err != nil {
			return report, err
		}
		report.Deleted++
	}
	return report, nil
}
func (e Engine) validatePayloadKey(project, collection, key string, raw json.RawMessage) error {
	if e.Space == nil || e.Generation == "" {
		return errors.New("private payload generation is required")
	}
	if collection == Namespace+"manifestShard" {
		var shard manifest
		if json.Unmarshal(raw, &shard) != nil || shard.Type != collection || shard.ProjectID != project || len(shard.Refs) > 100 || shard.Digest != refDigest(shard.Refs) {
			return ErrInvalidCanonical
		}
		canonical, _ := json.Marshal(shard)
		if e.shardKey(collection, canonical) != key {
			return errors.New("private shard does not belong to retired generation")
		}
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return ErrInvalidCanonical
	}
	entry, err := decodeEntity(project, fields)
	if err != nil {
		return err
	}
	item, err := e.encode(project, entry)
	if err != nil {
		return err
	}
	if item.Collection != collection || item.Key != key || !strings.HasPrefix(e.recordURI(e.Space.Authority, collection, key), e.spaceURI()+"/") {
		return errors.New("private payload does not belong to retired generation")
	}
	return nil
}
