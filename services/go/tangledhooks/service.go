// Package tangledhooks stores private, authenticated push receipts for durable
// dispatch. It never acknowledges or starts detached background work.
package tangledhooks

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/identity"
	"github.com/CountableNewt/my-context-protocol/services/go/security"
	"github.com/CountableNewt/my-context-protocol/services/go/syncservice"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
	"github.com/bluesky-social/indigo/atproto/syntax"
)

const MigrationSQL = `
CREATE TABLE tangled_webhooks(id TEXT PRIMARY KEY,project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,connection_id TEXT NOT NULL REFERENCES repo_connections(id) ON DELETE CASCADE,repository_did TEXT NOT NULL,actor_did TEXT NOT NULL,branch TEXT NOT NULL,full_name TEXT NOT NULL DEFAULT '',secret_encrypted TEXT NOT NULL,enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),created_at INTEGER NOT NULL);
CREATE UNIQUE INDEX tangled_webhooks_active_project ON tangled_webhooks(project_id) WHERE enabled=1;
CREATE TABLE tangled_webhook_events(id TEXT PRIMARY KEY,hook_id TEXT NOT NULL REFERENCES tangled_webhooks(id) ON DELETE CASCADE,revision TEXT NOT NULL,status TEXT NOT NULL CHECK(status IN ('queued','publishing','ready','failed','ignored')),job_id TEXT,release_id TEXT,created_at INTEGER NOT NULL,updated_at INTEGER NOT NULL);
CREATE INDEX tangled_webhook_events_hook ON tangled_webhook_events(hook_id,created_at);
`

type Database interface {
	Execute(context.Context, turso.Statement) (*turso.Result, error)
	Batch(context.Context, []turso.Statement) ([]turso.Result, error)
}

// FullName, when supplied, must come from authenticated repository resolution,
// never from a webhook payload or caller input.
type Binding struct{ RepositoryDID, ActorDID, Branch, FullName string }
type Config struct {
	Provisioner    WebhookProvisioner
	WebhookOrigin  string
	DB             Database
	Encrypt        func(string) (string, error)
	Decrypt        func(string) (string, error)
	InternalToken  string
	ScopeProject   func(context.Context, string) (context.Context, error)
	ResolveBinding func(context.Context, string) (Binding, error)
	// Lock shares the provider operation lease used by repository rebinding.
	// Its release function must use a bounded cleanup context.
	Lock func(context.Context, string) (func(), error)
	Run  func(context.Context, string, string) (syncservice.Job, error)
	Now  func() time.Time
}
type Service struct{ cfg Config }
type Status struct {
	RegistrationState string       `json:"registration_state"`
	RegistrationError string       `json:"registration_error,omitempty"`
	RemoteHookID      string       `json:"remote_hook_id,omitempty"`
	SpindleDID        string       `json:"spindle_did,omitempty"`
	HookID            string       `json:"hook_id,omitempty"`
	ProjectID         string       `json:"project_id"`
	ConnectionID      string       `json:"connection_id,omitempty"`
	RepositoryDID     string       `json:"repository_did,omitempty"`
	FullName          string       `json:"repository_full_name,omitempty"`
	ActorDID          string       `json:"actor_did,omitempty"`
	Branch            string       `json:"branch,omitempty"`
	Enabled           bool         `json:"enabled"`
	LatestEvent       *EventStatus `json:"latest_event,omitempty"`
}
type EventStatus struct {
	EventID   string `json:"event_id"`
	Revision  string `json:"revision"`
	Status    string `json:"status"`
	JobID     string `json:"job_id,omitempty"`
	ReleaseID string `json:"release_id,omitempty"`
	UpdatedAt string `json:"updated_at"`
}
type SetupResult struct {
	Status
	Secret string `json:"secret,omitempty"`
}
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string                 { return e.Message }
func (e *Error) HTTPStatus() int               { return e.Status }
func problem(status int, message string) error { return &Error{status, message} }

