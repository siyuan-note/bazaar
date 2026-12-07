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
	"fmt"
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

func prJSON(draft bool, state string, labels []string, author string) map[string]any {
	labelItems := make([]any, 0, len(labels))
	for _, label := range labels {
		labelItems = append(labelItems, map[string]any{"name": label})
	}
	return map[string]any{
		"number": 7,
		"draft":  draft,
		"state":  state,
		"user":   map[string]any{"login": author},
		"labels": labelItems,
	}
}

func filePage(names ...string) []any {
	out := make([]any, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]any{"filename": name, "status": "modified"})
	}
	return out
}

func TestParsePRNumber(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"", "0", "-1", "abc", "  "} {
		if _, err := parsePRNumber(raw); err == nil {
			t.Errorf("parsePRNumber(%q) should fail", raw)
		}
	}
	if n, err := parsePRNumber(" 42 "); err != nil || n != 42 {
		t.Fatalf("parsePRNumber(\" 42 \") = %d, %v", n, err)
	}
}

func TestSkipReason(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		pr   *github.PullRequest
		want string
	}{
		{
			name: "normal open PR",
			pr:   &github.PullRequest{State: github.Ptr("open")},
			want: "",
		},
		{
			name: "draft",
			pr:   &github.PullRequest{State: github.Ptr("open"), Draft: github.Ptr(true)},
			want: "is a draft",
		},
		{
			name: "closed",
			pr:   &github.PullRequest{State: github.Ptr("closed")},
			want: "is closed",
		},
		{
			name: "ci-skip label",
			pr: &github.PullRequest{
				State:  github.Ptr("open"),
				Labels: []*github.Label{{Name: github.Ptr("CI-Skip")}},
			},
			want: "has label ci-skip",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := skipReason(tt.pr); got != tt.want {
				t.Fatalf("skipReason = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFirstPRCheckOwnedPath(t *testing.T) {
	t.Parallel()

	codeOnly := []*github.CommitFile{
		{Filename: github.Ptr("actions/check/main.go")},
		{Filename: github.Ptr("README.md")},
	}
	if path, owned := firstPRCheckOwnedPath(codeOnly); owned {
		t.Fatalf("code-only PR should not be owned by PR Check, got %q", path)
	}

	withList := []*github.CommitFile{
		{Filename: github.Ptr("actions/check/main.go")},
		{Filename: github.Ptr("./plugins.txt")},
	}
	if path, owned := firstPRCheckOwnedPath(withList); !owned || path != "plugins.txt" {
		t.Fatalf("firstPRCheckOwnedPath = %q, %v; want plugins.txt, true", path, owned)
	}

	withStage := []*github.CommitFile{
		{Filename: github.Ptr(`stage\widgets.json`)},
	}
	if path, owned := firstPRCheckOwnedPath(withStage); !owned || path != "stage/widgets.json" {
		t.Fatalf("firstPRCheckOwnedPath = %q, %v; want stage/widgets.json, true", path, owned)
	}
}

func TestListChangedFilesPaginates(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/repos/o/r/pulls/7/files", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			writeJSON(w, http.StatusOK, filePage("two.go"))
			return
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s%s?page=2>; rel="next"`, "http://"+r.Host, r.URL.Path))
		writeJSON(w, http.StatusOK, filePage("one.go"))
	})

	files, err := listChangedFiles(context.Background(), newTestGitHubClient(t, mux), "o", "r", 7)
	if err != nil {
		t.Fatalf("listChangedFiles: %v", err)
	}
	var names []string
	for _, file := range files {
		names = append(names, file.GetFilename())
	}
	if want := []string{"one.go", "two.go"}; !slices.Equal(names, want) {
		t.Fatalf("files = %v, want %v", names, want)
	}
}

func TestRunWith(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// prStub 描述 PR #7 的当前状态；测试只关心「最终有没有发 POST 请求」。
	type prStub struct {
		prBody   map[string]any
		files    []any
		timeline []any // GET /issues/7/timeline
		pending  []string
		teams    []string
	}

	// newMux 按 stub 生成 handlers，返回的 posted 记录实际发出的审查请求。
	newMux := func(t *testing.T, stub prStub) (http.Handler, *[][]string) {
		t.Helper()
		var posted [][]string
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/pulls/7", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, stub.prBody)
		})
		mux.HandleFunc("/api/v3/repos/o/r/pulls/7/files", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, stub.files)
		})
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/timeline", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, stub.timeline)
		})
		mux.HandleFunc("/api/v3/repos/o/r/pulls/7/requested_reviewers", func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				users := make([]any, 0, len(stub.pending))
				for _, login := range stub.pending {
					users = append(users, map[string]any{"login": login})
				}
				teams := make([]any, 0, len(stub.teams))
				for _, name := range stub.teams {
					teams = append(teams, map[string]any{"name": name})
				}
				writeJSON(w, http.StatusOK, map[string]any{"users": users, "teams": teams})
				return
			}
			var payload github.ReviewersRequest
			_ = json.NewDecoder(r.Body).Decode(&payload)
			posted = append(posted, payload.Reviewers)
			writeJSON(w, http.StatusCreated, map[string]any{"users": []any{}, "teams": []any{}})
		})
		return mux, &posted
	}

	run := func(t *testing.T, stub prStub, logins []string) *[][]string {
		t.Helper()
		mux, posted := newMux(t, stub)
		if err := runWith(ctx, newTestGitHubClient(t, mux), "o", "r", 7, logins); err != nil {
			t.Fatalf("runWith: %v", err)
		}
		return posted
	}

	codePR := func() map[string]any { return prJSON(false, "open", nil, "contributor") }

	t.Run("code PR with no history gets reviewers", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{prBody: codePR(), files: filePage("actions/x.go", "README.md")},
			[]string{"maintainer", "contributor"})
		// 作者本人必须被排除
		if want := [][]string{{"maintainer"}}; !slices.EqualFunc(*posted, want, slices.Equal) {
			t.Fatalf("posted = %v, want %v", *posted, want)
		}
	})

	t.Run("package list PR is left to PR Check", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{prBody: codePR(), files: filePage("actions/x.go", "plugins.txt")}, []string{"maintainer"})
		if len(*posted) != 0 {
			t.Fatalf("posted = %v, want none", *posted)
		}
	})

	t.Run("deprecated registry PR is left to PR Check", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{prBody: codePR(), files: filePage("deprecated.json")}, []string{"maintainer"})
		if len(*posted) != 0 {
			t.Fatalf("posted = %v, want none", *posted)
		}
	})

	t.Run("draft PR is skipped", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{prBody: prJSON(true, "open", nil, "contributor"), files: filePage("actions/x.go")},
			[]string{"maintainer"})
		if len(*posted) != 0 {
			t.Fatalf("posted = %v, want none", *posted)
		}
	})

	t.Run("ci-skip PR is skipped", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{
			prBody: prJSON(false, "open", []string{skipLabel}, "contributor"),
			files:  filePage("actions/x.go"),
		}, []string{"maintainer"})
		if len(*posted) != 0 {
			t.Fatalf("posted = %v, want none", *posted)
		}
	})

	// 维护者手动配置过的 reviewer 列表不能被工作流改写。
	t.Run("pending reviewer means the list is managed", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{
			prBody:  codePR(),
			files:   filePage("actions/x.go"),
			pending: []string{"someone-else"},
		}, []string{"maintainer"})
		if len(*posted) != 0 {
			t.Fatalf("posted = %v, want none", *posted)
		}
	})

	t.Run("pending team also counts", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{
			prBody: codePR(),
			files:  filePage("actions/x.go"),
			teams:  []string{"maintainers"},
		}, []string{"maintainer"})
		if len(*posted) != 0 {
			t.Fatalf("posted = %v, want none", *posted)
		}
	})

	t.Run("removed review request stops the workflow", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{
			prBody:   codePR(),
			files:    filePage("actions/x.go"),
			timeline: []any{map[string]any{"event": "review_request_removed"}},
		}, []string{"maintainer"})
		if len(*posted) != 0 {
			t.Fatalf("posted = %v, want none", *posted)
		}
	})

	t.Run("timeline without removal still gets reviewers", func(t *testing.T) {
		t.Parallel()

		posted := run(t, prStub{
			prBody:   codePR(),
			files:    filePage("actions/x.go"),
			timeline: []any{map[string]any{"event": "labeled"}, map[string]any{"event": "review_requested"}},
		}, []string{"maintainer"})
		if want := [][]string{{"maintainer"}}; !slices.EqualFunc(*posted, want, slices.Equal) {
			t.Fatalf("posted = %v, want %v", *posted, want)
		}
	})
}

func TestInspectReviewerList(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// 分页：removed 事件在第二页也要被发现。
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/repos/o/r/pulls/7/requested_reviewers", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"users": []any{}, "teams": []any{}})
	})
	mux.HandleFunc("/api/v3/repos/o/r/issues/7/timeline", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "2" {
			writeJSON(w, http.StatusOK, []any{map[string]any{"event": "review_request_removed"}})
			return
		}
		w.Header().Set("Link", fmt.Sprintf(`<%s%s?page=2>; rel="next"`, "http://"+r.Host, r.URL.Path))
		writeJSON(w, http.StatusOK, []any{map[string]any{"event": "labeled"}})
	})

	got, err := inspectReviewerList(ctx, newTestGitHubClient(t, mux), "o", "r", 7)
	if err != nil {
		t.Fatalf("inspectReviewerList: %v", err)
	}
	if !got.ReviewRemoved || !got.handled() {
		t.Fatalf("state = %+v, want ReviewRemoved", got)
	}
}

func TestReviewerListStateReason(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		state reviewerListState
		want  string
	}{
		{name: "clean", state: reviewerListState{}, want: ""},
		{name: "pending", state: reviewerListState{PendingReviewers: 2}, want: "already has 2 pending reviewer(s), leaving the list as is"},
		{name: "removed", state: reviewerListState{ReviewRemoved: true}, want: "a review request was removed manually, leaving the list as is"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.state.reason(); got != tt.want {
				t.Fatalf("reason = %q, want %q", got, tt.want)
			}
			if handled := tt.state.handled(); handled != (tt.want != "") {
				t.Fatalf("handled = %v, want %v", handled, tt.want != "")
			}
		})
	}
}
