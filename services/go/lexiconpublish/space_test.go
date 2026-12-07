package lexiconpublish

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/domainrecords"
)

func TestPrivateSpaceSchemasCoverStoredDataWithoutPublicGrants(t *testing.T) {
	schemas, err := LoadDirectory("../../../lexicons")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Schema{}
	for _, schema := range schemas {
		byName[schema.NSID] = schema
	}
	var declaration struct {
		Defs map[string]struct {
			Type        string   `json:"type"`
			Collections []string `json:"collections"`
		} `json:"defs"`
	}
	if err := json.Unmarshal(byName["dev.mycontextprotocol.space.project"].Record, &declaration); err != nil {
		t.Fatal(err)
	}
	main := declaration.Defs["main"]
	if main.Type != "space" {
		t.Fatal("private destination is not a Space declaration")
	}
	want := []string{domainrecords.Namespace + "manifest", domainrecords.Namespace + "manifestShard"}
	for _, definition := range domainrecords.SpaceRegistry() {
		want = append(want, definition.Collection)
		if byName[definition.Collection].NSID == "" {
			t.Fatalf("private projection has no published schema: %s", definition.Collection)
		}
	}
	slices.Sort(want)
	if !slices.Equal(main.Collections, want) {
		t.Fatalf("Space declaration differs from private projection collections: got %v want %v", main.Collections, want)
	}
	privateLog := byName[domainrecords.Namespace+"privateRequestLog"]
	var document struct {
		Defs map[string]struct {
			Record struct {
				Properties map[string]any `json:"properties"`
			} `json:"record"`
		} `json:"defs"`
	}
	if err := json.Unmarshal(privateLog.Record, &document); err != nil {
		t.Fatal(err)
	}
	properties := document.Defs["main"].Record.Properties
	for _, forbidden := range []string{"error_message", "request", "body", "authorization", "token"} {
		if _, exists := properties[forbidden]; exists {
			t.Fatalf("private request history exposes operational contents: %s", forbidden)
		}
	}
	for _, name := range []string{"data.authRecords", "space.authRecords"} {
		raw, err := os.ReadFile("../../../lexicons/dev.mycontextprotocol." + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var permissionSet struct {
			Defs map[string]struct {
				Permissions []struct {
					Resource  string `json:"resource"`
					Authority string `json:"authority"`
				} `json:"permissions"`
			} `json:"defs"`
		}
		if err := json.Unmarshal(raw, &permissionSet); err != nil {
			t.Fatal(err)
		}
		permissions := permissionSet.Defs["main"].Permissions
		if name == "data.authRecords" && len(permissions) != 0 {
			t.Fatal("retired permission set restored public write access")
		}
		if name == "space.authRecords" && (len(permissions) != 1 || permissions[0].Resource != "space" || permissions[0].Authority != "self") {
			t.Fatal("private permission set does not bind the owner's Space")
		}
	}
}

func TestOnlyExactPublicProjectGrantCanBeRetired(t *testing.T) {
	previous := []byte(`{"lexicon":1,"id":"dev.mycontextprotocol.data.authRecords","defs":{"main":{"type":"permission-set","title":"Public project records","detail":"Public copies may be replicated.","permissions":[{"type":"permission","resource":"repo","collection":["dev.mycontextprotocol.data.project"],"action":["create","update","delete"]}]}}}`)
	next, err := os.ReadFile("../../../lexicons/dev.mycontextprotocol.data.authRecords.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := Compatible(previous, next); err != nil {
		t.Fatal("reviewed revoke-all retirement was blocked", err)
	}
	for _, test := range []struct {
		name   string
		change func(map[string]any, map[string]any)
	}{
		{"new grants", func(_, n map[string]any) {
			n["permissions"] = []any{map[string]any{"type": "permission", "resource": "repo", "collection": []any{"dev.mycontextprotocol.data.project"}}}
		}},
		{"mixed resources", func(p, _ map[string]any) {
			p["permissions"] = append(p["permissions"].([]any), map[string]any{"type": "permission", "resource": "rpc", "lxm": []any{"dev.mycontextprotocol.project.getProject"}, "inheritAud": true})
		}},
		{"unknown resource", func(p, _ map[string]any) { p["permissions"].([]any)[0].(map[string]any)["resource"] = "future" }},
		{"unknown constraint", func(p, _ map[string]any) { p["permissions"].([]any)[0].(map[string]any)["future"] = true }},
		{"wildcard collections", func(p, _ map[string]any) { p["permissions"].([]any)[0].(map[string]any)["collection"] = []any{"*"} }},
		{"unrelated collection", func(p, _ map[string]any) {
			p["permissions"].([]any)[0].(map[string]any)["collection"] = []any{"app.bsky.feed.post"}
		}},
		{"unknown actions", func(p, _ map[string]any) { p["permissions"].([]any)[0].(map[string]any)["action"] = []any{"future"} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			var oldDoc, newDoc map[string]any
			_ = json.Unmarshal(previous, &oldDoc)
			_ = json.Unmarshal(next, &newDoc)
			test.change(oldDoc["defs"].(map[string]any)["main"].(map[string]any), newDoc["defs"].(map[string]any)["main"].(map[string]any))
			oldRaw, _ := json.Marshal(oldDoc)
			newRaw, _ := json.Marshal(newDoc)
			if err := Compatible(oldRaw, newRaw); err == nil {
				t.Fatal("retirement exception accepted unreviewed grants or constraints")
			}
		})
	}
	var oldDoc, newDoc map[string]any
	_ = json.Unmarshal(previous, &oldDoc)
	_ = json.Unmarshal(next, &newDoc)
	oldDoc["id"], newDoc["id"] = "dev.mycontextprotocol.other.authRecords", "dev.mycontextprotocol.other.authRecords"
	oldRaw, _ := json.Marshal(oldDoc)
	newRaw, _ := json.Marshal(newDoc)
	if err := Compatible(oldRaw, newRaw); err == nil {
		t.Fatal("retirement exception generalized to an unrelated permission set")
	}
}
