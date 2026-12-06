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
	"encoding/json"
	"fmt"
	"strings"

	"github.com/siyuan-note/bazaar/rules"
)

// MergeIntentFileName 是 PR Check 分析阶段写出的自动合并意图文件名。
//
// 它只描述「本 PR 通过了检查、想增删什么」，是**事实**而非授权：自动合并会重新读取
// PR 当前状态与 main 上的列表后重新判定。文件随 check job 的 artifact 上传，
// 贡献者无法写入（artifact 只能由本仓库的 workflow 产生）。
const MergeIntentFileName = "bazaar-merge.json"

// MergeIntentSchemaV 为意图文件结构版本；自动合并遇到未知版本会直接放弃该候选。
const MergeIntentSchemaV = 1

// 自动合并支持的两种形态。更换维护者不在此列：它与「接管他人包」结构同构，必须人工核实。
const (
	MergeIntentAddKind    = "add"
	MergeIntentDelistKind = "delist"
)

// MergeIntentEntry 是单个 owner/repo 的增删目标。
type MergeIntentEntry struct {
	Type string `json:"type"` // plugin / theme / icon / template / widget
	Repo string `json:"repo"` // owner/repo，与 PR 提交的列表文件逐字节一致
	// PackageName 仅在 add 时存在，为 rules.Check 读取到的清单 name。
	// 自动合并用它在当前 stage 索引中重新做一次跨类型唯一性检查。
	PackageName string `json:"package_name,omitempty"`
}

// MergeIntent 是 PR Check 产出给自动合并的意图。
type MergeIntent struct {
	V       int                `json:"v"`
	Number  int                `json:"number"`
	HeadSHA string             `json:"head_sha"`
	Kind    string             `json:"kind"`
	Entries []MergeIntentEntry `json:"entries"`
}

// ValidateMergeIntent 校验意图文件的结构。返回的 error 只用于日志，不是双语 Issue。
func ValidateMergeIntent(m *MergeIntent) error {
	if m == nil {
		return fmt.Errorf("nil merge intent")
	}
	if m.V != MergeIntentSchemaV {
		return fmt.Errorf("unsupported merge intent schema version %d", m.V)
	}
	if m.Number < 1 {
		return fmt.Errorf("invalid PR number %d", m.Number)
	}
	if len(m.HeadSHA) != 40 || strings.Trim(m.HeadSHA, "0123456789abcdef") != "" {
		return fmt.Errorf("invalid head sha %q", m.HeadSHA)
	}
	if len(m.Entries) == 0 {
		return fmt.Errorf("merge intent has no entries")
	}
	switch m.Kind {
	case MergeIntentAddKind:
		if len(m.Entries) != 1 {
			return fmt.Errorf("add intent must carry exactly one entry, got %d", len(m.Entries))
		}
	case MergeIntentDelistKind:
		// 重复项会让「删除条数」与目标条数对不上：applyIntent 会报错并放弃合并，
		// 与其在写入阶段失败，不如在这里就拒绝，错误信息也更清楚。
		seen := make(map[string]struct{}, len(m.Entries))
		for _, e := range m.Entries {
			key := e.Type + "/" + strings.ToLower(e.Repo)
			if _, dup := seen[key]; dup {
				return fmt.Errorf("delist entry %q (%s) appears more than once", e.Repo, e.Type)
			}
			seen[key] = struct{}{}
		}
	default:
		return fmt.Errorf("unknown merge intent kind %q", m.Kind)
	}
	for _, e := range m.Entries {
		if _, ok := rules.ParsePackageType(e.Type); !ok {
			return fmt.Errorf("unknown package type %q", e.Type)
		}
		if !validRepoPath(e.Repo) {
			return fmt.Errorf("invalid repo %q", e.Repo)
		}
		if m.Kind == MergeIntentAddKind && e.PackageName == "" {
			return fmt.Errorf("add entry %q is missing package_name", e.Repo)
		}
	}
	return nil
}

// MarshalMergeIntent 序列化意图文件（紧凑 JSON，供 artifact 使用）。
func MarshalMergeIntent(m *MergeIntent) ([]byte, error) {
	return json.Marshal(m)
}

// ParseMergeIntent 解析意图文件内容。
func ParseMergeIntent(data []byte) (*MergeIntent, error) {
	var m MergeIntent
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse merge intent: %w", err)
	}
	if err := ValidateMergeIntent(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// OwnerOf 返回 owner/repo 的 owner；格式不合法时返回空串。
func OwnerOf(ownerRepo string) string {
	if !validRepoPath(ownerRepo) {
		return ""
	}
	owner, _, _ := strings.Cut(ownerRepo, "/")
	return owner
}

// validRepoPath 要求恰好一段 "/"，两侧非空、无空白；与 ParseReposFromTxt 的判定一致。
func validRepoPath(repoPath string) bool {
	owner, repo, ok := strings.Cut(repoPath, "/")
	return ok && owner != "" && repo != "" &&
		!strings.Contains(repo, "/") &&
		strings.TrimSpace(repoPath) == repoPath &&
		!strings.ContainsAny(repoPath, " \t")
}
