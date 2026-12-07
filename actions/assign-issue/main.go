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
assign-issue 给非 Stage 工作流产生的 Issue 自动 assign 维护者。

Stage 会为每个入库失败的包创建带 `stage-fail` 标签的 Issue，正文直接 @ 包作者；
这类 Issue 不在这里处理。其余 Issue（人工提交、其它自动化）在打开或重开时，
从 BAZAAR_MAINTAINERS（未设置时回退 BAZAAR_REVIEWERS）取的名单中 assign 维护者。

跳过规则：
  - Issue 是 PR（issues 事件不会给 PR 触发，这里只做防御性判断）
  - Issue 不是 open
  - 带 stage-fail 标签
  - 已有 assignee（不覆盖人工指派）

名单解析、跳过 author、去重与 10 人上限都是纯函数，便于单测。

GitHub 限制：用 GITHUB_TOKEN 创建 Issue 不会触发 issues 事件（防递归规则）。
其它工作流若用 GITHUB_TOKEN 创建 Issue，需要在创建后直接执行本 action
（设置 ISSUE_NUMBER 后 `go run ./actions/assign-issue`），或改用 PAT 创建。
*/

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/88250/gulu"
	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

const (
	stageFailLabel = "stage-fail"
	// GitHub 单个 Issue 最多 10 个 assignee，超出会被 API 拒绝。
	maxAssignees = 10

	requestTimeout = 30 * time.Second
)

var (
	logger = gulu.Log.NewLogger(os.Stdout)

	GITHUB_REPOSITORY  = os.Getenv("GITHUB_REPOSITORY") // bazaar 仓库 owner/repo（Actions 自动注入）
	GITHUB_TOKEN       = os.Getenv("GITHUB_TOKEN")      // Actions 令牌，需 issues: write
	ISSUE_NUMBER       = os.Getenv("ISSUE_NUMBER")      // 目标 Issue 编号
	BAZAAR_MAINTAINERS = os.Getenv("BAZAAR_MAINTAINERS")
	BAZAAR_REVIEWERS   = os.Getenv("BAZAAR_REVIEWERS")
)

func main() {
	if err := run(context.Background()); err != nil {
		logger.Fatalf("%s", err)
	}
}

func run(ctx context.Context) error {
	owner, repo, ok := util.SplitOwnerRepo(strings.TrimSpace(GITHUB_REPOSITORY))
	if !ok {
		return fmt.Errorf("GITHUB_REPOSITORY %q is not owner/repo", GITHUB_REPOSITORY)
	}
	number, err := parseIssueNumber(ISSUE_NUMBER)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(GITHUB_TOKEN)
	if token == "" {
		return errors.New("GITHUB_TOKEN is empty")
	}
	client, err := util.NewGitHubClient(token, requestTimeout)
	if err != nil {
		return fmt.Errorf("create GitHub client: %w", err)
	}

	logins := pickMaintainers(BAZAAR_MAINTAINERS, BAZAAR_REVIEWERS)
	if len(logins) == 0 {
		logger.Infof("skip assign: both BAZAAR_MAINTAINERS and BAZAAR_REVIEWERS are empty")
		return nil
	}
	return assignMaintainers(ctx, client, owner, repo, number, logins)
}

func parseIssueNumber(raw string) (int, error) {
	number, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || number <= 0 {
		return 0, fmt.Errorf("ISSUE_NUMBER %q is not a positive integer", raw)
	}
	return number, nil
}

// pickMaintainers 优先使用维护者名单；未设置时回退到审查者名单，
// 让本工作流在只配置了 BAZAAR_REVIEWERS 的仓库里也能直接工作。
func pickMaintainers(primary, fallback string) []string {
	if logins := util.ParseLoginList(primary); len(logins) != 0 {
		return logins
	}
	return util.ParseLoginList(fallback)
}

