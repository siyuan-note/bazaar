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
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/siyuan-note/bazaar/rules"
)

// ThemeJsAllowlistRelPath 为仓库根目录下「允许包含 theme.js」的主题列表相对路径。
const ThemeJsAllowlistRelPath = "config/themes-theme-js-allowlist.txt"

// ParseReposFromTxt 从 TXT 文件解析包列表：按行分割、跳过空行，校验每行为合法 owner/repo，返回 []string。
// 不做 TrimSpace，行首尾或 owner/repo 内含空格均视为解析错误。兼容多种换行符（\n、\r\n、\r）。
// 空行与重复 owner/repo 是否允许不在本函数把关：Stage / 弃用校验 / 巡检用宽松语义
// （跳过空行、重复项保留首次出现并记警告），PR Check 用 ParseReposFromTxtStrict。
func ParseReposFromTxt(filePath string) (repos []string, err error) {
	return parseReposFromFile(filePath, false)
}

// ParseReposFromTxtStrict 与 ParseReposFromTxt 相同，但额外要求空行只能出现在文件末尾且最多一行，
// 且同一个 owner/repo 只能出现一次。
// 仅供 PR Check 校验本 PR 提交的列表文件：Stage 读的是 main 上的既有内容，不应因一处多余空行整轮失败。
func ParseReposFromTxtStrict(filePath string) (repos []string, err error) {
	return parseReposFromFile(filePath, true)
}

func parseReposFromFile(filePath string, strict bool) (repos []string, err error) {
	fileLabel := filepath.Base(filePath)
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, rules.LocalizedErr(
			fmt.Sprintf("无法读取 `%s`：%v。请确认该文件存在于 PR 变更中且路径正确。", fileLabel, err),
			fmt.Sprintf("Couldn't read `%s`: %v. Please make sure the file exists in the PR changes and the path is correct.", fileLabel, err),
			err,
		)
	}
	return ParseReposFromBytesWithMode(fileLabel, data, strict)
}

// ParseReposFromBytes 从 TXT 内容解析包列表，规则与 ParseReposFromTxt 相同（跳过空行）。
// fileLabel 用于错误文案（通常为文件名，如 plugins.txt）。
func ParseReposFromBytes(fileLabel string, data []byte) (repos []string, err error) {
	return ParseReposFromBytesWithMode(fileLabel, data, false)
}

// ParseReposFromBytesStrict 从 TXT 内容解析包列表，额外要求空行只能出现在文件末尾且最多一行，
// 且同一个 owner/repo 只能出现一次。
func ParseReposFromBytesStrict(fileLabel string, data []byte) (repos []string, err error) {
	return ParseReposFromBytesWithMode(fileLabel, data, true)
}

