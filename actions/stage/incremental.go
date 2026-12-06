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
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

const (
	stageModeFull        = "full"
	stageModeIncremental = "incremental"
	// stageModeHeal 只对齐「列表」与「stage/*.json」的差异：补上缺的、去掉多的。
	// 用作定时兜底：两者一致时不产生任何仓库 API 调用，且不依赖调用方提供 baseline。
	stageModeHeal = "heal"
)

// packageStageJob 某一包类型本轮要执行的 staging。
// checkRepos == nil 表示对 repos 全量打 API；非 nil 时仅检查集合内路径（可为空，用于纯下架重建）。
type packageStageJob struct {
	repos        []string
	checkRepos   Set
	registryOnly bool
}

// stageJobs 本轮要跑的类型 → job；未出现的类型在增量模式下表示列表未变，跳过。
type stageJobs map[rules.PackageType]packageStageJob

func stageModeFromEnv() string {
	mode := strings.TrimSpace(strings.ToLower(os.Getenv("STAGE_MODE")))
	switch mode {
	case stageModeIncremental, stageModeHeal:
		return mode
	default:
		return stageModeFull
	}
}

func stageBeforeSHAFromEnv() string {
	return strings.TrimSpace(os.Getenv("STAGE_BEFORE_SHA"))
}

// isZeroGitSHA 判断是否为 GitHub 对「新 ref 首次 push」使用的全零占位 SHA。
func isZeroGitSHA(sha string) bool {
	return strings.Trim(sha, "0") == ""
}

// shouldCheck 判断 owner/repo 是否需要打 GitHub API。
// checkRepos == nil 表示全查。
func shouldCheck(ownerRepo string, checkRepos Set) bool {
	if checkRepos == nil {
		return true
	}
	_, ok := checkRepos[ownerRepo]
	return ok
}

// reposAdded 返回 after 相对 before 新出现的路径（保序）。
func reposAdded(before, after []string) []string {
	beforeSet := repoSet(before)
	added := make([]string, 0)
	for _, r := range after {
		if _, ok := beforeSet[r]; !ok {
			added = append(added, r)
		}
	}
	return added
}

// repoSet 把仓库列表转为集合。列表文件本就要求无重复行，因此不需要去重提示。
func repoSet(repos []string) Set {
	set := make(Set, len(repos))
	for _, r := range repos {
		set[r] = struct{}{}
	}
	return set
}

// reposSetEqual 判断两个列表作为集合是否相等（忽略顺序）。
func reposSetEqual(a, b []string) bool {
	return len(a) == len(b) && maps.Equal(repoSet(a), repoSet(b))
}

func countCheckRepos(jobs stageJobs) int {
	var n int
	for _, job := range jobs {
		if job.checkRepos == nil {
			n += len(job.repos)
			continue
		}
		n += len(job.checkRepos)
	}
	return n
}

// registryOnlyStageJobs 判断本轮是否只因弃用注册表变化而重建索引。
func registryOnlyStageJobs(jobs stageJobs) bool {
	if len(jobs) == 0 {
		return false
	}
	for _, job := range jobs {
		if !job.registryOnly {
			return false
		}
	}
	return true
}

func buildFullStageJobs(reposByType map[rules.PackageType][]string) stageJobs {
	jobs := make(stageJobs, len(reposByType))
	for packageType, repos := range reposByType {
		jobs[packageType] = packageStageJob{repos: repos, checkRepos: nil}
	}
	return jobs
}

// resolveStageJobs 按 STAGE_MODE / STAGE_BEFORE_SHA 决定本轮 jobs。
// 增量失败（before 无效、git 不可读、解析失败）时回退全量。
func resolveStageJobs(ctx context.Context, repoRoot string, reposByType map[rules.PackageType][]string) (stageJobs, string) {
	mode := stageModeFromEnv()
	switch mode {
	case stageModeHeal:
		jobs, err := buildHealStageJobs(repoRoot, reposByType)
		if err != nil {
			logger.Errorf("build heal stage jobs failed: %s; falling back to full", err)
			return buildFullStageJobs(reposByType), stageModeFull
		}
		logger.Infof("stage mode: heal, types=%d, repos to check=%d", len(jobs), countCheckRepos(jobs))
		return jobs, stageModeHeal
	case stageModeIncremental:
	default:
		logger.Infof("stage mode: full")
		return buildFullStageJobs(reposByType), stageModeFull
	}

	beforeSHA := stageBeforeSHAFromEnv()
	if isZeroGitSHA(beforeSHA) {
		logger.Errorf("stage mode incremental requested but STAGE_BEFORE_SHA empty/zero; falling back to full")
		return buildFullStageJobs(reposByType), stageModeFull
	}
	if !gitCommitReadable(ctx, repoRoot, beforeSHA) {
		logger.Errorf("stage mode incremental requested but before commit [%s] not readable (shallow clone?); falling back to full", beforeSHA)
		return buildFullStageJobs(reposByType), stageModeFull
	}

	jobs, err := buildIncrementalStageJobs(ctx, repoRoot, beforeSHA, reposByType)
	if err != nil {
		logger.Errorf("build incremental stage jobs failed: %s; falling back to full", err)
		return buildFullStageJobs(reposByType), stageModeFull
	}
	logger.Infof("stage mode: incremental (before=%s), types=%d, repos to check=%d", beforeSHA, len(jobs), countCheckRepos(jobs))
	return jobs, stageModeIncremental
}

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
// 两侧一致时返回空 map。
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

