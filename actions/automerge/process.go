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
		// 占用集与 Stage 窗口都只在 add 时需要：delist 不依赖 package.name。
		occupied := make(map[string]struct{})
		opts := decideOptions{}
		if intent.Kind == util.MergeIntentAddKind {
			staged, err := loadStagedRepos(s.root)
			if err != nil {
				logger.Errorf("PR #%d: load staged repos failed: %s", number, err)
				return false
			}
			occupied = occupiedPackageNames(lists, staged)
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
		// 本轮前面已合并但 Stage 尚未覆盖的名字也要算占用，否则同一批里的同名包会互相放行。
		for name := range s.added {
			occupied[name] = struct{}{}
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

// finish 在推送成功后收尾：审计评论、感谢评论、自动合并标记、关闭 PR。
// Stage 由调用方在整批结束后统一唤醒（见 dispatchStage），避免每合并一个就排一轮增量。
func (s *session) finish(pr *github.PullRequest, intent *util.MergeIntent, sha string, verdict reason) {
	number := pr.GetNumber()
	s.audit(pr, intent, sha, verdict, false)
	s.thank(pr, sha)
	// 自动合并的 PR 是 closed 但不是 merged，列表里与人工关闭无法区分；打标后才能筛出来复核。
	if err := addAutoMergeLabel(githubContext, s.client, s.owner, s.repo, number); err != nil {
		logger.Errorf("PR #%d: add %s label failed: %s", number, autoMergeLabel, err)
	}

	state := "closed"
	if _, _, err := s.client.PullRequests.Edit(githubContext, s.owner, s.repo, number, &github.PullRequest{State: &state}); err != nil {
		logger.Errorf("PR #%d: close failed: %s", number, err)
	}
}

// thank 在 PR 上发感谢评论。
//
// 不 dispatch 给人向合并用的 pr-thanks.yml：用 GITHUB_TOKEN 关闭 PR 不会产生 closed 事件，
// 只能靠 workflow_dispatch，而该仓的 Actions 事件策略不放行这个触发（dispatch 会 startup_failure）。
// 直接发评论既少一个工作流，也不再依赖任何策略白名单。
func (s *session) thank(pr *github.PullRequest, sha string) {
	body, err := thanksBody(sha)
	if err != nil {
		logger.Errorf("PR #%d: %s", pr.GetNumber(), err)
		return
	}
	if _, _, err := s.client.Issues.CreateComment(githubContext, s.owner, s.repo, pr.GetNumber(), &github.IssueComment{Body: &body}); err != nil {
		logger.Errorf("PR #%d: post thank-you comment failed: %s", pr.GetNumber(), err)
	}
}

// audit 在 PR 上留下审计评论：判定原因、PR head、写入 main 的提交。
// 文案固定部分在 merge-audit.md.tpl，这里只传会变的值。
func (s *session) audit(pr *github.PullRequest, intent *util.MergeIntent, sha string, verdict reason, dryRun bool) {
	body, err := mergeAuditBody(dryRun, intent, sha, verdict)
	if err != nil {
		logger.Errorf("PR #%d: %s", pr.GetNumber(), err)
		return
	}
	if _, _, err := s.client.Issues.CreateComment(githubContext, s.owner, s.repo, pr.GetNumber(), &github.IssueComment{Body: &body}); err != nil {
		logger.Errorf("PR #%d: post audit comment failed: %s", pr.GetNumber(), err)
	}
}
