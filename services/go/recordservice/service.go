// Package recordservice connects user-owned canonical records to hosted services.
package recordservice

import (
	"context"
	"errors"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/atidentity"
	"github.com/CountableNewt/my-context-protocol/services/go/atproto"
	"github.com/CountableNewt/my-context-protocol/services/go/domainrecords"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
	"github.com/bluesky-social/indigo/atproto/auth/oauth"
)

type Database interface{ ataccount.FullDatabase }
type Service struct {
	DB        Database
	Accounts  *ataccount.Manager
	Hydrate   func(context.Context, string, string) error
	WorkLimit int
	// reconcile replaces Reconcile in tests that simulate owner PDS failures.
	reconcile func(context.Context, string, string) error
}

const ProjectSpaceType = "dev.mycontextprotocol.space.project"

func ProjectSpace(owner, project string) atproto.Space {
	return atproto.Space{Authority: owner, Type: ProjectSpaceType, Key: atproto.StableKey(ProjectSpaceType, project)}
}

func (s *Service) WithEngine(ctx context.Context, account, project string, apply func(context.Context, string, *domainrecords.Engine) error) error {
	if s == nil || s.Accounts == nil || s.DB == nil {
		return errors.New("canonical record service is not configured")
	}
	linked, err := s.Accounts.Identities.ATProtoIdentity(ctx, account)
	if err != nil {
		return err
	}
	if linked == nil || linked.AccountID != account {
		return ataccount.ErrReconnect
	}
	owned, err := s.DB.Execute(ctx, turso.Statement{SQL: "SELECT id FROM projects WHERE id=? AND account_id=?", Args: []turso.Value{turso.Text(project), turso.Text(account)}, WantRows: true})
	if err != nil {
		return err
	}
	if project == "" || owned == nil || len(owned.Rows) != 1 {
		return errors.New("project is not owned by account")
	}
	space := ProjectSpace(linked.DID, project)
	return s.Accounts.WithSession(ctx, account, func(ctx context.Context, session *oauth.ClientSession) error {
		client, err := atidentity.SessionRecords(session)
		if err != nil {
			return err
		}
		records, err := atproto.NewSpaceClient(client, linked.DID, space)
		if err != nil {
			return err
		}
		// Inspection never creates a Space. Every hosted operation verifies the
		// private policy before reading, and writes create it only after consent.
		if err := records.GetSpace(ctx); err != nil && !errors.Is(err, atproto.ErrSpaceNotFound) {
			return err
		}
		engine := &domainrecords.Engine{Space: &space, DB: s.DB, Publisher: atproto.Publisher{Records: records, Journal: atproto.SQLJournal{DB: s.DB}}, Records: records, Hydrate: s.Hydrate, WorkLimit: s.WorkLimit}
		engine.BeforePublish = func(ctx context.Context, _ domainrecords.Review) error { return records.EnsureSpace(ctx) }
		return apply(ctx, linked.DID, engine)
	})
}

func (s *Service) IsCanonical(ctx context.Context, account, project string) (bool, error) {
	r, err := s.DB.Execute(ctx, turso.Statement{SQL: `SELECT owner_did,space_uri FROM domain_canonical_projects WHERE project_id=? AND account_id=? AND private_consent=1`, Args: []turso.Value{turso.Text(project), turso.Text(account)}, WantRows: true})
	if err != nil {
		return false, err
	}
	if r == nil || len(r.Rows) == 0 {
		return false, nil
	}
	if len(r.Rows) != 1 || len(r.Rows[0]) != 2 {
		return false, errors.New("invalid private Space receipt")
	}
	return cell(r.Rows[0][1]) == ProjectSpace(cell(r.Rows[0][0]), project).URI(), nil
}

func (s *Service) Reconcile(ctx context.Context, account, project string) error {
	if err := s.resumeNative(ctx, account, project); err != nil {
		return err
	}
	return s.WithEngine(ctx, account, project, func(ctx context.Context, owner string, e *domainrecords.Engine) error {
		return e.Reconcile(ctx, account, owner, project)
	})
}

func (s *Service) Update(ctx context.Context, account, project string, changes []domainrecords.Change) error {
	return s.WithEngine(ctx, account, project, func(ctx context.Context, owner string, e *domainrecords.Engine) error {
		_, err := e.Update(ctx, account, owner, project, changes)
		return err
	})
}
