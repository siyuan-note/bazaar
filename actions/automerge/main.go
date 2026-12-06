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
//   - 先 push 成功，再评论、关闭 PR；整批结束后再 dispatch Stage。
//     dispatch 只用于 Stage：用 GITHUB_TOKEN 推送不会触发 push 事件，而 workflow_dispatch
//     是官方例外；感谢评论则直接在这里发（该仓事件策略不放行 pr-thanks 的 dispatch）。
package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/88250/gulu"
	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

const (
	// maxPushAttempts main 被他人推进时的重放次数（属于写入细节，不是准入策略）。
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

	owner, repo, ok := util.SplitOwnerRepo(GITHUB_REPOSITORY)
	if !ok {
		logger.Fatalf("invalid GITHUB_REPOSITORY %q", GITHUB_REPOSITORY)
	}
	if owner != "siyuan-note" || repo != "bazaar" {
		logger.Infof("automerge only runs in siyuan-note/bazaar; skipping %s", GITHUB_REPOSITORY)
		return
	}
	if !util.IsTruthy(AUTOMERGE_ENABLED) {
		logger.Infof("automerge disabled (AUTOMERGE_ENABLED=%q)", AUTOMERGE_ENABLED)
		return
	}
	if GITHUB_TOKEN == "" {
		logger.Fatalf("GITHUB_TOKEN is required")
	}
	// 名单缺失不会让流程失败，但所有转人工都只会留评论、不会真的通知到人。
	if len(util.ParseLoginList(BAZAAR_REVIEWERS)) == 0 {
		logger.Warnf("BAZAAR_REVIEWERS is empty: escalated PRs will only get a comment, nobody will be notified")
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
	slices.Sort(numbers)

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

func envOr(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}
