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
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/template"
	"time"

	"github.com/88250/gulu"
	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

/*
路径黑白名单（最先执行）：
1. git diff（PR merge base → head）得到变更文件
2. 五个包列表文件必须是普通的不可执行 100644 文件且不超过 2MiB；否则写 FlowError，仍发布检查评论与 ci-failed（不中止分析）
3. 黑名单（stage/**、config/themes-theme-js-allowlist.txt）：写 FlowError，跳过包检查
4. 白名单（五个 *.txt）：进入下方 Diff / Check；若同时改了白名单以外的文件则 FlowError
5. deprecated.json：独立进入弃用注册表校验，不访问包仓库 API；与其他文件混改则 FlowError。有有效变更时自动改 PR 标题（Deprecate / Restore / Update deprecation）
6. 命中黑名单时优先失败；无白名单或弃用注册表改动（含纯灰区）时模板展示「无实际变更」，ci-failed

Diff 流程（以 plugins.txt 为例）：
1. 签出 bazaar head（主分支最新）：读 plugins.txt，得到 bazaar head 的 owner/repo 集合，用于过滤
2. 签出 PR head：读 plugins.txt（PR 当前状态）
3. 签出 PR base（merge base）：读 plugins.txt（与 GitHub "Files changed" 的基准一致）
4. 比较 base 与 head：候选新增 = head 有 base 无，候选删除 = base 有 head 无
5. 过滤候选新增：排除已在 bazaar head 中的仓库（可能是解决冲突时从 bazaar head 合并来的）
6. 过滤候选删除：排除在 bazaar head 中已不存在的仓库（可能是其他 PR 删除的）
7. 流程规则：仅允许纯新增 1 个 / 更换维护者（新增 1 + 删除同名同类型旧仓）/ 纯下架一个或多个；违反则写 FlowError，跳过后续 Check（评论亦不展示下架列表）
8. 流程通过后：自动改 PR 标题（Add/Delist [type] owner/repo，插件省略类型；换维护者附 (maintainer change)；多仓纯下架为 Delist N packages）

Check 流程（流程通过后，对 plan.diff.New 中的仓库）：
1. 从 bazaar head 的 stage/*.json 加载 OccupiedNames（跨类型；比较前统一转小写）
2. 校验仓库公开；不公开（私有 / 不可访问）则记 Issue 并跳过后续检查
3. 校验根目录 LICENSE / LICENSE.txt；缺失则记 Issue（不阻断后续）
4. 获取仓库 Latest Release 与 package.zip
5. 下载并解压 package.zip
6. 调用 rules.Check（OccupiedNames / AllowThemeJS；纯新仓 OldName/OldVersion 为空；换维护者从旧 stage 取 OldName+OldVersion，视同更新须升版）
7. 通过后将 name 写入 OccupiedNames（同 PR 内唯一性）

收尾（无论是否跑过包检查）：
1. 无实际变更且 PR 已合并/关闭：跳过结果评论与标签同步（解冲突触发检查后立刻合并的竞态，避免误打 ci-failed）
2. 用模板写出检查结果（含下架列表、检查 Issues；换维护者时附流程说明链接），并写入可选输出文件
3. 分析阶段若通过且形态可自动合并，额外写出 bazaar-merge.json（见 merge_intent.go），随同一 artifact 上传供 automerge 使用
4. 同步标签：类型标签按涉及的 *.txt 对账；CI 状态打 ci-failed 或 ci-passed（互斥，同一次 Replace）
5. 自行发/改 PR 检查评论：结果未变则编辑当前评；结果变了则将旧评折叠为过时并新建
6. 结束后用响应头记录 PAT / GITHUB_TOKEN 开始/结束剩余配额与当次实际 core 请求次数（samples）

定时复检（schedule）：
1. go run ./actions/check -select：列出开放非 ci-passed PR，以及 ci-passed+manual-review；先关开立超 30 天且仍为 ci-failed 或 ci-passed+manual-review 者（评论后关闭）；再对非 ci-passed 按评论开头 bazaar-check-meta（指纹变更 / 退避到期 / max-age）筛选
2. 对入选 PR 跑完整 Check；评论写回新 meta（JSON）
*/

