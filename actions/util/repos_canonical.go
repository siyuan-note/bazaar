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

// 列表文件的规范形式：按 owner/repo 字典序排列、每行一个、LF、末尾单个换行。
//
// 行序不影响任何语义（PR Check 的 diff、Stage 的增量判断都按集合比较，stage/*.json 的顺序
// 由 updated 决定），但排好序能让同一作者的条目相邻，减少并发 PR 在同一位置的冲突。
// 解析与逐行校验见 repos.go。

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"
)

// CompareRepoPaths 按 owner/repo 的字典序比较，用于把列表文件按作者聚成相邻区块。
//
// 大小写不敏感（GitHub 的 owner/repo 不区分大小写），先比 owner 再比 repo；
// 两者折叠后仍相等时退回原始字节序，保证全序稳定，避免排序结果依赖输入顺序。
func CompareRepoPaths(a, b string) int {
	aOwner, aRepo, _ := strings.Cut(a, "/")
	bOwner, bRepo, _ := strings.Cut(b, "/")
	if c := strings.Compare(strings.ToLower(aOwner), strings.ToLower(bOwner)); c != 0 {
		return c
	}
	if c := strings.Compare(strings.ToLower(aRepo), strings.ToLower(bRepo)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

// SortRepoPaths 返回按 CompareRepoPaths 升序排列的新切片，不修改入参。
func SortRepoPaths(repos []string) []string {
	sorted := append([]string(nil), repos...)
	slices.SortFunc(sorted, CompareRepoPaths)
	return sorted
}

// RepoListSorted 判断仓库列表是否已按 CompareRepoPaths 严格升序排列。
// 重复项视为未排序（相等即违反严格升序），与 ParseReposFromTxtStrict 的去重要求一致。
func RepoListSorted(repos []string) bool {
	for i := 1; i < len(repos); i++ {
		if CompareRepoPaths(repos[i-1], repos[i]) >= 0 {
			return false
		}
	}
	return true
}

// FormatRepoList 把仓库列表序列化为列表文件内容：每行一个 owner/repo、LF 换行、末尾恰好一个换行。
// 空列表返回 nil（不产生孤立换行）。写回一律走本函数，避免 CRLF 与末尾换行缺失。
func FormatRepoList(repos []string) []byte {
	if len(repos) == 0 {
		return nil
	}
	var b strings.Builder
	b.Grow(len(repos) * 24)
	for _, repo := range repos {
		b.WriteString(repo)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// normalizedRepoList 读取列表文件并返回其规范形式：去重、按 CompareRepoPaths 升序、LF、末尾单个换行。
func normalizedRepoList(filePath string) (data []byte, err error) {
	repos, err := ParseReposFromTxt(filePath)
	if err != nil {
		return nil, err
	}
	return FormatRepoList(SortRepoPaths(repos)), nil
}

// RepoListNeedsSort 判断列表文件是否与规范形式不同，即是否需要重排。
// 按字节比较，因此乱序、重复行、CRLF、缺失的末尾换行都会被报告为需要重排。
// 只读，可直接用于 CI 校验。
func RepoListNeedsSort(filePath string) (needs bool, err error) {
	data, err := normalizedRepoList(filePath)
	if err != nil {
		return false, err
	}
	current, err := os.ReadFile(filePath)
	if err != nil {
		return false, err
	}
	return !bytes.Equal(current, data), nil
}

// SortRepoListFile 读取列表文件、按 CompareRepoPaths 重排后写回，返回是否发生改动。
//
// 解析用宽松模式（与 Stage 读取 main 的语义一致），写回统一为 LF + 末尾单个换行，
// 因此也会顺带修正 CRLF 与缺失的末尾换行。文件不存在时返回错误。
// 已是规范形式时不做写入，保证工作流可反复运行而不再产生提交。
func SortRepoListFile(filePath string) (changed bool, err error) {
	data, err := normalizedRepoList(filePath)
	if err != nil {
		return false, err
	}
	current, err := os.ReadFile(filePath)
	if err != nil {
		return false, err
	}
	if bytes.Equal(current, data) {
		return false, nil
	}
	if err = os.WriteFile(filePath, data, 0644); err != nil {
		return false, err
	}
	return true, nil
}

// HasRepoPath 判断列表中是否已存在该 owner/repo（大小写不敏感，与 GitHub 语义一致）。
func HasRepoPath(repos []string, repoPath string) bool {
	return slices.ContainsFunc(repos, func(repo string) bool {
		return strings.EqualFold(repo, repoPath)
	})
}

// InsertRepoSorted 把 owner/repo 插到列表中的有序位置并返回新列表。
//
// 已存在（大小写不敏感）时返回原列表与 inserted=false，调用方据此判断幂等性。
// 入参视为已排序；未排序的列表只会得到「位置不精确」的结果，不会失败。
func InsertRepoSorted(repos []string, repoPath string) (out []string, inserted bool, err error) {
	if _, _, ok := SplitOwnerRepo(repoPath); !ok {
		return nil, false, fmt.Errorf("invalid repo path %q", repoPath)
	}
	if HasRepoPath(repos, repoPath) {
		return repos, false, nil
	}
	at := slices.IndexFunc(repos, func(existing string) bool {
		return CompareRepoPaths(existing, repoPath) > 0
	})
	if at < 0 {
		at = len(repos)
	}
	out = make([]string, 0, len(repos)+1)
	out = append(out, repos[:at]...)
	out = append(out, repoPath)
	out = append(out, repos[at:]...)
	return out, true, nil
}

// RemoveRepoPaths 从列表中删除指定的 owner/repo（大小写不敏感），返回新列表与删除条数。
func RemoveRepoPaths(repos []string, remove []string) (out []string, removed int) {
	if len(remove) == 0 {
		return repos, 0
	}
	out = make([]string, 0, len(repos))
	for _, repo := range repos {
		if slices.ContainsFunc(remove, func(target string) bool {
			return strings.EqualFold(repo, target)
		}) {
			removed++
			continue
		}
		out = append(out, repo)
	}
	return out, removed
}
