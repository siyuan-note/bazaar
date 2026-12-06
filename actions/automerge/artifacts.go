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
	"sort"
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
	artifactListPages = 3
	// artifactMaxAge 兜底扫描只回看这个时长内的产物。stage 的窗口与 PR 更新周期都远小于它，
	// 更早的意图即便存在也几乎必然是过期 head，下载只是白花配额。
	artifactMaxAge = 6 * time.Hour
	// maxArtifactDownloads 单次运行最多下载的 artifact 数，防止定时兜底刷爆 GITHUB_TOKEN 限额。
	maxArtifactDownloads = 30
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

// collectIntents 收集自动合并意图，返回 PR 编号 → 该 PR 的全部意图（可能来自不同 revision）。
//
// runID > 0 时只读取该次 PR Check 运行的 artifact（workflow_run 触发，最精确）；
// 否则扫描最近的 artifact（定时兜底：覆盖推送被拒、事件丢失等情况）。
// 两种来源都只包含本仓库 workflow 产出的文件，贡献者无法写入。
func collectIntents(ctx context.Context, client *github.Client, owner, repo string, runID int64) (map[int][]*util.MergeIntent, error) {
	artifacts, err := listMergeArtifacts(ctx, client, owner, repo, runID)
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

// listMergeArtifacts 列出候选 artifact，新的在前。
//
// 兜底扫描（runID == 0）时做三道裁剪，避免为几百个历史产物付下载代价：
//  1. 只保留 artifactMaxAge 内创建的
//  2. 每个 PR 只保留最新一个（旧 head 的意图本来也不会被采用）
//  3. 总数不超过 maxArtifactDownloads
//
// workflow_run 触发（runID > 0）时产物只来自那一次运行，不做时间裁剪。
func listMergeArtifacts(ctx context.Context, client *github.Client, owner, repo string, runID int64) ([]*github.Artifact, error) {
	var all []*github.Artifact
	if runID > 0 {
		opts := &github.ListOptions{PerPage: 100}
		for {
			list, resp, err := client.Actions.ListWorkflowRunArtifacts(ctx, owner, repo, runID, opts)
			if err != nil {
				return nil, fmt.Errorf("list artifacts of run %d: %w", runID, err)
			}
			all = append(all, list.Artifacts...)
			if resp == nil || resp.NextPage == 0 {
				break
			}
			opts.Page = resp.NextPage
		}
	} else {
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
	}

	since := time.Now().Add(-artifactMaxAge)
	merge := make([]*github.Artifact, 0, len(all))
	shown := make(map[int]struct{}, len(all))
	for _, artifact := range all {
		if artifact.GetExpired() {
			continue
		}
		number, _, ok := parseArtifactName(artifact.GetName())
		if !ok {
			continue
		}
		if runID == 0 {
			if created := artifact.GetCreatedAt().Time; !created.IsZero() && created.Before(since) {
				continue
			}
			if _, dup := shown[number]; dup {
				continue // 同一 PR 只取最新一个产物
			}
			shown[number] = struct{}{}
		}
		merge = append(merge, artifact)
		if len(merge) >= maxArtifactDownloads {
			break
		}
	}
	// 新的在前：同一 PR 的多个 revision 中优先使用最新产物。
	sort.SliceStable(merge, func(i, j int) bool { return merge[i].GetID() > merge[j].GetID() })
	return merge, nil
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
