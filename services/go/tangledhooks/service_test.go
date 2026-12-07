package tangledhooks

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/internal/sqlitetest"
	"github.com/CountableNewt/my-context-protocol/services/go/security"
	"github.com/CountableNewt/my-context-protocol/services/go/syncservice"
	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

const testToken = "internal-webhook-token-01234567890123456789"
const repoDID = "did:plc:q22mwin7t5blmxvh4ssmftfp"
const actorDID = "did:plc:qy5pluw2bsuq2x6albsgkvx3"
const testSchema = `
CREATE TABLE projects(id TEXT PRIMARY KEY,account_id TEXT NOT NULL,suspended_at INTEGER);
CREATE TABLE repo_connections(id TEXT PRIMARY KEY,project_id TEXT NOT NULL REFERENCES projects(id),provider TEXT,default_branch TEXT);
CREATE TABLE project_archives(project_id TEXT PRIMARY KEY,archived_at INTEGER);
CREATE TABLE project_deletions(project_id TEXT PRIMARY KEY,deleted_at INTEGER);
CREATE TABLE releases(id TEXT PRIMARY KEY,project_id TEXT NOT NULL,status TEXT,commit_sha TEXT);
CREATE TABLE sync_jobs(id TEXT PRIMARY KEY,project_id TEXT NOT NULL,release_id TEXT,delivery_key TEXT,status TEXT);
INSERT INTO projects VALUES('project','owner',NULL);
INSERT INTO repo_connections VALUES('connection','project','tangled','main');
`

