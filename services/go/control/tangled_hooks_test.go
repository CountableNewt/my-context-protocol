package control

import (
	"context"
	"errors"
	"testing"
)

func TestTangledHookManagementIsOwnerScoped(t *testing.T) {
	s, _ := fixture(t)
	var actions []string
	s.cfg.ManageTangledHook = func(_ context.Context, account, project, action string) (any, error) {
		if account != ownerID || project != projectID {
			t.Fatal("lost owner scope")
		}
		actions = append(actions, action)
		return map[string]any{"hook_id": "hook", "enabled": true}, nil
	}
	path := "/projects/" + projectID + "/tangled-webhook"
	for _, test := range []struct{ method, path string }{{"GET", path}, {"POST", path}, {"POST", path + "/rotate"}, {"DELETE", path}} {
		expectStatus(t, call(t, s, test.method, test.path, otherCookie, "", "https://app.example.com"), 404)
		expectStatus(t, call(t, s, test.method, test.path, ownerCookie, "", "https://app.example.com"), 200)
	}
	if len(actions) != 4 || actions[0] != "get" || actions[1] != "setup" || actions[2] != "rotate" || actions[3] != "disable" {
		t.Fatal(actions)
	}
}

type unavailableWebhookRecords struct {
	recordController
	calls int
}

func (r *unavailableWebhookRecords) Scope(ctx context.Context, account, project string) (context.Context, error) {
	r.calls++
	return nil, errors.New("owner PDS unavailable")
}

func TestPrivateWebhookManagementBypassesUnavailableCanonicalScope(t *testing.T) {
	s, _ := fixture(t)
	records := &unavailableWebhookRecords{}
	s.cfg.Records = records
	actions := []string{}
	s.cfg.ManageTangledHook = func(_ context.Context, account, project, action string) (any, error) {
		if account != ownerID || project != projectID {
			t.Fatal("private manager lost owner scope")
		}
		actions = append(actions, action)
		return map[string]any{"project_id": project, "enabled": false, "registration_state": "authorization_required"}, nil
	}
	path := "/projects/" + projectID + "/tangled-webhook"
	for _, test := range []struct{ method, path string }{{"GET", path}, {"DELETE", path}, {"POST", path}, {"POST", path + "/rotate"}} {
		expectStatus(t, call(t, s, test.method, test.path, otherCookie, "", "https://app.example.com"), 404)
		expectStatus(t, call(t, s, test.method, test.path, ownerCookie, "", "https://app.example.com"), 200)
	}
	if records.calls != 0 || len(actions) != 4 {
		t.Fatal("outer canonical scope blocked private webhook management")
	}
}

func TestDeletedProjectStillAllowsPrivateWebhookRevocation(t *testing.T) {
	s, _ := fixture(t)
	records := &unavailableWebhookRecords{}
	s.cfg.Records = records
	mustExec(t, s, "INSERT INTO project_deletions(project_id,deleted_at) VALUES(?,1)", projectID)
	actions := 0
	s.cfg.ManageTangledHook = func(_ context.Context, account, project, action string) (any, error) {
		if account != ownerID || project != projectID || action != "disable" {
			t.Fatal("deleted project reached provisioning")
		}
		actions++
		return map[string]any{"project_id": project, "enabled": false, "registration_state": "disabled"}, nil
	}
	path := "/projects/" + projectID + "/tangled-webhook"
	expectStatus(t, call(t, s, "DELETE", path, otherCookie, "", "https://app.example.com"), 404)
	expectStatus(t, call(t, s, "DELETE", path, ownerCookie, "", "https://app.example.com"), 200)
	expectStatus(t, call(t, s, "POST", path, ownerCookie, "", "https://app.example.com"), 409)
	if actions != 1 || records.calls != 0 {
		t.Fatal("deleted project revocation lost private ownership boundary")
	}
}