// ParseReposFromBytesWithMode 按 strict 决定是否把中间空行与重复 owner/repo 视为错误。
// strict 只用于 PR Check：它要提示作者改掉多余空行与重复行，而 Stage 读的是 main 上的既有内容。
// 宽松模式下重复项保留首次出现，避免 stage 索引出现两个指向同一仓库的条目。
func ParseReposFromBytesWithMode(fileLabel string, data []byte, strict bool) (repos []string, err error) {
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	lines := make([]string, 0)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err = scanner.Err(); err != nil {
		return nil, rules.LocalizedErr(
			fmt.Sprintf("读取 `%s` 失败：%v。请确认文件编码与换行正常后重新提交。", fileLabel, err),
			fmt.Sprintf("Failed to read `%s`: %v. Please make sure the file encoding and line endings are fine, then submit again.", fileLabel, err),
			err,
		)
	}

	repos = make([]string, 0, len(lines))
	// 同一 owner/repo 只允许出现一次：重复行会让 stage 索引出现两个指向同一仓库的条目，
	// 也会让「一个 PR 只能添加一个包」的计数与包名唯一性检查互相打架。
	firstLineByRepo := make(map[string]int, len(lines))
	for i, line := range lines {
		lineNum := i + 1
		// 空行：宽松模式跳过；严格模式只允许出现在文件末尾且最多一行（形如 "a\n\n"）
		if line == "" || strings.TrimSpace(line) == "" {
			if !strict {
				continue
			}
			if line == "" && i == len(lines)-1 {
				continue
			}
			return nil, emptyLineError(fileLabel, lineNum)
		}
		if line != strings.TrimSpace(line) {
			return nil, rules.LocalizedErr(
				fmt.Sprintf("`%s` 第 %d 行首尾不能含空格：`%s`。请删除首尾空格后重新提交。", fileLabel, lineNum, line),
				fmt.Sprintf("`%s` line %d can't have leading or trailing spaces: `%s`. Please remove the spaces and submit again.", fileLabel, lineNum, line),
				nil,
			)
		}
		parts := strings.Split(line, "/")
		if len(parts) != 2 {
			return nil, rules.LocalizedErr(
				fmt.Sprintf("`%s` 第 %d 行格式无效（应为 `owner/repo`）：`%s`。请改成例如 `siyuan-note/plugin-sample` 后重新提交。", fileLabel, lineNum, line),
				fmt.Sprintf("`%s` line %d has an invalid format (expected `owner/repo`): `%s`. Please change it to something like `siyuan-note/plugin-sample`, then submit again.", fileLabel, lineNum, line),
				nil,
			)
		}
		owner, repo := parts[0], parts[1]
		if owner == "" || repo == "" {
			return nil, rules.LocalizedErr(
				fmt.Sprintf("`%s` 第 %d 行格式无效（owner 与 repo 均不能为空）：`%s`。请改成 `owner/repo` 格式后重新提交。", fileLabel, lineNum, line),
				fmt.Sprintf("`%s` line %d is invalid (owner and repo both need to be non-empty): `%s`. Please use the `owner/repo` format, then submit again.", fileLabel, lineNum, line),
				nil,
			)
		}
		if strings.IndexFunc(owner, unicode.IsSpace) >= 0 || strings.IndexFunc(repo, unicode.IsSpace) >= 0 {
			return nil, rules.LocalizedErr(
				fmt.Sprintf("`%s` 第 %d 行 `owner/repo` 不能含空格：`%s`。请去掉空格后重新提交。", fileLabel, lineNum, line),
				fmt.Sprintf("`%s` line %d `owner/repo` can't contain spaces: `%s`. Please remove the spaces and submit again.", fileLabel, lineNum, line),
				nil,
			)
		}
		repoPath := owner + "/" + repo
		// 判定键统一转小写：GitHub 的 owner/repo 不区分大小写，大小写不同的两条指向的是同一个仓库。
		key := strings.ToLower(repoPath)
		if firstLine, duplicated := firstLineByRepo[key]; duplicated {
			if strict {
				return nil, duplicateLineError(fileLabel, lineNum, firstLine, repoPath)
			}
			logger.Warnf("%s line %d repeats line %d (%s); ignoring the duplicate", fileLabel, lineNum, firstLine, repoPath)
			continue
		}
		firstLineByRepo[key] = lineNum
		repos = append(repos, repoPath)
	}
	return repos, nil
}

// emptyLineError 生成「列表文件中间出现空行」的双语错误。
func emptyLineError(fileLabel string, lineNum int) error {
	return rules.LocalizedErr(
		fmt.Sprintf("`%s` 第 %d 行不能为空行或只含空格。空行只允许出现在文件末尾，且最多一行；请删除该行后重新提交。", fileLabel, lineNum),
		fmt.Sprintf("`%s` line %d must not be empty or contain only spaces. A blank line is allowed only at the end of the file, at most one; please remove this line and submit again.", fileLabel, lineNum),
		nil,
	)
}

// duplicateLineError 生成「列表文件出现重复 owner/repo」的双语错误，指出重复行与其首次出现的行号。
func duplicateLineError(fileLabel string, lineNum, firstLine int, repoPath string) error {
	return rules.LocalizedErr(
		fmt.Sprintf("`%s` 第 %d 行的 `%s` 与第 %d 行重复。每个 `owner/repo` 在文件中只能出现一次；请删除重复行后重新提交。", fileLabel, lineNum, repoPath, firstLine),
		fmt.Sprintf("`%s` line %d repeats `%s` from line %d. Each `owner/repo` may appear only once in the file; please remove the duplicate line and submit again.", fileLabel, lineNum, repoPath, firstLine),
		nil,
	)
}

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
	for _, repo := range repos {
		if strings.EqualFold(repo, repoPath) {
			return true
		}
	}
	return false
}

// InsertRepoSorted 把 owner/repo 插到列表中的有序位置并返回新列表。
//
// 已存在（大小写不敏感）时返回原列表与 inserted=false，调用方据此判断幂等性。
// 入参视为已排序；未排序的列表只会得到「位置不精确」的结果，不会失败。
func InsertRepoSorted(repos []string, repoPath string) (out []string, inserted bool, err error) {
	if !validRepoPath(repoPath) {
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
		hit := false
		for _, target := range remove {
			if strings.EqualFold(repo, target) {
				hit = true
				break
			}
		}
		if hit {
			removed++
			continue
		}
		out = append(out, repo)
	}
	return out, removed
}