func buildIncrementalStageJobs(ctx context.Context, repoRoot, beforeSHA string, reposByType map[rules.PackageType][]string) (stageJobs, error) {
	jobs := make(stageJobs)
	for _, packageType := range rules.AllPackageTypes() {
		listFile := packageType.ReposListFile()
		beforeData, err := gitShowFile(ctx, repoRoot, beforeSHA, listFile)
		if err != nil {
			return nil, fmt.Errorf("git show %s:%s: %w", beforeSHA, listFile, err)
		}
		beforeRepos, err := util.ParseReposFromBytes(listFile, beforeData)
		if err != nil {
			return nil, fmt.Errorf("parse before %s: %w", listFile, err)
		}
		afterRepos := reposByType[packageType]
		listsChanged := !reposSetEqual(beforeRepos, afterRepos)
		check := make(Set)
		if listsChanged {
			for _, r := range reposAdded(beforeRepos, afterRepos) {
				check[r] = struct{}{}
			}
		}
		// 自愈：把列表与索引的差异一并纳入本轮。
		//
		// 增量范围来自 before_sha，而 before_sha 由调用方给出。自动合并每次推送都会
		// dispatch 一轮 Stage，若其中某轮排队时被更晚的 dispatch 顶掉（concurrency 只保留
		// 一个 pending），被顶掉那轮的新增就再也不会出现在后续轮的 diff 里。
		// 用「列表 == 索引」这条不变式兜住：两个方向的差异都在本轮处理。
		pending, stale, err := listStageDiff(repoRoot, packageType, afterRepos)
		if err != nil {
			return nil, err
		}
		added := len(check)
		for _, repo := range pending {
			check[repo] = struct{}{}
		}
		// 列表有变化（含纯下架）、有待入库、或索引尚有已下架条目时，都必须重建该类型。
		if !listsChanged && len(check) == 0 && len(stale) == 0 {
			continue
		}
		jobs[packageType] = packageStageJob{repos: afterRepos, checkRepos: check}
		logger.Infof("incremental [%s]: listed=%d added=%d pending=%d stale=%d", packageType.Plural(), len(afterRepos), added, len(check)-added, len(stale))
	}
	registryChanged, err := gitPathChanged(ctx, repoRoot, beforeSHA, util.DeprecatedRegistryRelPath)
	if err != nil {
		return nil, fmt.Errorf("check %s change: %w", util.DeprecatedRegistryRelPath, err)
	}
	if registryChanged {
		for _, packageType := range rules.AllPackageTypes() {
			if _, exists := jobs[packageType]; exists {
				continue
			}
			jobs[packageType] = packageStageJob{
				repos:        reposByType[packageType],
				checkRepos:   make(Set),
				registryOnly: true,
			}
		}
		logger.Infof("incremental [%s]: rebuild all package types without repository API checks", util.DeprecatedRegistryRelPath)
	}
	return jobs, nil
}

func gitPathChanged(ctx context.Context, repoRoot, beforeSHA, relPath string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "diff", "--name-only", beforeSHA, "--", filepath.ToSlash(relPath))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return false, fmt.Errorf("git diff --name-only %s -- %s: %s", beforeSHA, relPath, msg)
	}
	return strings.TrimSpace(stdout.String()) != "", nil
}

func gitCommitReadable(ctx context.Context, repoRoot, sha string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "cat-file", "-e", sha+"^{commit}")
	return cmd.Run() == nil
}

func gitShowFile(ctx context.Context, repoRoot, rev, relPath string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// 统一用正斜杠路径，兼容 Windows 工作区
	relPath = filepath.ToSlash(relPath)
	cmd := exec.CommandContext(ctx, "git", "-C", repoRoot, "show", rev+":"+relPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return stdout.Bytes(), nil
}