var (
	BAZAAR_HEAD_PATH    = os.Getenv("BAZAAR_HEAD_PATH")    // bazaar 主分支最新代码目录（用于过滤、OccupiedNames、theme.js 白名单）
	PR_HEAD_PATH        = os.Getenv("PR_HEAD_PATH")        // 本 PR 当前提交的代码目录（PR head）
	PR_BASE_PATH        = os.Getenv("PR_BASE_PATH")        // 本 PR 的 merge base 代码目录（做 diff 的旧侧，与 GitHub "Files changed" 一致）
	PAT                 = os.Getenv("PAT")                 // 个人访问令牌（Release API）
	GITHUB_TOKEN        = os.Getenv("GITHUB_TOKEN")        // Actions 令牌（改本仓 PR 标题 / 标签 / 请求审查）
	CHECK_RESULT_OUTPUT = os.Getenv("CHECK_RESULT_OUTPUT") // 检查结果输出文件路径
	// MERGE_INTENT_OUTPUT 自动合并意图输出路径；仅分析通过且形态可自动合并时写出。
	MERGE_INTENT_OUTPUT = os.Getenv("MERGE_INTENT_OUTPUT")
	// MERGE_INTENT_INPUT 发布阶段读取的自动合并意图路径（与检查结果同一个 artifact）。
	MERGE_INTENT_INPUT = os.Getenv("MERGE_INTENT_INPUT")
	// AUTOMERGE_ENABLED 仓库变量；与意图同时存在时才抑制人工审查请求。
	AUTOMERGE_ENABLED = os.Getenv("AUTOMERGE_ENABLED")

	REQUEST_TIMEOUT = 30 * time.Second // 请求超时时间

	logger           = gulu.Log.NewLogger(os.Stdout)
	githubContext    context.Context
	githubClient     *github.Client // PAT：跨仓 Release
	githubRepoClient *github.Client // GITHUB_TOKEN：本仓 PR 标题 / 标签 / 请求审查
	patRateObs       *util.RateHeaderObserver
	repoRateObs      *util.RateHeaderObserver
)

//go:embed check-result.md.tpl
var checkResultTemplateText string

func formatIssueIndex(i, total int) string {
	if total < 1 {
		total = 1
	}
	// 前导零，按 issue 总数决定序号位数，至少两位
	width := max(len(strconv.Itoa(total)), 2)
	return fmt.Sprintf("%0*d", width, i+1)
}

// bazaarDocURL 生成指向本次 bazaar head 提交的 README 锚点链接。
func bazaarDocURL(bazaarHeadSHA, file, anchor string) string {
	repo := GITHUB_REPOSITORY
	if repo == "" {
		repo = "siyuan-note/bazaar"
	}
	return fmt.Sprintf("https://github.com/%s/blob/%s/%s#%s", repo, bazaarHeadSHA, file, anchor)
}

// installPageBaseURL 是集市「一键安装」跳板页的固定地址（GitHub Pages，见 .github/workflows/pages.yml）。
//
// 评论里必须给出 https 链接：GitHub 会剔除非 http(s) / mailto / xmpp 协议的链接目标，直接写
// `siyuan://` 只会剩下纯文本。页面负责把点击转成协议跳转，并按 `lang` 渲染纯中文或纯英文文案，
// 页面里的插件名与参数校验见 pages/install/index.html（更换插件时同步修改那里）。
const installPageBaseURL = "https://siyuan-note.github.io/bazaar/install/"

// installPageURL 生成跳板页链接，仓库路径、tag 与语种作为查询参数。
//
// tag 需要转义：查询串里的裸 `+` 会被解析成空格，形如 `v1.0.0+build` 的 tag 会被改坏。
// repo 不转义（GitHub 的 owner/repo 字符集不含 `&`、`#` 等会破坏查询串的字符）。
func installPageURL(repo, tag, lang string) string {
	uri := installPageBaseURL + "?repo=" + repo
	if tag != "" {
		uri += "&tag=" + url.QueryEscape(tag)
	}
	if lang != "" {
		uri += "&lang=" + url.QueryEscape(lang)
	}
	return uri
}

