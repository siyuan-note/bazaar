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
	"fmt"
	"strconv"
	"strings"
)

// ParsePositiveInt 解析 GitHub Actions 注入的编号（PR_NUMBER / ISSUE_NUMBER 等）。
// name 仅用于错误文案。缺失、非法或非正时返回错误。
//
// 各工作流都需要「把环境变量里的编号转成正整数」，集中在此以免每个 action 各写一份。
func ParsePositiveInt(name, raw string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s %q is not a positive integer", name, raw)
	}
	return n, nil
}

// IsTruthy 判断「是否启用」类配置值：1 / true / yes / y / on（大小写不敏感，忽略首尾空白）视为开启。
//
// 仓库变量既可能由 workflow 的 `||` 表达式拼出空串，也可能被维护者手写成 `True`、`y` 等，
// 因此各处判定必须走同一个函数；否则同一个值在不同工作流里会得到不同结论。
func IsTruthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "y", "on":
		return true
	default:
		return false
	}
}

// SplitOwnerRepo 严格解析 `owner/repo`：恰好一个斜杠、两侧非空且不含空白。
//
// 用于处理来自外部（PR 内容、意图文件、配置）的标识。GitHub 框架注入的
// `GITHUB_REPOSITORY` 也走这里：多判一条空白不会误伤，却能挡住手填的脏值。
func SplitOwnerRepo(ownerRepo string) (owner, repo string, ok bool) {
	owner, repo, ok = strings.Cut(ownerRepo, "/")
	if !ok || owner == "" || repo == "" {
		return "", "", false
	}
	if strings.Contains(repo, "/") {
		return "", "", false
	}
	if strings.TrimSpace(ownerRepo) != ownerRepo {
		return "", "", false
	}
	if strings.ContainsAny(owner, " \t") || strings.ContainsAny(repo, " \t") {
		return "", "", false
	}
	return owner, repo, true
}

// OwnerOf 返回 owner/repo 的 owner；格式不合法时返回空串。
func OwnerOf(ownerRepo string) string {
	owner, _, ok := SplitOwnerRepo(ownerRepo)
	if !ok {
		return ""
	}
	return owner
}
