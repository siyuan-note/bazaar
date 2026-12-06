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
	"strings"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

var (
	BAZAAR_REVIEWERS = os.Getenv("BAZAAR_REVIEWERS") // 逗号分隔的 GitHub 用户名（仓库 Variables 注入）
)

// automergeWillHandle 判断该 PR 是否会被自动合并工作流直接写入 main。
//
// 两个条件必须同时成立：
//  1. 仓库变量 AUTOMERGE_ENABLED 为真（自动合并确实会运行）
//  2. 本轮分析产出的意图与当前 PR head 一致（意图文件随 artifact 一同发布）
//
// 只要有一条不成立就照常请求人工审查：自动合并被关掉、跑失败、或作者又推了新提交时，
// 审查请求是唯一能保证 PR 不会无人处理的手段。
func automergeWillHandle() bool {
	if !isTruthyValue(AUTOMERGE_ENABLED) {
		return false
	}
	path := strings.TrimSpace(MERGE_INTENT_INPUT)
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logger.Warnf("read merge intent [%s] failed: %s", path, err)
		}
		return false
	}
	intent, err := util.ParseMergeIntent(data)
	if err != nil {
		logger.Warnf("parse merge intent [%s] failed: %s", path, err)
		return false
	}
	headSHA := strings.TrimSpace(os.Getenv("PR_HEAD_SHA"))
	return headSHA == "" || intent.HeadSHA == headSHA
}

// isTruthyValue 判断「是否启用」类变量值：1 / true / yes / on 视为开启。
func isTruthyValue(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// maybeRequestReviewers 在检查通过后请求审查者。
// 名单来自 BAZAAR_REVIEWERS；会跳过 PR 作者与已请求者。
// 缺环境变量、名单为空或 API 失败时只记日志，不中断检查。
func maybeRequestReviewers(checkResult *CheckResult) {
	if !checkResultCIPassed(checkResult) {
		return
	}
	// 会被自动合并的 PR 不再请求人工审查：合并关闭后审查请求只剩噪音。
	if automergeWillHandle() {
		logger.Infof("skip request reviewers: PR qualifies for automerge")
		return
	}
	users := util.ParseLoginList(BAZAAR_REVIEWERS)
	if len(users) == 0 {
		logger.Infof("skip request reviewers: BAZAAR_REVIEWERS empty")
		return
	}

	owner, repo, prNumber, ok := prIdentity()
	if !ok {
		logger.Infof("skip request reviewers: PR_NUMBER or GITHUB_REPOSITORY not set / invalid")
		return
	}

	pr, _, err := githubRepoClient.PullRequests.Get(githubContext, owner, repo, prNumber)
	if err != nil {
		logger.Errorf("get PR #%d for reviewers failed: %s", prNumber, err)
		return
	}
	users = util.FilterLogin(users, pr.GetUser().GetLogin())

	requested, _, err := githubRepoClient.PullRequests.ListReviewers(githubContext, owner, repo, prNumber)
	if err != nil {
		logger.Errorf("list PR #%d reviewers failed: %s", prNumber, err)
		return
	}
	alreadyUsers := make(map[string]struct{}, len(requested.Users))
	for _, u := range requested.Users {
		alreadyUsers[strings.ToLower(u.GetLogin())] = struct{}{}
	}
	users = util.FilterLoginSet(users, alreadyUsers)
	if len(users) == 0 {
		logger.Infof("PR #%d reviewers already requested, skip", prNumber)
		return
	}

	_, _, err = githubRepoClient.PullRequests.RequestReviewers(githubContext, owner, repo, prNumber, github.ReviewersRequest{
		Reviewers: users,
	})
	if err != nil {
		logger.Errorf("request reviewers on PR #%d failed: %s", prNumber, err)
		return
	}
	logger.Infof("requested reviewers on PR #%d: %v", prNumber, users)
}