func New(cfg Config) (*Service, error) {
	if cfg.DB == nil || cfg.Encrypt == nil || cfg.Decrypt == nil || cfg.ScopeProject == nil || cfg.ResolveBinding == nil || cfg.Run == nil {
		return nil, errors.New("Tangled webhook dependencies are required")
	}
	return &Service{cfg: cfg}, nil
}
func (s *Service) now() time.Time {
	if s.cfg.Now != nil {
		return s.cfg.Now()
	}
	return time.Now().UTC()
}
func (s *Service) lock(ctx context.Context, project string) (func(), error) {
	if s.cfg.Lock == nil {
		return func() {}, nil
	}
	unlock, err := s.cfg.Lock(ctx, project)
	if err != nil {
		return nil, err
	}
	if unlock == nil {
		return nil, errors.New("Repository operation lease was not confirmed")
	}
	return unlock, nil
}
func stmt(sql string, args ...turso.Value) turso.Statement {
	return turso.Statement{SQL: sql, Args: args, WantRows: true}
}
func scalar(row []turso.Value, i int) string {
	if i >= len(row) || row[i].Type == "null" {
		return ""
	}
	return fmt.Sprint(row[i].Value)
}
func (s *Service) query(ctx context.Context, sql string, args ...turso.Value) ([][]turso.Value, error) {
	r, err := s.cfg.DB.Execute(ctx, stmt(sql, args...))
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errors.New("invalid webhook database response")
	}
	return r.Rows, nil
}

const hookColumns = "h.id,h.project_id,h.connection_id,h.repository_did,h.actor_did,h.branch,h.full_name,h.secret_encrypted,h.enabled"

type hook struct {
	Status
	encrypted string
}