func parseCheckResultTemplate(ctx context.Context) (*template.Template, error) {
	bazaarHeadSHA, err := gitRevParseHEAD(ctx, BAZAAR_HEAD_PATH)
	if err != nil {
		return nil, err
	}
	logger.Infof("bazaar head SHA [%s]", bazaarHeadSHA)
	return template.New("check-result.md.tpl").Funcs(template.FuncMap{
		"issueIndex": formatIssueIndex,
		"bazaarDocURL": func(file, anchor string) string {
			return bazaarDocURL(bazaarHeadSHA, file, anchor)
		},
		"installPageURL": installPageURL,
	}).Parse(util.NormalizeNewlines(checkResultTemplateText))
}

// typeCheckPlan 单类型 diff 与后续包检查所需上下文。
type typeCheckPlan struct {
	packageType     rules.PackageType
	diff            repoDiff
	themeJsAllowSet Set
	parseError      *ListParseError
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-select" {
		runSelect()
		return
	}

	logger.Infof("PR Check started")

	var stop context.CancelFunc
	githubContext, stop = signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	if mode == "-publish" {
		if err := publishReport(); err != nil {
			logger.Fatalf("publish PR check: %s", err)
		}
		return
	}
	analyzeOnly := mode == "-analyze"
	readToken := PAT
	var pendingListFileProblems []listFileProblem
	if analyzeOnly {
		if PAT != "" || GITHUB_TOKEN == "" {
			logger.Fatalf("analysis requires the read-only Actions token and no PAT")
		}
		readToken = GITHUB_TOKEN
		cleanup, listFileProblems, err := preparePRSnapshots(githubContext)
		if err != nil {
			logger.Fatalf("prepare PR data: %s", err)
		}
		defer cleanup()
		pendingListFileProblems = listFileProblems
	}
	var err error
	githubClient, patRateObs, err = util.NewGitHubClientWithRateObserver(readToken, REQUEST_TIMEOUT)
	if err != nil {
		logger.Fatalf("create github client failed: %s", err)
	}
	if !analyzeOnly {
		repoToken := GITHUB_TOKEN
		if repoToken == "" {
			repoToken = PAT
			logger.Infof("GITHUB_TOKEN empty, fall back to PAT for PR title/labels/reviewers")
		}
		githubRepoClient, repoRateObs, err = util.NewGitHubClientWithRateObserver(repoToken, REQUEST_TIMEOUT)
		if err != nil {
			logger.Fatalf("create github repo client failed: %s", err)
		}
		seedRateHeaderBaselines()
	}
	var suggestedTitle string

	checkResult := &CheckResult{}
	var plans []typeCheckPlan
	var expectedTypes Set

	if len(pendingListFileProblems) > 0 {
		checkResult.FlowError = formatInvalidListFileFlowError(pendingListFileProblems)
		logger.Errorf("invalid package list files; skip remaining analysis")
		changedFiles, listErr := listPRChangedFiles(githubContext)
		if listErr != nil {
			logger.Errorf("list PR changed files failed: %s", listErr)
			expectedTypes = typeLabelsFromListPaths(listFileProblemNames(pendingListFileProblems))
		} else {
			_, whiteFiles, _, _ := classifyPRFiles(changedFiles)
			expectedTypes = typeLabelsFromListPaths(append(listFileProblemNames(pendingListFileProblems), whiteFiles...))
		}
	} else {
		changedFiles, err := listPRChangedFiles(githubContext)
		if err != nil {
			logger.Fatalf("list PR changed files failed: %s", err)
		}
		blackFiles, whiteFiles, deprecatedFiles, otherFiles := classifyPRFiles(changedFiles)
		logger.Infof("PR path scope: changed=%d black=%d white=%d deprecated=%d other=%d", len(changedFiles), len(blackFiles), len(whiteFiles), len(deprecatedFiles), len(otherFiles))

		switch {
		case len(blackFiles) > 0:
			// 黑名单优先：固定 FlowError，跳过包列表 diff 与包检查
			checkResult.FlowError = formatBlacklistFlowError()
			logger.Errorf("blacklisted path changes: %s", strings.Join(blackFiles, ", "))
		case len(deprecatedFiles) > 0 && (len(whiteFiles) > 0 || len(otherFiles) > 0):
			checkResult.FlowError = formatMixedDeprecationFlowError()
			logger.Errorf("deprecation registry change mixed with other paths")
		case len(deprecatedFiles) > 0:
			checkResult.Deprecation = checkDeprecationRegistry()
			if checkResult.Deprecation == nil {
				logger.Infof("deprecation registry has no actual change relative to bazaar head")
			} else {
				logger.Infof("deprecation registry check: types=%d changes=%d issues=%d", len(checkResult.Deprecation.Types), len(checkResult.Deprecation.Changes), len(checkResult.Deprecation.Issues))
				if title, ok := conventionalDeprecationPRTitle(checkResult.Deprecation); ok {
					suggestedTitle = title
				}
			}
		case len(whiteFiles) > 0 && len(otherFiles) > 0:
			// 改了列表文件时不允许再改其他路径（例如 .github/workflows）
			checkResult.FlowError = formatBlacklistFlowError()
			logger.Errorf("whitelist changes mixed with other paths: %s", strings.Join(otherFiles, ", "))
		case len(whiteFiles) > 0:
			// 第一阶段：各类型并行算 diff（不下载、不跑 Pkg Check）
			packageTypes := rules.AllPackageTypes()
			plans = make([]typeCheckPlan, len(packageTypes))
			var planWg sync.WaitGroup
			for i, packageType := range packageTypes {
				planWg.Go(func() {
					plans[i] = prepareTypeCheckPlan(packageType)
				})
			}
			planWg.Wait()

			for _, plan := range plans {
				if plan.parseError != nil {
					checkResult.ParseError = append(checkResult.ParseError, *plan.parseError)
					continue
				}
				// 将本 PR 的删除列表写入检查结果（流程失败时模板不展示）
				if !checkResult.setDeleted(plan.packageType, plan.diff.Deleted) {
					panic("main: invalid package type")
				}
			}

			// 流程规则：仅允许纯新增 1 个 / 更换维护者 / 纯下架
			if flowErr := validatePRListChangeFlow(plans); flowErr != "" {
				checkResult.FlowError = flowErr
				logger.Errorf("PR list-change flow rule violated")
			} else {
				// 流程通过后：自动改 PR 标题（含纯下架；多仓下架为 Delist N packages）
				if title, ok := conventionalPRTitle(plans); ok {
					suggestedTitle = title
				}

				occupiedNames, err := util.LoadOccupiedNames(BAZAAR_HEAD_PATH)
				if err != nil {
					logger.Fatalf("load occupied names failed: %s", err)
				}

				// 流程通过后最多只有一个类型含新增，顺序检查即可
				for _, plan := range plans {
					if plan.parseError != nil || len(plan.diff.New) == 0 {
						continue
					}
					runTypePackageChecks(plan, checkResult, occupiedNames)
				}
			}
		default:
			// 无包列表或弃用注册表改动（且未命中黑名单）：不跑包检查，模板展示「无实际变更」，ci-failed
			logger.Infof("no whitelisted package-list or deprecation-registry changes; skip package checks")
		}

		expectedTypes = typeLabelSyncPlan(plans, checkResult)
	}
	if analyzeOnly {
		if err := writeReport(checkResult, expectedTypes, suggestedTitle); err != nil {
			logger.Fatalf("write check report: %s", err)
		}
		if err := writeMergeIntent(checkResult, plans); err != nil {
			logger.Fatalf("write merge intent: %s", err)
		}
		return
	}
	publishResult(checkResult, expectedTypes, suggestedTitle)
}