// hasLabel 判断 Issue 是否带指定标签；GitHub 标签名大小写不敏感。
func hasLabel(issue *github.Issue, name string) bool {
	for _, label := range issue.GetLabels() {
		if strings.EqualFold(label.GetName(), name) {
			return true
		}
	}
	return false
}

// assigneeCandidates 从名单里去掉 Issue 作者与已有 assignee，并截到 GitHub 的 10 人上限。
// 已经指派过的用户不重复添加；author 为空时不做排除。
func assigneeCandidates(logins []string, author string, existing map[string]struct{}) []string {
	authorKey := strings.ToLower(strings.TrimSpace(author))
	out := make([]string, 0, min(len(logins), maxAssignees))
	for _, login := range logins {
		key := strings.ToLower(login)
		if key != "" && key == authorKey {
			continue
		}
		if _, ok := existing[key]; ok {
			continue
		}
		out = append(out, login)
		if len(out) == maxAssignees {
			break
		}
	}
	return out
}

func loginSet(users []*github.User) map[string]struct{} {
	out := make(map[string]struct{}, len(users))
	for _, user := range users {
		if login := strings.TrimSpace(user.GetLogin()); login != "" {
			out[strings.ToLower(login)] = struct{}{}
		}
	}
	return out
}

func loginList(users []*github.User) []string {
	out := make([]string, 0, len(users))
	for _, user := range users {
		if login := strings.TrimSpace(user.GetLogin()); login != "" {
			out = append(out, login)
		}
	}
	return out
}

func isUnprocessable(err error) bool {
	resp, ok := errors.AsType[*github.ErrorResponse](err)
	return ok && resp.Response != nil && resp.Response.StatusCode == http.StatusUnprocessableEntity
}

// assignMaintainers 读取 Issue 现状后按跳过规则决定是否指派。
// 整批指派返回 422 时逐个重试：名单里混入非仓库协作者时仍能把有效的人指派上。
func assignMaintainers(ctx context.Context, client *github.Client, owner, repo string, number int, logins []string) error {
	issue, _, err := client.Issues.Get(ctx, owner, repo, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if issue.IsPullRequest() {
		logger.Infof("skip assign: #%d is a pull request", number)
		return nil
	}
	if issue.GetState() != "open" {
		logger.Infof("skip assign: #%d is %s", number, issue.GetState())
		return nil
	}
	if hasLabel(issue, stageFailLabel) {
		logger.Infof("skip assign: #%d has label %q (created by Stage)", number, stageFailLabel)
		return nil
	}
	existing := loginSet(issue.GetAssignees())
	if len(existing) != 0 {
		logger.Infof("skip assign: #%d already has assignees %v", number, loginList(issue.GetAssignees()))
		return nil
	}

	candidates := assigneeCandidates(logins, issue.GetUser().GetLogin(), existing)
	if len(candidates) == 0 {
		logger.Infof("skip assign: #%d has no candidate after excluding the author and existing assignees", number)
		return nil
	}

	if _, _, err = client.Issues.AddAssignees(ctx, owner, repo, number, candidates); err == nil {
		logger.Infof("assigned #%d to %v", number, candidates)
		return nil
	} else if !isUnprocessable(err) {
		return fmt.Errorf("add assignees %v to #%d: %w", candidates, number, err)
	}

	// 整批被拒（通常是名单里有人不是仓库协作者），逐个人重试，只跳过无效项。
	logger.Warnf("batch assign to #%d failed (%s), retrying one by one", number, err)
	var added []string
	for _, login := range candidates {
		if _, _, err := client.Issues.AddAssignees(ctx, owner, repo, number, []string{login}); err != nil {
			if isUnprocessable(err) {
				logger.Warnf("skip invalid assignee %q for #%d: %s", login, number, err)
				continue
			}
			return fmt.Errorf("add assignee %q to #%d: %w", login, number, err)
		}
		added = append(added, login)
	}
	if len(added) == 0 {
		logger.Warnf("no assignee could be added to #%d", number)
		return nil
	}
	logger.Infof("assigned #%d to %v", number, added)
	return nil
}
