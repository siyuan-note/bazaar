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
	"net/http"
	"strings"

	"github.com/google/go-github/v89/github"
)

const CheckLabel = "Check"

// HasLabel 判断标签集合里是否有 name。GitHub 标签名大小写不敏感，比较时忽略大小写。
func HasLabel(labels []*github.Label, name string) bool {
	for _, label := range labels {
		if strings.EqualFold(label.GetName(), name) {
			return true
		}
	}
	return false
}

// EnsureRepoLabel 确保仓库存在指定标签；不存在时按给定颜色与说明创建，返回本次是否新建。
//
// 各工作流都会「先打标、遇 404 再补标签」，这里只保留这一种最小原语，颜色与说明由调用方决定：
//   - 并发创建（另一个运行同时补同一个标签）不算失败：创建报错后再读一次，能读到即视为就绪
//   - 空说明照旧创建；GitHub 允许标签没有说明
func EnsureRepoLabel(ctx context.Context, client *github.Client, owner, repo, name, color, description string) (created bool, err error) {
	_, resp, err := client.Issues.GetLabel(ctx, owner, repo, name)
	if err == nil {
		return false, nil
	}
	if resp == nil || resp.StatusCode != http.StatusNotFound {
		return false, err
	}

	label := &github.Label{Name: new(name), Color: new(color)}
	if description != "" {
		label.Description = new(description)
	}
	if _, _, err = client.Issues.CreateLabel(ctx, owner, repo, label); err != nil {
		// 并发创建时可能已存在，读到即视为成功
		if _, _, getErr := client.Issues.GetLabel(ctx, owner, repo, name); getErr != nil {
			return false, err
		}
		return false, nil
	}
	return true, nil
}
