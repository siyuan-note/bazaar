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

/*
request-review 给「PR Check 不负责」的 PR 请求集市维护者审查。

PR Check 只在 PR 涉及五个包列表、deprecated.json 或黑名单路径时触发
（见 .github/workflows/pr-check.yml 的 paths）。这些 PR 的审查请求由 PR Check 自己决定：
检查通过后请求，会被自动合并的形态则抑制（见 actions/check/reviewer.go）。
其余 PR（改 actions/、工作流、文档等）原本没有任何工作流盯着，审查请求由本 action 补上。

跳过：
  - draft：与 PR Check 同一不变式，转 ready 后事件会再次触发
  - PR 已关闭或合并（排队期间被合并的竞态）
  - 带 ci-skip 标签：维护者的刹车
  - 触及 PR Check 负责的路径：否则会与「自动合并形态不请求审查」冲突
  - PR 上的审查名单已被人为安排：存在待审者，或 timeline 里出现过
    review_request_removed。本工作流只负责填初始值，维护者手动增删 reviewer
    后不会再把名单加回去（见 inspectReviewerList）。

是否有人提交过 review 不参与判断：提交 review 会让该用户从 requested_reviewers
消失，若据此跳过，维护者给出 CHANGES_REQUESTED 后作者推修复提交就等不到复检请求。

名单来自 BAZAAR_REVIEWERS，作者与已请求者由 util.RequestReviewers 排除；
名单为空、身份非法或 API 失败时只记日志，不中断工作流。
*/

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/88250/gulu"
	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

const (
	// skipLabel 维护者的刹车：与 PR Check 一致，带此标签就不再自动处理。
	skipLabel = "ci-skip"

	requestTimeout = 30 * time.Second
)

var (
	logger = gulu.Log.NewLogger(os.Stdout)

	GITHUB_REPOSITORY = os.Getenv("GITHUB_REPOSITORY") // bazaar 仓库 owner/repo（Actions 自动注入）
	GITHUB_TOKEN      = os.Getenv("GITHUB_TOKEN")      // Actions 令牌，需 pull-requests: write
	PR_NUMBER         = os.Getenv("PR_NUMBER")         // 目标 PR 编号
	BAZAAR_REVIEWERS  = os.Getenv("BAZAAR_REVIEWERS")  // 逗号分隔的 GitHub 用户名（仓库 Variables 注入）
)

func main() {
	if err := run(context.Background()); err != nil {
		logger.Fatalf("%s", err)
	}
}

func run(ctx context.Context) error {
	users := util.ParseLoginList(BAZAAR_REVIEWERS)
	if len(users) == 0 {
		logger.Infof("skip request reviewers: BAZAAR_REVIEWERS empty")
		return nil
	}
	owner, repo, ok := util.SplitOwnerRepo(strings.TrimSpace(GITHUB_REPOSITORY))
	if !ok {
		return fmt.Errorf("GITHUB_REPOSITORY %q is not owner/repo", GITHUB_REPOSITORY)
	}
	number, err := parsePRNumber(PR_NUMBER)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(GITHUB_TOKEN)
	if token == "" {
		return fmt.Errorf("GITHUB_TOKEN is empty")
	}
	client, err := util.NewGitHubClient(token, requestTimeout)
	if err != nil {
		return fmt.Errorf("create GitHub client: %w", err)
	}
	return runWith(ctx, client, owner, repo, number, users)
}

// runWith 与 GitHub 客户端的构造解耦，便于用 httptest 覆盖完整判定。
func runWith(ctx context.Context, client *github.Client, owner, repo string, number int, users []string) error {
	pr, _, err := client.PullRequests.Get(ctx, owner, repo, number)
	if err != nil {
		return fmt.Errorf("get PR #%d: %w", number, err)
	}
	if reason := skipReason(pr); reason != "" {
		logger.Infof("skip request reviewers: PR #%d %s", number, reason)
		return nil
	}

	files, err := listChangedFiles(ctx, client, owner, repo, number)
	if err != nil {
		return fmt.Errorf("list files of PR #%d: %w", number, err)
	}
	if path, owned := firstPRCheckOwnedPath(files); owned {
		logger.Infof("skip request reviewers: PR #%d touches %q, PR Check owns those PRs", number, path)
		return nil
	}

	// 名单已被人为安排就完全不动：本工作流只负责填初始值。
	// 维护者手动增删 reviewer 后，这里绝不能把名单重新加回去。
	state, err := inspectReviewerList(ctx, client, owner, repo, number)
	if err != nil {
		return fmt.Errorf("inspect reviewers of PR #%d: %w", number, err)
	}
	if state.handled() {
		logger.Infof("skip request reviewers: PR #%d %s", number, state.reason())
		return nil
	}

	result := util.RequestReviewers(ctx, client, owner, repo, pr, users)
	if !result.Notified() {
		logger.Infof("PR #%d: no reviewer was notified (empty list, author only, or API failure)", number)
	}
	return nil
}

