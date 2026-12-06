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

// FilterLoginSet 去掉 already 中已有的项（大小写不敏感）；already 为空则原样返回。
func FilterLoginSet(logins []string, already map[string]struct{}) []string {
	if len(logins) == 0 || len(already) == 0 {
		return logins
	}
	out := make([]string, 0, len(logins))
	for _, login := range logins {
		if _, ok := already[strings.ToLower(login)]; ok {
			continue
		}
		out = append(out, login)
	}
	return out
}

// RequestReviewers 给单个 PR 请求审查者，跳过 PR 作者与已请求者。
//
// PR Check 与 automerge 都需要这一步，只有「是否跳过作者」的差异：两边都跳。
// 名单为空、PR 已无可请求对象或 API 失败时只记日志，不返回错误 —— 请求审查是尽力而为，
// 调用方的流程不应因此中断。
func RequestReviewers(ctx context.Context, client *github.Client, owner, repo string, pr *github.PullRequest, logins []string) {
	if client == nil || pr == nil || len(logins) == 0 {
		return
	}
	number := pr.GetNumber()
	users := FilterLogin(logins, pr.GetUser().GetLogin())

	requested, _, err := client.PullRequests.ListReviewers(ctx, owner, repo, number)
	if err != nil {
		logger.Errorf("PR #%d: list reviewers failed: %s", number, err)
		return
	}
	already := make(map[string]struct{}, len(requested.Users))
	for _, u := range requested.Users {
		already[strings.ToLower(u.GetLogin())] = struct{}{}
	}
	users = FilterLoginSet(users, already)
	if len(users) == 0 {
		logger.Infof("PR #%d: reviewers already requested", number)
		return
	}
	if _, _, err := client.PullRequests.RequestReviewers(ctx, owner, repo, number,
		github.ReviewersRequest{Reviewers: users}); err != nil {
		logger.Errorf("PR #%d: request reviewers failed: %s", number, err)
		return
	}
	logger.Infof("PR #%d: requested reviewers %v", number, users)
}
