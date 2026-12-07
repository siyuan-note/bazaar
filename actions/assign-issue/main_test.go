// SiYuan community bazaar.
// Copyright (c) 2021-present, b3log.org
//
// Bazaar is licensed under Mulan PSL v2.
// You can use this software according to the terms and conditions of the Mulan PSL v2.
// You may obtain a copy of Mulan PSL v2 at:
//         http://license.coscl.org.cn/MulanPSL2
// THIS SOFTWARE IS PROVIDED ON AN "AS IS" BASIS, WITHOUT WARRANTIES OF ANY KIND, EITHER EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO NON-INFRINGEMENT, MERCHANTABILITY OR FIT FOR A PARTICULAR PURPOSE.
// See the Mulan PSL v2 for more details.

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/go-github/v89/github"
)

func newTestGitHubClient(t *testing.T, handler http.Handler) *github.Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client, err := github.NewClient(github.WithEnterpriseURLs(srv.URL, srv.URL))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestPickMaintainers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		primary  string
		fallback string
		want     []string
	}{
		{
			name:     "primary wins",
			primary:  "alice, bob",
			fallback: "carol",
			want:     []string{"alice", "bob"},
		},
		{
			name:     "fallback when primary is blank",
			primary:  " , ",
			fallback: "carol, Dave",
			want:     []string{"carol", "Dave"},
		},
		{
			name:     "both empty",
			primary:  "",
			fallback: " ",
			want:     nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := pickMaintainers(tt.primary, tt.fallback); !slices.Equal(got, tt.want) {
				t.Fatalf("pickMaintainers(%q, %q) = %v, want %v", tt.primary, tt.fallback, got, tt.want)
			}
		})
	}
}

func TestAssigneeCandidates(t *testing.T) {
	t.Parallel()

	t.Run("keeps everyone when nobody is assigned yet", func(t *testing.T) {
		t.Parallel()
		got := assigneeCandidates(
			[]string{"Alice", "bob", "carol", "dave"},
			map[string]struct{}{},
		)
		want := []string{"Alice", "bob", "carol", "dave"}
		if !slices.Equal(got, want) {
			t.Fatalf("assigneeCandidates = %v, want %v", got, want)
		}
	})

	t.Run("drops already assigned logins case-insensitively", func(t *testing.T) {
		t.Parallel()
		got := assigneeCandidates(
			[]string{"Alice", "bob", "carol", "dave"},
			map[string]struct{}{"carol": {}},
		)
		want := []string{"Alice", "bob", "dave"}
		if !slices.Equal(got, want) {
			t.Fatalf("assigneeCandidates = %v, want %v", got, want)
		}
	})

	t.Run("caps at the GitHub assignee limit", func(t *testing.T) {
		t.Parallel()
		logins := make([]string, 0, maxAssignees+2)
		for i := 0; i < maxAssignees+2; i++ {
			logins = append(logins, string(rune('a'+i)))
		}
		got := assigneeCandidates(logins, nil)
		if len(got) != maxAssignees {
			t.Fatalf("len(assigneeCandidates) = %d, want %d", len(got), maxAssignees)
		}
	})
}

func TestHasLabel(t *testing.T) {
	t.Parallel()

	issue := &github.Issue{Labels: []*github.Label{{Name: github.Ptr("stage-fail")}}}
	if !hasLabel(issue, "Stage-Fail") {
		t.Fatal("label lookup should be case-insensitive")
	}
	if hasLabel(issue, "bug") {
		t.Fatal("unexpected label match")
	}
	if hasLabel(&github.Issue{}, "stage-fail") {
		t.Fatal("empty issue should not match")
	}
}

func issueJSON(state string, author string, labels, assignees []string) map[string]any {
	labelItems := make([]any, 0, len(labels))
	for _, label := range labels {
		labelItems = append(labelItems, map[string]any{"name": label})
	}
	assigneeItems := make([]any, 0, len(assignees))
	for _, login := range assignees {
		assigneeItems = append(assigneeItems, map[string]any{"login": login})
	}
	return map[string]any{
		"number":    7,
		"state":     state,
		"user":      map[string]any{"login": author},
		"labels":    labelItems,
		"assignees": assigneeItems,
	}
}