func decodeHook(row []turso.Value) (hook, error) {
	if len(row) != 9 {
		return hook{}, errors.New("invalid webhook binding row")
	}
	return hook{Status: Status{HookID: scalar(row, 0), ProjectID: scalar(row, 1), ConnectionID: scalar(row, 2), RepositoryDID: scalar(row, 3), FullName: scalar(row, 6), ActorDID: scalar(row, 4), Branch: scalar(row, 5), Enabled: scalar(row, 8) == "1"}, encrypted: scalar(row, 7)}, nil
}
func (s *Service) owned(ctx context.Context, account, project string) error {
	rows, err := s.query(ctx, "SELECT id FROM projects WHERE id=? AND account_id=?", turso.Text(project), turso.Text(account))
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return problem(404, "Project not found")
	}
	return nil
}
func (s *Service) active(ctx context.Context, project string) (bool, error) {
	rows, err := s.query(ctx, "SELECT id FROM projects WHERE id=? AND suspended_at IS NULL AND NOT EXISTS(SELECT 1 FROM project_archives WHERE project_id=projects.id) AND NOT EXISTS(SELECT 1 FROM project_deletions WHERE project_id=projects.id)", turso.Text(project))
	return len(rows) == 1, err
}
func (s *Service) Get(ctx context.Context, account, project string) (Status, error) {
	if err := s.owned(ctx, account, project); err != nil {
		return Status{}, err
	}
	rows, err := s.query(ctx, "SELECT "+hookColumns+" FROM tangled_webhooks h WHERE project_id=? ORDER BY enabled DESC,created_at DESC,id DESC LIMIT 1", turso.Text(project))
	if err != nil {
		return Status{}, err
	}
	if len(rows) == 0 {
		return Status{ProjectID: project, RegistrationState: "unregistered"}, nil
	}
	h, err := decodeHook(rows[0])
	if err != nil {
		return Status{}, err
	}
	events, err := s.query(ctx, "SELECT id,revision,status,job_id,release_id,updated_at FROM tangled_webhook_events WHERE hook_id=? ORDER BY created_at DESC,id DESC LIMIT 1", turso.Text(h.HookID))
	if err != nil {
		return Status{}, err
	}
	if len(events) == 1 {
		h.LatestEvent = &EventStatus{EventID: scalar(events[0], 0), Revision: scalar(events[0], 1), Status: scalar(events[0], 2), JobID: scalar(events[0], 3), ReleaseID: scalar(events[0], 4), UpdatedAt: scalar(events[0], 5)}
	}
	if err := s.registrationStatus(ctx, &h.Status); err != nil {
		return Status{}, err
	}
	return h.Status, nil
}
func (s *Service) Disable(ctx context.Context, account, project string) (Status, error) {
	if err := s.owned(ctx, account, project); err != nil {
		return Status{}, err
	}
	_, err := s.cfg.DB.Execute(ctx, stmt("UPDATE tangled_webhooks SET enabled=0,registration_state='disabled' WHERE project_id=?", turso.Text(project)))
	return Status{ProjectID: project}, err
}
func (s *Service) Setup(ctx context.Context, account, project string) (SetupResult, error) {
	return s.setup(ctx, account, project, false)
}
func (s *Service) Rotate(ctx context.Context, account, project string) (SetupResult, error) {
	return s.setup(ctx, account, project, true)
}
func (s *Service) setup(ctx context.Context, account, project string, rotate bool) (SetupResult, error) {
	if err := s.owned(ctx, account, project); err != nil {
		return SetupResult{}, err
	}
	ctx, err := s.cfg.ScopeProject(ctx, project)
	if err != nil {
		return SetupResult{}, err
	}
	unlock, err := s.lock(ctx, project)
	if err != nil {
		return SetupResult{}, err
	}
	defer unlock()
	if err := s.owned(ctx, account, project); err != nil {
		return SetupResult{}, err
	}
	active, err := s.active(ctx, project)
	if err != nil {
		return SetupResult{}, err
	}
	if !active {
		return SetupResult{}, problem(409, "Restore the project before enabling its webhook")
	}
	rows, err := s.query(ctx, "SELECT id FROM repo_connections WHERE project_id=? AND provider='tangled' ORDER BY id", turso.Text(project))
	if err != nil {
		return SetupResult{}, err
	}
	if len(rows) != 1 {
		return SetupResult{}, problem(409, "Connect one Tangled repository before enabling its webhook")
	}
	connection := scalar(rows[0], 0)
	b, err := s.cfg.ResolveBinding(ctx, connection)
	if err != nil {
		return SetupResult{}, err
	}
	if _, err := syntax.ParseDID(b.RepositoryDID); err != nil {
		return SetupResult{}, problem(409, "Invalid Tangled repository identity")
	}
	if _, err := syntax.ParseDID(b.ActorDID); err != nil {
		return SetupResult{}, problem(409, "Invalid linked actor identity")
	}
	if b.Branch == "" || len(b.Branch) > 244 || strings.ContainsAny(b.Branch, "\x00\r\n") {
		return SetupResult{}, problem(409, "Invalid Tangled branch")
	}
	existing, err := s.Get(ctx, account, project)
	if err != nil {
		return SetupResult{}, err
	}
	if existing.Enabled && !rotate && existing.ConnectionID == connection && existing.RepositoryDID == b.RepositoryDID && existing.ActorDID == b.ActorDID && existing.Branch == b.Branch && existing.FullName == b.FullName {
		return SetupResult{Status: existing}, nil
	}
	id, err := identity.UUID()
	if err != nil {
		return SetupResult{}, err
	}
	secret, err := security.NewOpaqueToken()
	if err != nil {
		return SetupResult{}, err
	}
	encrypted, err := s.cfg.Encrypt(secret)
	if err != nil {
		return SetupResult{}, err
	}
	_, err = s.cfg.DB.Batch(ctx, []turso.Statement{
		stmt("UPDATE tangled_webhooks SET enabled=0 WHERE project_id=? AND id=?", turso.Text(project), turso.Text(existing.HookID)),
		stmt("INSERT INTO tangled_webhooks(id,project_id,connection_id,repository_did,actor_did,branch,full_name,secret_encrypted,enabled,created_at) SELECT ?,?,?,?,?,?,?,?,1,? WHERE EXISTS(SELECT 1 FROM projects p JOIN repo_connections r ON r.project_id=p.id WHERE p.id=? AND p.account_id=? AND r.id=? AND r.provider='tangled' AND r.default_branch=? AND NOT EXISTS(SELECT 1 FROM tangled_webhooks WHERE project_id=p.id AND enabled=1) AND p.suspended_at IS NULL AND NOT EXISTS(SELECT 1 FROM project_archives WHERE project_id=p.id) AND NOT EXISTS(SELECT 1 FROM project_deletions WHERE project_id=p.id))", turso.Text(id), turso.Text(project), turso.Text(connection), turso.Text(b.RepositoryDID), turso.Text(b.ActorDID), turso.Text(b.Branch), turso.Text(b.FullName), turso.Text(encrypted), turso.Integer(s.now().Unix()), turso.Text(project), turso.Text(account), turso.Text(connection), turso.Text(b.Branch)),
	})
	if err != nil {
		return SetupResult{}, err
	}
	status, err := s.Get(ctx, account, project)
	if err != nil {
		return SetupResult{}, err
	}
	if status.HookID != id {
		return SetupResult{}, problem(409, "Repository changed; inspect webhook status before retrying")
	}
	return SetupResult{Status: status, Secret: secret}, nil
}

