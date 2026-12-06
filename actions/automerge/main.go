// SiYuan community bazaar.
// Copyright (c) 2021-present, b3log.org
//
// Bazaar is licensed under Mulan PSL v2.
// You can use this software according to the terms and conditions of the Mulan PSL v2.
// You may obtain a copy of Mulan PSL v2 at:
//         http://license.coscl.org.cn/MulanPSL2
// THIS SOFTWARE IS PROVIDED ON AN "AS IS" BASIS, WITHOUT WARRANTIES OF ANY KIND, EITHER EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO NON-INFRINGEMENT, MERCHANTABILITY OR FIT FOR A PARTICULAR PURPOSE.
// See the Mulan PSL v2 for more details.

// automerge 把「已上架作者新增自己的包 / 下架自己的包」这两类 PR 的合并交给工作流完成。
//
// 设计要点：
//   - 判定依据是 PR Check 上传的 artifact（`bazaar-merge.json`）+ 实时 PR 状态 + 当前 main。
//     artifact 只能由本仓库 workflow 产生，贡献者无法伪造；评论、PR 正文一律不采信。
//   - 合并内容由可信侧重建：从 origin/main 重新解析列表，插入或删除一行后写回，
//     不复制 PR 的字节（行尾、空行、BOM 都不会进入 main）。
//   - 先 push 成功，再评论、关闭 PR，最后 dispatch Stage 与 PR Thanks。
//     用 GITHUB_TOKEN 推送不会触发 push 事件，因此主动 dispatch（workflow_dispatch 是官方例外）。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/88250/gulu"
	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

const (
	// maxCandidatesPerRun 单次运行最多合并的 PR 数，避免一次推送过多提交。
	maxCandidatesPerRun = 5
	// maxMergesPerActor 同一作者单次运行最多合并的 PR 数，抑制批量下架。
	maxMergesPerActor = 3
	// maxPushAttempts main 被他人推进时的重放次数。
	maxPushAttempts = 3

	auditCommentMarker = "<!-- bazaar-automerge -->"
	automergeRuleTag   = "automerge/v1"
)

var (
	GITHUB_TOKEN      = os.Getenv("GITHUB_TOKEN")
	GITHUB_REPOSITORY = os.Getenv("GITHUB_REPOSITORY")
	BAZAAR_ROOT_PATH  = envOr("BAZAAR_ROOT_PATH", ".")
	// AUTOMERGE_ENABLED 为全局刹车（仓库 Variables 注入），非 true 时直接退出。
	AUTOMERGE_ENABLED = os.Getenv("AUTOMERGE_ENABLED")

	logger        = gulu.Log.NewLogger(os.Stdout)
	githubContext context.Context
)

// session 保存一次运行的客户端与限流状态。
type session struct {
	client   *github.Client
	owner    string
	repo     string
	root     string
	dryRun   bool
	added    map[string]struct{} // 本轮已写入索引的 package.name（小写）
	perActor map[string]int      // 小写登录名 → 本轮合并数
	// baseMain 是本轮第一次推送前的 main；合并成批后用它作一次增量的基线。
	baseMain string
	// merged 记录本轮是否有提交写入 main，决定要不要唤醒 Stage。
	merged bool
}

func main() {
	dryRun := flag.Bool("dry-run", false, "log decisions without writing to main")
	flag.Parse()

	var stop context.CancelFunc
	githubContext, stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	owner, repo, ok := splitRepo(GITHUB_REPOSITORY)
	if !ok {
		logger.Fatalf("invalid GITHUB_REPOSITORY %q", GITHUB_REPOSITORY)
	}
	if owner != "siyuan-note" || repo != "bazaar" {
		logger.Infof("automerge only runs in siyuan-note/bazaar; skipping %s", GITHUB_REPOSITORY)
		return
	}
	if !truthy(AUTOMERGE_ENABLED) {
		logger.Infof("automerge disabled (AUTOMERGE_ENABLED=%q)", AUTOMERGE_ENABLED)
		return
	}
	if GITHUB_TOKEN == "" {
		logger.Fatalf("GITHUB_TOKEN is required")
	}

	client, _, err := util.NewGitHubClientWithRateObserver(GITHUB_TOKEN, 30*time.Second)
	if err != nil {
		logger.Fatalf("create github client failed: %s", err)
	}

	intents, err := collectIntents(githubContext, client, owner, repo)
	if err != nil {
		logger.Fatalf("collect merge intents failed: %s", err)
	}
	logger.Infof("automerge: %d candidate PR(s) (dryRun=%v)", len(intents), *dryRun)

	s := &session{
		client:   client,
		owner:    owner,
		repo:     repo,
		root:     BAZAAR_ROOT_PATH,
		dryRun:   *dryRun,
		added:    map[string]struct{}{},
		perActor: map[string]int{},
	}
	// 记下本轮开跑时的 main：即使途中被人推进，也只会让增量范围变大（多查几个仓），不会漏。
	if err := syncMain(githubContext, s.root); err != nil {
		logger.Fatalf("sync main failed: %s", err)
	}
	if head, err := git(githubContext, s.root, "rev-parse", "HEAD"); err == nil {
		s.baseMain = strings.TrimSpace(head)
	} else {
		logger.Errorf("resolve base main failed: %s", err)
	}

	numbers := make([]int, 0, len(intents))
	for number := range intents {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)

	merged := 0
	for _, number := range numbers {
		if merged >= maxCandidatesPerRun {
			logger.Infof("automerge: reached %d merges for this run; leaving the rest for the next round", maxCandidatesPerRun)
			break
		}
		if githubContext.Err() != nil {
			logger.Infof("automerge: context cancelled; stopping")
			break
		}
		if s.process(number, intents[number]) {
			merged++
		}
	}
	// 整批只唤醒一次 Stage：
	// 每合并一个 PR 就 dispatch 一轮会排成 N 轮增量，而 stage 的 concurrency 只保留一个 pending，
	// 被顶掉那轮的新增会从后续轮的 diff 里消失。用批次起点的 main 作基线，一轮覆盖全部提交。
	if s.merged && !s.dryRun {
		s.dispatchStage()
	}
	logger.Infof("automerge finished: merged=%d", merged)
}

