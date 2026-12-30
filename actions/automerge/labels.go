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
	"context"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

const (
	// autoMergeLabel 标记由本工作流写入 main 的 PR。
	//
	// 自动合并不经过 GitHub 的 merge，PR 最终状态是 closed 而非 merged，列表里看不出区别；
	// 打标签后可以按它筛出这批 PR 复核。名字与颜色沿用维护者手工打的那一个。
	autoMergeLabel      = "Auto-merge"
	autoMergeLabelColor = "32f445"
	checkLabelColor     = "0969DA"
)

func addPRLabel(ctx context.Context, client *github.Client, owner, repo string, number int, name, color string) error {
	labels := []string{name}
	_, _, err := client.Issues.AddLabelsToIssue(ctx, owner, repo, number, labels)
	if err == nil {
		return nil
	}
	// PR 是刚取回来的，404 只可能是仓库没有这个标签：建好后重试一次。
	if !util.IsGitHubNotFound(err) {
		return err
	}
	if _, err := util.EnsureRepoLabel(ctx, client, owner, repo, name, color, ""); err != nil {
		return err
	}
	_, _, err = client.Issues.AddLabelsToIssue(ctx, owner, repo, number, labels)
	return err
}
