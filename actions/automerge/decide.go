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

// 准入策略：一次运行能合并多少、同一作者能合并多少。
// 放在判定旁边而不是 main.go，因为这些数字是策略而非接线。
const (
	// maxCandidatesPerRun 单次运行最多合并的 PR 数，避免一次推送过多提交。
	maxCandidatesPerRun = 15
	// maxMergesPerActor 同一作者单次运行最多合并的 PR 数，抑制批量下架。
	maxMergesPerActor = 10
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
// 不构成授权。返回原因是带分类的值，调用方据此决定是否转人工（见 reason.go）。
func decide(intent *util.MergeIntent, pr *github.PullRequest, lists *listSnapshot, occupied map[string]struct{}, opts decideOptions) (ok bool, reason reason) {
	if intent == nil || pr == nil || lists == nil {
		return false, reasonInvalidInput
	}
	// 意图来自 artifact，本不必再校验；但 decide 要能独立于来源成立（单测、将来换数据源），
	// 因此这里是有意的二次校验，而不是与 ParseMergeIntent 重复。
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
		case "ci-failed":
			// 意图绑定的是 PR head SHA，包仓库的 Release 却可以在 PR 不变的情况下更换。
			// 检查失败过就说明旧意图不再代表当前被测对象，等新的通过结论再动。
			return false, reasonCIFailed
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
