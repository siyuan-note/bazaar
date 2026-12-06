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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

// errPushRejected 表示远程 main 已前进，需要重新对齐后重放。
var errPushRejected = errors.New("push rejected")

// git 在 root 下执行 git 命令，失败时返回包含 stderr 的错误。
func git(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.String(), nil
}

// syncMain 把工作区强制对齐到最新 origin/main。
// 只读可信侧内容，绝不签出 PR 的分支或工作树。
func syncMain(ctx context.Context, root string) error {
	// 显式 refspec：浅克隆下 `git fetch origin main` 只写 FETCH_HEAD，不一定更新
	// refs/remotes/origin/main，而后续 checkout / reset 依赖该引用。
	if _, err := git(ctx, root, "fetch", "--no-tags", "--quiet", "origin", "+refs/heads/main:refs/remotes/origin/main"); err != nil {
		return err
	}
	if _, err := git(ctx, root, "checkout", "--detach", "--quiet", "origin/main"); err != nil {
		return err
	}
	_, err := git(ctx, root, "reset", "--hard", "--quiet", "origin/main")
	return err
}

// applyIntent 在当前（已对齐 main 的）工作区里重建目标列表文件。
//
// 用 Go 重新解析并写回，而不是复制 PR 的字节：行尾、空行、BOM 都不可能进入 main。
// 写回统一为 LF + 末尾单个换行，并按 owner/repo 字典序插入。
func applyIntent(root string, intent *util.MergeIntent) error {
	byType := make(map[rules.PackageType][]string, len(intent.Entries))
	for _, entry := range intent.Entries {
		typ, ok := rules.ParsePackageType(entry.Type)
		if !ok {
			return fmt.Errorf("unknown package type %q", entry.Type)
		}
		byType[typ] = append(byType[typ], entry.Repo)
	}
	for typ, targets := range byType {
		path := filepath.Join(root, typ.ReposListFile())
		repos, err := util.ParseReposFromTxt(path)
		if err != nil {
			return err
		}
		switch intent.Kind {
		case util.MergeIntentAddKind:
			for _, target := range targets {
				next, inserted, err := util.InsertRepoSorted(repos, target)
				if err != nil {
					return err
				}
				if !inserted {
					return fmt.Errorf("%s already lists %s", typ.ReposListFile(), target)
				}
				repos = next
			}
		case util.MergeIntentDelistKind:
			next, removed := util.RemoveRepoPaths(repos, targets)
			if removed != len(targets) {
				return fmt.Errorf("%s: removed %d of %d repos", typ.ReposListFile(), removed, len(targets))
			}
			repos = next
		default:
			return fmt.Errorf("unknown merge intent kind %q", intent.Kind)
		}
		if err := os.WriteFile(path, util.FormatRepoList(util.SortRepoPaths(repos)), 0644); err != nil {
			return err
		}
	}
	return nil
}

// commitMessage 生成与仓库历史一致的提交信息：标题沿用 squash 格式，正文用 Closes 关联 PR，
// 并以 Co-authored-by 保留贡献者署名（自动合并不会让贡献记录归到机器人名下）。
func commitMessage(intent *util.MergeIntent, pr *github.PullRequest) (subject, body string) {
	number := intent.Number
	switch intent.Kind {
	case util.MergeIntentAddKind:
		subject = fmt.Sprintf("Add %s (#%d)", intent.Entries[0].Repo, number)
	case util.MergeIntentDelistKind:
		if len(intent.Entries) == 1 {
			subject = fmt.Sprintf("Delist %s (#%d)", intent.Entries[0].Repo, number)
		} else {
			subject = fmt.Sprintf("Delist %d packages (#%d)", len(intent.Entries), number)
		}
	default:
		subject = fmt.Sprintf("Update package lists (#%d)", number)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Closes #%d\n", number)
	if login := pr.GetUser().GetLogin(); login != "" {
		email := fmt.Sprintf("%d+%s@users.noreply.github.com", pr.GetUser().GetID(), login)
		if pr.GetUser().GetID() == 0 {
			email = login + "@users.noreply.github.com"
		}
		fmt.Fprintf(&b, "\nCo-authored-by: %s <%s>\n", login, email)
	}
	return subject, b.String()
}

// commitChanges 暂存指定路径并提交，返回新提交的 SHA。
func commitChanges(ctx context.Context, root, subject, body string, paths []string) (string, error) {
	args := append([]string{"add", "--"}, paths...)
	if _, err := git(ctx, root, args...); err != nil {
		return "", err
	}
	commitArgs := []string{
		"-c", "user.name=github-actions[bot]",
		"-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com",
		"commit", "-m", subject,
	}
	if strings.TrimSpace(body) != "" {
		commitArgs = append(commitArgs, "-m", body)
	}
	if _, err := git(ctx, root, commitArgs...); err != nil {
		return "", err
	}
	sha, err := git(ctx, root, "rev-parse", "HEAD")
	return strings.TrimSpace(sha), err
}

// pushMain 推送当前提交到 origin/main；被抢先合并时返回 errPushRejected。
func pushMain(ctx context.Context, root string) error {
	_, err := git(ctx, root, "push", "--quiet", "origin", "HEAD:main")
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{"rejected", "non-fast-forward", "failed to push", "fetch first"} {
		if strings.Contains(msg, marker) {
			return errPushRejected
		}
	}
	return err
}
