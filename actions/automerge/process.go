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
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

// 单个 PR 的完整处理：重新判定 → 重建文件 → 提交 → 推送 → 收尾。
//
// 每一轮重试都从头重新对齐 main 并重新读取 PR 状态，使「判定」与「写入」的间隔尽量短；
// 推送被拒说明 main 被推进，直接进入下一轮而不是硬失败。

// process 处理单个 PR；返回是否真的写入了 main。
func (s *session) process(number int, intents []*util.MergeIntent) bool {
	for attempt := range maxPushAttempts {
		if err := syncMain(githubContext, s.root); err != nil {
			logger.Errorf("PR #%d: sync main failed: %s", number, err)
			return false
		}
		pr, _, err := s.client.PullRequests.Get(githubContext, s.owner, s.repo, number)
		if err != nil {
			logger.Errorf("PR #%d: get pull request failed: %s", number, err)
			return false
		}
		headSHA := pr.GetHead().GetSHA()
		intent := pickIntent(intents, headSHA)
		if intent == nil {
			logger.Infof("PR #%d: no merge intent for head %s; waiting for the next check", number, headSHA)
			return false
		}

		lists, err := loadListSnapshot(s.root)
		if err != nil {
			logger.Errorf("PR #%d: load package lists failed: %s", number, err)
			return false
		}
		occupied, err := util.LoadOccupiedNames(s.root)
		if err != nil {
			logger.Errorf("PR #%d: load occupied names failed: %s", number, err)
			return false
		}
		for name := range s.added {
			occupied[name] = struct{}{}
		}

		opts := decideOptions{}
		if intent.Kind == util.MergeIntentAddKind {
			// 只在 add 时计算 Stage 窗口：delist 不依赖 package.name 占用集。
			staged, err := loadStagedRepos(s.root)
			if err != nil {
				logger.Errorf("PR #%d: load staged repos failed: %s", number, err)
				return false
			}
			recent, err := stagingInFlight(githubContext, s.root, lists, staged, time.Now())
			if err != nil {
				logger.Errorf("PR #%d: detect staging window failed: %s", number, err)
				return false
			}
			if len(recent) > 0 {
				opts.stagingPending = true
				logger.Infof("PR #%d: staging window open, pending repos: %v", number, recent)
			}
		}
		deprecated, err := loadDeprecatedSet(s.root)
		if err != nil {
			logger.Errorf("PR #%d: load deprecated registry failed: %s", number, err)
			return false
		}
		opts.deprecated = deprecated

		ok, verdict := decide(intent, pr, lists, occupied, opts)
		if !ok {
			// 推送成功但收尾前中断时，PR 会停在「内容已在 main、状态仍 open」。
			// 此时不再重复写入，只补上审计评论与关闭，避免 PR 永久挂起。
			if verdict.recoverable() && alreadyApplied(intent, lists) {
				if s.dryRun {
					logger.Infof("PR #%d: dry-run would close an already-applied PR", number)
					return false
				}
				logger.Infof("PR #%d: intent already reflected in main; closing without a new commit", number)
				s.finish(pr, intent, "", reasonAlreadyApplied)
				return false
			}
			logger.Infof("PR #%d: skip automerge (%s)", number, verdict)
			if verdict.escalates() {
				if s.dryRun {
					logger.Infof("PR #%d: dry-run would escalate to reviewers", number)
				} else {
					s.escalate(pr, verdict)
				}
			}
			return false
		}

		login := pr.GetUser().GetLogin()
		actorKey := strings.ToLower(login)
		if s.perActor[actorKey] >= maxMergesPerActor {
			logger.Infof("PR #%d: skip automerge (actor %s already reached %d merges)", number, login, maxMergesPerActor)
			return false
		}

		subject, body := commitMessage(intent, pr)
		if s.dryRun {
			// 预演只写日志：不要在一个个 PR 上留下「本可合并」的评论。
			logger.Infof("PR #%d: dry-run would merge (%s): %s", number, verdict, subject)
			return false
		}

		if err := applyIntent(s.root, intent); err != nil {
			logger.Errorf("PR #%d: apply merge intent failed: %s", number, err)
			return false
		}
		sha, err := commitChanges(githubContext, s.root, subject, body, listFilesFor(intent))
		if err != nil {
			logger.Errorf("PR #%d: commit failed: %s", number, err)
			return false
		}
		if err := pushMain(githubContext, s.root); err != nil {
			if errors.Is(err, errPushRejected) {
				logger.Infof("PR #%d: main moved while merging, retrying (%d/%d)", number, attempt+1, maxPushAttempts)
				continue
			}
			logger.Errorf("PR #%d: push failed: %s", number, err)
			return false
		}

		s.perActor[actorKey]++
		for _, entry := range intent.Entries {
			if entry.PackageName != "" {
				s.added[strings.ToLower(entry.PackageName)] = struct{}{}
			}
		}
		logger.Infof("PR #%d: merged as %s (%s)", number, sha, verdict)
		s.merged = true
		s.finish(pr, intent, sha, verdict)
		return true
	}
	logger.Errorf("PR #%d: gave up after %d push attempts", number, maxPushAttempts)
	return false
}

