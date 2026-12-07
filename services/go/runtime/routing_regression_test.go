package runtime

import (
	"encoding/json"
	"os"
	"sort"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The fixture preserves the nine published policies and original frontmatter
// from samclemente.me/skills revision 479c7cebcde70922655aa38804952a94f01030db.
// Keeping descriptions matters: broad description overlap caused the original
// false positives even when the authored activation policy was more specific.
func issue44Snapshot(t *testing.T) Snapshot {
	t.Helper()
	policyBytes, err := os.ReadFile("testdata/issue44/skills.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var policy struct {
		Skills map[string]struct {
			Metadata struct {
				Kind        string
				Scope       string
				Activation  Activation
				AvoidWhen   []string `yaml:"avoid_when"`
				Enforcement string
				Priority    int
				Requires    []struct {
					Capability string
					Required   bool
					OnMissing  string `yaml:"on_missing"`
				}
			}
		}
	}
	if err := yaml.Unmarshal(policyBytes, &policy); err != nil {
		t.Fatal(err)
	}
	frontmatterBytes, err := os.ReadFile("testdata/issue44/frontmatter.json")
	if err != nil {
		t.Fatal(err)
	}
	var frontmatter map[string]string
	if err := json.Unmarshal(frontmatterBytes, &frontmatter); err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(policy.Skills))
	for id := range policy.Skills {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) != 9 || len(frontmatter) != 9 {
		t.Fatalf("expected exact nine-skill publication fixture: policies=%d frontmatter=%d", len(ids), len(frontmatter))
	}
	documents := make([]*Document, 0, len(ids))
	for _, id := range ids {
		metadata := policy.Skills[id].Metadata
		var source struct{ Name, Description string }
		if err := yaml.Unmarshal([]byte(frontmatter[id]), &source); err != nil {
			t.Fatal(err)
		}
		if source.Name != id || source.Description == "" {
			t.Fatalf("missing original frontmatter for %s", id)
		}
		d := doc(id, metadata.Activation.Mode, metadata.Kind, metadata.Scope)
		d.Name, d.Description = source.Name, source.Description
		d.Activation, d.AvoidWhen = metadata.Activation, metadata.AvoidWhen
		d.Enforcement, d.Priority = metadata.Enforcement, metadata.Priority
		for _, requirement := range metadata.Requires {
			d.Requires = append(d.Requires, Requirement{Capability: requirement.Capability, Required: requirement.Required, OnMissing: requirement.OnMissing})
		}
		documents = append(documents, d)
	}
	return snapshot(documents...)
}

func TestPublishedSkillRoutingPositiveAndNegativeScenarios(t *testing.T) {
	s := issue44Snapshot(t)
	for _, tc := range []struct {
		id       string
		positive string
		negative string
	}{
		{"tangled-workflow", "Track implementation and prepare a Tangled PR", "What is 17 plus 25?"},
		{"skills-feedback-loop", "Review observed missing or misrouted guidance", "Implement an ordinary endpoint"},
		{"skills-contribution-workflow", "Improve a reusable skill", "Fix application code"},
		{"mycontext-skill-maintenance", "Synchronize and activate with myctx", "Author a local skill"},
		{"release-verification", "Verify deployed revision and promotion", "Change application code"},
		{"sqlite-operations", "Diagnose SQLite lock contention and backup/restore", "Read existing SQLite data"},
		{"supabase-best-practices", "Design a Postgres schema/migration", "Diagnose SQLite lock contention in a SQLite-only project"},
		{"swift-strict-concurrency", "Repair Swift 6 diagnostics", "Explain concurrency concepts"},
		{"ui-grammar", "Fix capitalization and count-driven grammar", "Change layout and colors"},
	} {
		for _, positive := range []bool{true, false} {
			request := tc.negative
			if positive {
				request = tc.positive
			}
			t.Run(tc.id+"/"+request, func(t *testing.T) {
				r, err := Resolve(s, ResolveInput{
					Request:        request,
					Context:        Context{Repository: "samclemente.me/skills", Workspace: "Stygian Tech", Task: request},
					AvailableTools: []Tool{{Server: "source", Name: "read"}, {Server: "command", Name: "execute"}},
				})
				if err != nil {
					t.Fatal(err)
				}
				selected := false
				for _, skill := range append(r.ActiveSkills, r.SuggestedTaskSkills...) {
					selected = selected || skill.ID == tc.id
				}
				if selected != positive {
					t.Fatalf("skill %s selected=%v, want %v; trace=%+v", tc.id, selected, positive, r.ResolutionTrace)
				}
				if (request == "Change layout and colors" || request == "What is 17 plus 25?") && len(r.ActiveSkills)+len(r.SuggestedTaskSkills) != 0 {
					t.Fatalf("unrelated request selected skills: active=%+v suggested=%+v", r.ActiveSkills, r.SuggestedTaskSkills)
				}
			})
		}
	}
}
