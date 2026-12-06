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

	mergeAuditTemplate = template.Must(template.New("merge-audit.md.tpl").Parse(util.NormalizeNewlines(mergeAuditTemplateText)))
	escalateTemplate   = template.Must(template.New("escalate.md.tpl").Parse(util.NormalizeNewlines(escalateTemplateText)))
)

// mergeAuditData 是审计评论的可变部分。
type mergeAuditData struct {
	Marker         string
	DryRun         bool
	AlreadyApplied bool
	Verdict        reason
	RuleTag        string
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
		RuleTag:        automergeRuleTag,
		HeadSHA:        intent.HeadSHA,
		CommitSHA:      sha,
		Entries:        intent.Entries,
	})
	if err != nil {
		return "", fmt.Errorf("render merge audit comment: %w", err)
	}
	return buf.String(), nil
}

// escalateData 是「转人工」评论的可变部分。
type escalateData struct {
	Marker   string
	Notified bool
	Reason   reason
	RuleTag  string
	HeadSHA  string
}

// escalateBody 渲染「转人工」评论正文；Marker 行带上 head SHA，供 alreadyEscalated 去重。
// notified=false 表示没能在 GitHub 上请求到任何审查者，文案要如实说明。
func escalateBody(pr *github.PullRequest, verdict reason, notified bool) (string, error) {
	var buf bytes.Buffer
	err := escalateTemplate.Execute(&buf, escalateData{
		Marker:   escalateCommentMarker + " " + pr.GetHead().GetSHA() + " -->",
		Notified: notified,
		Reason:   verdict,
		RuleTag:  automergeRuleTag,
		HeadSHA:  pr.GetHead().GetSHA(),
	})
	if err != nil {
		return "", fmt.Errorf("render escalation comment: %w", err)
	}
	return buf.String(), nil
}
