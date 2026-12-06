// SiYuan community bazaar.
// Copyright (c) 2021-present, b3log.org
//
// Bazaar is licensed under Mulan PSL v2.
// You can use this software according to the terms and conditions of the Mulan PSL v2.
// You may obtain a copy of Mulan PSL v2 at:
//         http://license.coscl.org.cn/MulanPSL2
// THIS SOFTWARE IS PROVIDED ON AN "AS IS" BASIS, WITHOUT WARRANTIES OF ANY KIND, EITHER EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO NON-INFRINGEMENT, MERCHANTABILITY OR FIT FOR A PARTICULAR PURPOSE.
// See the Mulan PSL v2 for more details.

package util

import (
	"strings"
	"testing"
)

const testIntentHead = "0123456789abcdef0123456789abcdef01234567"

func TestValidateMergeIntent(t *testing.T) {
	t.Parallel()

	valid := func(kind string, entries ...MergeIntentEntry) *MergeIntent {
		return &MergeIntent{V: MergeIntentSchemaV, Number: 7, HeadSHA: testIntentHead, Kind: kind, Entries: entries}
	}

	t.Run("add requires exactly one entry with a name", func(t *testing.T) {
		if err := ValidateMergeIntent(valid(MergeIntentAddKind, MergeIntentEntry{Type: "plugin", Repo: "alice/a", PackageName: "a"})); err != nil {
			t.Fatalf("valid add rejected: %v", err)
		}
		if err := ValidateMergeIntent(valid(MergeIntentAddKind, MergeIntentEntry{Type: "plugin", Repo: "alice/a"})); err == nil {
			t.Fatal("add without package name must fail")
		}
		if err := ValidateMergeIntent(valid(MergeIntentAddKind,
			MergeIntentEntry{Type: "plugin", Repo: "alice/a", PackageName: "a"},
			MergeIntentEntry{Type: "plugin", Repo: "alice/b", PackageName: "b"})); err == nil {
			t.Fatal("add with two entries must fail")
		}
	})

	t.Run("delist rejects repeated repositories", func(t *testing.T) {
		if err := ValidateMergeIntent(valid(MergeIntentDelistKind,
			MergeIntentEntry{Type: "plugin", Repo: "alice/a"},
			MergeIntentEntry{Type: "theme", Repo: "alice/b"})); err != nil {
			t.Fatalf("distinct repositories must be accepted: %v", err)
		}
		for _, entries := range [][]MergeIntentEntry{
			{{Type: "plugin", Repo: "alice/a"}, {Type: "plugin", Repo: "Alice/A"}},
			// 同一仓库只属于一个类型列表，跨类型重复同样是坏意图。
			{{Type: "plugin", Repo: "alice/a"}, {Type: "theme", Repo: "alice/a"}},
		} {
			err := ValidateMergeIntent(valid(MergeIntentDelistKind, entries...))
			if err == nil || !strings.Contains(err.Error(), "appears more than once") {
				t.Fatalf("duplicate delist entry must fail, got %v", err)
			}
		}
	})

	t.Run("rejects unknown type and malformed repo", func(t *testing.T) {
		if err := ValidateMergeIntent(valid(MergeIntentDelistKind, MergeIntentEntry{Type: "extension", Repo: "alice/a"})); err == nil {
			t.Fatal("unknown type must fail")
		}
		if err := ValidateMergeIntent(valid(MergeIntentDelistKind, MergeIntentEntry{Type: "plugin", Repo: "alice"})); err == nil {
			t.Fatal("repo without owner/repo shape must fail")
		}
	})

	t.Run("rejects bad envelope", func(t *testing.T) {
		cases := map[string]*MergeIntent{
			"schema": {V: 99, Number: 7, HeadSHA: testIntentHead, Kind: MergeIntentDelistKind, Entries: []MergeIntentEntry{{Type: "plugin", Repo: "alice/a"}}},
			"number": {V: MergeIntentSchemaV, Number: 0, HeadSHA: testIntentHead, Kind: MergeIntentDelistKind, Entries: []MergeIntentEntry{{Type: "plugin", Repo: "alice/a"}}},
			"head":   {V: MergeIntentSchemaV, Number: 7, HeadSHA: "abc", Kind: MergeIntentDelistKind, Entries: []MergeIntentEntry{{Type: "plugin", Repo: "alice/a"}}},
			"kind":   {V: MergeIntentSchemaV, Number: 7, HeadSHA: testIntentHead, Kind: "transfer", Entries: []MergeIntentEntry{{Type: "plugin", Repo: "alice/a"}}},
			"empty":  {V: MergeIntentSchemaV, Number: 7, HeadSHA: testIntentHead, Kind: MergeIntentDelistKind},
		}
		for name, intent := range cases {
			if err := ValidateMergeIntent(intent); err == nil {
				t.Errorf("%s: want error", name)
			}
		}
	})
}

func TestOwnerOf(t *testing.T) {
	t.Parallel()

	if got := OwnerOf("alice/plugin"); got != "alice" {
		t.Fatalf("got %q", got)
	}
	for _, bad := range []string{"", "alice", "alice/", "/plugin", "alice/plugin/extra", " alice/plugin"} {
		if got := OwnerOf(bad); got != "" {
			t.Errorf("OwnerOf(%q)=%q, want empty", bad, got)
		}
	}
}
