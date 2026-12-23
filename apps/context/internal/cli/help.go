package cli

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

type helpEntry struct{ name, description string }

// Human help includes local commands as well as API operations. The machine
// operation registry remains unchanged for agents that consume its JSON.
func helpEntries() []helpEntry {
	entries := []helpEntry{
		{"auth login", "Sign in through a browser or import a session"},
		{"auth status", "Show the selected profile's authentication status"},
		{"config show", "Show the selected profile's configuration"},
		{"config set", "Update the selected profile's configuration"},
		{"api operations", "List all API operations as JSON"},
		{"xrpc", "Call an XRPC method by NSID"},
		{"commands", "List all API operations as JSON"},
		{"version", "Show the CLI version"},
		{"help", "Show help for a command or category"},
	}
	for _, op := range discoverOperations() {
		entries = append(entries, helpEntry{op.Name, op.Description})
	}
	return entries
}

func isHelpGroup(path []string) bool {
	prefix := strings.Join(path, " ") + " "
	for _, entry := range helpEntries() {
		if strings.HasPrefix(entry.name, prefix) {
			return true
		}
	}
	return len(path) == 1 && path[0] == "xrpc"
}

var groupDescriptions = map[string]string{
	"auth": "Sign in and manage authentication", "config": "Manage CLI profiles and configuration",
	"dashboard": "View account analytics", "projects": "Manage projects and synchronization",
	"catalog": "Manage the active skill catalog", "repos": "Manage repository connections",
	"releases": "Inspect, validate and activate releases", "skills": "Read and update project guidelines",
	"runtime": "Manage runtime settings and assignments", "keys": "Manage tenant API keys",
	"logs": "Inspect request logs", "domains": "Manage custom domains",
	"tangled": "Discover and connect Tangled repositories", "github": "Discover and connect GitHub repositories",
	"publication": "Review and migrate private ATProto Spaces records", "admin": "Administer the platform",
	"feedback": "Report and triage guideline feedback", "tenant": "Call the tenant skill runtime",
	"api":     "Call the raw API or inspect operations",
	"webhook": "Manage signed Tangled push synchronization",
}

func writeHelp(output io.Writer, path []string) error {
	prefix := strings.Join(path, " ")
	children := map[string]string{}
	var description string
	for _, entry := range helpEntries() {
		if entry.name == prefix {
			description = entry.description
		}
		rest := entry.name
		if prefix != "" {
			if !strings.HasPrefix(rest, prefix+" ") {
				continue
			}
			rest = strings.TrimPrefix(rest, prefix+" ")
		}
		child, _, nested := strings.Cut(rest, " ")
		if nested {
			children[child] = groupDescriptions[child]
		} else {
			children[child] = entry.description
		}
	}
	if prefix != "" && description == "" && len(children) == 0 {
		return Usage("Unknown command " + prefix)
	}
	if prefix == "" {
		fmt.Fprintln(output, "MyContextCLI — agent-friendly MyContextProtocol CLI\n\nUsage: myctx <command> [flags]")
	} else {
		usage := "myctx " + prefix
		if len(children) > 0 {
			usage += " <command>"
		}
		switch prefix {
		case "api":
			usage = "myctx api METHOD /path"
		case "xrpc":
			usage += " NSID"
		case "help":
			usage += " [command...]"
		}
		fmt.Fprintf(output, "Usage: %s [flags]\n", usage)
		if description == "" {
			description = groupDescriptions[prefix]
		}
		if description != "" {
			fmt.Fprintf(output, "\n%s\n", description)
		}
		fmt.Fprintln(output)
	}
	if len(children) > 0 {
		fmt.Fprintln(output, "Commands:")
		names := make([]string, 0, len(children))
		for name := range children {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(output, "  %-20s %s\n", name, children[name])
		}
		commandPrefix := prefix
		if commandPrefix != "" {
			commandPrefix += " "
		}
		fmt.Fprintf(output, "\nRun myctx %s<command> --help for details.\n", commandPrefix)
	} else {
		switch prefix {
		case "auth login":
			fmt.Fprintln(output, "Login flags: --provider github|atproto --handle HANDLE_OR_DID\n             --service-did DID --no-browser --session-stdin")
		case "publication publish":
			fmt.Fprintln(output, "Migration flags: --project ID --data JSON|@file|-\nJSON fields: review_digest, private=true, public=false, space_uri, telemetry\nUse the exact digest and space_uri returned by publication review. Public publishing is unavailable.")
		case "config set":
			fmt.Fprintln(output, "Configuration flags: --url ORIGIN --web-url ORIGIN --project ID")
		case "auth status", "config show", "commands", "version", "help":
		default:
			fmt.Fprintln(output, "Request flags: --id ID --release-id ID --compiled-skill-id ID --key-id ID\n               --feedback-id ID --data JSON|@file|- --set field=JSON --query key=value")
		}
	}
	if prefix == "api" {
		fmt.Fprintln(output, "\nRequest flags: --data JSON|@file|- --set field=JSON --query key=value")
	}
	if len(path) > 0 && path[0] == "tenant" {
		fmt.Fprintln(output, "\nTenant flags: --tenant-url ORIGIN --tenant-key KEY | --tenant-token TOKEN")
	}
	fmt.Fprintln(output, "\nGlobal flags: --url ORIGIN --profile NAME --config FILE --project ID\n              --web-url ORIGIN --timeout 30s --compact --json")
	return nil
}
