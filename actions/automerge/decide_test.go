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
		ok, reason := decide(addIntent("alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if !ok || reason != reasonAdd {
			t.Fatalf("want add, got %v %s", ok, reason)
		}
	})

	t.Run("owner mismatch", func(t *testing.T) {
		ok, reason := decide(addIntent("bob/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonAddOwnerMismatch {
			t.Fatalf("want owner mismatch, got %v %s", ok, reason)
		}
	})

	t.Run("owner not listed yet", func(t *testing.T) {
		ok, reason := decide(addIntent("carol/new", "siyuan-new"), testPR(100, "carol", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonAddOwnerUnlisted {
			t.Fatalf("want unlisted owner, got %v %s", ok, reason)
		}
	})

	t.Run("repo already listed", func(t *testing.T) {
		ok, reason := decide(addIntent("alice/existing", "siyuan-existing"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonAddRepoExists {
			t.Fatalf("want repo exists, got %v %s", ok, reason)
		}
	})

	t.Run("package name taken by concurrent PR", func(t *testing.T) {
		occupied := map[string]struct{}{"siyuan-new": {}}
		ok, reason := decide(addIntent("alice/new", "SiYuan-New"), testPR(100, "alice", testHeadSHA), lists, occupied, decideOptions{})
		if ok || reason != reasonAddNameOccupied {
			t.Fatalf("want name occupied (case-insensitive), got %v %s", ok, reason)
		}
	})

	t.Run("case-insensitive owner match", func(t *testing.T) {
		ok, reason := decide(addIntent("Alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if !ok || reason != reasonAdd {
			t.Fatalf("want add, got %v %s", ok, reason)
		}
	})

	t.Run("staging window still open", func(t *testing.T) {
		// 列表已写入但 Stage 未跑完：占用集滞后，允许 add 会放过同名包并发。
		ok, reason := decide(addIntent("alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{stagingPending: true})
		if ok || reason != reasonAddStagePending {
			t.Fatalf("want staging pending, got %v %s", ok, reason)
		}
	})
}

func TestDecideDelist(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{
		"plugin": {"alice/existing", "alice/second", "bob/other"},
	})

	t.Run("happy path", func(t *testing.T) {
		ok, reason := decide(delistIntent("alice/existing", "alice/second"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if !ok || reason != reasonDelist {
			t.Fatalf("want delist, got %v %s", ok, reason)
		}
	})

	t.Run("one repo belongs to someone else", func(t *testing.T) {
		ok, reason := decide(delistIntent("alice/existing", "bob/other"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonDelistOwnership {
			t.Fatalf("want ownership failure, got %v %s", ok, reason)
		}
	})

	t.Run("repo vanished from main", func(t *testing.T) {
		ok, reason := decide(delistIntent("alice/gone"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonDelistMissing {
			t.Fatalf("want missing repo, got %v %s", ok, reason)
		}
	})

	t.Run("repo is deprecated", func(t *testing.T) {
		// deprecated.json 由维护者维护，自动合并不碰；下架已弃用的包必须转人工。
		opts := decideOptions{deprecated: map[string]struct{}{"plugin/alice/existing": {}}}
		ok, reason := decide(delistIntent("alice/existing"), testPR(100, "alice", testHeadSHA), lists, nil, opts)
		if ok || reason != reasonDelistDeprecated {
			t.Fatalf("want delist-deprecated, got %v %s", ok, reason)
		}
	})

	t.Run("deprecated entry of another type does not block", func(t *testing.T) {
		opts := decideOptions{deprecated: map[string]struct{}{"theme/alice/existing": {}}}
		ok, reason := decide(delistIntent("alice/existing"), testPR(100, "alice", testHeadSHA), lists, nil, opts)
		if !ok || reason != reasonDelist {
			t.Fatalf("want delist, got %v %s", ok, reason)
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
		{name: "ci skip", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: new("ci-skip")}}
		}, want: reasonCISkip},
		{name: "ci failed after the intent was written", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: new("ci-passed")}, {Name: new("ci-failed")}}
		}, want: reasonCIFailed},
		{name: "number mismatch", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Number = new(101)
		}, want: reasonNumberMismatch},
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
			ok, verdict := decide(c.intent, pr, lists, nil, decideOptions{})
			if ok || verdict != c.want {
				t.Fatalf("want %s, got ok=%v reason=%s", c.want, ok, verdict)
			}
		})
	}
}

// TestAlreadyApplied 覆盖「推送成功但收尾前中断」的补救判定：
// 只有全部目标都已体现在 main 上才算已生效，部分满足要留给人工。
func TestAlreadyApplied(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{"plugin": {"alice/existing", "alice/kept"}})

	t.Run("add already present", func(t *testing.T) {
		if !alreadyApplied(addIntent("Alice/Existing", "existing"), lists) {
			t.Fatal("want already applied (case-insensitive)")
		}
	})
	t.Run("add not present yet", func(t *testing.T) {
		if alreadyApplied(addIntent("alice/new", "new"), lists) {
			t.Fatal("must not treat a missing repo as applied")
		}
	})
	t.Run("delist fully absent", func(t *testing.T) {
		if !alreadyApplied(delistIntent("alice/gone", "alice/never"), lists) {
			t.Fatal("all targets absent means the intent is applied")
		}
	})
	t.Run("delist partly present", func(t *testing.T) {
		if alreadyApplied(delistIntent("alice/gone", "alice/kept"), lists) {
			t.Fatal("a still-listed target means the intent is only partly applied")
		}
	})
	t.Run("nil inputs", func(t *testing.T) {
		if alreadyApplied(nil, lists) || alreadyApplied(addIntent("alice/existing", "existing"), nil) {
			t.Fatal("nil intent or lists must not report applied")
		}
	})
}
