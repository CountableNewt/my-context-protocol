package domains

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CountableNewt/my-context-protocol/services/go/turso"
)

func assignedDomain(t *testing.T) *Service {
	t.Helper()
	s, _, _, _ := fixture(t)
	if _, err := s.Set(context.Background(), "PROJECT", "mcp.example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Execute(context.Background(), turso.Statement{SQL: "UPDATE projects SET custom_domain_verified_at=123 WHERE id='PROJECT'"}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRemoveDomainDetachesOnlyProjectAssociation(t *testing.T) {
	s := assignedDomain(t)
	calls := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.URL.Path != "/v9/projects/project/domains/mcp.example.com" || r.URL.Query().Get("teamId") != "team" || r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("wrong scoped request", r.URL, r.Header)
		}
		if r.Method == "GET" {
			json.NewEncoder(w).Encode(domain{Name: "mcp.example.com", ProjectID: "project"})
			return
		}
		if r.Method != "DELETE" {
			t.Error("unexpected mutation", r.Method)
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	s.api = server.URL
	result, err := s.Remove(context.Background(), "PROJECT")
	if err != nil || result["hostname"] != nil || result["verified"] != false {
		t.Fatal(result, err)
	}
	project, err := s.load(context.Background(), "PROJECT")
	if err != nil || project.host != "" || project.token != "" || project.verified {
		t.Fatal(project, err)
	}
	if len(calls) != 2 {
		t.Fatal(calls)
	}
	if _, err = s.Remove(context.Background(), "PROJECT"); err != nil || len(calls) != 2 {
		t.Fatal("repeat removal reached provider", calls, err)
	}
}

func TestRemoveDomainMissingProviderAssociationIsRetryable(t *testing.T) {
	for _, missingAt := range []string{"GET", "DELETE"} {
		t.Run(missingAt, func(t *testing.T) {
			s := assignedDomain(t)
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Method == missingAt {
					w.WriteHeader(404)
					return
				}
				json.NewEncoder(w).Encode(domain{Name: "mcp.example.com", ProjectID: "project"})
			}))
			defer server.Close()
			s.api = server.URL
			result, err := s.Remove(context.Background(), "PROJECT")
			if err != nil || result["hostname"] != nil {
				t.Fatal(result, err)
			}
			want := 1
			if missingAt == "DELETE" {
				want = 2
			}
			if calls != want {
				t.Fatal(calls, want)
			}
		})
	}
}

func TestRemoveDomainProviderUncertaintyPreservesLocalRouting(t *testing.T) {
	for _, scenario := range []string{"get-failure", "delete-failure", "wrong-association", "bad-json", "redirect"} {
		t.Run(scenario, func(t *testing.T) {
			s := assignedDomain(t)
			before, _ := s.load(context.Background(), "PROJECT")
			deleted := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "DELETE" {
					deleted = true
					if scenario == "delete-failure" {
						w.WriteHeader(503)
						return
					}
				}
				switch scenario {
				case "get-failure":
					w.WriteHeader(503)
				case "wrong-association":
					json.NewEncoder(w).Encode(domain{Name: "mcp.example.com", ProjectID: "other"})
				case "bad-json":
					w.Write([]byte("invalid json"))
				case "redirect":
					w.Header().Set("Location", "https://elsewhere.invalid")
					w.WriteHeader(302)
				default:
					json.NewEncoder(w).Encode(domain{Name: "mcp.example.com", ProjectID: "project"})
				}
			}))
			defer server.Close()
			s.api = server.URL
			if _, err := s.Remove(context.Background(), "PROJECT"); err == nil {
				t.Fatal("uncertain detach reported successful")
			}
			after, err := s.load(context.Background(), "PROJECT")
			if err != nil || *before != *after {
				t.Fatal("changed local routing", before, after, err)
			}
			if scenario != "delete-failure" && deleted {
				t.Fatal("deleted unconfirmed association")
			}
		})
	}
}

func TestRemoveDomainDoesNotClearConcurrentReplacement(t *testing.T) {
	s := assignedDomain(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" {
			_, err := s.db.Execute(context.Background(), turso.Statement{SQL: "UPDATE projects SET custom_domain='new.example.com',custom_domain_verification_token='new-token' WHERE id='PROJECT'"})
			if err != nil {
				t.Error(err)
			}
			w.WriteHeader(204)
			return
		}
		json.NewEncoder(w).Encode(domain{Name: "mcp.example.com", ProjectID: "project"})
	}))
	defer server.Close()
	s.api = server.URL
	_, err := s.Remove(context.Background(), "PROJECT")
	var failure *Error
	if !errors.As(err, &failure) || failure.Status != 409 {
		t.Fatal(err)
	}
	current, err := s.load(context.Background(), "PROJECT")
	if err != nil || current.host != "new.example.com" || current.token != "new-token" {
		t.Fatal(current, err)
	}
}

func TestRemoveDomainMissingProject(t *testing.T) {
	s, _, _, _ := fixture(t)
	_, err := s.Remove(context.Background(), "MISSING")
	var failure *Error
	if !errors.As(err, &failure) || failure.Status != 404 || !strings.Contains(failure.Message, "Project") {
		t.Fatal(err)
	}
}