func publishResult(checkResult *CheckResult, expectedTypes Set, title string) {
	// 无实际变更且 PR 已合并/关闭：多为解冲突后立刻合并，检查相对最新 main 滤空；跳过评论与标签，避免误打 ci-failed
	if isNoActualChange(checkResult) && prIsMergedOrClosed() {
		logger.Infof("no actual list change and PR already merged/closed; skip result comment and label sync")
		appendGitHubOutput("skip_side_effects", "true")
		logger.Infof("%s", util.FormatRateHeaderObservation("PAT", patRateObs))
		logger.Infof("%s", util.FormatRateHeaderObservation("GITHUB_TOKEN", repoRateObs))
		logger.Infof("PR Check completed (skipped side effects)")
		return
	}

	checkResultTemplate, err := parseCheckResultTemplate(githubContext)
	if err != nil {
		logger.Fatalf("load check result template failed: %s", err)
	}
	maybeUpdatePRTitle(title)
	resultChanged := attachCheckMeta(checkResult)

	var resultBuf bytes.Buffer
	if err := checkResultTemplate.Execute(&resultBuf, checkResult); err != nil {
		logger.Fatalf("render check result failed: %s", err)
	}
	resultBody := resultBuf.String()
	// 将检查结果写入文件（便于 Actions 产物 / 本地调试）；发评由下方 Go 直接完成
	if CHECK_RESULT_OUTPUT != "" {
		if err := os.WriteFile(CHECK_RESULT_OUTPUT, []byte(resultBody), 0644); err != nil {
			logger.Fatalf("write check result failed: %s", err)
		}
	}
	if owner, repo, prNumber, ok := prIdentity(); ok && githubRepoClient != nil {
		if err := publishCheckResultComment(githubContext, githubRepoClient, owner, repo, prNumber, resultBody, resultChanged); err != nil {
			logger.Errorf("publish check-result comment failed: %s", err)
		}
	} else {
		logger.Errorf("publish check-result comment skipped: missing PR identity or github client")
	}

	// 类型标签 + CI 状态标签对账（失败只记日志）
	syncPRLabels(expectedTypes, checkResult)

	// 检查通过后请求审查者（名单来自仓库 Variables，失败只记日志）
	maybeRequestReviewers(checkResult)

	logger.Infof("%s", util.FormatRateHeaderObservation("PAT", patRateObs))
	logger.Infof("%s", util.FormatRateHeaderObservation("GITHUB_TOKEN", repoRateObs))
	logger.Infof("PR Check completed")
}

