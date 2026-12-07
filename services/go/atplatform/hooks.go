package atplatform

import (
	"context"
	"errors"
	"strings"

	"github.com/CountableNewt/my-context-protocol/services/go/providerhub"
	"github.com/CountableNewt/my-context-protocol/services/go/security"
	"github.com/CountableNewt/my-context-protocol/services/go/syncservice"
	"github.com/CountableNewt/my-context-protocol/services/go/tangledhooks"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

// Hooks keeps signing secrets and delivery receipts in private operational
// storage. Repository identity still comes from the authenticated canonical scope.
func (p *Platform) Hooks(hub *providerhub.Hub, cipher *security.TokenCipher, token, origin string, run func(context.Context, string, string) (syncservice.Job, error)) (*tangledhooks.Service, error) {
	return tangledhooks.New(tangledhooks.Config{
		DB: p.Raw, Provisioner: p.Tangled, WebhookOrigin: origin, Encrypt: cipher.Encrypt, Decrypt: cipher.Decrypt,
		InternalToken: token, ScopeProject: p.ScopeProject, Run: run, Lock: hub.LockRepository,
		ResolveBinding: func(ctx context.Context, connection string) (tangledhooks.Binding, error) {
			b, err := hub.ResolveTangledConnection(ctx, connection)
			if err != nil {
				return tangledhooks.Binding{}, err
			}
			r, err := p.DB.Execute(ctx, turso.Statement{SQL: "SELECT repo_owner,repo_name FROM repo_connections WHERE id=? AND provider='tangled'", Args: []turso.Value{turso.Text(connection)}, WantRows: true})
			if err != nil {
				return tangledhooks.Binding{}, err
			}
			if r == nil || len(r.Rows) != 1 || len(r.Rows[0]) != 2 {
				return tangledhooks.Binding{}, errors.New("Tangled connection is unavailable")
			}
			owner, ok := r.Rows[0][0].Value.(string)
			name, named := r.Rows[0][1].Value.(string)
			if !ok || !named || owner != b.OwnerDID || name == "" {
				return tangledhooks.Binding{}, errors.New("Tangled connection identity changed")
			}
			return tangledhooks.Binding{RepositoryDID: b.RepositoryDID, ActorDID: b.ActorDID, Branch: b.Branch, FullName: owner + "/" + strings.ToLower(name)}, nil
		},
	})
}
