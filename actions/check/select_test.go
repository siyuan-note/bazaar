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
	"net/http"
	"testing"
	"time"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/internal/githubtest"
)

func TestSelectRequestedCheck(t *testing.T) {
	t.Parallel()

	pr := func(number int, draft bool, labels ...string) *github.PullRequest {
		p := &github.PullRequest{
			Number: new(number), Draft: new(draft),
			Head: &github.PullRequestBranch{SHA: new("head"), Repo: &github.Repository{FullName: new("author/repo")}},
			Base: &github.PullRequestBranch{SHA: new("base")},
		}
		for _, label := range labels {
			p.Labels = append(p.Labels, &github.Label{Name: new(label)})
		}
		return p
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v3/repos/o/r/pulls", func(w http.ResponseWriter, r *http.Request) {
		githubtest.WriteJSON(t, w, http.StatusOK, []*github.PullRequest{
			pr(1, false, "ci-passed", "Check"),
			pr(2, false, "ci-passed"),
			pr(3, true, "ci-passed", "Check"),
			pr(4, false, "ci-passed", "Check", "ci-skip"),
			pr(5, false, "ci-passed", "manual-review"),
		})
	})
	prs, err := listOpenPRsForSelect(t.Context(), githubtest.NewClient(t, mux), "o", "r")
	if err != nil || len(prs) != 2 || prs[0].GetNumber() != 1 || prs[1].GetNumber() != 5 {
		t.Fatalf("unexpected selection: %v, %v", prs, err)
	}
	c, include := evaluateSelectPR(t.Context(), "o", "r", prs[0], time.Now(), false)
	if !include || !c.entry.CheckRequested || c.entry.Number != 1 || c.entry.HeadSHA != "head" || c.entry.BaseSHA != "base" {
		t.Fatalf("requested check not queued: %+v", c)
	}
	if cmpSelectCandidate(c, selectCandidate{fpChanged: true}) >= 0 {
		t.Fatal("explicit checks should run before normal retries")
	}
	if _, include := evaluateSelectPR(t.Context(), "o", "r", prs[1], time.Now(), true); include {
		t.Fatal("passed PR under manual review should only be considered for stale closure")
	}
}
