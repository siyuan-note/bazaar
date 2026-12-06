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
	"maps"
	"testing"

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
