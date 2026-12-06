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
	"os"

	"github.com/siyuan-note/bazaar/actions/util"
)

// writeMergeIntent 在分析通过时写出自动合并意图文件，供 automerge 工作流消费。
//
// 只记录「本次通过检查的事实」：形态、目标 owner/repo、清单 name。是否真的自动合并
// 由 automerge 用实时 PR 状态与最新 main 重新判定，本文件不构成授权。
// 以下情形一律不写（即必须人工合并）：更换维护者、deprecated.json、纯下架之外的混合改动、
// 存在任何 Issue / ParseError / FlowError。
func writeMergeIntent(checkResult *CheckResult, plans []typeCheckPlan) error {
	if MERGE_INTENT_OUTPUT == "" {
		return nil
	}
	intent := buildMergeIntent(checkResult, plans)
	if intent == nil {
		return nil
	}
	data, err := util.MarshalMergeIntent(intent)
	if err != nil {
		return err
	}
	return os.WriteFile(MERGE_INTENT_OUTPUT, data, 0600)
}

// buildMergeIntent 从通过检查的 diff 构造意图；不符合自动合并形态时返回 nil。
func buildMergeIntent(checkResult *CheckResult, plans []typeCheckPlan) *util.MergeIntent {
	if !checkResultCIPassed(checkResult) {
		return nil
	}
	_, _, number, ok := prIdentity()
	if !ok {
		return nil
	}

	var added, deleted []util.MergeIntentEntry
	for _, plan := range plans {
		if plan.parseError != nil {
			continue
		}
		for _, repo := range plan.diff.New {
			// 更换维护者永远需要人工核实原维护者的转让意愿，不进入自动合并。
			if _, maintainerChanged := plan.diff.PreviousRepos[repo]; maintainerChanged {
				return nil
			}
			pc := checkResult.findPackageCheck(plan.packageType, repo)
			if pc == nil || pc.PackageName == "" || pc.MaintainerChanged || len(pc.Issues) > 0 {
				return nil
			}
			added = append(added, util.MergeIntentEntry{
				Type:        plan.packageType.String(),
				Repo:        repo,
				PackageName: pc.PackageName,
			})
		}
		for _, repo := range plan.diff.Deleted {
			if isPreviousRepo(plan.diff, repo) {
				continue // 换维护者时被替换掉的旧行，不单独计入下架
			}
			deleted = append(deleted, util.MergeIntentEntry{
				Type: plan.packageType.String(),
				Repo: repo,
			})
		}
	}

	intent := &util.MergeIntent{
		V:       util.MergeIntentSchemaV,
		Number:  number,
		HeadSHA: prSnapshotsHead(),
	}
	switch {
	case len(added) == 1 && len(deleted) == 0:
		intent.Kind = util.MergeIntentAddKind
		intent.Entries = added
	case len(added) == 0 && len(deleted) > 0:
		intent.Kind = util.MergeIntentDelistKind
		intent.Entries = deleted
	default:
		return nil
	}
	if err := util.ValidateMergeIntent(intent); err != nil {
		logger.Warnf("skip merge intent: %s", err)
		return nil
	}
	return intent
}

// prSnapshotsHead 返回 preparePRSnapshots 记录的 PR head SHA；未初始化时回退到环境变量。
func prSnapshotsHead() string {
	if prSnapshots != nil {
		return prSnapshots.head
	}
	return os.Getenv("PR_HEAD_SHA")
}
