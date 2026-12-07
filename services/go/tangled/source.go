package tangled

import (
	"context"
	"errors"
	"github.com/CountableNewt/my-context-protocol/services/go/sourceproposal"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

// WriteAuthenticatedSourceBranch changes a single explicitly supplied authored
// file. Tree integrity is verified for each ancestor; untouched objects retain
// their original hashes, modes and bytes (including supporting package files).
func (c Client) WriteAuthenticatedSourceBranch(ctx context.Context, change MetadataChange) (MetadataBranch, error) {
	if change.Source == nil {
		return MetadataBranch{}, errors.New("source change is required")
	}
	return c.WriteAuthenticatedMetadataBranch(ctx, change)
}
func (c Client) writeAuthenticatedSource(ctx context.Context, change MetadataChange, store *memory.Storage, root []object.TreeEntry) (MetadataBranch, error) {
	r := *change.Source
	parts := strings.Split(r.Path, "/")
	if len(parts) > 32 {
		return MetadataBranch{}, errors.New("source path exceeds depth limit")
	}
	trees := [][]object.TreeEntry{root}
	parent := ""
	for _, part := range parts[:len(parts)-1] {
		current := trees[len(trees)-1]
		var found *object.TreeEntry
		for i := range current {
			if current[i].Name == part {
				found = &current[i]
				break
			}
		}
		var entries []object.TreeEntry
		if found != nil {
			if found.Mode != filemode.Dir {
				return MetadataBranch{}, errors.New("source parent is not a directory")
			}
			if parent != "" {
				parent += "/"
			}
			parent += part
			var err error
			entries, err = c.authenticatedTree(ctx, change, parent, found.Hash, store)
			if err != nil {
				return MetadataBranch{}, err
			}
		} else {
			if r.Action != "create" {
				return MetadataBranch{}, errors.New("source parent does not exist")
			}
			if parent != "" {
				parent += "/"
			}
			parent += part
		}
		trees = append(trees, entries)
	}
	leaf := parts[len(parts)-1]
	entries := trees[len(trees)-1]
	var prior *object.TreeEntry
	for i := range entries {
		if entries[i].Name == leaf {
			prior = &entries[i]
			break
		}
	}
	var original []byte
	if prior != nil {
		if prior.Mode != filemode.Regular && prior.Mode != filemode.Executable {
			return MetadataBranch{}, errors.New("source is not a regular file")
		}
		const method = "org.tangled.temp.git.getBlob"
		response, err := c.serviceRequest(ctx, change.ActorDID, method, url.Values{"repo": {change.RepositoryDID}, "ref": {change.ExpectedBase}, "path": {r.Path}})
		if err != nil {
			return MetadataBranch{}, err
		}
		if response.StatusCode != http.StatusOK {
			response.Body.Close()
			return MetadataBranch{}, &StatusError{response.StatusCode, method}
		}
		original, err = io.ReadAll(io.LimitReader(response.Body, (512<<10)+1))
		response.Body.Close()
		if err != nil || len(original) > 512<<10 {
			return MetadataBranch{}, errors.New("source exceeds limit or was interrupted")
		}
		if plumbing.ComputeHash(plumbing.BlobObject, original) != prior.Hash {
			return MetadataBranch{}, errors.New("source blob integrity mismatch")
		}
	}
	if err := r.CheckOriginal(original, prior != nil); err != nil {
		return MetadataBranch{}, err
	}
	if r.Source != nil && string(original) == *r.Source {
		return MetadataBranch{}, errors.New("source already matches")
	}
	objects := []plumbing.Hash{}
	if r.Action == "delete" {
		filtered := []object.TreeEntry{}
		for _, entry := range entries {
			if entry.Name != leaf {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	} else {
		blob := store.NewEncodedObject()
		blob.SetType(plumbing.BlobObject)
		blob.SetSize(int64(len(*r.Source)))
		writer, err := blob.Writer()
		if err != nil {
			return MetadataBranch{}, err
		}
		if _, err = io.WriteString(writer, *r.Source); err != nil {
			return MetadataBranch{}, err
		}
		if err = writer.Close(); err != nil {
			return MetadataBranch{}, err
		}
		hash, err := store.SetEncodedObject(blob)
		if err != nil {
			return MetadataBranch{}, err
		}
		mode := filemode.Regular
		if prior != nil {
			mode = prior.Mode
		}
		entries = replaceTreeEntry(entries, object.TreeEntry{Name: leaf, Mode: mode, Hash: hash})
		objects = append(objects, hash)
	}
	treeHash, err := saveTree(store, entries)
	if err != nil {
		return MetadataBranch{}, err
	}
	objects = append(objects, treeHash)
	for depth := len(trees) - 2; depth >= 0; depth-- {
		entries := append([]object.TreeEntry(nil), trees[depth]...)
		entries = replaceTreeEntry(entries, object.TreeEntry{Name: parts[depth], Mode: filemode.Dir, Hash: treeHash})
		treeHash, err = saveTree(store, entries)
		if err != nil {
			return MetadataBranch{}, err
		}
		objects = append(objects, treeHash)
	}
	signature := object.Signature{Name: "MyContextProtocol", Email: "source@mycontextprotocol.dev", When: change.CommitTime.UTC()}
	commit := object.Commit{Author: signature, Committer: signature, Message: r.ProposalTitle() + "\n\nMyContextProtocol operation: " + r.OperationID + "\n", TreeHash: treeHash, ParentHashes: []plumbing.Hash{plumbing.NewHash(change.ExpectedBase)}}
	encoded := store.NewEncodedObject()
	if err = commit.Encode(encoded); err != nil {
		return MetadataBranch{}, err
	}
	head, err := store.SetEncodedObject(encoded)
	if err != nil {
		return MetadataBranch{}, err
	}
	objects = append(objects, head)
	repo, err := c.ResolveRepository(ctx, change.RepositoryDID)
	if err != nil {
		return MetadataBranch{}, err
	}
	return c.pushMetadataBranch(ctx, change, repo, store, plumbing.NewHash(change.ExpectedBase), head, objects)
}

func (c Client) ReadAuthenticatedSource(ctx context.Context, actor, repository, branch, path, revision string) (map[string]any, error) {
	if err := sourceproposal.ValidateRead(path, revision); err != nil {
		return nil, err
	}
	if revision == "" {
		var err error
		revision, err = c.authenticatedBranch(ctx, actor, repository, branch)
		if err != nil {
			return nil, err
		}
	}
	const method = "org.tangled.temp.git.getBlob"
	response, err := c.serviceRequest(ctx, actor, method, url.Values{"repo": {repository}, "ref": {revision}, "path": {path}})
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusNotFound {
		response.Body.Close()
		return map[string]any{"path": path, "revision": revision, "exists": false, "checksum": nil, "source": nil}, nil
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, &StatusError{response.StatusCode, method}
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, (512<<10)+1))
	response.Body.Close()
	if err != nil || len(content) > 512<<10 || !utf8.Valid(content) {
		return nil, errors.New("source exceeds limit or is not UTF-8")
	}
	const entryMethod = "org.tangled.temp.git.getEntry"
	response, err = c.serviceRequest(ctx, actor, entryMethod, url.Values{"repo": {repository}, "ref": {revision}, "path": {path}})
	if err != nil {
		return nil, err
	}
	var entry struct{ OID, Mode string }
	if err = decodeResponse(response, entryMethod, &entry); err != nil {
		return nil, err
	}
	if entry.Mode != "100644" && entry.Mode != "0100644" && entry.Mode != "100755" && entry.Mode != "0100755" {
		return nil, errors.New("source is not a regular file")
	}
	if plumbing.ComputeHash(plumbing.BlobObject, content).String() != entry.OID {
		return nil, errors.New("source blob integrity mismatch")
	}
	return map[string]any{"path": path, "revision": revision, "exists": true, "checksum": sourceproposal.Checksum(content), "source": string(content)}, nil
}
