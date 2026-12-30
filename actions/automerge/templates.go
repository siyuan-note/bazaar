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
	_ "embed"
	"fmt"
	"text/template"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

// 评论正文固定文案放在 tpl，代码只传会变的部分。
var (
	//go:embed merge-audit.md.tpl
	mergeAuditTemplateText string

	//go:embed escalate.md.tpl
	escalateTemplateText string

	//go:embed thanks.md.tpl
	thanksTemplateText string

	mergeAuditTemplate = template.Must(template.New("merge-audit.md.tpl").Parse(util.NormalizeNewlines(mergeAuditTemplateText)))
	escalateTemplate   = template.Must(template.New("escalate.md.tpl").Parse(util.NormalizeNewlines(escalateTemplateText)))
	thanksTemplate     = template.Must(template.New("thanks.md.tpl").Parse(util.NormalizeNewlines(thanksTemplateText)))
)

// thanksData 是感谢评论的可变部分。
type thanksData struct {
	CommitSHA string
}

// thanksBody 渲染感谢评论正文；commit 为空时省略「已合并为」那一行。
//
// 文案与人向合并时由 pr-thanks.yml 发出的评论一致，修改时需同步那边。
func thanksBody(commitSHA string) (string, error) {
	var buf bytes.Buffer
	if err := thanksTemplate.Execute(&buf, thanksData{CommitSHA: commitSHA}); err != nil {
		return "", fmt.Errorf("render thank-you comment: %w", err)
	}
	return buf.String(), nil
}

// mergeAuditData 是审计评论的可变部分。
type mergeAuditData struct {
	Marker         string
	DryRun         bool
	AlreadyApplied bool
	Verdict        reason
	HeadSHA        string
	CommitSHA      string
	Entries        []util.MergeIntentEntry
}

// mergeAuditBody 渲染审计评论正文。
// already-applied 不是一次新合并（内容已在 main，只是补关闭），文案与正常合并分开。
func mergeAuditBody(dryRun bool, intent *util.MergeIntent, sha string, verdict reason) (string, error) {
	var buf bytes.Buffer
	err := mergeAuditTemplate.Execute(&buf, mergeAuditData{
		Marker:         auditCommentMarker,
		DryRun:         dryRun,
		AlreadyApplied: verdict == reasonAlreadyApplied,
		Verdict:        verdict,
		HeadSHA:        intent.HeadSHA,
		CommitSHA:      sha,
		Entries:        intent.Entries,
	})
	if err != nil {
		return "", fmt.Errorf("render merge audit comment: %w", err)
	}
	return buf.String(), nil
}

var reviewExplanations = map[reason]struct{ zh, en string }{
	reasonAddOwnerMismatch: {
		"PR 提交者不是仓库所有者，代为上架需要人工审查。",
		"The PR author does not own the repository. Submissions on behalf of another owner require manual review.",
	},
	reasonAddOwnerUnlisted: {
		"集市中目前没有该作者的包，本次申请需按首次上架流程进行人工审查。",
		"The author has no packages currently listed in the bazaar, so this PR requires manual review as a first submission.",
	},
	reasonDelistOwnership: {
		"本次下架涉及其他所有者的仓库，代为下架需要人工审查。",
		"This PR includes repositories that the PR author does not own. Delisting them requires manual review.",
	},
	reasonDelistDeprecated: {
		"本次下架涉及已弃用的包，需由维护者同步移除弃用记录。",
		"This PR delists a deprecated package, so a maintainer must also remove its deprecation entry.",
	},
}

// escalateData 是「转人工」评论的可变部分。
type escalateData struct {
	Marker   string
	Notified bool
	ReasonZH string
	ReasonEN string
}

// escalateBody 渲染「转人工」评论正文；Marker 行带上 head SHA，供 alreadyEscalated 去重。
// notified=false 表示没能在 GitHub 上请求到任何审查者，文案要如实说明。
func escalateBody(pr *github.PullRequest, verdict reason, notified bool) (string, error) {
	explanation, ok := reviewExplanations[verdict]
	if !ok {
		return "", fmt.Errorf("missing manual review explanation for %q", verdict)
	}
	var buf bytes.Buffer
	err := escalateTemplate.Execute(&buf, escalateData{
		Marker:   escalateCommentMarker + " " + pr.GetHead().GetSHA() + " -->",
		Notified: notified,
		ReasonZH: explanation.zh,
		ReasonEN: explanation.en,
	})
	if err != nil {
		return "", fmt.Errorf("render escalation comment: %w", err)
	}
	return buf.String(), nil
}
