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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

const (
	stageModeFull        = "full"
	stageModeIncremental = "incremental"
	// stageModeHeal 只检查「列表里有、stage/*.json 里没有」的仓库。
	// 用作定时兜底：索引健康时不产生任何仓库 API 调用，且不依赖调用方提供 baseline。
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
	if sha == "" {
		return true
	}
	for _, c := range sha {
		if c != '0' {
			return false
		}
	}
	return true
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
	beforeSet := make(Set, len(before))
	for _, r := range before {
		beforeSet[r] = struct{}{}
	}
	added := make([]string, 0)
	for _, r := range after {
		if _, ok := beforeSet[r]; !ok {
			added = append(added, r)
		}
	}
	return added
}

// reposSetEqual 判断两个列表作为集合是否相等（忽略顺序）。
func reposSetEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	setA := make(Set, len(a))
	for _, r := range a {
		setA[r] = struct{}{}
	}
	for _, r := range b {
		if _, ok := setA[r]; !ok {
			return false
		}
	}
	return true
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

// pendingCheckRepos 返回列表中尚未出现在 stage/<type>.json 的仓库（保序、去重）。
//
// 这是「列表 ⊆ 索引」不变式的检测端：正常情况下为空；非空表示某轮增量 Stage 没跑完，
// 或该仓库持续 Stage 失败。增量与 heal 两种模式都靠它收敛。
func pendingCheckRepos(repoRoot string, packageType rules.PackageType, repos []string) (Set, error) {
	staged, err := util.StagedRepoPaths(repoRoot, packageType)
	if err != nil {
		return nil, fmt.Errorf("read stage %s: %w", packageType.StageJSONFile(), err)
	}
	pending := make(Set)
	for _, repo := range repos {
		if _, ok := staged[strings.ToLower(repo)]; ok {
			continue
		}
		pending[repo] = struct{}{}
	}
	return pending, nil
}

// buildHealStageJobs 只针对待入库仓库生成 jobs；没有待入库仓库时返回空 map。
func buildHealStageJobs(repoRoot string, reposByType map[rules.PackageType][]string) (stageJobs, error) {
	jobs := make(stageJobs)
	for _, packageType := range rules.AllPackageTypes() {
		repos := reposByType[packageType]
		check, err := pendingCheckRepos(repoRoot, packageType, repos)
		if err != nil {
			return nil, err
		}
		if len(check) == 0 {
			continue
		}
		jobs[packageType] = packageStageJob{repos: repos, checkRepos: check}
		logger.Infof("heal [%s]: listed=%d pending=%d", packageType.Plural(), len(repos), len(check))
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
		// 自愈：把「列表里有、索引里没有」的仓库一并纳入本轮检查。
		//
		// 增量范围来自 before_sha，而 before_sha 由调用方给出。自动合并每次推送都会
		// dispatch 一轮 Stage，若其中某轮排队时被更晚的 dispatch 顶掉（concurrency 只保留
		// 一个 pending），被顶掉那轮的新增就再也不会出现在后续轮的 diff 里。
		// 用「列表 ⊆ 索引」这条不变式兜住：只要还有仓库没入库，就本轮补上。
		pending, err := pendingCheckRepos(repoRoot, packageType, afterRepos)
		if err != nil {
			return nil, err
		}
		added := len(check)
		for r := range pending {
			check[r] = struct{}{}
		}
		// 列表有变化（含纯下架）时必须重建该类型索引，即使没有任何仓库需要打 API。
		if !listsChanged && len(check) == 0 {
			continue
		}
		jobs[packageType] = packageStageJob{repos: afterRepos, checkRepos: check}
		logger.Infof("incremental [%s]: listed=%d added=%d pending=%d", packageType.Plural(), len(afterRepos), added, len(check)-added)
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