func (s *Service) live(ctx context.Context, h hook) (bool, error) {
	if !h.Enabled {
		return false, nil
	}
	active, err := s.active(ctx, h.ProjectID)
	if err != nil {
		return false, err
	}
	rows, err := s.query(ctx, "SELECT r.id FROM repo_connections r JOIN tangled_webhooks h ON h.connection_id=r.id WHERE r.id=? AND r.project_id=? AND r.provider='tangled' AND r.default_branch=? AND h.id=? AND h.enabled=1", turso.Text(h.ConnectionID), turso.Text(h.ProjectID), turso.Text(h.Branch), turso.Text(h.HookID))
	if err != nil {
		return false, err
	}
	if !active || len(rows) != 1 {
		return false, s.disableHook(ctx, h.HookID)
	}
	b, err := s.cfg.ResolveBinding(ctx, h.ConnectionID)
	if err != nil {
		var public interface{ HTTPStatus() int }
		if errors.Is(err, ataccount.ErrReconnect) || errors.As(err, &public) && (public.HTTPStatus() == 404 || public.HTTPStatus() == 409) {
			return false, s.disableHook(ctx, h.HookID)
		}
		return false, err
	}
	if b.RepositoryDID != h.RepositoryDID || b.ActorDID != h.ActorDID || b.Branch != h.Branch || b.FullName != h.FullName {
		return false, s.disableHook(ctx, h.HookID)
	}
	return true, nil
}
func (s *Service) disableHook(ctx context.Context, id string) error {
	_, err := s.cfg.DB.Execute(ctx, stmt("UPDATE tangled_webhooks SET enabled=0 WHERE id=?", turso.Text(id)))
	return err
}
func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