func parsePRNumber(raw string) (int, error) {
	number, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || number <= 0 {
		return 0, fmt.Errorf("PR_NUMBER %q is not a positive integer", raw)
	}
	return number, nil
}

// skipReason 返回跳过原因；空串表示应当继续请求审查。
// 纯函数，便于单测。
func skipReason(pr *github.PullRequest) string {
	if pr.GetDraft() {
		return "is a draft"
	}
	if state := pr.GetState(); state != "open" {
		return "is " + state
	}
	for _, label := range pr.GetLabels() {
		if strings.EqualFold(label.GetName(), skipLabel) {
			return "has label " + skipLabel
		}
	}
	return ""
}

// firstPRCheckOwnedPath 返回第一个属于 PR Check 的路径；没有则 owned=false。
//
// 只要 PR 涉及这类路径，PR Check 就会被触发（其 paths 过滤器），由它统一决定审查请求，
// 这里必须让路。路径先 normalize，防止 `./plugins.txt`、`stage\plugins.json` 漏判。
func firstPRCheckOwnedPath(files []*github.CommitFile) (path string, owned bool) {
	for _, file := range files {
		p := util.NormalizeRepoRelPath(file.GetFilename())
		if util.IsPRCheckOwnedPath(p) {
			return p, true
		}
	}
	return "", false
}

// reviewerListState 描述 PR 上审查名单是否已被人为安排过。
//
// 只看「名单本身」的两个信号，不看是否有人提交过 review：
// 提交 review 会让该用户从 requested_reviewers 消失，此时若也跳过，
// 维护者给出 CHANGES_REQUESTED 后作者推修复提交就永远等不到复检请求。
type reviewerListState struct {
	PendingReviewers int  // 仍在等待的 reviewer 数（user + team）
	ReviewRemoved    bool // timeline 中出现过 review_request_removed
}

func (s reviewerListState) handled() bool {
	return s.PendingReviewers > 0 || s.ReviewRemoved
}

func (s reviewerListState) reason() string {
	switch {
	case s.PendingReviewers > 0:
		return fmt.Sprintf("already has %d pending reviewer(s), leaving the list as is", s.PendingReviewers)
	case s.ReviewRemoved:
		return "a review request was removed manually, leaving the list as is"
	default:
		return ""
	}
}

// inspectReviewerList 按「便宜到贵」的顺序检查名单是否已被人为安排，命中即提前返回：
// 1. requested_reviewers：已有待审者（此前请求过，或人工添加）
// 2. timeline：出现过 review_request_removed（人工移除过请求）
//
// 两者都没有，说明这份名单还没人碰过，可以填初始值。
func inspectReviewerList(ctx context.Context, client *github.Client, owner, repo string, number int) (reviewerListState, error) {
	var out reviewerListState

	requested, _, err := client.PullRequests.ListReviewers(ctx, owner, repo, number)
	if err != nil {
		return out, fmt.Errorf("list requested reviewers: %w", err)
	}
	out.PendingReviewers = len(requested.Users) + len(requested.Teams)
	if out.PendingReviewers > 0 {
		return out, nil
	}

	opts := &github.ListOptions{PerPage: 100}
	for {
		events, resp, err := client.Issues.ListIssueTimeline(ctx, owner, repo, number, opts)
		if err != nil {
			return out, fmt.Errorf("list timeline: %w", err)
		}
		for _, event := range events {
			if event.GetEvent() == "review_request_removed" {
				out.ReviewRemoved = true
				return out, nil
			}
		}
		if resp.NextPage == 0 {
			return out, nil
		}
		opts.Page = resp.NextPage
	}
}

// listChangedFiles 拉取 PR 的全部变更文件（GitHub 分页，最多 3000 个）。
func listChangedFiles(ctx context.Context, client *github.Client, owner, repo string, number int) ([]*github.CommitFile, error) {
	var out []*github.CommitFile
	opts := &github.ListOptions{PerPage: 100}
	for {
		files, resp, err := client.PullRequests.ListFiles(ctx, owner, repo, number, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
		if resp.NextPage == 0 {
			return out, nil
		}
		opts.Page = resp.NextPage
	}
}
