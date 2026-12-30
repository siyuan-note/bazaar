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
// 只要有一条不成立就照常请求人工审查。反过来，两条都成立时不再请求审查者：
// automerge 会在产物保留期（见 actions/automerge/artifacts.go 的 artifactMaxAge）内
// 每 30 分钟重试，直到合并、被拒转人工，或 PR head 变更。
//
// 因此产物保留期不可短于 Stage 窗口：窗口期内 add 会被暂态跳过且不转人工，
// 若产物先过期，这类 PR 就既不再合并也不再复检（常规复检跳过未带 Check 的 ci-passed PR）。
func automergeWillHandle() bool {
	if !util.IsTruthy(AUTOMERGE_ENABLED) {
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
	util.RequestReviewers(githubContext, githubRepoClient, owner, repo, pr, users)
}
