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
	"strconv"
	"testing"
	"time"

	"github.com/google/go-github/v89/github"
)

// testArtifact 构造 PR Check 上传的产物，名字格式与真实产物一致。
func testArtifact(pr int, created time.Time, expired bool) *github.Artifact {
	return &github.Artifact{
		Name:      github.Ptr("bazaar-check-1-" + strconv.Itoa(pr) + "-" + testHeadSHA),
		CreatedAt: &github.Timestamp{Time: created},
		Expired:   github.Ptr(expired),
	}
}

func artifactNames(artifacts []*github.Artifact) []string {
	names := make([]string, 0, len(artifacts))
	for _, artifact := range artifacts {
		names = append(names, artifact.GetName())
	}
	return names
}

func TestSelectMergeArtifacts(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	// 3 故意不在 open 集合内，用于「PR 已关闭」；4 在集合内，确保年龄裁剪独立生效。
	open := map[int]struct{}{1: {}, 2: {}, 4: {}, 5: {}}

	t.Run("keeps open PRs inside the retention window", func(t *testing.T) {
		got := selectMergeArtifacts([]*github.Artifact{
			testArtifact(1, now.Add(-time.Hour), false),
			// 6 天前的产物：旧的 6h 回看会丢掉它，Stage 窗口内的暂态跳过就再无机会重试。
			testArtifact(2, now.Add(-6*24*time.Hour), false),
		}, open, now)
		if len(got) != 2 {
			t.Fatalf("kept %v, want both", artifactNames(got))
		}
	})

	t.Run("drops expired, closed, too old and malformed artifacts", func(t *testing.T) {
		kept := testArtifact(5, now.Add(-time.Hour), false)
		malformed := &github.Artifact{
			Name:      github.Ptr("bazaar-merge"),
			CreatedAt: &github.Timestamp{Time: now.Add(-time.Hour)},
		}
		got := selectMergeArtifacts([]*github.Artifact{
			testArtifact(1, now.Add(-time.Hour), true),       // 已过期
			testArtifact(3, now.Add(-time.Hour), false),      // PR 已关闭（不在 open 集合）
			testArtifact(4, now.Add(-8*24*time.Hour), false), // 超出保留期
			malformed, // 名字不合规
			kept,
		}, open, now)
		if len(got) != 1 || got[0] != kept {
			t.Fatalf("kept %v, want only the valid one", artifactNames(got))
		}
	})

	t.Run("keeps only the newest artifact per PR", func(t *testing.T) {
		newest := testArtifact(2, now.Add(-time.Minute), false)
		older := testArtifact(2, now.Add(-2*time.Hour), false)
		got := selectMergeArtifacts([]*github.Artifact{older, newest}, open, now)
		if len(got) != 1 || got[0] != newest {
			t.Fatalf("kept %v, want the newest one", artifactNames(got))
		}
	})

	t.Run("nil open set disables the open filter", func(t *testing.T) {
		// 拿不到开放 PR 列表时宁可多下载，也不能漏掉待合并的 PR。
		got := selectMergeArtifacts([]*github.Artifact{testArtifact(42, now.Add(-time.Hour), false)}, nil, now)
		if len(got) != 1 {
			t.Fatalf("kept %v, want the only artifact", artifactNames(got))
		}
	})

	t.Run("caps candidates at the newest maxMergeCandidates", func(t *testing.T) {
		total := maxMergeCandidates + 5
		all := make([]*github.Artifact, 0, total)
		openAll := make(map[int]struct{}, total)
		for pr := 1; pr <= total; pr++ {
			openAll[pr] = struct{}{}
			all = append(all, testArtifact(pr, now.Add(-time.Duration(pr)*time.Minute), false))
		}
		got := selectMergeArtifacts(all, openAll, now)
		if len(got) != maxMergeCandidates {
			t.Fatalf("kept %d, want %d", len(got), maxMergeCandidates)
		}
		if got[0] != all[0] {
			t.Fatalf("first candidate is not the newest")
		}
		for _, artifact := range got {
			if artifact == all[len(all)-1] {
				t.Fatal("the oldest candidate must be dropped")
			}
		}
	})
}
