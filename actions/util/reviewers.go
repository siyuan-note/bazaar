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
	"context"
	"strings"

	"github.com/google/go-github/v89/github"
)

// ParseLoginList 解析逗号分隔的 GitHub 登录名：去空白、去空项、保序去重（大小写不敏感）。
// 空串或缺省返回 nil，调用方据此跳过请求审查。
func ParseLoginList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		key := strings.ToLower(item)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, item)
	}
	return out
}

// FilterLogin 从列表中去掉指定登录名（大小写不敏感）；exclude 为空则原样返回。
func FilterLogin(logins []string, exclude string) []string {
	if exclude == "" || len(logins) == 0 {
		return logins
	}
	ex := strings.ToLower(exclude)
	out := make([]string, 0, len(logins))
	for _, login := range logins {
		if strings.ToLower(login) == ex {
			continue
		}
		out = append(out, login)
	}
	return out
}

// ReviewRequest 描述一次「请求审查者」的实际结果。
type ReviewRequest struct {
	// Requested 是本次新请求成功的登录名。
	Requested []string
	// Pending 是此前已被请求、仍在等待的登录名。
	Pending []string
}

// Notified 报告是否至少有一位审查者会被通知到（新请求或已在等待）。
// 调用方据此决定能否在评论里说「已转给维护者」。
func (r ReviewRequest) Notified() bool {
	return len(r.Requested)+len(r.Pending) > 0
}

// planReviewRequest 从候选名单里分出「本次要请求」与「已在等待」，跳过 PR 作者。
// 纯函数，便于单独验证这两条排除规则。
func planReviewRequest(logins []string, author string, already map[string]struct{}) (fresh, pending []string) {
	for _, login := range FilterLogin(logins, author) {
		if _, ok := already[strings.ToLower(login)]; ok {
			pending = append(pending, login)
			continue
		}
		fresh = append(fresh, login)
	}
	return fresh, pending
}

// RequestReviewers 给单个 PR 请求审查者，跳过 PR 作者与已请求者。
//
// PR Check 与 automerge 都需要这一步，只有「是否跳过作者」的差异：两边都跳。
// 名单为空、PR 已无可请求对象或 API 失败时只记日志，不返回错误 —— 请求审查是尽力而为，
// 调用方的流程不应因此中断；返回值让调用方知道自己是否真的通知到了人。
func RequestReviewers(ctx context.Context, client *github.Client, owner, repo string, pr *github.PullRequest, logins []string) ReviewRequest {
	var result ReviewRequest
	if client == nil || pr == nil || len(logins) == 0 {
		return result
	}
	number := pr.GetNumber()

	requested, _, err := client.PullRequests.ListReviewers(ctx, owner, repo, number)
	if err != nil {
		logger.Errorf("PR #%d: list reviewers failed: %s", number, err)
		return result
	}
	already := make(map[string]struct{}, len(requested.Users))
	for _, u := range requested.Users {
		already[strings.ToLower(u.GetLogin())] = struct{}{}
	}
	fresh, pending := planReviewRequest(logins, pr.GetUser().GetLogin(), already)
	result.Pending = pending
	if len(fresh) == 0 {
		// 两种「没有可请求对象」的原因要分开记：名单里只有作者时，说「已经请求过」会误导排查。
		if len(pending) > 0 {
			logger.Infof("PR #%d: reviewers already requested: %v", number, pending)
		} else {
			logger.Infof("PR #%d: no reviewer left after excluding the PR author %q", number, pr.GetUser().GetLogin())
		}
		return result
	}
	if _, _, err := client.PullRequests.RequestReviewers(ctx, owner, repo, number,
		github.ReviewersRequest{Reviewers: fresh}); err != nil {
		logger.Errorf("PR #%d: request reviewers failed: %s", number, err)
		return result
	}
	result.Requested = fresh
	logger.Infof("PR #%d: requested reviewers %v", number, fresh)
	return result
}
