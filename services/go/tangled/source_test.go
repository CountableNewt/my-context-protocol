package tangled

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
)

func TestAuthenticatedSourceChangePreservesUnrelatedObjects(t *testing.T) {
	for _, action := range []string{"create", "update", "delete"} {
		t.Run(action, func(t *testing.T) {
			store, base, _ := gitFixture(t)
			original, _ := object.GetCommit(store, base)
			tree, _ := original.Tree()
			entries := append([]object.TreeEntry(nil), tree.Entries...)
			entries = append(entries, object.TreeEntry{Name: "untouched", Mode: filemode.Symlink, Hash: plumbing.NewHash(strings.Repeat("d", 40))})
			rootHash, _ := saveTree(store, entries)
			original.TreeHash = rootHash
			encoded := store.NewEncodedObject()
			original.Encode(encoded)
			base, _ = store.SetEncodedObject(encoded)
			source := "---\r\nname: Guide\r\n---\r\nExact authored update\r\n"
			path := "SKILL.md"
			if action == "create" {
				path = "new/SKILL.md"
			}
			request := sourceproposal.Request{OperationID: "11111111-1111-4111-8111-111111111111", Action: action, Path: path, ExpectedRevision: base.String()}
			if action != "create" {
				request.ExpectedChecksum = sourceproposal.Checksum([]byte("original"))
			}
			if action != "delete" {
				request.Source = &source
			}
			change := metadataChange(base)
			change.Source = &request
			change.Branch = request.Branch()
			pushes := 0
			var entryMints atomic.Int32
			var minting atomic.Bool
			var consumed sync.Map
			c := clientForEndpoint(t, "https://knot.example/repo/6fsyucgyitqeptzh2l665dyqwy", func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "bobbin.example" {
					expectedAuthorization := "Bearer bobbin-jwt"
					if strings.HasSuffix(req.URL.Path, "/org.tangled.temp.git.getEntry") {
						expectedAuthorization = req.Header.Get("Authorization")
						if !strings.HasPrefix(expectedAuthorization, "Bearer entry-jwt-") {
							t.Fatal("entry request lacked a distinct scoped JWT")
						}
						if _, replay := consumed.LoadOrStore(expectedAuthorization, true); replay {
							return response(http.StatusUnauthorized, []byte(`{"error":"TokenReplay"}`)), nil
						}
					}
					if req.Header.Get("Authorization") != expectedAuthorization {
						t.Fatal("private source lost authorization")
					}
					var value any
					switch req.URL.Path {
					case "/xrpc/org.tangled.temp.git.getBranch":
						value = map[string]any{"name": "main", "hash": base.String()}
					case "/xrpc/org.tangled.temp.git.listCommits":
						value = map[string]any{"commits": []any{map[string]any{"oid": base.String(), "tree": rootHash.String()}}}
					case "/xrpc/org.tangled.temp.git.getTree":
						out := []map[string]any{}
						for _, entry := range entries {
							size := 8
							if entry.Name == "untouched" {
								size = 12
							}
							out = append(out, map[string]any{"name": entry.Name, "mode": fmt.Sprintf("%07o", entry.Mode), "size": size})
						}
						value = map[string]any{"entries": out}
					case "/xrpc/org.tangled.temp.git.getEntry":
						for _, entry := range entries {
							if entry.Name == req.URL.Query().Get("path") {
								size := 8
								if entry.Name == "untouched" {
									size = 12
								}
								value = map[string]any{"name": entry.Name, "mode": fmt.Sprintf("%07o", entry.Mode), "oid": entry.Hash.String(), "size": size}
							}
						}
					case "/xrpc/org.tangled.temp.git.getBlob":
						if req.URL.Query().Get("ref") != base.String() || req.URL.Query().Get("path") != "SKILL.md" {
							t.Fatal("unpinned source read")
						}
						return response(200, []byte("original")), nil
					default:
						t.Fatal(req.URL)
					}
					b, _ := json.Marshal(value)
					return response(200, b), nil
				}
				if req.URL.Host != "knot.example" || req.Header.Get("Authorization") != "Bearer push-jwt" || (req.URL.Path != "/"+repoDID+"/info/refs" && req.URL.Path != "/"+repoDID+"/git-receive-pack") {
					t.Fatal("unexpected Git destination")
				}
				if strings.HasSuffix(req.URL.Path, "info/refs") {
					return advertisedGit(t, "git-receive-pack", map[string]plumbing.Hash{"refs/heads/main": base}), nil
				}
				if !strings.HasSuffix(req.URL.Path, "git-receive-pack") {
					t.Fatal("anonymous source fetch")
				}
				pushes++
				update := packp.NewReferenceUpdateRequest()
				if err := update.Decode(req.Body); err != nil {
					t.Fatal(err)
				}
				if update.Commands[0].Old != plumbing.ZeroHash || update.Commands[0].Name.String() != "refs/heads/"+request.Branch() {
					t.Fatal("existing branch rewritten")
				}
				if err := packfile.UpdateObjectStorage(store, update.Packfile); err != nil {
					t.Fatal(err)
				}
				commit, err := object.GetCommit(store, update.Commands[0].New)
				if err != nil {
					t.Fatal(err)
				}
				updated, _ := commit.Tree()
				untouched, err := updated.FindEntry("untouched")
				if err != nil || untouched.Hash != plumbing.NewHash(strings.Repeat("d", 40)) || untouched.Mode != filemode.Symlink {
					t.Fatal("unrelated object changed")
				}
				file, err := updated.File(path)
				if action == "delete" {
					if err == nil {
						t.Fatal("source not deleted")
					}
				} else {
					if err != nil {
						t.Fatal(err)
					}
					actual, _ := file.Contents()
					if actual != source {
						t.Fatal("authored bytes reconstructed", actual)
					}
				}
				if action == "create" {
					original, _ := updated.File("SKILL.md")
					actual, _ := original.Contents()
					if actual != "original" {
						t.Fatal("original overwritten")
					}
				}
				status := packp.ReportStatus{UnpackStatus: "ok", CommandStatuses: []*packp.CommandStatus{{ReferenceName: update.Commands[0].Name, Status: "ok"}}}
				var body bytes.Buffer
				status.Encode(&body)
				reply := response(200, body.Bytes())
				reply.Header.Set("Content-Type", "application/x-git-receive-pack-result")
				return reply, nil
			})
			c.ReadService = &ReadService{Origin: "https://bobbin.example", DID: bobbinDID}
			c.Tokens = tokenFunc(func(_ context.Context, actor, audience, method string) (string, error) {
				if !minting.CompareAndSwap(false, true) {
					return "", fmt.Errorf("concurrent rotating OAuth token mint")
				}
				defer minting.Store(false)
				if actor != actorDID {
					t.Fatal("wrong actor")
				}
				if audience == bobbinDID {
					if method == "org.tangled.temp.git.getEntry" {
						return fmt.Sprintf("entry-jwt-%d", entryMints.Add(1)), nil
					}
					return "bobbin-jwt", nil
				}
				return "push-jwt", nil
			})
			result, err := c.WriteAuthenticatedSourceBranch(context.Background(), change)
			if err != nil || pushes != 1 || result.Base != base.String() {
				t.Fatal(result, pushes, err)
			}
			if entryMints.Load() != int32(len(entries)) {
				t.Fatalf("getEntry request mints = %d, want %d", entryMints.Load(), len(entries))
			}
		})
	}
}