// finish 在推送成功后收尾：审计评论、关闭 PR、唤醒 PR Thanks。
// Stage 由调用方在整批结束后统一唤醒（见 dispatchStage），避免每合并一个就排一轮增量。
func (s *session) finish(pr *github.PullRequest, intent *util.MergeIntent, sha string, verdict reason) {
	number := pr.GetNumber()
	s.audit(pr, intent, sha, verdict, false)

	state := "closed"
	if _, _, err := s.client.PullRequests.Edit(githubContext, s.owner, s.repo, number, &github.PullRequest{State: &state}); err != nil {
		logger.Errorf("PR #%d: close failed: %s", number, err)
	}

	// 用 GITHUB_TOKEN 关闭 PR 不会产生 closed 事件，PR Thanks 需要显式唤醒。
	s.dispatch("pr-thanks.yml", map[string]any{
		"pr":     strconv.Itoa(number),
		"commit": sha,
	})
}

// audit 在 PR 上留下审计评论：判定原因、PR head、写入 main 的提交。
func (s *session) audit(pr *github.PullRequest, intent *util.MergeIntent, sha string, verdict reason, dryRun bool) {
	var b strings.Builder
	b.WriteString(auditCommentMarker)
	b.WriteString("\n")
	if dryRun {
		b.WriteString("### 自动合并预演 / Automerge dry run\n\n")
	} else {
		b.WriteString("### 已自动合并 / Merged automatically\n\n")
	}
	fmt.Fprintf(&b, "- 判定 / Decision: `%s`\n", verdict)
	fmt.Fprintf(&b, "- 规则版本 / Rules: `%s`\n", automergeRuleTag)
	fmt.Fprintf(&b, "- PR head: `%s`\n", intent.HeadSHA)
	if sha != "" {
		fmt.Fprintf(&b, "- 合并提交 / Commit: `%s`\n", sha)
	}
	b.WriteString("\n")
	for _, entry := range intent.Entries {
		fmt.Fprintf(&b, "- `%s`: `%s`\n", entry.Type, entry.Repo)
	}
	b.WriteString("\n")
	if dryRun {
		b.WriteString("本 PR 满足自动合并条件，但当前为预演模式，未写入 `main`。\n\nThis PR meets the automerge conditions, but this run was a dry run — nothing was written to `main`.\n")
	} else {
		b.WriteString("本 PR 属于「已上架作者新增自己的包 / 下架自己的包」，检查通过后由工作流直接写入 `main`，未经过人工审阅。索引随后会自动重建；如需撤销，请提一个下架 PR 或由维护者 revert 该提交。\n\n")
		b.WriteString("This PR adds or delists packages owned by an already-listed author. It was written to `main` by a workflow after checks passed, without manual review. The index rebuilds automatically; to undo, open a delisting PR or ask a maintainer to revert the commit.\n")
	}
	body := b.String()
	if _, _, err := s.client.Issues.CreateComment(githubContext, s.owner, s.repo, pr.GetNumber(), &github.IssueComment{Body: &body}); err != nil {
		logger.Errorf("PR #%d: post audit comment failed: %s", pr.GetNumber(), err)
	}
}