type fixture struct {
	s          *Service
	db         *sqlitetest.DB
	binding    Binding
	calls      int
	scopes     int
	run        func(string) (syncservice.Job, error)
	bindingErr error
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{db: sqlitetest.New(t, testSchema+MigrationSQL+RegistrationMigrationSQL), binding: Binding{RepositoryDID: repoDID, ActorDID: actorDID, Branch: "main", FullName: actorDID + "/skills"}}
	cipher, err := security.NewTokenCipher(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	f.s, err = New(Config{DB: f.db, Encrypt: cipher.Encrypt, Decrypt: cipher.Decrypt, InternalToken: testToken,
		ScopeProject:   func(ctx context.Context, project string) (context.Context, error) { f.scopes++; return ctx, nil },
		ResolveBinding: func(context.Context, string) (Binding, error) { return f.binding, f.bindingErr },
		Run: func(_ context.Context, project, key string) (syncservice.Job, error) {
			f.calls++
			if project != "project" {
				t.Fatal("wrong project")
			}
			if f.run != nil {
				return f.run(key)
			}
			return syncservice.Job{Status: "publishing"}, syncservice.ErrPending
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func execute(t *testing.T, db Database, sql string, args ...turso.Value) {
	t.Helper()
	if _, err := db.Execute(context.Background(), stmt(sql, args...)); err != nil {
		t.Fatal(err)
	}
}
func value(t *testing.T, db Database, sql string) string {
	t.Helper()
	r, err := db.Execute(context.Background(), stmt(sql))
	if err != nil || len(r.Rows) != 1 {
		t.Fatalf("query failed: %v %+v", err, r)
	}
	return scalar(r.Rows[0], 0)
}
func newHook(t *testing.T, f *fixture) SetupResult {
	t.Helper()
	result, err := f.s.Setup(context.Background(), "owner", "project")
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func signedBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
func pushBody(repo, branch, revision string) []byte {
	body, _ := json.Marshal(map[string]any{"ref": "refs/heads/" + branch, "after": revision, "repository": map[string]string{"full_name": repo}})
	return body
}
func call(s *Service, path string, body []byte, secret string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
	r.Header.Set("Authorization", "Bearer "+testToken)
	r.Header.Set("X-Tangled-Event", "push")
	if secret != "" {
		r.Header.Set("X-Tangled-Signature-256", signedBody(secret, body))
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func accept(t *testing.T, f *fixture, h SetupResult, revision string) string {
	t.Helper()
	w := call(f.s, "/internal/tangled-hooks/accept/"+h.HookID, pushBody(f.binding.FullName, "main", revision), h.Secret)
	if w.Code != 200 {
		t.Fatalf("accept %d: %s", w.Code, w.Body.String())
	}
	var response struct {
		EventID string `json:"event_id"`
	}
	if json.Unmarshal(w.Body.Bytes(), &response) != nil || response.EventID == "" {
		t.Fatal(w.Body.String())
	}
	return response.EventID
}
func process(f *fixture, event string) *httptest.ResponseRecorder {
	return call(f.s, "/internal/tangled-hooks/process/"+event, nil, "")
}
func ready(t *testing.T, f *fixture, key, revision, jobID string) syncservice.Job {
	return outcome(t, f, key, revision, jobID, "ready")
}
func outcome(t *testing.T, f *fixture, key, revision, jobID, status string) syncservice.Job {
	t.Helper()
	release := "release-" + jobID
	execute(t, f.db, "INSERT INTO releases VALUES(?,?,?,?)", turso.Text(release), turso.Text("project"), turso.Text(status), turso.Text(revision))
	execute(t, f.db, "INSERT INTO sync_jobs VALUES(?,?,?,?,?)", turso.Text(jobID), turso.Text("project"), turso.Text(release), turso.Text(key), turso.Text(status))
	return syncservice.Job{ID: jobID, ProjectID: "project", ReleaseID: release, Status: status}
}

func TestSetupSecretsOwnershipAndExplicitRotation(t *testing.T) {
	f := setup(t)
	h := newHook(t, f)
	if len(h.Secret) != 64 || !h.Enabled || h.RepositoryDID != repoDID {
		t.Fatal("invalid hook setup")
	}
	stored := value(t, f.db, "SELECT secret_encrypted FROM tangled_webhooks")
	if strings.Contains(stored, h.Secret) || stored == h.Secret {
		t.Fatal("secret stored without encryption")
	}
	status, err := f.s.Get(context.Background(), "owner", "project")
	raw, _ := json.Marshal(status)
	if err != nil || strings.Contains(string(raw), h.Secret) || strings.Contains(string(raw), "secret") {
		t.Fatal("status exposed secret")
	}
	again, err := f.s.Setup(context.Background(), "owner", "project")
	if err != nil || again.HookID != h.HookID || again.Secret != "" {
		t.Fatal("setup silently rotated or repeated secret")
	}
	if _, err := f.s.Setup(context.Background(), "other", "project"); err == nil {
		t.Fatal("nonowner configured hook")
	}
	event := accept(t, f, h, strings.Repeat("a", 40))
	rotated, err := f.s.Rotate(context.Background(), "owner", "project")
	if err != nil || rotated.HookID == h.HookID || rotated.Secret == h.Secret {
		t.Fatal("rotation did not revoke old identity")
	}
	w := process(f, event)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ignored") || f.calls != 0 {
		t.Fatal("old receipt ran after rotation")
	}
}

func TestAcceptanceAuthenticatesRawBodyAndBindsRepositoryAndBranch(t *testing.T) {
	f := setup(t)
	h := newHook(t, f)
	for _, tc := range []struct {
		name    string
		body    []byte
		secret  string
		status  int
		ignored bool
	}{
		{"unsigned malformed", []byte("not JSON"), "", 401, false},
		{"wrong signature", pushBody(f.binding.FullName, "main", strings.Repeat("a", 40)), "wrong-secret", 401, false},
		{"signed malformed", []byte("not JSON"), h.Secret, 400, false},
		{"wrong repository", pushBody(actorDID+"/other", "main", strings.Repeat("a", 40)), h.Secret, 400, false},
		{"wrong branch", pushBody(f.binding.FullName, "feature", strings.Repeat("a", 40)), h.Secret, 200, true},
		{"branch deletion", pushBody(f.binding.FullName, "main", strings.Repeat("0", 40)), h.Secret, 200, true},
		{"oversized", []byte(strings.Repeat("x", (1<<20)+1)), h.Secret, 413, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := call(f.s, "/internal/tangled-hooks/accept/"+h.HookID, tc.body, tc.secret)
			if w.Code != tc.status || tc.ignored && !strings.Contains(w.Body.String(), "ignored") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
		})
	}
	if value(t, f.db, "SELECT COUNT(*) FROM tangled_webhook_events") != "0" {
		t.Fatal("rejected event persisted")
	}
	r := httptest.NewRequest("POST", "/internal/tangled-hooks/accept/"+h.HookID, nil)
	w := httptest.NewRecorder()
	f.s.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("internal endpoint was public")
	}
}

func TestReceiptDeduplicationAndRapidPushes(t *testing.T) {
	f := setup(t)
	h := newHook(t, f)
	first := accept(t, f, h, strings.Repeat("a", 40))
	duplicate := accept(t, f, h, strings.Repeat("A", 40))
	second := accept(t, f, h, strings.Repeat("b", 40))
	if first != duplicate || second == first || value(t, f.db, "SELECT COUNT(*) FROM tangled_webhook_events") != "2" {
		t.Fatal("commit receipt identity is not stable")
	}
	if f.calls != 0 {
		t.Fatal("accept performed sync before durable dispatch")
	}
}

func TestDurableContinuationAndReadyDeduplication(t *testing.T) {
	f := setup(t)
	h := newHook(t, f)
	revision := strings.Repeat("a", 40)
	event := accept(t, f, h, revision)
	first := process(f, event)
	if first.Code != 202 || value(t, f.db, "SELECT status FROM tangled_webhook_events") != "publishing" {
		t.Fatal(first.Body.String())
	}
	// Reconstruct the handler from the same durable state, without in-memory work.
	restarted, err := New(f.s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	f.s = restarted
	f.run = func(key string) (syncservice.Job, error) {
		if key != "tangled:"+event {
			t.Fatal("unstable idempotency key")
		}
		return ready(t, f, key, revision, "job"), nil
	}
	w := process(f, event)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "ready") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if value(t, f.db, "SELECT status FROM tangled_webhook_events") != "ready" {
		t.Fatal("ready result not persisted")
	}
	status, err := f.s.Get(context.Background(), "owner", "project")
	if err != nil || status.LatestEvent == nil || status.LatestEvent.EventID != event || status.LatestEvent.Status != "ready" || status.LatestEvent.ReleaseID != "release-job" {
		t.Fatal("operator status lost its durable receipt")
	}
	_ = process(f, event)
	if f.calls != 2 {
		t.Fatal("completed duplicate invoked sync")
	}
}

func TestBindingAuthorizationRevocationIsTerminalButOutagesRetry(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		t.Run(map[bool]string{false: "outage", true: "revoked"}[revoke], func(t *testing.T) {
			f := setup(t)
			h := newHook(t, f)
			event := accept(t, f, h, strings.Repeat("a", 40))
			f.bindingErr = errors.New("private-provider-token")
			if revoke {
				f.bindingErr = ataccount.ErrReconnect
			}
			w := process(f, event)
			if f.calls != 0 || strings.Contains(w.Body.String(), "private-provider-token") {
				t.Fatal("invalid binding reached sync or exposed cause")
			}
			if revoke && (w.Code != 200 || value(t, f.db, "SELECT enabled FROM tangled_webhooks") != "0") {
				t.Fatal("revoked actor left webhook active")
			}
			if !revoke && (w.Code != 503 || value(t, f.db, "SELECT enabled FROM tangled_webhooks") != "1") {
				t.Fatal("temporary outage revoked webhook")
			}
		})
	}
}

func TestPermanentFailureBusyAndTransientRetry(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		status   int
		terminal bool
	}{
		{"busy", syncservice.ErrBusy, 202, false},
		{"pending", syncservice.ErrPending, 202, false},
		{"compiler", syncservice.ErrInvalid, 200, true},
		{"provider", errors.New("private-provider-token"), 503, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t)
			h := newHook(t, f)
			event := accept(t, f, h, strings.Repeat("a", 40))
			f.run = func(key string) (syncservice.Job, error) {
				if tc.terminal {
					return outcome(t, f, key, "pending", "failed-job", "failed"), tc.err
				}
				return syncservice.Job{}, tc.err
			}
			w := process(f, event)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "private-provider-token") {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			_ = process(f, event)
			if tc.terminal && f.calls != 1 {
				t.Fatal("permanent compiler error retried")
			}
			if !tc.terminal && f.calls != 2 {
				t.Fatal("retry lost")
			}
		})
	}
}

func TestEarlierPublicationCannotAcknowledgeNewPush(t *testing.T) {
	f := setup(t)
	h := newHook(t, f)
	event := accept(t, f, h, strings.Repeat("b", 40))
	f.run = func(string) (syncservice.Job, error) {
		return ready(t, f, "earlier-key", strings.Repeat("a", 40), "earlier"), nil
	}
	if w := process(f, event); w.Code != 202 {
		t.Fatal("earlier ready release acknowledged a newer push")
	}
	f.run = func(key string) (syncservice.Job, error) {
		return ready(t, f, key, strings.Repeat("c", 40), "current"), nil
	}
	if w := process(f, event); w.Code != 200 || !strings.Contains(w.Body.String(), "ready") {
		t.Fatal("a coalesced newer revision did not finish its own event")
	}
}

func TestEarlierFailedPublicationCannotFailNewPush(t *testing.T) {
	f := setup(t)
	h := newHook(t, f)
	event := accept(t, f, h, strings.Repeat("b", 40))
	f.run = func(string) (syncservice.Job, error) {
		return outcome(t, f, "earlier-key", strings.Repeat("a", 40), "earlier", "failed"), syncservice.ErrInvalid
	}
	if w := process(f, event); w.Code != 202 || value(t, f.db, "SELECT status FROM tangled_webhook_events") != "publishing" {
		t.Fatal("earlier failed release consumed a newer push")
	}
	f.run = func(key string) (syncservice.Job, error) {
		return ready(t, f, key, strings.Repeat("b", 40), "current"), nil
	}
	if w := process(f, event); w.Code != 200 || !strings.Contains(w.Body.String(), "ready") {
		t.Fatal("new push did not recover after older publication failure")
	}
}

func TestProviderLeaseContentionRetriesWithoutRunningSync(t *testing.T) {
	f := setup(t)
	h := newHook(t, f)
	event := accept(t, f, h, strings.Repeat("a", 40))
	f.s.cfg.Lock = func(context.Context, string) (func(), error) {
		return nil, problem(409, "A repository operation is already running")
	}
	w := process(f, event)
	if w.Code != 202 || f.calls != 0 || value(t, f.db, "SELECT status FROM tangled_webhook_events") != "queued" {
		t.Fatal("contended receipt ran or was consumed")
	}
	locked, released := false, 0
	f.s.cfg.Lock = func(_ context.Context, project string) (func(), error) {
		if project != "project" || f.scopes < 2 {
			t.Fatal("lease acquired before canonical scope")
		}
		locked = true
		return func() { locked = false; released++ }, nil
	}
	f.run = func(string) (syncservice.Job, error) {
		if !locked {
			t.Fatal("sync ran without rebind exclusion")
		}
		return syncservice.Job{}, syncservice.ErrPending
	}
	w = process(f, event)
	if w.Code != 202 || f.calls != 1 || locked || released != 1 {
		t.Fatal("provider lease was not held and released around sync")
	}
}

func TestSetupSharesProviderLeaseAndFailsSafelyOnContention(t *testing.T) {
	f := setup(t)
	f.s.cfg.Lock = func(context.Context, string) (func(), error) {
		return nil, problem(409, "A repository operation is already running")
	}
	_, err := f.s.Setup(context.Background(), "owner", "project")
	if err == nil || value(t, f.db, "SELECT COUNT(*) FROM tangled_webhooks") != "0" {
		t.Fatal("setup bypassed provider lease")
	}
	locked, released := false, 0
	f.s.cfg.Lock = func(context.Context, string) (func(), error) {
		locked = true
		return func() { locked = false; released++ }, nil
	}
	f.s.cfg.ResolveBinding = func(context.Context, string) (Binding, error) {
		if !locked {
			t.Fatal("setup read binding outside lease")
		}
		return f.binding, nil
	}
	_ = newHook(t, f)
	if locked || released != 1 {
		t.Fatal("setup did not release provider lease")
	}
}

func TestLifecycleAndBindingChangesRevokePendingEvents(t *testing.T) {
	for _, change := range []string{"archive", "delete", "suspend", "actor", "repository", "branch", "connection"} {
		t.Run(change, func(t *testing.T) {
			f := setup(t)
			h := newHook(t, f)
			event := accept(t, f, h, strings.Repeat("a", 40))
			switch change {
			case "archive":
				execute(t, f.db, "INSERT INTO project_archives VALUES('project',1)")
			case "delete":
				execute(t, f.db, "INSERT INTO project_deletions VALUES('project',1)")
			case "suspend":
				execute(t, f.db, "UPDATE projects SET suspended_at=1")
			case "actor":
				f.binding.ActorDID = "did:plc:abcdefghijklmnopqrstuvwx"
			case "repository":
				f.binding.RepositoryDID = "did:plc:abcdefghijklmnopqrstuvwx"
			case "branch":
				f.binding.Branch = "other"
			case "connection":
				execute(t, f.db, "UPDATE repo_connections SET provider='github'")
			}
			w := process(f, event)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "ignored") || f.calls != 0 || value(t, f.db, "SELECT enabled FROM tangled_webhooks") != "0" {
				t.Fatalf("stale hook ran: %d %s", w.Code, w.Body.String())
			}
		})
	}
}