// dispatchStage 用 workflow_dispatch 唤醒增量 Stage，基线为本轮开跑时的 main。
func (s *session) dispatchStage() {
	if s.baseMain == "" {
		logger.Errorf("skip stage dispatch: base main unknown")
		return
	}
	s.dispatch("stage.yml", map[string]any{
		"mode":       "incremental",
		"before_sha": s.baseMain,
	})
}

// process 处理单个 PR；返回是否真的写入了 main。
func (s *session) process(number int, intents []*util.MergeIntent) bool {
	for attempt := 1; attempt <= maxPushAttempts; attempt++ {
		// 每轮都重新对齐 main 并重新读取 PR 状态，使判定与写入的间隔尽可能短。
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

		ok, reason := decide(intent, pr, lists, occupied, opts)
		if !ok {
			// 推送成功但收尾前中断时，PR 会停在「内容已在 main、状态仍 open」。
			// 此时不再重复写入，只补上审计评论与关闭，避免 PR 永久挂起。
			if (reason == reasonAddRepoExists || reason == reasonDelistMissing) && alreadyApplied(intent, lists) {
				if s.dryRun {
					logger.Infof("PR #%d: dry-run would close an already-applied PR", number)
					return false
				}
				logger.Infof("PR #%d: intent already reflected in main; closing without a new commit", number)
				s.finish(pr, intent, "", reasonAlreadyApplied)
				return false
			}
			logger.Infof("PR #%d: skip automerge (%s)", number, reason)
			if shouldEscalateReviewer(reason) {
				if s.dryRun {
					logger.Infof("PR #%d: dry-run would escalate to reviewers", number)
				} else {
					s.escalate(pr, reason)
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
			logger.Infof("PR #%d: dry-run would merge (%s): %s", number, reason, subject)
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
				logger.Infof("PR #%d: main moved while merging, retrying (%d/%d)", number, attempt, maxPushAttempts)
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
		logger.Infof("PR #%d: merged as %s (%s)", number, sha, reason)
		s.merged = true
		s.finish(pr, intent, sha, reason)
		return true
	}
	logger.Errorf("PR #%d: gave up after %d push attempts", number, maxPushAttempts)
	return false
}

// finish 在推送成功后收尾：审计评论、关闭 PR、唤醒 PR Thanks。
// Stage 由调用方在整批结束后统一唤醒（见 dispatchStage），避免每合并一个就排一轮增量。
func (s *session) finish(pr *github.PullRequest, intent *util.MergeIntent, sha, reason string) {
	number := pr.GetNumber()
	s.audit(pr, intent, sha, reason, false)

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
func (s *session) audit(pr *github.PullRequest, intent *util.MergeIntent, sha, reason string, dryRun bool) {
	var b strings.Builder
	b.WriteString(auditCommentMarker)
	b.WriteString("\n")
	if dryRun {
		b.WriteString("### 自动合并预演 / Automerge dry run\n\n")
	} else {
		b.WriteString("### 已自动合并 / Merged automatically\n\n")
	}
	fmt.Fprintf(&b, "- 判定 / Decision: `%s`\n", reason)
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

// dispatch 用 workflow_dispatch 唤醒其他工作流。
// 依次用 GITHUB_TOKEN 推送/关闭不会触发 push 与 closed 事件，dispatch 是官方例外。
func (s *session) dispatch(workflow string, inputs map[string]any) {
	_, _, err := s.client.Actions.CreateWorkflowDispatchEventByFileName(githubContext, s.owner, s.repo, workflow,
		github.CreateWorkflowDispatchEventRequest{Ref: "main", Inputs: inputs})
	if err != nil {
		logger.Errorf("dispatch %s failed: %s", workflow, err)
		return
	}
	logger.Infof("dispatched %s with %v", workflow, inputs)
}

// listFilesFor 返回意图涉及的列表文件（相对路径与仓库根目录下的文件名一致）。
func listFilesFor(intent *util.MergeIntent) []string {
	seen := map[string]struct{}{}
	var files []string
	for _, entry := range intent.Entries {
		typ, ok := rules.ParsePackageType(entry.Type)
		if !ok {
			continue
		}
		name := typ.ReposListFile()
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		files = append(files, name)
	}
	return files
}

func splitRepo(full string) (owner, repo string, ok bool) {
	owner, repo, ok = strings.Cut(full, "/")
	if !ok || owner == "" || repo == "" || strings.Contains(repo, "/") {
		return "", "", false
	}
	return owner, repo, true
}

func truthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func envOr(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}
