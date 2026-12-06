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
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

// applyDeprecatedRegistry 在全部类型写盘后统一应用弃用注册表。
//
// 不再在 performStage 内按类型就地应用：替代包可以跨类型，解析包名需要读取目标类型的 Stage，
// 而 performStage 按 plugins → themes → icons → templates → widgets 顺序写盘，
// 就地应用时「插件 → 挂件」这类目标类型尚未重写的组合只能读到上一轮的 Stage 数据。
//
// 只回写本轮 stagedTypes 中的类型：未重写的类型其弃用字段与未变化的注册表一致，保持原样；
// 但解析表始终读全部五个 Stage 文件，跨类型目标才能定位到包名。
func applyDeprecatedRegistry(root string, stagedTypes []rules.PackageType, registry *util.DeprecatedRegistry) error {
	if registry == nil || len(stagedTypes) == 0 {
		return nil
	}

	reposByType := make(map[rules.PackageType][]util.StageRepo, len(rules.AllPackageTypes()))
	for _, packageType := range rules.AllPackageTypes() {
		stageFile, err := util.ReadStageFile(filepath.Join(root, "stage", packageType.StageJSONFile()))
		if err != nil {
			return fmt.Errorf("read stage [%s] for deprecation: %w", packageType.StageJSONFile(), err)
		}
		reposByType[packageType] = stageFile.Repos
	}
	targets := util.NewDeprecatedTargets(reposByType)

	for _, packageType := range stagedTypes {
		repos := reposByType[packageType]
		if repos == nil {
			continue
		}
		for _, warning := range util.ApplyDeprecatedRegistry(packageType, repos, registry, targets) {
			logger.Errorf("deprecation registry warning: %s", warning)
		}
		for i := range repos {
			// 与 performStage 写盘前一致：弃用原因是在这之后写入的，冗余 locale 与空 funding 需再清理一次。
			rules.ClearEmptyFunding(&repos[i].Package)
			rules.ClearRedundantLocales(&repos[i].Package)
		}
		data, err := util.MarshalSortedIndentedJSON(util.StageFile{Repos: repos})
		if err != nil {
			return fmt.Errorf("marshal stage [%s]: %w", packageType.StageJSONFile(), err)
		}
		if err = os.WriteFile(filepath.Join(root, "stage", packageType.StageJSONFile()), data, 0644); err != nil {
			return fmt.Errorf("write stage [%s]: %w", packageType.StageJSONFile(), err)
		}
	}
	return nil
}

// deprecatedDriftTypes 返回「索引里的弃用字段与注册表不一致」的包类型。
//
// 只改 deprecated.json 的那轮 Stage 会重建全部类型；若它失败（推送冲突、限流中止、
// 进程中断），索引就停在旧的弃用信息上。listStageDiff 只比较仓库集合，看不出这种差异，
// 于是每隔一小时的 heal 会一直认为索引健康，错误信息留到下一次有人改列表为止。
//
// 判断方式是直接复用写盘流水线：把磁盘上的索引重新走一遍 applyDeprecatedRegistry 的
// 后处理，按同一格式序列化，再与现有字节比较。这样不必另写一套「弃用标志、原因、
// 替代包、choices 是否一致」的比对，也就不会与真正的写盘逻辑漂移。
//
// 只读本地文件，不访问仓库 API。缺索引文件的类型跳过：那属于待入库，由 listStageDiff 负责。
func deprecatedDriftTypes(root string, registry *util.DeprecatedRegistry) ([]rules.PackageType, error) {
	if registry == nil {
		return nil, nil
	}

	rawByType := make(map[rules.PackageType][]byte, len(rules.AllPackageTypes()))
	reposByType := make(map[rules.PackageType][]util.StageRepo, len(rules.AllPackageTypes()))
	for _, packageType := range rules.AllPackageTypes() {
		raw, err := os.ReadFile(filepath.Join(root, "stage", packageType.StageJSONFile()))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("read stage [%s] for deprecation drift: %w", packageType.StageJSONFile(), err)
		}
		stageFile, err := util.ParseStageFile(raw)
		if err != nil {
			return nil, fmt.Errorf("parse stage [%s] for deprecation drift: %w", packageType.StageJSONFile(), err)
		}
		rawByType[packageType] = raw
		reposByType[packageType] = stageFile.Repos
	}
	if len(rawByType) == 0 {
		return nil, nil
	}
	// 替代包可跨类型，解析包名必须读全部已存在的索引。
	targets := util.NewDeprecatedTargets(reposByType)

	var drift []rules.PackageType
	for _, packageType := range rules.AllPackageTypes() {
		raw, ok := rawByType[packageType]
		if !ok {
			continue
		}
		// 解析同一份字节两次得到互不影响的数据：后处理会就地修改 Package。
		candidate, err := util.ParseStageFile(raw)
		if err != nil {
			return nil, fmt.Errorf("parse stage [%s] for deprecation drift: %w", packageType.StageJSONFile(), err)
		}
		util.ApplyDeprecatedRegistry(packageType, candidate.Repos, registry, targets)
		for i := range candidate.Repos {
			rules.ClearEmptyFunding(&candidate.Repos[i].Package)
			rules.ClearRedundantLocales(&candidate.Repos[i].Package)
		}
		want, err := util.MarshalSortedIndentedJSON(candidate)
		if err != nil {
			return nil, fmt.Errorf("marshal stage [%s] for deprecation drift: %w", packageType.StageJSONFile(), err)
		}
		// 工作区的检出换行可能不是 LF（Windows 上 core.autocrlf=true），比较前统一。
		if !bytes.Equal(want, normalizeNewlinesBytes(raw)) {
			drift = append(drift, packageType)
		}
	}
	return drift, nil
}

// addDeprecatedDriftJobs 为索引与注册表不一致的类型补一个只重建、不打仓库 API 的 job。
// 检测失败只记日志：这是兜底，不该让它中断整轮 Stage。
func addDeprecatedDriftJobs(repoRoot string, jobs stageJobs, registry *util.DeprecatedRegistry, reposByType map[rules.PackageType][]string) {
	drift, err := deprecatedDriftTypes(repoRoot, registry)
	if err != nil {
		logger.Errorf("detect deprecation registry drift failed: %s", err)
		return
	}
	for _, packageType := range drift {
		if _, exists := jobs[packageType]; exists {
			continue // 已安排重建（列表变化或弃用注册表变化），后处理会顺带修正
		}
		jobs[packageType] = packageStageJob{
			repos:        reposByType[packageType],
			checkRepos:   make(Set),
			registryOnly: true,
		}
		logger.Infof("deprecation drift [%s]: rebuilding the index without repository API checks", packageType.Plural())
	}
}

// normalizeNewlinesBytes 把 CRLF 折叠为 LF，用于与规范写盘结果做字节比较。
func normalizeNewlinesBytes(data []byte) []byte {
	return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
}