func seedRateHeaderBaselines() {
	ctx, cancel := context.WithTimeout(githubContext, 10*time.Second)
	defer cancel()
	owner, repo, ok := util.SplitOwnerRepo(GITHUB_REPOSITORY)
	if !ok {
		logger.Errorf("seed rate header baselines skipped: invalid GITHUB_REPOSITORY %q", GITHUB_REPOSITORY)
		return
	}
	if _, err := util.SeedRateHeaderBaseline(ctx, githubClient, owner, repo); err != nil {
		logger.Errorf("seed PAT rate header baseline failed: %s", err)
	}
	if _, err := util.SeedRateHeaderBaseline(ctx, githubRepoClient, owner, repo); err != nil {
		logger.Errorf("seed GITHUB_TOKEN rate header baseline failed: %s", err)
	}
}

// attachCheckMeta 读取上次评论 meta，生成本轮调度元数据并填入 MetaJSON。
// 返回 resultChanged：与上次 result_hash 不同（或无上次 meta）时为 true，调用方据此折叠旧评并新建。
func attachCheckMeta(checkResult *CheckResult) (resultChanged bool) {
	var prev *CheckMeta
	if owner, repo, prNumber, ok := prIdentity(); ok && githubRepoClient != nil {
		prev, _ = loadCheckMetaFromPRComments(githubContext, githubRepoClient, owner, repo, prNumber)
	}
	meta := buildNextCheckMeta(prev, checkResult, time.Now())
	metaJSON, err := marshalCheckMetaJSON(meta)
	if err != nil {
		logger.Errorf("marshal check meta failed: %s", err)
		return true
	}
	checkResult.MetaJSON = metaJSON
	resultChanged = prev == nil || prev.ResultHash == "" || prev.ResultHash != meta.ResultHash
	logger.Infof("check meta: hash=%s streak=%d next_due=%s fp_repo=%v result_changed=%v",
		meta.ResultHash, meta.UnchangedStreak, meta.NextDueAt, meta.FP != nil, resultChanged)
	return resultChanged
}

// appendGitHubOutput 向 GITHUB_OUTPUT 追加 name=value（非 Actions 环境则忽略）。
// value 含换行或 JSON 引号时用 heredoc，避免 Actions 截断 / 解析失败。
func appendGitHubOutput(name, value string) {
	path := os.Getenv("GITHUB_OUTPUT")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		logger.Errorf("open GITHUB_OUTPUT failed: %s", err)
		return
	}
	defer f.Close()
	useHeredoc := strings.ContainsAny(value, "\n\r\"'") || strings.Contains(value, "{")
	var writeErr error
	if useHeredoc {
		_, writeErr = fmt.Fprintf(f, "%s<<EOF\n%s\nEOF\n", name, value)
	} else {
		_, writeErr = fmt.Fprintf(f, "%s=%s\n", name, value)
	}
	if writeErr != nil {
		logger.Errorf("write GITHUB_OUTPUT failed: %s", writeErr)
	}
}

