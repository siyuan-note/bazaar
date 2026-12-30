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
	reservedNames  map[string]struct{}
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

func decide(intent *util.MergeIntent, pr *github.PullRequest, lists *listSnapshot, occupied map[string]struct{}, opts decideOptions) (reason, *util.MergeIntent) {
	if intent == nil || pr == nil || lists == nil {
		return reasonInvalidInput, nil
	}
	// 意图来自 artifact，本不必再校验；但 decide 要能独立于来源成立（单测、将来换数据源），
	// 因此这里是有意的二次校验，而不是与 ParseMergeIntent 重复。
	if err := util.ValidateMergeIntent(intent); err != nil {
		return reasonInvalidIntent, nil
	}
	if pr.GetNumber() != intent.Number || intent.Number < 1 {
		return reasonNumberMismatch, nil
	}
	if pr.GetState() != "open" {
		return reasonNotOpen, nil
	}
	if pr.GetDraft() {
		return reasonDraft, nil
	}
	if pr.GetBase().GetRef() != "main" {
		return reasonBaseNotMain, nil
	}
	// SHA 绑定：意图由某次检查产出，PR 之后只要再推一次提交就作废。
	if pr.GetHead().GetSHA() != intent.HeadSHA {
		return reasonStaleHead, nil
	}
	for _, label := range pr.Labels {
		switch label.GetName() {
		case util.CheckLabel:
			return reasonCheckPending, nil
		case "manual-review":
			return reasonManualReview, nil
		case "ci-skip":
			return reasonCISkip, nil
		case "ci-failed":
			// 意图绑定的是 PR head SHA，包仓库的 Release 却可以在 PR 不变的情况下更换。
			// 检查失败过就说明旧意图不再代表当前被测对象，等新的通过结论再动。
			return reasonCIFailed, nil
		}
	}
	login := pr.GetUser().GetLogin()
	if login == "" {
		return reasonMissingAuthor, nil
	}
	if strings.HasSuffix(strings.ToLower(login), "[bot]") {
		return reasonBotAuthor, nil
	}

	switch intent.Kind {
	case util.MergeIntentAddKind:
		e := intent.Entries[0]
		typ, _ := rules.ParsePackageType(e.Type)
		if !strings.EqualFold(util.OwnerOf(e.Repo), login) {
			return reasonAddOwnerMismatch, nil
		}
		if lists.hasRepo(typ, e.Repo) {
			return reasonAlreadyApplied, intent
		}
		name := strings.ToLower(e.PackageName)
		if _, taken := occupied[name]; taken {
			return reasonAddNameOccupied, nil
		}
		if _, reserved := opts.reservedNames[name]; reserved {
			return reasonAddStagePending, nil
		}
		if !lists.hasOwner(login) {
			return reasonAddOwnerUnlisted, nil
		}
		if opts.stagingPending {
			return reasonAddStagePending, nil
		}
		return reasonAdd, intent
	case util.MergeIntentDelistKind:
		remaining := make([]util.MergeIntentEntry, 0, len(intent.Entries))
		for _, e := range intent.Entries {
			if !strings.EqualFold(util.OwnerOf(e.Repo), login) {
				return reasonDelistOwnership, nil
			}
			typ, _ := rules.ParsePackageType(e.Type)
			if !lists.hasRepo(typ, e.Repo) {
				continue
			}
			if opts.isDeprecated(typ, e.Repo) {
				return reasonDelistDeprecated, nil
			}
			remaining = append(remaining, e)
		}
		if len(remaining) == 0 {
			return reasonAlreadyApplied, intent
		}
		effective := *intent
		effective.Entries = remaining
		return reasonDelist, &effective
	default:
		return reasonInvalidIntent, nil
	}
}
