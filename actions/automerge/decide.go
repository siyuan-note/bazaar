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
	"strings"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

// listSnapshot 是 origin/main 上五个包列表的只读视图。
type listSnapshot struct {
	repos  map[rules.PackageType][]string
	owners map[string]struct{} // 小写 owner
}

// loadListSnapshot 从工作区（已对齐到 origin/main）读取五个列表。
func loadListSnapshot(root string) (*listSnapshot, error) {
	repos, err := util.LoadReposByPackageType(root)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]struct{})
	for _, list := range repos {
		for _, repo := range list {
			if owner := util.OwnerOf(repo); owner != "" {
				owners[strings.ToLower(owner)] = struct{}{}
			}
		}
	}
	return &listSnapshot{repos: repos, owners: owners}, nil
}

func (s *listSnapshot) hasRepo(typ rules.PackageType, repoPath string) bool {
	return util.HasRepoPath(s.repos[typ], repoPath)
}

func (s *listSnapshot) hasOwner(owner string) bool {
	_, ok := s.owners[strings.ToLower(owner)]
	return ok
}

// 准入判决的稳定原因码，供日志与审计使用。
const (
	reasonAdd              = "add"
	reasonDelist           = "delist"
	reasonInvalidInput     = "invalid-input"
	reasonInvalidIntent    = "invalid-intent"
	reasonNumberMismatch   = "number-mismatch"
	reasonNotOpen          = "not-open"
	reasonDraft            = "draft"
	reasonBaseNotMain      = "base-not-main"
	reasonStaleHead        = "stale-head"
	reasonManualReview     = "label-manual-review"
	reasonCISkip           = "label-ci-skip"
	reasonMissingAuthor    = "missing-author"
	reasonBotAuthor        = "bot-author"
	reasonAddOwnerMismatch = "add-owner-mismatch"
	reasonAddOwnerUnlisted = "add-owner-not-listed"
	reasonAddRepoExists    = "add-repo-exists"
	reasonAddNameOccupied  = "add-name-occupied"
	reasonDelistOwnership  = "delist-owner-mismatch"
	reasonDelistMissing    = "delist-repo-missing"
	reasonDelistDeprecated = "delist-deprecated"
	reasonAddStagePending  = "add-stage-pending"
	reasonUnknownKind      = "unknown-kind"
	// reasonAlreadyApplied 表示意图已体现在 main 上（上轮推送成功但收尾中断），只需补关闭。
	reasonAlreadyApplied = "already-applied"
)

// decideOptions 是判定所需的、来自 Stage 索引与弃用注册表的旁证。
type decideOptions struct {
	// stagingPending 为真表示列表里有刚加入、索引尚未生成的仓库（Stage 窗口未关闭）。
	// 此时 package.name 占用集是滞后的，允许 add 会放过同名包的并发。
	stagingPending bool
	// deprecated 是已弃用条目集合，键为「类型/owner-repo」（小写）。
	deprecated map[string]struct{}
}

// isDeprecated 判断该仓库是否已登记在 deprecated.json 中。
func (o decideOptions) isDeprecated(typ rules.PackageType, repoPath string) bool {
	if len(o.deprecated) == 0 {
		return false
	}
	_, ok := o.deprecated[typ.String()+"/"+strings.ToLower(repoPath)]
	return ok
}

// alreadyApplied 判断意图是否已经体现在当前 main 上。
//
// 用于覆盖「推送成功但收尾前进程中断」的窗口：此时内容已在 main，但 PR 仍是 open。
// 只在全部目标都满足时才成立；部分满足说明 main 与预期不一致，留给人工处理。
func alreadyApplied(intent *util.MergeIntent, lists *listSnapshot) bool {
	if intent == nil || lists == nil {
		return false
	}
	switch intent.Kind {
	case util.MergeIntentAddKind:
		typ, ok := rules.ParsePackageType(intent.Entries[0].Type)
		return ok && lists.hasRepo(typ, intent.Entries[0].Repo)
	case util.MergeIntentDelistKind:
		for _, entry := range intent.Entries {
			typ, ok := rules.ParsePackageType(entry.Type)
			if !ok || lists.hasRepo(typ, entry.Repo) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// decide 判断该意图能否在本轮自动执行。
//
// 全部依据都来自**实时** PR 状态与**当前** main 列表：意图只提供「检查时通过了什么」，
// 不构成授权。返回 ok=false 时 reason 为稳定原因码，用于日志与审计。
func decide(intent *util.MergeIntent, pr *github.PullRequest, lists *listSnapshot, occupied map[string]struct{}, opts decideOptions) (ok bool, reason string) {
	if intent == nil || pr == nil || lists == nil {
		return false, reasonInvalidInput
	}
	if err := util.ValidateMergeIntent(intent); err != nil {
		return false, reasonInvalidIntent
	}
	if pr.GetNumber() != intent.Number || intent.Number < 1 {
		return false, reasonNumberMismatch
	}
	if pr.GetState() != "open" {
		return false, reasonNotOpen
	}
	if pr.GetDraft() {
		return false, reasonDraft
	}
	if pr.GetBase().GetRef() != "main" {
		return false, reasonBaseNotMain
	}
	// SHA 绑定：意图由某次检查产出，PR 之后只要再推一次提交就作废。
	if pr.GetHead().GetSHA() != intent.HeadSHA {
		return false, reasonStaleHead
	}
	for _, label := range pr.Labels {
		switch label.GetName() {
		case "manual-review":
			return false, reasonManualReview
		case "ci-skip":
			return false, reasonCISkip
		}
	}
	login := pr.GetUser().GetLogin()
	if login == "" {
		return false, reasonMissingAuthor
	}
	if strings.HasSuffix(strings.ToLower(login), "[bot]") {
		return false, reasonBotAuthor
	}

	switch intent.Kind {
	case util.MergeIntentAddKind:
		e := intent.Entries[0]
		typ, _ := rules.ParsePackageType(e.Type)
		// 只允许把自己的仓库加到自己已上架的 owner 名下。
		if !strings.EqualFold(util.OwnerOf(e.Repo), login) {
			return false, reasonAddOwnerMismatch
		}
		if !lists.hasOwner(login) {
			return false, reasonAddOwnerUnlisted
		}
		if lists.hasRepo(typ, e.Repo) {
			return false, reasonAddRepoExists
		}
		// 同名包并发：占用集必须按当前 stage 索引重算，不能复用检查时的快照。
		if _, taken := occupied[strings.ToLower(e.PackageName)]; taken {
			return false, reasonAddNameOccupied
		}
		// Stage 窗口未关闭时占用集是滞后的，宁可晚几分钟合并。
		if opts.stagingPending {
			return false, reasonAddStagePending
		}
		return true, reasonAdd
	case util.MergeIntentDelistKind:
		for _, e := range intent.Entries {
			typ, _ := rules.ParsePackageType(e.Type)
			if !strings.EqualFold(util.OwnerOf(e.Repo), login) {
				return false, reasonDelistOwnership
			}
			if !lists.hasRepo(typ, e.Repo) {
				return false, reasonDelistMissing
			}
			// 已弃用的包从列表移除后，deprecated.json 会留下指向不存在源包的过期条目，
			// 而该注册表由维护者集中维护，不由自动合并改动。
			if opts.isDeprecated(typ, e.Repo) {
				return false, reasonDelistDeprecated
			}
		}
		return true, reasonDelist
	default:
		return false, reasonUnknownKind
	}
}
