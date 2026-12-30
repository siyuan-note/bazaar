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
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

const (
	// stagingWindow 是「列表已写入、索引尚未生成」的有效窗口。
	//
	// 自动合并写 main 后会 dispatch Stage，正常几分钟内完成。这段时间里 stage/*.json 还是旧的，
	// package.name 占用集也因此滞后：同名的另一个 add PR 若在此窗口内合并，索引里会出现两个同名包。
	// 因此在窗口内拒绝 add；本轮已成功推送且已保留包名的仓库除外。
	//
	// 之所以要限定时长而不是永久拒绝：某个仓库若因 Release 损坏长期 Stage 失败，它一直是
	// 「在列表里但不在索引里」，永久拒绝会让所有 add 都被它阻塞。
	stagingWindow = 6 * time.Hour
	// stagingPendingMaxChecks 限制逐仓查 git 历史的次数，避免异常状态下刷历史。
	stagingPendingMaxChecks = 2 * maxCandidatesPerRun
)

type batchRepo struct {
	typ  rules.PackageType
	repo string // 小写 owner/repo
}

// batchAdditions 只记录本轮已成功推送的新增包，不能用候选意图提前豁免 Stage 窗口。
type batchAdditions map[batchRepo]string

func (added batchAdditions) recordPush(intent *util.MergeIntent) {
	for _, e := range intent.Entries {
		typ, _ := rules.ParsePackageType(e.Type) // 已由 decide 校验
		key := batchRepo{typ, strings.ToLower(e.Repo)}
		if intent.Kind == util.MergeIntentAddKind {
			added[key] = strings.ToLower(e.PackageName)
		} else {
			delete(added, key)
		}
	}
}

// 每次对齐 main 后重新核对；外部下架的仓库不能继续占名或享有本轮豁免。
func (added batchAdditions) reservedNames(lists *listSnapshot) map[string]struct{} {
	names := make(map[string]struct{}, len(added))
	for key, name := range added {
		if !lists.hasRepo(key.typ, key.repo) {
			delete(added, key)
			continue
		}
		names[name] = struct{}{}
	}
	return names
}

// loadStagedRepos 读取五个 stage/*.json，返回每个类型已入库的仓库（键为小写）。
func loadStagedRepos(root string) (map[rules.PackageType]map[string]util.StagedRepoEntry, error) {
	staged := make(map[rules.PackageType]map[string]util.StagedRepoEntry, len(rules.AllPackageTypes()))
	for _, typ := range rules.AllPackageTypes() {
		entries, err := util.StagedRepoEntries(root, typ)
		if err != nil {
			return nil, fmt.Errorf("read stage %s: %w", typ.StageJSONFile(), err)
		}
		staged[typ] = entries
	}
	return staged, nil
}

// occupiedPackageNames 用「当前列表 + 索引」重建已占用的 package.name（键为小写）。
//
// 不能直接用索引里的全部 name：已下架、索引尚未重建的条目仍留在 stage/*.json 里，
// 它们的名字不属于任何在架包。算进占用集会让新包的合法名字被判为「已被占用」，
// 从而触发不必要的复检。
func occupiedPackageNames(lists *listSnapshot, staged map[rules.PackageType]map[string]util.StagedRepoEntry) map[string]struct{} {
	occupied := make(map[string]struct{})
	if lists == nil || staged == nil {
		return occupied
	}
	for typ, entries := range staged {
		for _, entry := range entries {
			if entry.PackageName == "" || !lists.hasRepo(typ, entry.RepoPath) {
				continue
			}
			occupied[strings.ToLower(entry.PackageName)] = struct{}{}
		}
	}
	return occupied
}

// loadDeprecatedSet 读取 deprecated.json，返回「类型/owner-repo」（小写）集合。
func loadDeprecatedSet(root string) (map[string]struct{}, error) {
	registry, err := util.ReadDeprecatedRegistry(filepath.Join(root, util.DeprecatedRegistryRelPath))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", util.DeprecatedRegistryRelPath, err)
	}
	set := make(map[string]struct{})
	for _, typ := range rules.AllPackageTypes() {
		for repoPath := range registry.Entries(typ) {
			set[typ.String()+"/"+strings.ToLower(repoPath)] = struct{}{}
		}
	}
	return set, nil
}

// pendingStagedRepos 返回尚未入库且本轮也没有保留包名的仓库。
func pendingStagedRepos(lists *listSnapshot, staged map[rules.PackageType]map[string]util.StagedRepoEntry, added batchAdditions) []string {
	if lists == nil || staged == nil {
		return nil
	}
	var pending []string
	for typ, repos := range lists.repos {
		entries := staged[typ]
		for _, repo := range repos {
			key := strings.ToLower(repo)
			if _, ok := entries[key]; !ok && added[batchRepo{typ, key}] == "" {
				pending = append(pending, repo)
			}
		}
	}
	return pending
}

// recentlyStaged 判断该仓库是否在 window 内被加入列表。
//
// 用 git log -S 找最后一次改变该行出现次数的提交：字符串带上换行，
// 避免 owner/repo 是另一个更长仓库名的前缀时误命中。
func recentlyStaged(ctx context.Context, root, repoPath string, listFile string, since time.Time) (bool, error) {
	out, err := git(ctx, root, "log", "-1", "--format=%ct", "-S", repoPath+"\n", "--", listFile)
	if err != nil {
		return false, err
	}
	text := strings.TrimSpace(out)
	if text == "" {
		return false, nil
	}
	seconds, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return false, fmt.Errorf("parse commit time %q: %w", text, err)
	}
	return time.Unix(seconds, 0).After(since), nil
}

// stagingInFlight 判断「窗口是否尚未关闭」，返回处于窗口内的仓库供日志。
//
// 只在确实存在待入库仓库、且其中至少一个是在 window 内加入时返回 true。
// 长期 Stage 失败的仓库加入时间已远早于窗口，不会阻塞新的自动合并。
func stagingInFlight(ctx context.Context, root string, lists *listSnapshot, staged map[rules.PackageType]map[string]util.StagedRepoEntry, added batchAdditions, now time.Time) ([]string, error) {
	pending := pendingStagedRepos(lists, staged, added)
	if len(pending) == 0 {
		return nil, nil
	}
	if len(pending) > stagingPendingMaxChecks {
		// 待入库数量异常多时说明 Stage 整体积压，保守地视为窗口开启。
		return pending, nil
	}
	since := now.Add(-stagingWindow)
	listFileByRepo := make(map[string]string, len(pending))
	for typ, repos := range lists.repos {
		for _, repo := range repos {
			listFileByRepo[repo] = typ.ReposListFile()
		}
	}
	var recent []string
	for _, repo := range pending {
		ok, err := recentlyStaged(ctx, root, repo, listFileByRepo[repo], since)
		if err != nil {
			return nil, err
		}
		if ok {
			recent = append(recent, repo)
		}
	}
	return recent, nil
}
