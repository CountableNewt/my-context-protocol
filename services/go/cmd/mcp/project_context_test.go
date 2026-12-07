package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/ataccount"
	"github.com/CountableNewt/my-context-protocol/services/go/mcp"
)

func TestExplainProjectContextKeepsCauseAndClassifiesReconnect(t *testing.T) {
	if explainProjectContext(nil) != nil {
		t.Fatal("success became an error")
	}
	wrapped := fmt.Errorf("resume: %w", ataccount.ErrReconnect)
	var known *mcp.ProjectContextError
	if err := explainProjectContext(wrapped); !errors.As(err, &known) || !errors.Is(err, ataccount.ErrReconnect) || known.Message == "" {
		t.Fatalf("reconnect was not explained: %v", err)
	}
	unknown := errors.New("unclassified")
	if err := explainProjectContext(unknown); err != unknown {
		t.Fatalf("unclassified cause was rewritten: %v", err)
	}
}
