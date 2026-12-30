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
	"slices"
	"testing"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

func TestDecideAdd(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{
		"plugin": {"alice/existing", "bob/other"},
	})

	t.Run("happy path", func(t *testing.T) {
		verdict, _ := decide(addIntent("alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if verdict != reasonAdd {
			t.Fatalf("want add, got %s", verdict)
		}
	})

	t.Run("owner mismatch", func(t *testing.T) {
		verdict, _ := decide(addIntent("bob/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if verdict != reasonAddOwnerMismatch {
			t.Fatalf("want owner mismatch, got %s", verdict)
		}
	})

	t.Run("owner not listed yet", func(t *testing.T) {
		verdict, _ := decide(addIntent("carol/new", "siyuan-new"), testPR(100, "carol", testHeadSHA), lists, nil, decideOptions{})
		if verdict != reasonAddOwnerUnlisted {
			t.Fatalf("want unlisted owner, got %s", verdict)
		}
	})

	t.Run("repo already listed", func(t *testing.T) {
		verdict, _ := decide(addIntent("Alice/Existing", "siyuan-existing"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if verdict != reasonAlreadyApplied {
			t.Fatalf("want already applied, got %s", verdict)
		}
	})

	t.Run("package name taken by concurrent PR", func(t *testing.T) {
		occupied := map[string]struct{}{"siyuan-new": {}}
		verdict, _ := decide(addIntent("alice/new", "SiYuan-New"), testPR(100, "alice", testHeadSHA), lists, occupied, decideOptions{})
		if verdict != reasonAddNameOccupied || verdict.action != actionRecheck {
			t.Fatalf("want name occupied (case-insensitive), got %s", verdict)
		}
	})

	t.Run("case-insensitive owner match", func(t *testing.T) {
		verdict, _ := decide(addIntent("Alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if verdict != reasonAdd {
			t.Fatalf("want add, got %s", verdict)
		}
	})

	t.Run("staging window still open", func(t *testing.T) {
		// 列表已写入但 Stage 未跑完：占用集滞后，允许 add 会放过同名包并发。
		verdict, _ := decide(addIntent("alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{stagingPending: true})
		if verdict != reasonAddStagePending || verdict.action != actionSkip {
			t.Fatalf("want staging pending, got %s", verdict)
		}
	})
}

func TestDecideDelist(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{
		"plugin": {"alice/existing", "alice/second", "bob/other"},
	})

	t.Run("happy path", func(t *testing.T) {
		verdict, _ := decide(delistIntent("alice/existing", "alice/second"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if verdict != reasonDelist {
			t.Fatalf("want delist, got %s", verdict)
		}
	})

	t.Run("one repo belongs to someone else", func(t *testing.T) {
		verdict, _ := decide(delistIntent("alice/existing", "bob/other"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if verdict != reasonDelistOwnership {
			t.Fatalf("want ownership failure, got %s", verdict)
		}
	})

	t.Run("all targets already delisted", func(t *testing.T) {
		for _, intent := range []*util.MergeIntent{delistIntent("alice/gone"), delistIntent("alice/gone", "alice/other")} {
			if got, _ := decide(intent, testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{}); got != reasonAlreadyApplied {
				t.Fatalf("want already applied, got %s", got)
			}
		}
	})

	t.Run("only some targets already delisted", func(t *testing.T) {
		for _, intent := range []*util.MergeIntent{delistIntent("alice/gone", "alice/existing"), delistIntent("alice/existing", "alice/gone")} {
			got, effective := decide(intent, testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
			if got != reasonDelist || effective == nil || !slices.Equal(effective.Entries, delistIntent("alice/existing").Entries) {
				t.Fatalf("want delist of existing repo only, got %s %+v", got, effective)
			}
			retryLists := testLists(t, map[string][]string{"plugin": {"alice/gone", "alice/existing"}})
			got, effective = decide(intent, testPR(100, "alice", testHeadSHA), retryLists, nil, decideOptions{})
			if got != reasonDelist || effective == nil || len(effective.Entries) != 2 {
				t.Fatalf("retry must use the original intent, got %s %+v", got, effective)
			}
		}
	})

	t.Run("remaining deprecated repo still requires review", func(t *testing.T) {
		opts := decideOptions{deprecated: map[string]struct{}{"plugin/alice/existing": {}}}
		got, effective := decide(delistIntent("alice/gone", "alice/existing"), testPR(100, "alice", testHeadSHA), lists, nil, opts)
		if got != reasonDelistDeprecated || effective != nil {
			t.Fatalf("want review, got %s %+v", got, effective)
		}
	})

	t.Run("missing target does not bypass ownership checks", func(t *testing.T) {
		got, _ := decide(delistIntent("alice/gone", "bob/gone"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if got != reasonDelistOwnership {
			t.Fatalf("want ownership check, got %s", got)
		}
	})

	t.Run("repo is deprecated", func(t *testing.T) {
		// deprecated.json 由维护者维护，自动合并不碰；下架已弃用的包必须转人工。
		opts := decideOptions{deprecated: map[string]struct{}{"plugin/alice/existing": {}}}
		verdict, _ := decide(delistIntent("alice/existing"), testPR(100, "alice", testHeadSHA), lists, nil, opts)
		if verdict != reasonDelistDeprecated {
			t.Fatalf("want delist-deprecated, got %s", verdict)
		}
	})

	t.Run("deprecated entry of another type does not block", func(t *testing.T) {
		opts := decideOptions{deprecated: map[string]struct{}{"theme/alice/existing": {}}}
		verdict, _ := decide(delistIntent("alice/existing"), testPR(100, "alice", testHeadSHA), lists, nil, opts)
		if verdict != reasonDelist {
			t.Fatalf("want delist, got %s", verdict)
		}
	})
}

func TestDecideGuards(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{"plugin": {"alice/existing"}})

	cases := []struct {
		name   string
		intent *util.MergeIntent
		mutate func(*github.PullRequest)
		want   reason
	}{
		{name: "nil intent", mutate: func(*github.PullRequest) {}, want: reasonInvalidInput},
		{name: "manual review blocks closing an already listed PR", intent: addIntent("alice/existing", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: new("manual-review")}}
		}, want: reasonManualReview},
		{name: "stale head", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Head.SHA = new(testBaseSHA)
		}, want: reasonStaleHead},
		{name: "draft", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Draft = new(true)
		}, want: reasonDraft},
		{name: "closed", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.State = new("closed")
		}, want: reasonNotOpen},
		{name: "wrong base", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Base.Ref = new("dev")
		}, want: reasonBaseNotMain},
		{name: "manual review", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: new("manual-review")}}
		}, want: reasonManualReview},
		{name: "pending check blocks stale intent", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: new("ci-passed")}, {Name: new("Check")}}
		}, want: reasonCheckPending},
		{name: "ci skip", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: new("ci-skip")}}
		}, want: reasonCISkip},
		{name: "ci failed after the intent was written", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: new("ci-passed")}, {Name: new("ci-failed")}}
		}, want: reasonCIFailed},
		{name: "number mismatch", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Number = new(101)
		}, want: reasonNumberMismatch},
		{name: "missing author", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.User = nil
		}, want: reasonMissingAuthor},
		{name: "bot author", intent: addIntent("dependabot[bot]/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.User.Login = new("dependabot[bot]")
		}, want: reasonBotAuthor},
		{name: "add with two entries", intent: &util.MergeIntent{
			V: util.MergeIntentSchemaV, Number: 100, HeadSHA: testHeadSHA, Kind: util.MergeIntentAddKind,
			Entries: []util.MergeIntentEntry{
				{Type: "plugin", Repo: "alice/a", PackageName: "a"},
				{Type: "plugin", Repo: "alice/b", PackageName: "b"},
			},
		}, mutate: func(*github.PullRequest) {}, want: reasonInvalidIntent},
		{name: "unknown package type", intent: &util.MergeIntent{
			V: util.MergeIntentSchemaV, Number: 100, HeadSHA: testHeadSHA, Kind: util.MergeIntentDelistKind,
			Entries: []util.MergeIntentEntry{{Type: "extension", Repo: "alice/existing"}},
		}, mutate: func(*github.PullRequest) {}, want: reasonInvalidIntent},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pr := testPR(100, "alice", testHeadSHA)
			c.mutate(pr)
			verdict, _ := decide(c.intent, pr, lists, nil, decideOptions{})
			if verdict != c.want || verdict.action != actionSkip {
				t.Fatalf("want %s, got %s (action %d)", c.want, verdict, verdict.action)
			}
		})
	}
}
