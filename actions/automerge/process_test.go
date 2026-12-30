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
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/internal/githubtest"
	"github.com/siyuan-note/bazaar/actions/util"
)

func TestProcessChangedMain(t *testing.T) {
	previous := githubContext
	githubContext = t.Context()
	t.Cleanup(func() { githubContext = previous })

	_, root, git := setUpRemote(t)
	if err := os.Mkdir(filepath.Join(root, "stage"), 0755); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{
		"plugins.txt": "alice/b\nalice/c\nbob/keep\n",
		"themes.txt":  "bob/theme\n",
		"icons.txt":   "", "templates.txt": "", "widgets.txt": "",
		"deprecated.json":    `{"plugins":{},"themes":{},"icons":{},"templates":{},"widgets":{}}`,
		"stage/plugins.json": `{"repos":[{"url":"alice/b@1234567","package":{"name":"taken"}},{"url":"alice/c@1234567"},{"url":"bob/keep@1234567"}]}`,
		"stage/themes.json":  `{"repos":[{"url":"bob/theme@1234567"}]}`,
	} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "update lists")
	git("push", "--quiet", "origin", "HEAD:main")
	before := git("rev-parse", "HEAD")

	var labels, comments []string
	var closed bool
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v3/repos/o/r/pulls/100", func(w http.ResponseWriter, r *http.Request) {
		githubtest.WriteJSON(t, w, http.StatusOK, testPR(100, "alice", testHeadSHA))
	})
	mux.HandleFunc("POST /api/v3/repos/o/r/issues/100/labels", func(w http.ResponseWriter, r *http.Request) {
		var names []string
		if err := json.NewDecoder(r.Body).Decode(&names); err != nil || len(names) != 1 {
			t.Errorf("unexpected labels: %v, %v", names, err)
			return
		}
		labels = append(labels, names[0])
		githubtest.WriteJSON(t, w, http.StatusOK, []github.Label{{Name: &names[0]}})
	})
	mux.HandleFunc("POST /api/v3/repos/o/r/issues/100/comments", func(w http.ResponseWriter, r *http.Request) {
		var comment github.IssueComment
		if err := json.NewDecoder(r.Body).Decode(&comment); err != nil {
			t.Error(err)
		}
		comments = append(comments, comment.GetBody())
		githubtest.WriteJSON(t, w, http.StatusCreated, comment)
	})
	mux.HandleFunc("PATCH /api/v3/repos/o/r/pulls/100", func(w http.ResponseWriter, r *http.Request) {
		var pr github.PullRequest
		if err := json.NewDecoder(r.Body).Decode(&pr); err != nil {
			t.Error(err)
		}
		closed = pr.GetState() == "closed"
		githubtest.WriteJSON(t, w, http.StatusOK, pr)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected API call: %s %s", r.Method, r.URL)
		http.NotFound(w, r)
	})
	s := session{client: githubtest.NewClient(t, mux), owner: "o", repo: "r", root: root, added: batchAdditions{}, perActor: map[string]int{}}
	conflict := []*util.MergeIntent{addIntent("alice/new", "TAKEN")}
	s.dryRun = true
	if s.process(100, conflict) || len(labels) != 0 {
		t.Fatal("dry run must not request a recheck")
	}
	s.dryRun = false
	if s.process(100, conflict) || !slices.Equal(labels, []string{"Check"}) || len(comments) != 0 || closed || git("rev-parse", "HEAD") != before {
		t.Fatalf("name conflict should only queue PR Check: labels=%v comments=%v closed=%v", labels, comments, closed)
	}

	intent := delistIntent("alice/a", "alice/b", "alice/c")
	intent.Entries[0].Type = "theme"
	if !s.process(100, []*util.MergeIntent{intent}) || !closed || !s.merged {
		t.Fatal("remaining packages should be delisted and the PR closed")
	}
	if got := git("show", "origin/main:plugins.txt"); got != "bob/keep" {
		t.Fatalf("remaining plugins = %q", got)
	}
	if got := git("log", "-1", "--format=%s", "origin/main"); got != "Delist 2 packages (#100)" {
		t.Fatalf("commit subject = %q", got)
	}
	if len(comments) != 2 || strings.Contains(comments[0], "alice/a") || !strings.Contains(comments[0], "alice/b") || !strings.Contains(comments[0], "alice/c") {
		t.Fatalf("unexpected audit: %v", comments)
	}
}
