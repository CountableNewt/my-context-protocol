package providerhub

import (
	"context"
	"encoding/json"
)

// SourceHandlers supplies provider-native authored-source operations.
type SourceHandlers struct {
	Propose func(context.Context, string, string, map[string]json.RawMessage) (map[string]any, error)
	Read    func(context.Context, string, string, string, string) (map[string]any, error)
}