// parseReposFromRootTxt 从集市包列表 TXT（每行一个 owner/repo）解析出路径列表、路径集合和 name->owner 映射。
// strict 为 true 时把中间空行视为错误，只对本 PR 自己的列表副本启用；
// bazaar 主分支与合并基点都是既有内容，贡献者无从修改，一律宽松解析。
func parseReposFromRootTxt(filePath string, strict bool) (paths []string, pathSet Set, nameToOwner map[string]string, err error) {
	var repos []string
	if strict {
		repos, err = util.ParseReposFromTxtStrict(filePath)
	} else {
		repos, err = util.ParseReposFromTxt(filePath)
	}
	if err != nil {
		return
	}
	paths = make([]string, 0, len(repos))
	pathSet = make(Set, len(repos))
	nameToOwner = make(map[string]string, len(repos))
	for _, s := range repos {
		owner, name, ok := strings.Cut(s, "/")
		if !ok {
			logger.Fatalf("internal error: repo path %q has no owner/repo separator", s)
		}
		paths = append(paths, s)
		pathSet[s] = struct{}{}
		nameToOwner[name] = owner
	}
	return
}

// prepareTypeCheckPlan 解析三侧 TXT 并计算本类型 diff；失败时只填 parseError。
func prepareTypeCheckPlan(packageType rules.PackageType) typeCheckPlan {
	repoListTxtName := packageType.ReposListFile()
	bazaarHeadReposPath := filepath.Join(BAZAAR_HEAD_PATH, repoListTxtName)
	prBaseReposPath := filepath.Join(PR_BASE_PATH, repoListTxtName)
	prHeadReposPath := filepath.Join(PR_HEAD_PATH, repoListTxtName)

	logger.Infof("start repos diff [%s]", prHeadReposPath)

	plan := typeCheckPlan{packageType: packageType}

	// 加载三个版本的集市包列表：bazaar head（用于过滤）、PR base、PR head（用于 diff）
	_, bazaarHeadRepoSet, _, err := parseReposFromRootTxt(bazaarHeadReposPath, false)
	if err != nil {
		plan.parseError = newListParseError(repoListTxtName, ListSourceBazaarHead, err)
		logger.Errorf("load bazaar head repos [%s] failed: %s, skip this type", bazaarHeadReposPath, err)
		return plan
	}
	basePaths, baseSet, baseNameToOwner, err := parseReposFromRootTxt(prBaseReposPath, false)
	if err != nil {
		plan.parseError = newListParseError(repoListTxtName, ListSourcePRBase, err)
		logger.Errorf("load PR base repos [%s] failed: %s, skip this type", prBaseReposPath, err)
		return plan
	}
	headPaths, headSet, _, err := parseReposFromRootTxt(prHeadReposPath, true)
	if err != nil {
		plan.parseError = newListParseError(repoListTxtName, ListSourcePRHead, err)
		logger.Errorf("load PR head repos [%s] failed: %s, skip this type", prHeadReposPath, err)
		return plan
	}

	if packageType == rules.TypeTheme {
		// 白名单为黑名单路径（社区 PR 不可改），始终读 bazaar head
		ap := filepath.Join(BAZAAR_HEAD_PATH, util.ThemeJsAllowlistRelPath)
		paths, errAllow := util.ParseReposFromTxt(ap)
		if errAllow != nil {
			plan.parseError = newListParseError(util.ThemeJsAllowlistRelPath, ListSourceBazaarHead, errAllow)
			logger.Errorf("load theme.js allowlist [%s] failed: %s, skip this type", ap, errAllow)
			return plan
		}
		plan.themeJsAllowSet = make(Set, len(paths))
		for _, p := range paths {
			plan.themeJsAllowSet[p] = struct{}{}
		}
	}

	plan.diff = computeRepoDiff(headPaths, basePaths, baseSet, headSet, bazaarHeadRepoSet, baseNameToOwner)
	logger.Infof("finish repos diff [%s]: new=%d deleted=%d", prHeadReposPath, len(plan.diff.New), len(plan.diff.Deleted))
	return plan
}

