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
	"os"
	"strings"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

// BAZAAR_REVIEWERS 是退回人工审查时请求的名单（仓库 Variables 注入）。
var BAZAAR_REVIEWERS = os.Getenv("BAZAAR_REVIEWERS")

// escalateCommentMarker 标记「已退回人工」的评论；带上 head SHA，使 PR 更新后可以再次提示。
const escalateCommentMarker = "<!-- bazaar-automerge-escalate"

// escalate 把「本可自动合并但被拒」的 PR 交回人工：请求审查者并留一条说明原因的评论。
// 是否该转人工由 reason 的分类决定（见 reason.go 的 escalates），不在这里再判一次。
//
// 同一 head SHA 只做一次，避免定时扫描每轮重复打扰；PR 更新后（新 head）会重新提示。
// 未配置 BAZAAR_REVIEWERS 时不发评论：那样只会得到一句「已转给维护者」却没有任何人收到通知，
// 比沉默更让人困惑。此时记 error 日志，让维护者发现配置缺失。
func (s *session) escalate(pr *github.PullRequest, verdict reason) {
	number := pr.GetNumber()
	logins := util.ParseLoginList(BAZAAR_REVIEWERS)
	if len(logins) == 0 {
		logger.Errorf("PR #%d needs manual review (%s) but BAZAAR_REVIEWERS is empty", number, verdict)
		return
	}
	headSHA := pr.GetHead().GetSHA()

	escalated, err := s.alreadyEscalated(number, headSHA)
	if err != nil {
		logger.Warnf("PR #%d: list comments before escalation failed: %s", number, err)
	}
	if escalated {
		logger.Infof("PR #%d: already escalated for head %s; skipping", number, headSHA)
		return
	}

	util.RequestReviewers(githubContext, s.client, s.owner, s.repo, pr, logins)
	s.postEscalationComment(pr, verdict)
}

// postEscalationComment 说明该 PR 检查已通过但未自动合并的原因。
func (s *session) postEscalationComment(pr *github.PullRequest, verdict reason) {
	number := pr.GetNumber()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s -->\n", escalateCommentMarker, pr.GetHead().GetSHA())
	b.WriteString("### 已转人工审查 / Sent for manual review\n\n")
	b.WriteString("本 PR 通过了检查，但当前不满足自动合并条件，已转给维护者审阅。\n\n")
	b.WriteString("This PR passed the checks but doesn't meet the automerge conditions right now, so it has been sent to maintainers for review.\n\n")
	fmt.Fprintf(&b, "- 原因 / Reason: `%s`\n", verdict)
	b.WriteString("- 规则版本 / Rules: `" + automergeRuleTag + "`\n")
	body := b.String()
	if _, _, err := s.client.Issues.CreateComment(githubContext, s.owner, s.repo, number, &github.IssueComment{Body: &body}); err != nil {
		logger.Errorf("PR #%d: post escalation comment failed: %s", number, err)
	}
}

// requestReviewers 按 BAZAAR_REVIEWERS 请求审查，跳过 PR 作者与已请求者。
func (s *session) requestReviewers(pr *github.PullRequest) {
	util.RequestReviewers(githubContext, s.client, s.owner, s.repo, pr, util.ParseLoginList(BAZAAR_REVIEWERS))
}

// alreadyEscalated 判断该 head SHA 是否已经发过退回人工的评论。
func (s *session) alreadyEscalated(number int, headSHA string) (bool, error) {
	marker := escalateCommentMarker + " " + headSHA
	opts := &github.IssueListCommentsOptions{ListOptions: github.ListOptions{PerPage: 100}}
	for {
		comments, resp, err := s.client.Issues.ListComments(githubContext, s.owner, s.repo, number, opts)
		if err != nil {
			return false, err
		}
		for _, c := range comments {
			if strings.Contains(c.GetBody(), marker) {
				return true, nil
			}
		}
		if resp == nil || resp.NextPage == 0 {
			return false, nil
		}
		opts.Page = resp.NextPage
	}
}
