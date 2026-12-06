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

// Stage 的自愈模式与「列表 ⇄ 索引」差异检测。
//
// 不变式：列表里的每个 owner/repo 都应在 stage/<type>.json 里有条目，反之亦然。
// 两个方向的差异都在这里检测；增量模式与定时 heal 模式共用。

import (
	"fmt"
	"slices"
	"strings"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

// listStageDiff 比较列表与 stage/<type>.json，返回两个方向的差异。
//
//   - pending：列表有、索引无（某轮 Stage 没跑完，或该仓库持续 Stage 失败）
//   - stale：索引有、列表无（该仓库已下架，但索引尚未重建）
//
// 纯下架本来就会让多余条目消失：performStage 只遍历列表构建索引，列表变了就会重建该类型，
// 不在列表里的旧条目不进入结果（例如 33ff92a18 下架 hito0512/DynamicTodo 后，
// 7e20e85d4 的 Staging 提交随之删掉了它在 widgets.json 里的条目）。
// stale 因此只在「下架那次重建失败，且该类型此后没再重建」时残留；定时 heal 负责收口。
func listStageDiff(repoRoot string, packageType rules.PackageType, repos []string) (pending, stale []string, err error) {
	staged, err := util.StagedRepoPaths(repoRoot, packageType)
	if err != nil {
		return nil, nil, fmt.Errorf("read stage %s: %w", packageType.StageJSONFile(), err)
	}
	listed := make(map[string]struct{}, len(repos))
	for _, repo := range repos {
		key := strings.ToLower(repo)
		listed[key] = struct{}{}
		if _, ok := staged[key]; !ok {
			pending = append(pending, repo)
		}
	}
	for key, original := range staged {
		if _, ok := listed[key]; !ok {
			stale = append(stale, original)
		}
	}
	slices.Sort(stale)
	return pending, stale, nil
}

// buildHealStageJobs 对齐列表与索引：补上待入库仓库，并重建含多余条目的类型。
// 只有 stale 时 checkRepos 为空集合（重建但不打任何仓库 API）。两侧一致时返回空 map。
func buildHealStageJobs(repoRoot string, reposByType map[rules.PackageType][]string) (stageJobs, error) {
	jobs := make(stageJobs)
	for _, packageType := range rules.AllPackageTypes() {
		repos := reposByType[packageType]
		pending, stale, err := listStageDiff(repoRoot, packageType, repos)
		if err != nil {
			return nil, err
		}
		if len(pending) == 0 && len(stale) == 0 {
			continue
		}
		check := make(Set, len(pending))
		for _, repo := range pending {
			check[repo] = struct{}{}
		}
		jobs[packageType] = packageStageJob{repos: repos, checkRepos: check}
		logger.Infof("heal [%s]: listed=%d pending=%d stale=%d", packageType.Plural(), len(repos), len(pending), len(stale))
	}
	return jobs, nil
}