var revisionPattern = regexp.MustCompile(`^(?:[a-fA-F0-9]{40}|[a-fA-F0-9]{64})$`)

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	supplied := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(s.cfg.InternalToken) < 32 || subtle.ConstantTimeCompare([]byte(supplied), []byte(s.cfg.InternalToken)) != 1 {
		respond(w, 401, map[string]string{"error": "Unauthorized"})
		return
	}
	if r.Method != http.MethodPost {
		respond(w, 405, map[string]string{"error": "Method not allowed"})
		return
	}
	for _, action := range []string{"accept", "process"} {
		prefix := "/internal/tangled-hooks/" + action + "/"
		if strings.HasPrefix(r.URL.Path, prefix) {
			id := strings.TrimPrefix(r.URL.Path, prefix)
			if id == "" || len(id) > 128 || strings.ContainsAny(id, "/\r\n\x00") {
				respond(w, 404, map[string]string{"error": "Not found"})
				return
			}
			if action == "accept" {
				s.accept(w, r, id)
			} else {
				s.process(w, r, id)
			}
			return
		}
	}
	respond(w, 404, map[string]string{"error": "Not found"})
}
func (s *Service) accept(w http.ResponseWriter, r *http.Request, id string) {
	rows, err := s.query(r.Context(), "SELECT "+hookColumns+" FROM tangled_webhooks h WHERE id=?", turso.Text(id))
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook temporarily unavailable"})
		return
	}
	if len(rows) != 1 {
		respond(w, 401, map[string]string{"error": "Invalid webhook signature"})
		return
	}
	h, err := decodeHook(rows[0])
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook temporarily unavailable"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		respond(w, 413, map[string]string{"error": "Payload too large"})
		return
	}
	secret, err := s.cfg.Decrypt(h.encrypted)
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook temporarily unavailable"})
		return
	}
	if !syncservice.VerifySignature(secret, r.Header.Get("X-Tangled-Signature-256"), body) {
		respond(w, 401, map[string]string{"error": "Invalid webhook signature"})
		return
	}
	if r.Header.Get("X-Tangled-Event") != "push" {
		respond(w, 200, map[string]bool{"ignored": true})
		return
	}
	var payload struct {
		Ref        string `json:"ref"`
		After      string `json:"after"`
		Repository struct {
			DID           string `json:"did"`
			RepositoryDID string `json:"repository_did"`
			FullName      string `json:"full_name"`
		} `json:"repository"`
	}
	if json.Unmarshal(body, &payload) != nil || !revisionPattern.MatchString(payload.After) {
		respond(w, 400, map[string]string{"error": "Invalid push payload"})
		return
	}
	for _, did := range []string{payload.Repository.DID, payload.Repository.RepositoryDID} {
		if did != "" && did != h.RepositoryDID {
			respond(w, 400, map[string]string{"error": "Repository identity mismatch"})
			return
		}
	}
	identityMatches := payload.Repository.DID == h.RepositoryDID || payload.Repository.RepositoryDID == h.RepositoryDID || h.FullName != "" && payload.Repository.FullName == h.FullName || payload.Repository.FullName == h.RepositoryDID
	if !identityMatches {
		respond(w, 400, map[string]string{"error": "Repository identity mismatch"})
		return
	}
	if header := r.Header.Get("X-Tangled-Repo"); header != "" && header != h.FullName && header != h.RepositoryDID {
		respond(w, 400, map[string]string{"error": "Repository identity mismatch"})
		return
	}
	if payload.Ref != "refs/heads/"+h.Branch || strings.Trim(payload.After, "0") == "" {
		respond(w, 200, map[string]bool{"ignored": true})
		return
	}
	live, err := s.live(r.Context(), h)
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook binding temporarily unavailable"})
		return
	}
	if !live {
		respond(w, 200, map[string]bool{"ignored": true})
		return
	}
	digest := sha256.Sum256([]byte(h.HookID + "\x00" + h.RepositoryDID + "\x00" + payload.Ref + "\x00" + strings.ToLower(payload.After)))
	eventID := hex.EncodeToString(digest[:])
	_, err = s.cfg.DB.Execute(r.Context(), stmt("INSERT INTO tangled_webhook_events(id,hook_id,revision,status,created_at,updated_at) SELECT ?,?,?,'queued',?,? WHERE EXISTS(SELECT 1 FROM tangled_webhooks WHERE id=? AND enabled=1) ON CONFLICT(id) DO NOTHING", turso.Text(eventID), turso.Text(id), turso.Text(strings.ToLower(payload.After)), turso.Integer(s.now().Unix()), turso.Integer(s.now().Unix()), turso.Text(id)))
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook receipt was not confirmed"})
		return
	}
	confirmed, err := s.query(r.Context(), "SELECT id FROM tangled_webhook_events WHERE id=? AND hook_id=?", turso.Text(eventID), turso.Text(id))
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook receipt was not confirmed"})
		return
	}
	if len(confirmed) != 1 {
		respond(w, 200, map[string]bool{"ignored": true})
		return
	}
	respond(w, 200, map[string]string{"event_id": eventID})
}

