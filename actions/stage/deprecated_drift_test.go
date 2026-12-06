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
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

// driftFixture 建一个「索引已是规范形式、且尚未登记弃用」的插件列表。
func driftFixture(t *testing.T) (root string) {
	t.Helper()
	root = t.TempDir()
	writeStageRepoFixtures(t, root, map[rules.PackageType][]util.StageRepo{
		rules.TypePlugin: {
			{URL: "alice/one@aaaaaaa", Package: rules.Package{Name: "one"}},
			{URL: "alice/two@bbbbbbb", Package: rules.Package{Name: "two"}},
		},
	})
	return root
}

func deprecatedFixture() *util.DeprecatedRegistry {
	return &util.DeprecatedRegistry{
		Plugins: map[string]util.DeprecatedEntry{
			"alice/one": {
				Reason:       rules.LocaleStrings{"default": "no longer maintained"},
				Alternatives: []string{"alice/two"},
			},
		},
	}
}

// TestStageFilesSurviveStructRoundTrip 守卫漂移检测的前提：真实索引解析回结构体再序列化后
// 必须逐字节复原。若 StageRepo 缺少 JSON 里的某个字段，往返会丢数据，漂移检测就会永久误报，
// 每小时重建一次索引。
func TestStageFilesSurviveStructRoundTrip(t *testing.T) {
	root := bazaarRoot(t)
	for _, name := range stageJSONFiles {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(root, "stage", name))
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := util.ParseStageFile(raw)
			if err != nil {
				t.Fatal(err)
			}
			got, err := util.MarshalSortedIndentedJSON(parsed)
			if err != nil {
				t.Fatal(err)
			}
			want := normalizeNewlinesBytes(raw)
			if !bytes.Equal(got, want) {
				t.Fatalf("struct round trip changed %s: got %d bytes, want %d; a field is missing from util.StageRepo", name, len(got), len(want))
			}
		})
	}
}

func TestDeprecatedDriftTypes(t *testing.T) {
	t.Parallel()

	t.Run("nil registry is never drift", func(t *testing.T) {
		t.Parallel()
		drift, err := deprecatedDriftTypes(driftFixture(t), nil)
		if err != nil || len(drift) != 0 {
			t.Fatalf("drift=%v err=%v", drift, err)
		}
	})

	t.Run("index without the deprecated fields drifts", func(t *testing.T) {
		t.Parallel()
		drift, err := deprecatedDriftTypes(driftFixture(t), deprecatedFixture())
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(drift, []rules.PackageType{rules.TypePlugin}) {
			t.Fatalf("drift=%v, want [plugin]", drift)
		}
	})

	t.Run("index written by the real pipeline does not drift", func(t *testing.T) {
		t.Parallel()
		root := driftFixture(t)
		registry := deprecatedFixture()
		// 用真正的写盘逻辑生成索引，再判断漂移：两边必须完全一致。
		if err := applyDeprecatedRegistry(root, []rules.PackageType{rules.TypePlugin}, registry); err != nil {
			t.Fatal(err)
		}
		drift, err := deprecatedDriftTypes(root, registry)
		if err != nil {
			t.Fatal(err)
		}
		if len(drift) != 0 {
			t.Fatalf("drift=%v, want none", drift)
		}
	})

	t.Run("removing a deprecated entry drifts", func(t *testing.T) {
		t.Parallel()
		root := driftFixture(t)
		registry := deprecatedFixture()
		if err := applyDeprecatedRegistry(root, []rules.PackageType{rules.TypePlugin}, registry); err != nil {
			t.Fatal(err)
		}
		// 注册表清空后索引仍带弃用字段：同样属于漂移，需要重建。
		drift, err := deprecatedDriftTypes(root, &util.DeprecatedRegistry{})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(drift, []rules.PackageType{rules.TypePlugin}) {
			t.Fatalf("drift=%v, want [plugin]", drift)
		}
	})

	t.Run("missing index file is not drift", func(t *testing.T) {
		t.Parallel()
		// 待入库由 listStageDiff 负责，这里不该重复报告。
		drift, err := deprecatedDriftTypes(t.TempDir(), deprecatedFixture())
		if err != nil || len(drift) != 0 {
			t.Fatalf("drift=%v err=%v", drift, err)
		}
	})

	t.Run("CRLF in the worktree is not drift", func(t *testing.T) {
		t.Parallel()
		root := driftFixture(t)
		registry := deprecatedFixture()
		if err := applyDeprecatedRegistry(root, []rules.PackageType{rules.TypePlugin}, registry); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "stage", rules.TypePlugin.StageJSONFile())
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		crlf := make([]byte, 0, len(data)*2)
		for i, b := range data {
			if b == '\n' && (i == 0 || data[i-1] != '\r') {
				crlf = append(crlf, '\r')
			}
			crlf = append(crlf, b)
		}
		if err := os.WriteFile(path, crlf, 0o644); err != nil {
			t.Fatal(err)
		}
		drift, err := deprecatedDriftTypes(root, registry)
		if err != nil {
			t.Fatal(err)
		}
		if len(drift) != 0 {
			t.Fatalf("drift=%v, want none for an otherwise identical CRLF file", drift)
		}
	})
}

func TestAddDeprecatedDriftJobs(t *testing.T) {
	t.Parallel()

	root := driftFixture(t)
	reposByType := map[rules.PackageType][]string{
		rules.TypePlugin: {"alice/one", "alice/two"},
	}

	jobs := make(stageJobs)
	addDeprecatedDriftJobs(root, jobs, deprecatedFixture(), reposByType)
	job, ok := jobs[rules.TypePlugin]
	if !ok {
		t.Fatalf("jobs=%#v, want a plugin job", jobs)
	}
	// 只重建索引：既不打仓库 API，也不写 stage-fail Issue。
	if job.checkRepos == nil || len(job.checkRepos) != 0 || !job.registryOnly {
		t.Fatalf("job=%#v", job)
	}
	if countCheckRepos(jobs) != 0 {
		t.Fatal("drift rebuild must not require API calls")
	}

	// 已安排重建的类型不重复添加，也不覆盖原有 job。
	existing := stageJobs{rules.TypePlugin: {repos: reposByType[rules.TypePlugin], checkRepos: nil}}
	addDeprecatedDriftJobs(root, existing, deprecatedFixture(), reposByType)
	if existing[rules.TypePlugin].checkRepos != nil {
		t.Fatal("an existing job must not be replaced")
	}

	// 索引与注册表一致时不产生 job。
	consistent := driftFixture(t)
	registry := deprecatedFixture()
	if err := applyDeprecatedRegistry(consistent, []rules.PackageType{rules.TypePlugin}, registry); err != nil {
		t.Fatal(err)
	}
	clean := make(stageJobs)
	addDeprecatedDriftJobs(consistent, clean, registry, reposByType)
	if len(clean) != 0 {
		t.Fatalf("jobs=%#v, want empty", clean)
	}
}
