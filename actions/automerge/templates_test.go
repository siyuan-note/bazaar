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
	"strings"
	"testing"
)

func TestMergeAuditBody(t *testing.T) {
	t.Parallel()

	t.Run("merged", func(t *testing.T) {
		body, err := mergeAuditBody(false, addIntent("alice/new", "new"), "abc1234", reasonAdd)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			auditCommentMarker,
			"### 已自动合并 / Merged automatically",
			"- 判定 / Decision: `add`",
			"- PR head: `" + testHeadSHA + "`",
			"- 合并提交 / Commit: `abc1234`",
			"- `plugin`: `alice/new`",
			"若需要维护者撤销此提交",
			"To request a revert",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("merged body missing %q:\n%s", want, body)
			}
		}
		if strings.Contains(body, "预演") {
			t.Fatalf("merged body must not mention dry run:\n%s", body)
		}
	})

	t.Run("dry run without commit", func(t *testing.T) {
		body, err := mergeAuditBody(true, delistIntent("alice/a", "alice/b"), "", reasonDelist)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"### 自动合并预演 / Automerge dry run",
			"未写入 `main`",
			"- `plugin`: `alice/a`",
			"- `plugin`: `alice/b`",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("dry-run body missing %q:\n%s", want, body)
			}
		}
		// 没有提交时不应出现空的 Commit 行。
		if strings.Contains(body, "合并提交") {
			t.Fatalf("dry-run body must omit the commit line:\n%s", body)
		}
	})
}

func TestThanksBody(t *testing.T) {
	t.Parallel()

	// 文案必须与 pr-thanks.yml 里的同一句一致：人向合并与自动合并两种路径不能道谢道得不一样。
	const greeting = "感谢你的贡献，思源有你更精彩！\nThank you for your contribution. SiYuan will be more wonderful with you!"

	t.Run("with commit", func(t *testing.T) {
		body, err := thanksBody("abc1234")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(body, greeting+"\n\n") {
			t.Fatalf("thanks body missing greeting:\n%s", body)
		}
		if !strings.Contains(body, "`abc1234`") {
			t.Fatalf("thanks body missing commit:\n%s", body)
		}
		if strings.Count(body, "abc1234") != 2 {
			t.Fatalf("commit should appear once per language:\n%s", body)
		}
	})

	t.Run("without commit", func(t *testing.T) {
		body, err := thanksBody("")
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(body) != greeting {
			t.Fatalf("thanks body should be just the greeting when commit is unknown:\n%q", body)
		}
	})
}

func TestEscalateBody(t *testing.T) {
	t.Parallel()

	pr := testPR(100, "alice", testHeadSHA)
	const firstSubmission = "\n\n原因：集市中目前没有该作者的包，本次申请需按首次上架流程进行人工审查。\n\nReason: The author has no packages currently listed in the bazaar, so this PR requires manual review as a first submission."

	t.Run("notified", func(t *testing.T) {
		body, err := escalateBody(pr, reasonAddOwnerUnlisted, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			escalateCommentMarker + " " + testHeadSHA + " -->",
			"### 已转人工审查 / Sent for manual review",
			"for review." + firstSubmission,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("escalation body missing %q:\n%s", want, body)
			}
		}
		// 去重标记必须能被 alreadyEscalated 的匹配方式原样找到。
		if !strings.Contains(body, escalateCommentMarker+" "+testHeadSHA) {
			t.Fatalf("escalation body lost the dedupe marker:\n%s", body)
		}
	})

	t.Run("nobody notified", func(t *testing.T) {
		body, err := escalateBody(pr, reasonAddOwnerUnlisted, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"### 需人工审查（未能通知到人）/ Manual review needed (nobody notified)",
			"未能自动请求到任何审查者",
			"didn't reach anyone",
			"请在本 PR 中留言请求人工审查，并在同一条评论中手动提及相关的集市维护者",
			"mention the relevant bazaar maintainer directly in that same comment." + firstSubmission,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("escalation body missing %q:\n%s", want, body)
			}
		}
		// 没有通知到人时不能声称「已转给维护者」。
		if strings.Contains(body, "已转给维护者审阅") {
			t.Fatalf("body must not claim the PR was sent to maintainers:\n%s", body)
		}
	})
}

func TestEscalationReasons(t *testing.T) {
	t.Parallel()

	pr := testPR(100, "alice", testHeadSHA)
	for r, explanation := range reviewExplanations {
		t.Run(r.code, func(t *testing.T) {
			body, err := escalateBody(pr, r, true)
			if err != nil {
				t.Fatal(err)
			}
			if r.action != actionReview || strings.TrimSpace(explanation.zh) == "" || strings.TrimSpace(explanation.en) == "" ||
				!strings.Contains(body, "\n\n原因："+explanation.zh+"\n\nReason: "+explanation.en) || strings.Contains(body, r.code) {
				t.Fatalf("expected a bilingual explanation instead of a reason code:\n%s", body)
			}
		})
	}
}

func TestMergeAuditBodyAlreadyApplied(t *testing.T) {
	t.Parallel()

	body, err := mergeAuditBody(false, addIntent("alice/existing", "existing"), "", reasonAlreadyApplied)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"### 已存在于 main，已关闭 / Already applied, PR closed",
		"- 判定 / Decision: `already-applied`",
		"未产生新提交",
		"created no new commit",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}
	// 不能宣称刚刚完成了合并，也不能出现空的 Commit 行。
	for _, absent := range []string{"已自动合并", "合并提交", "自动合并预演"} {
		if strings.Contains(body, absent) {
			t.Fatalf("body must not contain %q:\n%s", absent, body)
		}
	}
}
