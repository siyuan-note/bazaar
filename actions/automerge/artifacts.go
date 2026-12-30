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
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
)

const (
	// maxArtifactZipBytes 单个 artifact zip 的大小上限，防御异常产物。
	maxArtifactZipBytes = 32 << 20
	// maxIntentBytes 意图文件本身的大小上限。
	maxIntentBytes = 1 << 20
	// artifactListPages 扫描历史 artifact 的页数上限（每页 100）。
	// 当前产量每天只有个位数，3 页足以覆盖保留期；产量大幅上升时需与 artifactMaxAge 一起复核。
	artifactListPages = 3
	// openPRListPages 列出开放 PR 的页数上限（每页 100）。
	openPRListPages = 3
	// artifactMaxAge 是回看产物的时长，必须与 pr-check.yml 的 retention-days 一致。
	//
	// 它决定「检查通过后最久多久内仍会被自动合并」：Stage 窗口（staging.go 的 stagingWindow）
	// 期间 add 会被暂态跳过，不评论也不转人工；若产物比窗口先过期，这类 PR 就会既不再被合并，
	// 也不会被重新检查（常规复检跳过未带 Check 的 ci-passed PR）。head SHA 绑定已经保证旧意图
	// 不会被误用，因此放宽回看只多花一点下载配额，不降低安全性。
	artifactMaxAge = 7 * 24 * time.Hour
	// maxMergeCandidates 单次运行最多保留的候选 PR 数（每个 PR 只取最新产物），
	// 防止刷爆 GITHUB_TOKEN 限额，也避免一轮运行处理过多 PR。
	maxMergeCandidates = 30
)

// artifactNamePattern 匹配 PR Check 上传的 artifact 名称：
// bazaar-check-<run_attempt>-<PR 编号>-<PR head SHA>。
var artifactNamePattern = regexp.MustCompile(`^bazaar-check-(\d+)-(\d+)-([0-9a-f]{40})$`)

var errNoMergeIntent = errors.New("artifact has no merge intent")

// parseArtifactName 解析 artifact 名称中的 PR 编号与 head SHA。
func parseArtifactName(name string) (number int, headSHA string, ok bool) {
	m := artifactNamePattern.FindStringSubmatch(name)
	if m == nil {
		return 0, "", false
	}
	number, err := strconv.Atoi(m[2])
	if err != nil || number < 1 {
		return 0, "", false
	}
	return number, m[3], true
}

// collectIntents 收集自动合并意图，返回 PR 编号 → 该 PR 的意图（每个 PR 至多一个）。
//
// 每次都扫描最近产出的全部 artifact，而不是只读触发本次运行的那一次 PR Check：
// automerge 用 concurrency 串行化，一批 PR 同时检查完时只有最后一个排队者会执行，
// 其余被 GitHub 标记为 cancelled；只读自己那次运行会漏掉它们。
func collectIntents(ctx context.Context, client *github.Client, owner, repo string) (map[int][]*util.MergeIntent, error) {
	// 只处理开放 PR：产物要保留 7 天，其中大部分属于已合并/关闭的 PR，
	// 不剔除会在候选上限内把真正待处理的旧 PR 挤出去。
	// 拿不到列表时退化为不过滤：宁可多下载几个，也不能漏掉待合并的 PR。
	open, err := listOpenPRNumbers(ctx, client, owner, repo)
	if err != nil {
		logger.Warnf("list open pull requests failed (%s); considering artifacts of every PR", err)
		open = nil
	}
	artifacts, err := listMergeArtifacts(ctx, client, owner, repo, open)
	if err != nil {
		return nil, err
	}
	intents := make(map[int][]*util.MergeIntent)
	for _, artifact := range artifacts {
		number, headSHA, ok := parseArtifactName(artifact.GetName())
		if !ok {
			continue
		}
		intent, err := fetchMergeIntent(ctx, client, owner, repo, artifact.GetID())
		if err != nil {
			if errors.Is(err, errNoMergeIntent) {
				continue // 该 PR 本次不满足自动合并形态
			}
			logger.Warnf("read merge intent from artifact [%s] failed: %s", artifact.GetName(), err)
			continue
		}
		if intent.Number != number || intent.HeadSHA != headSHA {
			logger.Warnf("artifact [%s] carries mismatched intent for PR #%d@%s; ignoring", artifact.GetName(), intent.Number, intent.HeadSHA)
			continue
		}
		intents[number] = append(intents[number], intent)
	}
	return intents, nil
}

