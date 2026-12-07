package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func helpOutput(t *testing.T, args ...string) string {
	t.Helper()
	var output bytes.Buffer
	// Invalid configuration and origin must not interfere with offline discovery.
	args = append([]string{"--config", "/missing/cli-profile.json", "--url", ":invalid"}, args...)
	if err := run(context.Background(), args, map[string]string{}, strings.NewReader(""), &output, &output, "test"); err != nil {
		t.Fatal(err)
	}
	return output.String()
}

func TestRootHelpShowsOnlyImmediateCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}, {"--help"}, {"-h"}} {
		out := helpOutput(t, args...)
		for _, name := range []string{"auth", "projects", "tenant", "config", "api", "xrpc", "health", "commands"} {
			if !strings.Contains(out, "  "+name+" ") {
				t.Fatalf("missing category %s: %s", name, out)
			}
		}
		for _, nested := range []string{"projects sync", "auth login", "skills propose-source", "tenant get-skill"} {
			if strings.Contains(out, nested) {
				t.Fatalf("root help includes nested command %s", nested)
			}
		}
	}
}

func TestGroupHelpUsesArgumentBoundariesAndIncludesLocalCommands(t *testing.T) {
	for _, args := range [][]string{{"auth"}, {"help", "auth"}, {"auth", "--help"}, {"auth", "-h"}} {
		out := helpOutput(t, args...)
		if !strings.Contains(out, "Usage: myctx auth <command>") {
			t.Fatal(out)
		}
		for _, name := range []string{"login", "status", "me", "logout"} {
			if !strings.Contains(out, "  "+name+" ") {
				t.Fatalf("missing auth command %s: %s", name, out)
			}
		}
		if strings.Contains(out, "projects") || strings.Contains(out, "auth me") {
			t.Fatal("group help is not scoped", out)
		}
	}
	for _, group := range []string{"projects", "skills", "tenant", "config", "api"} {
		out := helpOutput(t, group)
		if !strings.Contains(out, "Commands:") || strings.Contains(out, "  auth ") {
			t.Fatal(out)
		}
	}
}

func TestLeafHelpIsOfflineAndDoesNotListSiblings(t *testing.T) {
	for _, args := range [][]string{{"auth", "me", "--help"}, {"help", "auth", "me"}, {"auth", "login", "--help"}, {"projects", "delete", "--help"}, {"tenant", "resolve", "--help"}} {
		out := helpOutput(t, args...)
		if !strings.Contains(out, "Usage: myctx ") || strings.Contains(out, "Commands:") {
			t.Fatal(out)
		}
	}
	for _, args := range [][]string{{"help", "authentic"}, {"help", "auth", "missing"}, {"helpful", "--help"}} {
		var out bytes.Buffer
		if err := run(context.Background(), args, map[string]string{}, strings.NewReader(""), &out, &out, "test"); err == nil {
			t.Fatalf("unknown help path accepted: %v", args)
		}
	}
}