// newListParseError 把列表文件解析错误与其来源（哪一份副本）绑在一起，
// 供评论按「这份副本由谁维护」分别给出提示。
func newListParseError(file string, source ListSource, err error) *ListParseError {
	zh, en := rules.LocalizedMessages(err)
	return &ListParseError{
		File:   file,
		Source: source,
		Issue:  rules.Issue{MessageZh: zh, MessageEn: en},
	}
}

// runTypePackageChecks 对本类型新增/换维护者仓库执行 Latest Release → package.zip → rules.Check。
// 流程规则下通常只有一个仓库；更换维护者时从 bazaar head stage 取旧 name/version（视同更新）。
func runTypePackageChecks(
	plan typeCheckPlan,
	checkResult *CheckResult,
	occupiedNames map[string]struct{},
) {
	prHeadReposPath := filepath.Join(PR_HEAD_PATH, plan.packageType.ReposListFile())
	logger.Infof("start repos check [%s]", prHeadReposPath)

	for _, ownerRepo := range plan.diff.New {
		var allowThemeJS bool
		if plan.packageType == rules.TypeTheme {
			_, allowThemeJS = plan.themeJsAllowSet[ownerRepo]
		}
		var oldName, oldVersion string
		var legacyIssues []rules.Issue
		previousOwnerRepo, maintainerChanged := plan.diff.PreviousRepos[ownerRepo]
		if maintainerChanged {
			oldName, oldVersion, legacyIssues = resolveMaintainerChangeLegacy(plan.packageType, ownerRepo, previousOwnerRepo)
		}
		packageCheck := checkNewRepo(ownerRepo, occupiedNames, plan.packageType, allowThemeJS, oldName, oldVersion, legacyIssues)
		packageCheck.MaintainerChanged = maintainerChanged
		checkResult.appendCheck(plan.packageType, packageCheck)
	}
	logger.Infof("finish repos check [%s]", prHeadReposPath)
}

// resolveMaintainerChangeLegacy 从 bazaar head stage 读取换维护者前旧仓库的 name/version。
//
// 调用前提：TXT diff 已判定为更换维护者（同 GitHub 仓库名、不同 owner，且旧路径已删除），oldOwnerRepo 为被替换的旧路径。
// 此处只负责取出旧清单字段，供 rules.Check 校验「name 不变、version 升高」。
func resolveMaintainerChangeLegacy(packageType rules.PackageType, newOwnerRepo, oldOwnerRepo string) (oldName, oldVersion string, issues []rules.Issue) {
	if oldOwnerRepo == "" {
		// PreviousRepos 有键时值不应为空；落到这里是内部状态异常，不是作者列表写法问题。
		return "", "", []rules.Issue{rules.IssueFromErr(rules.LocalizedErr(
			fmt.Sprintf("内部错误：已将 `%s` 识别为更换维护者，但缺少对应的原 `owner/repo`。请联系集市维护者。", newOwnerRepo),
			fmt.Sprintf("Internal error: `%s` was detected as a maintainer change, but the previous `owner/repo` is missing. Please contact a bazaar maintainer.", newOwnerRepo),
			nil,
		))}
	}
	oldStage, err := util.FindStageRepo(BAZAAR_HEAD_PATH, packageType, oldOwnerRepo)
	if err != nil {
		logger.Errorf("load stage repo [%s] for maintainer change failed: %s", oldOwnerRepo, err)
		return "", "", []rules.Issue{rules.IssueFromErr(rules.LocalizedErr(
			fmt.Sprintf("更换维护者检查失败：读取原仓库 `%s` 的 stage 条目出错：%v。请联系集市维护者。", oldOwnerRepo, err),
			fmt.Sprintf("Maintainer-change check failed: error reading the stage entry for previous repo `%s`: %v. Please contact a bazaar maintainer.", oldOwnerRepo, err),
			err,
		))}
	}
	if oldStage == nil || oldStage.Package.Name == "" {
		// TXT 侧已是「旧路径 → 新路径」，但 stage 没有旧包元数据，无法做 name/version 连续性校验。
		return "", "", []rules.Issue{rules.IssueFromErr(rules.LocalizedErr(
			fmt.Sprintf("内部错误：已将 `%s` → `%s` 识别为更换维护者，但集市 stage 中没有原仓库 `%s` 的记录。请联系集市维护者。", oldOwnerRepo, newOwnerRepo, oldOwnerRepo),
			fmt.Sprintf("Internal error: `%s` → `%s` was detected as a maintainer change, but the bazaar stage has no entry for previous repo `%s`. Please contact a bazaar maintainer.", oldOwnerRepo, newOwnerRepo, oldOwnerRepo),
			nil,
		))}
	}
	logger.Infof("maintainer change [%s] <- [%s], old name [%s] version [%s]", newOwnerRepo, oldOwnerRepo, oldStage.Package.Name, oldStage.Package.Version)
	return oldStage.Package.Name, oldStage.Package.Version, nil
}