// listOpenPRNumbers 返回当前开放 PR 的编号集合。
// 列出失败时返回错误，调用方退化为不做该过滤。
func listOpenPRNumbers(ctx context.Context, client *github.Client, owner, repo string) (map[int]struct{}, error) {
	open := make(map[int]struct{})
	opts := &github.PullRequestListOptions{
		State:       "open",
		ListOptions: github.ListOptions{PerPage: 100},
	}
	for page := 0; page < openPRListPages; page++ {
		prs, resp, err := client.PullRequests.List(ctx, owner, repo, opts)
		if err != nil {
			return nil, fmt.Errorf("list open pull requests: %w", err)
		}
		for _, pr := range prs {
			open[pr.GetNumber()] = struct{}{}
		}
		if resp == nil || resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return open, nil
}

// listMergeArtifacts 列出候选 artifact，新的在前。
func listMergeArtifacts(ctx context.Context, client *github.Client, owner, repo string, open map[int]struct{}) ([]*github.Artifact, error) {
	var all []*github.Artifact
	opts := &github.ListArtifactsOptions{ListOptions: github.ListOptions{PerPage: 100}}
	for page := 0; page < artifactListPages; page++ {
		list, resp, err := client.Actions.ListArtifacts(ctx, owner, repo, opts)
		if err != nil {
			return nil, fmt.Errorf("list artifacts: %w", err)
		}
		all = append(all, list.Artifacts...)
		if resp == nil || resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return selectMergeArtifacts(all, open, time.Now()), nil
}

// selectMergeArtifacts 从产物中挑出本轮的候选 PR，按创建时间倒序。
//
// 四道裁剪，避免为几百个历史产物付下载代价：
//  1. 跳过已过期与名字不合规的产物
//  2. 跳过不在 open 集合内的 PR（已合并/关闭）；open 为 nil 表示没拿到开放列表，不做该过滤
//  3. 只保留 artifactMaxAge 内创建的
//  4. 每个 PR 只保留最新一个（旧 head 的意图本来也不会被采用），总数不超过 maxMergeCandidates
func selectMergeArtifacts(all []*github.Artifact, open map[int]struct{}, now time.Time) []*github.Artifact {
	// 不依赖 API 返回顺序，自己按创建时间倒序排：后面「同一 PR 只取第一个」依赖它。
	slices.SortStableFunc(all, func(a, b *github.Artifact) int {
		return b.GetCreatedAt().Compare(a.GetCreatedAt().Time)
	})
	since := now.Add(-artifactMaxAge)
	candidates := make([]*github.Artifact, 0, len(all))
	shown := make(map[int]struct{}, len(all))
	for _, artifact := range all {
		if artifact.GetExpired() {
			continue
		}
		number, _, ok := parseArtifactName(artifact.GetName())
		if !ok {
			continue
		}
		if open != nil {
			if _, isOpen := open[number]; !isOpen {
				continue
			}
		}
		if created := artifact.GetCreatedAt().Time; !created.IsZero() && created.Before(since) {
			continue
		}
		if _, dup := shown[number]; dup {
			continue // 同一 PR 只取最新一个产物
		}
		shown[number] = struct{}{}
		candidates = append(candidates, artifact)
		if len(candidates) >= maxMergeCandidates {
			break
		}
	}
	return candidates
}

// fetchMergeIntent 下载 artifact 并取出其中的 bazaar-merge.json。
func fetchMergeIntent(ctx context.Context, client *github.Client, owner, repo string, artifactID int64) (*util.MergeIntent, error) {
	data, err := downloadArtifactZip(ctx, client, owner, repo, artifactID)
	if err != nil {
		return nil, err
	}
	return extractMergeIntent(data)
}

// downloadArtifactZip 下载 artifact 的 zip 内容。
// DownloadArtifact 只返回签名 URL，真正的字节由独立的 http 客户端获取（签名 URL 不需要令牌）。
func downloadArtifactZip(ctx context.Context, client *github.Client, owner, repo string, artifactID int64) ([]byte, error) {
	u, _, err := client.Actions.DownloadArtifact(ctx, owner, repo, artifactID, 5)
	if err != nil {
		return nil, fmt.Errorf("resolve artifact %d url: %w", artifactID, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	httpClient := &http.Client{Timeout: 60 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download artifact %d: %w", artifactID, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download artifact %d: unexpected status %s", artifactID, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArtifactZipBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read artifact %d: %w", artifactID, err)
	}
	if len(data) > maxArtifactZipBytes {
		return nil, fmt.Errorf("artifact %d exceeds %d bytes", artifactID, maxArtifactZipBytes)
	}
	return data, nil
}

// extractMergeIntent 从 artifact zip 中找到并解析意图文件。
func extractMergeIntent(data []byte) (*util.MergeIntent, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open artifact zip: %w", err)
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || path.Base(f.Name) != util.MergeIntentFileName {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("open %s: %w", f.Name, err)
		}
		content, readErr := io.ReadAll(io.LimitReader(rc, maxIntentBytes+1))
		rc.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read %s: %w", f.Name, readErr)
		}
		if len(content) > maxIntentBytes {
			return nil, fmt.Errorf("%s exceeds %d bytes", f.Name, maxIntentBytes)
		}
		return util.ParseMergeIntent(content)
	}
	return nil, errNoMergeIntent
}

// pickIntent 选择与当前 PR head SHA 匹配的意图；没有则返回 nil（等待新一轮检查）。
func pickIntent(intents []*util.MergeIntent, headSHA string) *util.MergeIntent {
	for _, intent := range intents {
		if intent.HeadSHA == headSHA {
			return intent
		}
	}
	return nil
}