func (s *Service) process(w http.ResponseWriter, r *http.Request, eventID string) {
	ctx := r.Context()
	rows, err := s.query(ctx, "SELECT "+hookColumns+",e.revision,e.status FROM tangled_webhook_events e JOIN tangled_webhooks h ON h.id=e.hook_id WHERE e.id=?", turso.Text(eventID))
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook receipt temporarily unavailable"})
		return
	}
	if len(rows) != 1 || len(rows[0]) != 11 {
		respond(w, 404, map[string]string{"error": "Webhook receipt not found"})
		return
	}
	h, err := decodeHook(rows[0][:9])
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook receipt temporarily unavailable"})
		return
	}
	status := scalar(rows[0], 10)
	if status == "ready" || status == "failed" || status == "ignored" {
		respond(w, 200, map[string]string{"status": status})
		return
	}
	// Revoke disabled/deleted connections before any owner PDS work. Recheck
	// again after scope hydration, which may reveal a newer canonical binding.
	live, err := s.live(ctx, h)
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook binding temporarily unavailable"})
		return
	}
	if !live {
		s.finish(w, ctx, eventID, "ignored", syncservice.Job{})
		return
	}
	ctx, err = s.cfg.ScopeProject(ctx, h.ProjectID)
	if err != nil {
		respond(w, 503, map[string]string{"error": "Canonical project temporarily unavailable"})
		return
	}
	unlock, err := s.lock(ctx, h.ProjectID)
	if err != nil {
		var public interface{ HTTPStatus() int }
		if errors.Is(err, syncservice.ErrBusy) || errors.As(err, &public) && public.HTTPStatus() == 409 {
			respond(w, 202, map[string]string{"status": "publishing"})
			return
		}
		respond(w, 503, map[string]string{"error": "Repository operation lease temporarily unavailable"})
		return
	}
	defer unlock()
	live, err = s.live(ctx, h)
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook binding temporarily unavailable"})
		return
	}
	if !live {
		s.finish(w, ctx, eventID, "ignored", syncservice.Job{})
		return
	}
	key := "tangled:" + eventID
	job, err := s.cfg.Run(ctx, h.ProjectID, key)
	if errors.Is(err, syncservice.ErrPending) || errors.Is(err, syncservice.ErrBusy) || job.Status == "running" || job.Status == "publishing" {
		s.finish(w, ctx, eventID, "publishing", job)
		return
	}
	if errors.Is(err, syncservice.ErrInvalid) || err == nil && job.Status == "failed" {
		belongs, proofErr := s.outcomeBelongs(ctx, h, job, key, scalar(rows[0], 9), "failed")
		if proofErr != nil {
			respond(w, 503, map[string]string{"error": "Failed release could not be confirmed"})
			return
		}
		if !belongs {
			s.finish(w, ctx, eventID, "publishing", job)
			return
		}
		s.finish(w, ctx, eventID, "failed", job)
		return
	}
	if err != nil {
		respond(w, 503, map[string]string{"error": "Repository sync temporarily unavailable"})
		return
	}
	if job.Status != "ready" || job.ReleaseID == "" {
		respond(w, 503, map[string]string{"error": "Repository sync outcome was not confirmed"})
		return
	}
	// Run may finish an earlier publication before it claims this event. Only
	// acknowledge a ready release matching this push, or a job actually claimed
	// for this receipt (which may have fetched a newer branch head).
	belongs, err := s.outcomeBelongs(ctx, h, job, key, scalar(rows[0], 9), "ready")
	if err != nil {
		respond(w, 503, map[string]string{"error": "Ready release could not be confirmed"})
		return
	}
	if !belongs {
		s.finish(w, ctx, eventID, "publishing", job)
		return
	}
	// Do not advance last_revision from event.after: the branch may have moved
	// during publication. Daily authenticated reconciliation retains that duty.
	s.finish(w, ctx, eventID, "ready", job)
}
func (s *Service) outcomeBelongs(ctx context.Context, h hook, job syncservice.Job, key, revision, status string) (bool, error) {
	proof, err := s.query(ctx, "SELECT r.commit_sha,j.delivery_key FROM releases r JOIN sync_jobs j ON j.release_id=r.id WHERE r.id=? AND r.project_id=? AND r.status=? AND j.id=? AND j.project_id=? AND j.status=?", turso.Text(job.ReleaseID), turso.Text(h.ProjectID), turso.Text(status), turso.Text(job.ID), turso.Text(h.ProjectID), turso.Text(status))
	if err != nil || len(proof) != 1 {
		return false, err
	}
	if status == "ready" && !revisionPattern.MatchString(scalar(proof[0], 0)) {
		return false, nil
	}
	return scalar(proof[0], 0) == revision || scalar(proof[0], 1) == key, nil
}
func (s *Service) finish(w http.ResponseWriter, ctx context.Context, eventID, status string, job syncservice.Job) {
	_, err := s.cfg.DB.Execute(ctx, stmt("UPDATE tangled_webhook_events SET status=?,job_id=?,release_id=?,updated_at=? WHERE id=? AND status IN ('queued','publishing')", turso.Text(status), turso.Text(job.ID), turso.Text(job.ReleaseID), turso.Integer(s.now().Unix()), turso.Text(eventID)))
	if err != nil {
		respond(w, 503, map[string]string{"error": "Webhook outcome was not confirmed"})
		return
	}
	code := 200
	if status == "publishing" {
		code = 202
	}
	respond(w, code, map[string]string{"status": status})
}
