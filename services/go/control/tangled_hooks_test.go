package control

import (
	"context"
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
