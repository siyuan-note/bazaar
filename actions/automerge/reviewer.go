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

// shouldEscalateReviewer 判断「检查已通过、本可自动合并、但本轮放弃」的 PR 是否要交回人工。
//
// 只覆盖形态层面的拒绝：说明 PR 的内容本身需要人看（例如包名已被占用、要动别人的 owner）。
// 以下原因不退回，因为它们是临时的、下一轮会自行恢复：
//   - not-open / draft / stale-head：等新一轮检查即可
//   - label-manual-review / label-ci-skip：维护者已接手
//   - number-mismatch / invalid-*：产物与 PR 不匹配，重跑检查即可
func shouldEscalateReviewer(reason string) bool {
	switch reason {
	case reasonAddOwnerMismatch,
		reasonAddOwnerUnlisted,
		reasonAddRepoExists,
		reasonAddNameOccupied,
		reasonDelistOwnership,
		reasonDelistMissing,
		// 下架已弃用的包需要维护者同步清理 deprecated.json，自动合并不碰该文件。
		reasonDelistDeprecated:
		return true
	default:
		return false
	}
}

// escalate 把「本可自动合并但被拒」的 PR 交回人工：请求审查者并留一条说明原因的评论。
// 同一 head SHA 只做一次，避免定时扫描每轮重复打扰；PR 更新后（新 head）会重新提示。
//
// 未配置 BAZAAR_REVIEWERS 时不发评论：那样只会得到一句「已转给维护者」却没有任何人收到通知，
// 比沉默更让人困惑。此时记 error 日志，让维护者发现配置缺失。
func (s *session) escalate(pr *github.PullRequest, reason string) {
	number := pr.GetNumber()
	if len(util.ParseLoginList(BAZAAR_REVIEWERS)) == 0 {
		logger.Errorf("PR #%d needs manual review (%s) but BAZAAR_REVIEWERS is empty", number, reason)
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

	s.requestReviewers(pr)
	s.postEscalationComment(pr, reason)
}

// requestReviewers 按 BAZAAR_REVIEWERS 请求审查，跳过 PR 作者与已请求者。
func (s *session) requestReviewers(pr *github.PullRequest) {
	users := util.ParseLoginList(BAZAAR_REVIEWERS)
	if len(users) == 0 {
		return
	}
	users = util.FilterLogin(users, pr.GetUser().GetLogin())
	requested, _, err := s.client.PullRequests.ListReviewers(githubContext, s.owner, s.repo, pr.GetNumber())
	if err != nil {
		logger.Errorf("PR #%d: list reviewers failed: %s", pr.GetNumber(), err)
		return
	}
	already := make(map[string]struct{}, len(requested.Users))
	for _, u := range requested.Users {
		already[strings.ToLower(u.GetLogin())] = struct{}{}
	}
	users = util.FilterLoginSet(users, already)
	if len(users) == 0 {
		logger.Infof("PR #%d: reviewers already requested", pr.GetNumber())
		return
	}
	if _, _, err := s.client.PullRequests.RequestReviewers(githubContext, s.owner, s.repo, pr.GetNumber(),
		github.ReviewersRequest{Reviewers: users}); err != nil {
		logger.Errorf("PR #%d: request reviewers failed: %s", pr.GetNumber(), err)
		return
	}
	logger.Infof("PR #%d: requested reviewers %v", pr.GetNumber(), users)
}

// postEscalationComment 说明该 PR 检查已通过但未自动合并的原因。
func (s *session) postEscalationComment(pr *github.PullRequest, reason string) {
	number := pr.GetNumber()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s -->\n", escalateCommentMarker, pr.GetHead().GetSHA())
	b.WriteString("### 已转人工审查 / Sent for manual review\n\n")
	b.WriteString("本 PR 通过了检查，但当前不满足自动合并条件，已转给维护者审阅。\n\n")
	b.WriteString("This PR passed the checks but doesn't meet the automerge conditions right now, so it has been sent to maintainers for review.\n\n")
	fmt.Fprintf(&b, "- 原因 / Reason: `%s`\n", reason)
	b.WriteString("- 规则版本 / Rules: `" + automergeRuleTag + "`\n")
	body := b.String()
	if _, _, err := s.client.Issues.CreateComment(githubContext, s.owner, s.repo, number, &github.IssueComment{Body: &body}); err != nil {
		logger.Errorf("PR #%d: post escalation comment failed: %s", number, err)
	}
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