// checkNewRepo 检查 PR 新增的集市包仓库：公开性 / LICENSE → Latest Release / package.zip → 下载解压 → rules.Check
// oldName/oldVersion 在换维护者时来自旧 stage（视同更新）；legacyIssues 为解析旧条目时的前置错误。
func checkNewRepo(
	ownerRepo string,
	occupiedNames map[string]struct{},
	packageType rules.PackageType,
	allowThemeJS bool,
	oldName, oldVersion string,
	legacyIssues []rules.Issue,
) PackageCheck {
	logger.Infof("start repo check [%s]", ownerRepo)

	repoOwner, repoName, _ := strings.Cut(ownerRepo, "/")
	repoInfo := RepoInfo{
		Path: ownerRepo,
		Home: util.GitHubRepoURL(ownerRepo),
	}
	out := PackageCheck{
		RepoInfo: repoInfo,
	}
	if len(legacyIssues) > 0 {
		out.Issues = append(out.Issues, legacyIssues...)
		logger.Infof("finish repo check [%s] (legacy issues)", ownerRepo)
		return out
	}

	// 仓库须公开；否则跳过后续检查（无法可靠读取 Release / 源码）
	if err := util.CheckRepoPublic(githubContext, githubClient, repoOwner, repoName); err != nil {
		logger.Errorf("repo [%s/%s] public check failed: %s", repoOwner, repoName, err)
		out.Issues = append(out.Issues, rules.IssueFromErr(err))
		logger.Infof("finish repo check [%s] (not public)", ownerRepo)
		return out
	}

	// LICENSE / LICENSE.txt：缺失只记 Issue，继续跑 Release / Pkg Check
	if err := util.CheckRepoLicenseFile(githubContext, githubClient, repoOwner, repoName); err != nil {
		logger.Errorf("repo [%s/%s] license check failed: %s", repoOwner, repoName, err)
		out.Issues = append(out.Issues, rules.IssueFromErr(err))
	}

	// 检查 Latest Release / package.zip / tag
	releaseInfo, err := util.FetchLatestRelease(githubContext, githubClient, repoOwner, repoName)
	out.Release = releaseInfo
	if err != nil {
		logger.Errorf("fetch repo [%s/%s] latest release failed: %s", repoOwner, repoName, err)
		out.Issues = append(out.Issues, rules.IssueFromErr(err))
		// Release / package.zip 未通过时只报告流程层 Issue（可与 LICENSE Issue 并存），不调用 rules.Check
		logger.Infof("finish repo check [%s] (release issues)", ownerRepo)
		return out
	}

	tmpUnzipPath, zipData, cleanup, err := util.DownloadAndUnzipPackageZip(githubContext, githubClient, repoOwner, repoName, releaseInfo.PackageZipAssetID)
	if err != nil {
		logger.Errorf("download/unzip [%s] failed: %s", ownerRepo, err)
		out.Issues = append(out.Issues, rules.IssueFromErr(err))
		logger.Infof("finish repo check [%s] (download failed)", ownerRepo)
		return out
	}
	defer cleanup()

	result := rules.Check(rules.Input{
		PackageRoot:   tmpUnzipPath,
		OwnerRepo:     ownerRepo,
		Type:          packageType,
		ZipData:       zipData,
		OldName:       oldName,
		OldVersion:    oldVersion,
		OccupiedNames: occupiedNames,
		AllowThemeJS:  allowThemeJS,
	})
	if result.OK && result.Package.Name != "" {
		occupiedNames[strings.ToLower(result.Package.Name)] = struct{}{}
	}

	out.PackageName = result.Package.Name
	out.Issues = append(out.Issues, result.Issues...)
	logger.Infof("finish repo check [%s]", ownerRepo)
	return out
}