func TestAssignMaintainers(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("normal issue gets the maintainers", func(t *testing.T) {
		t.Parallel()

		var posted []string
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, issueJSON("open", "author", nil, nil))
		})
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/assignees", func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Assignees []string `json:"assignees"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			posted = payload.Assignees
			writeJSON(w, http.StatusCreated, issueJSON("open", "author", nil, posted))
		})

		if err := assignMaintainers(ctx, newTestGitHubClient(t, mux), "o", "r", 7, []string{"author", "alice", "bob"}); err != nil {
			t.Fatalf("assignMaintainers: %v", err)
		}
		want := []string{"author", "alice", "bob"}
		if !slices.Equal(posted, want) {
			t.Fatalf("posted assignees = %v, want %v", posted, want)
		}
	})

	t.Run("stage-fail issue is skipped", func(t *testing.T) {
		t.Parallel()

		assigned := false
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, issueJSON("open", "author", []string{stageFailLabel}, nil))
		})
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/assignees", func(w http.ResponseWriter, r *http.Request) {
			assigned = true
			writeJSON(w, http.StatusCreated, issueJSON("open", "author", nil, nil))
		})

		if err := assignMaintainers(ctx, newTestGitHubClient(t, mux), "o", "r", 7, []string{"alice"}); err != nil {
			t.Fatalf("assignMaintainers: %v", err)
		}
		if assigned {
			t.Fatal("stage-fail issue must not be assigned")
		}
	})

	t.Run("issue with existing assignee is skipped", func(t *testing.T) {
		t.Parallel()

		assigned := false
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, issueJSON("open", "author", nil, []string{"someone"}))
		})
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/assignees", func(w http.ResponseWriter, r *http.Request) {
			assigned = true
			writeJSON(w, http.StatusCreated, issueJSON("open", "author", nil, nil))
		})

		if err := assignMaintainers(ctx, newTestGitHubClient(t, mux), "o", "r", 7, []string{"alice"}); err != nil {
			t.Fatalf("assignMaintainers: %v", err)
		}
		if assigned {
			t.Fatal("manually assigned issue must not be overridden")
		}
	})

	t.Run("closed issue is skipped", func(t *testing.T) {
		t.Parallel()

		assigned := false
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, issueJSON("closed", "author", nil, nil))
		})
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/assignees", func(w http.ResponseWriter, r *http.Request) {
			assigned = true
			writeJSON(w, http.StatusCreated, issueJSON("closed", "author", nil, nil))
		})

		if err := assignMaintainers(ctx, newTestGitHubClient(t, mux), "o", "r", 7, []string{"alice"}); err != nil {
			t.Fatalf("assignMaintainers: %v", err)
		}
		if assigned {
			t.Fatal("closed issue must not be assigned")
		}
	})

	t.Run("invalid login falls back to one by one", func(t *testing.T) {
		t.Parallel()

		var attempted [][]string
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, issueJSON("open", "author", nil, nil))
		})
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/assignees", func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				Assignees []string `json:"assignees"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			logins := payload.Assignees
			attempted = append(attempted, logins)
			if slices.Contains(logins, "ghost") {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"message": "Validation Failed"})
				return
			}
			writeJSON(w, http.StatusCreated, issueJSON("open", "author", nil, logins))
		})

		if err := assignMaintainers(ctx, newTestGitHubClient(t, mux), "o", "r", 7, []string{"alice", "ghost"}); err != nil {
			t.Fatalf("assignMaintainers: %v", err)
		}
		want := [][]string{{"alice", "ghost"}, {"alice"}, {"ghost"}}
		if !slices.EqualFunc(attempted, want, func(a, b []string) bool { return slices.Equal(a, b) }) {
			t.Fatalf("attempts = %v, want %v", attempted, want)
		}
	})
}
