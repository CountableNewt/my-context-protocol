package control

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/migrations"
	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
)

func TestSourceAPIRoutesPreserveNativeReceiptsAndAuthorization(t *testing.T) {
	for _, provider := range []string{"github", "tangled"} {
		for _, transport := range []string{"rest", "xrpc"} {
			t.Run(provider+"/"+transport, func(t *testing.T) {
				principal := principalFor(ownerID, false, "repository.getSource", "repository.proposeSourceChange", "repository.listSourceProposals")
				s := xrpcFixture(t, &principal)
				statements, err := migrations.SplitSQL(sourceproposal.MigrationSQL)
				if err != nil {
					t.Fatal(err)
				}
				for _, statement := range statements {
					if _, err = s.exec(context.Background(), statement); err != nil {
						t.Fatal(err)
					}
				}
				revision := strings.Repeat("a", 40)
				source := "---\r\nname: Guide\r\n---\r\nFull authored source.\r\n"
				operation := "11111111-1111-4111-8111-111111111111"
				receipt := map[string]any{"operation_id": operation, "provider": provider, "status": "proposed", "source_path": "guide/SKILL.md", "action": "create", "expected_revision": revision, "source_checksum": sourceproposal.Checksum([]byte(source)), "branch": "mycontext/source/" + operation}
				if provider == "github" {
					receipt["pull_request_url"] = "https://github.com/owner/repo/pull/1"
				} else {
					receipt["ticket_uri"] = "at://did:plc:owner/org.tangled.track.ticket/1"
					receipt["patch_uri"] = "at://did:plc:owner/org.tangled.review.patch/1"
					receipt["head_revision"] = strings.Repeat("b", 40)
				}
				reads, proposals := 0, 0
				s.cfg.ReadSource = func(_ context.Context, account, project, path, ref string) (map[string]any, error) {
					reads++
					if account != ownerID || project != projectID || ref != revision {
						t.Fatal("read callback received wrong ownership or revision", account, project, path, ref)
					}
					if path == "missing/SKILL.md" {
						return map[string]any{"path": path, "revision": ref, "exists": false, "checksum": nil, "source": nil}, nil
					}
					if path != "guide/SKILL.md" {
						t.Fatal(path)
					}
					return map[string]any{"path": path, "revision": ref, "exists": true, "source": source, "checksum": sourceproposal.Checksum([]byte(source))}, nil
				}
				s.cfg.ProposeSource = func(ctx context.Context, account, project string, input map[string]json.RawMessage) (map[string]any, error) {
					proposals++
					if account != ownerID || project != projectID {
						t.Fatal("wrong proposal owner", account, project)
					}
					if _, exists := input["project_id"]; exists {
						t.Fatal("XRPC routing identifier leaked into strict source payload")
					}
					request, err := sourceproposal.Parse(input)
					if err != nil || request.Source == nil || *request.Source != source || request.Path != "guide/SKILL.md" {
						t.Fatal(request, err)
					}
					if err = sourceproposal.Begin(ctx, s.db, project, request); err != nil {
						t.Fatal(err)
					}
					if err = sourceproposal.Complete(ctx, s.db, project, request, receipt); err != nil {
						t.Fatal(err)
					}
					return receipt, nil
				}
				body := map[string]any{"operation_id": operation, "action": "create", "path": "guide/SKILL.md", "expected_revision": revision, "source": source}
				route := "/projects/" + projectID
				if transport == "rest" {
					expectStatus(t, call(t, s, "GET", route+"/source?path=guide%2FSKILL.md&revision="+revision, otherCookie, "", ""), 404)
					expectStatus(t, call(t, s, "POST", route+"/source-proposals", ownerCookie, encode(body), "https://evil.example"), 403)
					expectStatus(t, call(t, s, "POST", route+"/source-proposals", otherCookie, encode(body), "https://app.example.com"), 404)
					expectStatus(t, call(t, s, "GET", route+"/source-proposals", otherCookie, "", ""), 404)
				} else {
					principal.AccountID = otherID
					expectStatus(t, apiCall(t, s, "GET", "repository.getSource?project_id="+projectID+"&path=guide%2FSKILL.md&revision="+revision, ""), 404)
					foreign := map[string]any{}
					for k, v := range body {
						foreign[k] = v
					}
					foreign["project_id"] = projectID
					expectStatus(t, apiCall(t, s, "POST", "repository.proposeSourceChange", encode(foreign)), 404)
					expectStatus(t, apiCall(t, s, "GET", "repository.listSourceProposals?project_id="+projectID, ""), 404)
					principal.AccountID = ownerID
					principal.Scopes = map[string]bool{}
					expectStatus(t, apiCall(t, s, "GET", "repository.getSource?project_id="+projectID+"&path=guide%2FSKILL.md&revision="+revision, ""), 403)
					principal = principalFor(ownerID, false, "repository.getSource", "repository.proposeSourceChange", "repository.listSourceProposals")
				}
				if reads != 0 || proposals != 0 {
					t.Fatal("unauthorized request reached provider callbacks")
				}
				for _, path := range []string{"guide/SKILL.md", "missing/SKILL.md"} {
					var view map[string]any
					if transport == "rest" {
						w := call(t, s, "GET", route+"/source?path="+url.QueryEscape(path)+"&revision="+revision, ownerCookie, "", "")
						expectStatus(t, w, http.StatusOK)
						view = object(t, w)
					} else {
						w := apiCall(t, s, "GET", "repository.getSource?project_id="+projectID+"&path="+url.QueryEscape(path)+"&revision="+revision, "")
						expectStatus(t, w, http.StatusOK)
						view = object(t, w)
					}
					if view["path"] != path || view["revision"] != revision {
						t.Fatal(view)
					}
					if path == "guide/SKILL.md" {
						if view["exists"] != true || view["source"] != source || view["checksum"] != sourceproposal.Checksum([]byte(source)) {
							t.Fatal(view)
						}
					} else if view["exists"] != false || view["source"] != nil || view["checksum"] != nil {
						t.Fatal("missing source contract", view)
					}
				}
				var proposed map[string]any
				if transport == "rest" {
					w := call(t, s, "POST", route+"/source-proposals", ownerCookie, encode(body), "https://app.example.com")
					expectStatus(t, w, 200)
					proposed = object(t, w)
				} else {
					body["project_id"] = projectID
					w := apiCall(t, s, "POST", "repository.proposeSourceChange", encode(body))
					expectStatus(t, w, 200)
					proposed = object(t, w)
				}
				for key, value := range receipt {
					if proposed[key] != value {
						t.Fatal("native proposal field lost", key, proposed)
					}
				}
				if reads != 2 || proposals != 1 {
					t.Fatal(reads, proposals)
				}
				var listed map[string]any
				if transport == "rest" {
					w := call(t, s, "GET", route+"/source-proposals?operation_id="+operation+"&limit=1&offset=0", ownerCookie, "", "")
					expectStatus(t, w, 200)
					listed = object(t, w)
				} else {
					w := apiCall(t, s, "GET", "repository.listSourceProposals?project_id="+projectID+"&operation_id="+operation+"&limit=1&offset=0", "")
					expectStatus(t, w, 200)
					listed = object(t, w)
				}
				items, ok := listed["proposals"].([]any)
				if !ok || len(items) != 1 {
					t.Fatal(listed)
				}
				item := items[0].(map[string]any)
				if item["operation_id"] != operation || item["status"] != "complete" {
					t.Fatal(item)
				}
				var stored map[string]any
				if err = json.Unmarshal([]byte(item["receipt_json"].(string)), &stored); err != nil {
					t.Fatal(err)
				}
				for key, value := range receipt {
					if stored[key] != value {
						t.Fatal("listed receipt lost provider identity", key, stored)
					}
				}
			})
		}
	}
}
