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
	"strings"

	"github.com/siyuan-note/bazaar/rules"
)

// NormalizeRepoRelPath 将变更路径规范为仓库根相对、正斜杠形式，便于黑白名单匹配。
func NormalizeRepoRelPath(p string) string {
	return strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"), "./")
}

// IsPackageListPath 判断是否为社区可改的集市包列表文件（五个根目录 *.txt）。p 须已 normalize。
func IsPackageListPath(p string) bool {
	for _, typ := range rules.AllPackageTypes() {
		if p == typ.ReposListFile() {
			return true
		}
	}
	return false
}

// IsDeprecatedRegistryPath 判断是否为维护者集中管理的弃用注册表（根目录 deprecated.json）。p 须已 normalize。
func IsDeprecatedRegistryPath(p string) bool {
	return p == DeprecatedRegistryRelPath
}

// IsBlacklistedPRPath 判断是否为社区不可直接改动的路径（stage 索引、theme.js allowlist）。p 须已 normalize。
func IsBlacklistedPRPath(p string) bool {
	return p == ThemeJsAllowlistRelPath || p == "stage" || strings.HasPrefix(p, "stage/")
}

// IsPRCheckOwnedPath 判断 p 是否属于 PR Check 负责的路径。
//
// 与 .github/workflows/pr-check.yml 的 paths 触发器保持一致：会触发 PR Check 的 PR，
// 其审查请求也由 PR Check 决定（actions/check/reviewer.go），其它工作流不得再插手——
// 否则会破坏「自动合并形态的 PR 不请求审查」的设计。
func IsPRCheckOwnedPath(p string) bool {
	return IsPackageListPath(p) || IsDeprecatedRegistryPath(p) || IsBlacklistedPRPath(p)
}
