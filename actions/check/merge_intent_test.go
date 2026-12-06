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
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

const intentHeadSHA = "0123456789abcdef0123456789abcdef01234567"

// withPRIdentity 让 prIdentity 与 PR_HEAD_SHA 指向一个固定的 PR 提交。
// PR_NUMBER / GITHUB_REPOSITORY 是包级变量，必须直接赋值；PR_HEAD_SHA 由代码读环境变量。
func withPRIdentity(t *testing.T, number int) {
	t.Helper()
	prevNumber, prevRepo := PR_NUMBER, GITHUB_REPOSITORY
	PR_NUMBER, GITHUB_REPOSITORY = strconv.Itoa(number), "siyuan-note/bazaar"
	t.Setenv("PR_HEAD_SHA", intentHeadSHA)
	t.Cleanup(func() {
		PR_NUMBER, GITHUB_REPOSITORY = prevNumber, prevRepo
	})
}

// addPlan 构造「插件列表纯新增一个仓库」的检查计划。
func addPlan(repo string) []typeCheckPlan {
	return []typeCheckPlan{{packageType: rules.TypePlugin, diff: repoDiff{New: []string{repo}}}}
}

// addCheck 构造对应的包检查结果。
func addCheck(repo, name string) *CheckResult {
	return &CheckResult{Plugins: []PackageCheck{{RepoInfo: RepoInfo{Path: repo}, PackageName: name}}}
}

func TestBuildMergeIntentAdd(t *testing.T) {
	withPRIdentity(t, 2560)

	intent := buildMergeIntent(addCheck("alice/new", "siyuan-new"), addPlan("alice/new"))
	if intent == nil {
		t.Fatal("a passing add must produce an intent")
	}
	if intent.V != util.MergeIntentSchemaV || intent.Kind != util.MergeIntentAddKind ||
		intent.Number != 2560 || intent.HeadSHA != intentHeadSHA {
		t.Fatalf("unexpected envelope: %+v", intent)
	}
	want := util.MergeIntentEntry{Type: "plugin", Repo: "alice/new", PackageName: "siyuan-new"}
	if len(intent.Entries) != 1 || intent.Entries[0] != want {
		t.Fatalf("entries=%+v, want %+v", intent.Entries, want)
	}
}

func TestBuildMergeIntentDelist(t *testing.T) {
	withPRIdentity(t, 2561)

	plans := []typeCheckPlan{
		{packageType: rules.TypePlugin, diff: repoDiff{Deleted: []string{"alice/a"}}},
		{packageType: rules.TypeTheme, diff: repoDiff{Deleted: []string{"alice/b"}}},
	}
	result := &CheckResult{PluginsDeleted: []string{"alice/a"}, ThemesDeleted: []string{"alice/b"}}

	intent := buildMergeIntent(result, plans)
	if intent == nil || intent.Kind != util.MergeIntentDelistKind || len(intent.Entries) != 2 {
		t.Fatalf("intent=%+v", intent)
	}
	if intent.Entries[0] != (util.MergeIntentEntry{Type: "plugin", Repo: "alice/a"}) ||
		intent.Entries[1] != (util.MergeIntentEntry{Type: "theme", Repo: "alice/b"}) {
		t.Fatalf("entries=%+v", intent.Entries)
	}
}

// TestBuildMergeIntentRejects 覆盖「可自动合并」的全部反向条件：
// 任何一条命中都必须返回 nil，交回人工合并。
func TestBuildMergeIntentRejects(t *testing.T) {
	withPRIdentity(t, 2562)

	withIssue := addCheck("alice/new", "new")
	withIssue.Plugins[0].Issues = []rules.Issue{{}}
	maintainerChanged := addCheck("bob/x", "x")
	maintainerChanged.Plugins[0].MaintainerChanged = true

	cases := []struct {
		name   string
		result *CheckResult
		plans  []typeCheckPlan
	}{
		{name: "flow error", result: &CheckResult{FlowError: "one package at a time"}, plans: addPlan("alice/new")},
		{name: "package issues", result: withIssue, plans: addPlan("alice/new")},
		{name: "maintainer changed flag", result: maintainerChanged, plans: addPlan("bob/x")},
		{
			name:   "transfer recorded as previous repo",
			result: addCheck("bob/x", "x"),
			plans: []typeCheckPlan{{
				packageType: rules.TypePlugin,
				diff: repoDiff{
					New:           []string{"bob/x"},
					Deleted:       []string{"alice/x"},
					PreviousRepos: map[string]string{"bob/x": "alice/x"},
				},
			}},
		},
		{name: "missing package name", result: addCheck("alice/new", ""), plans: addPlan("alice/new")},
		{name: "check result missing the repo", result: addCheck("alice/other", "other"), plans: addPlan("alice/new")},
		{
			name:   "add mixed with unrelated delist",
			result: &CheckResult{Plugins: addCheck("alice/new", "new").Plugins, ThemesDeleted: []string{"alice/old"}},
			plans: []typeCheckPlan{
				{packageType: rules.TypePlugin, diff: repoDiff{New: []string{"alice/new"}}},
				{packageType: rules.TypeTheme, diff: repoDiff{Deleted: []string{"alice/old"}}},
			},
		},
		{name: "no changes at all", result: &CheckResult{}, plans: nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if intent := buildMergeIntent(c.result, c.plans); intent != nil {
				t.Fatalf("want nil, got %+v", intent)
			}
		})
	}
}

func TestBuildMergeIntentRequiresPRIdentity(t *testing.T) {
	prevNumber := PR_NUMBER
	PR_NUMBER = ""
	t.Cleanup(func() { PR_NUMBER = prevNumber })

	if intent := buildMergeIntent(addCheck("alice/new", "new"), addPlan("alice/new")); intent != nil {
		t.Fatalf("want nil without PR identity, got %+v", intent)
	}
}

func TestWriteMergeIntent(t *testing.T) {
	withPRIdentity(t, 2563)

	prev := MERGE_INTENT_OUTPUT
	t.Cleanup(func() { MERGE_INTENT_OUTPUT = prev })

	plans := addPlan("alice/new")
	result := addCheck("alice/new", "siyuan-new")

	path := filepath.Join(t.TempDir(), "bazaar-merge.json")
	MERGE_INTENT_OUTPUT = path
	if err := writeMergeIntent(result, plans); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	intent, err := util.ParseMergeIntent(data)
	if err != nil {
		t.Fatalf("written intent is invalid: %v\n%s", err, data)
	}
	if intent.Number != 2563 || intent.Kind != util.MergeIntentAddKind {
		t.Fatalf("intent=%+v", intent)
	}

	// 不符合自动合并形态时不写文件。
	skipped := filepath.Join(t.TempDir(), "skipped.json")
	MERGE_INTENT_OUTPUT = skipped
	if err := writeMergeIntent(&CheckResult{FlowError: "x"}, plans); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(skipped); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("must not write an intent for a failed check (err=%v)", err)
	}

	// 未配置输出路径时什么都不做。
	MERGE_INTENT_OUTPUT = ""
	if err := writeMergeIntent(result, plans); err != nil {
		t.Fatalf("empty output path must be a no-op: %v", err)
	}
}
