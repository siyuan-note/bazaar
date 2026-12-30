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
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

func TestOccupiedPackageNamesUsesListedReposOnly(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{
		"plugin": {"alice/live"},
		"theme":  {"alice/theme"},
	})
	staged := map[rules.PackageType]map[string]util.StagedRepoEntry{
		rules.TypePlugin: {
			"alice/live": {RepoPath: "alice/live", PackageName: "Live"},
			// 已下架、索引尚未重建：这个名字不再属于任何在架包，不能阻止新包使用。
			"alice/gone": {RepoPath: "alice/gone", PackageName: "Gone"},
		},
		rules.TypeTheme: {
			"alice/theme": {RepoPath: "alice/theme", PackageName: "Theme"},
		},
		rules.TypeIcon: {
			// 旧条目可能没有 name：不产生占用项。
			"alice/icon": {RepoPath: "alice/icon"},
		},
	}

	got := occupiedPackageNames(lists, staged)
	want := map[string]struct{}{"live": {}, "theme": {}}
	if !maps.Equal(got, want) {
		t.Fatalf("occupied=%v, want %v", got, want)
	}
}

func TestOccupiedPackageNamesNilInputs(t *testing.T) {
	t.Parallel()

	if got := occupiedPackageNames(nil, nil); len(got) != 0 {
		t.Fatalf("occupied=%v, want empty", got)
	}
}

func TestBatchAddsBeforeStage(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{"plugin": {"alice/existing"}})
	staged := map[rules.PackageType]map[string]util.StagedRepoEntry{
		rules.TypePlugin: {"alice/existing": {RepoPath: "alice/existing", PackageName: "live"}},
	}
	added := batchAdditions{}
	root := t.TempDir() // 本轮自己的新增不应触发任何 git 历史查询。
	// Stage 在整批结束后才运行，循环内只有 main 列表和本轮保留的名字在变。
	for i := range maxMergesPerActor {
		intent := addIntent(fmt.Sprintf("Alice/repo-%d", i), fmt.Sprintf("Pkg-%d", i))
		occupied := occupiedPackageNames(lists, staged)
		opts := decideOptions{reservedNames: added.reservedNames(lists)}
		pending, err := stagingInFlight(t.Context(), root, lists, staged, added, time.Now())
		if err != nil || len(pending) != 0 {
			t.Fatalf("add %d blocked by own batch: pending=%v err=%v", i, pending, err)
		}
		if verdict, _ := decide(intent, testPR(100, "alice", testHeadSHA), lists, occupied, opts); verdict != reasonAdd {
			t.Fatalf("add %d rejected: %s", i, verdict)
		}
		lists.repos[rules.TypePlugin] = append(lists.repos[rules.TypePlugin], intent.Entries[0].Repo)
		added.recordPush(intent)
	}
	occupied := occupiedPackageNames(lists, staged)
	opts := decideOptions{reservedNames: added.reservedNames(lists)}
	for _, name := range []string{"LIVE", "pkg-0", "PKG-9"} {
		verdict, _ := decide(addIntent("alice/other", name), testPR(100, "alice", testHeadSHA), lists, occupied, opts)
		want := reasonAddStagePending
		if name == "LIVE" {
			want = reasonAddNameOccupied
		}
		if verdict != want {
			t.Fatalf("name %s: want %s, got %s", name, want, verdict)
		}
	}
	if pending := pendingStagedRepos(lists, staged, nil); len(pending) != maxMergesPerActor {
		t.Fatalf("next run must not inherit exemptions: %v", pending)
	}
}

func TestBatchDoesNotExemptOtherChanges(t *testing.T) {
	t.Parallel()

	root, _ := initGitRepo(t, map[string]string{"plugins.txt": "alice/first\nalice/external\n"})
	lists := testLists(t, map[string][]string{"plugin": {"alice/first", "alice/external"}})
	staged := map[rules.PackageType]map[string]util.StagedRepoEntry{}
	added := batchAdditions{}
	added.recordPush(addIntent("Alice/First", "First"))
	recent, err := stagingInFlight(t.Context(), root, lists, staged, added, time.Now())
	if err != nil || !slices.Equal(recent, []string{"alice/external"}) {
		t.Fatalf("external addition must block: recent=%v err=%v", recent, err)
	}

	otherType := testLists(t, map[string][]string{"theme": {"alice/first"}})
	if pending := pendingStagedRepos(otherType, staged, added); !slices.Equal(pending, []string{"alice/first"}) {
		t.Fatalf("exemption leaked to another type: %v", pending)
	}
	added.recordPush(delistIntent("alice/first"))
	if len(added) != 0 {
		t.Fatalf("delisted repo still reserved: %v", added)
	}
	added.recordPush(addIntent("alice/first", "First"))
	occupied := added.reservedNames(otherType)
	if len(added) != 0 || len(occupied) != 0 {
		t.Fatalf("external removal left stale entries: %v %v", added, occupied)
	}
}
