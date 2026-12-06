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
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/siyuan-note/bazaar/actions/util"
)

func TestParseArtifactName(t *testing.T) {
	t.Parallel()

	number, sha, ok := parseArtifactName("bazaar-check-1-2560-" + testHeadSHA)
	if !ok || number != 2560 || sha != testHeadSHA {
		t.Fatalf("unexpected parse: %v %q %v", number, sha, ok)
	}
	for _, name := range []string{
		"bazaar-check-1-2560-" + testHeadSHA + "-extra",
		"bazaar-check-1-0-" + testHeadSHA,
		"bazaar-check-x-2560-" + testHeadSHA,
		"bazaar-merge",
	} {
		if _, _, ok := parseArtifactName(name); ok {
			t.Fatalf("%q should not parse", name)
		}
	}
}

func TestExtractMergeIntent(t *testing.T) {
	t.Parallel()

	data := buildZip(t, map[string]string{
		"bazaar-check.json": `{"Number":1}`,
		"bazaar-merge.json": `{"v":1,"number":100,"head_sha":"` + testHeadSHA + `","kind":"add","entries":[{"type":"plugin","repo":"alice/new","package_name":"new"}]}`,
	})
	intent, err := extractMergeIntent(data)
	if err != nil {
		t.Fatal(err)
	}
	if intent.Number != 100 || intent.Kind != util.MergeIntentAddKind || intent.Entries[0].Repo != "alice/new" {
		t.Fatalf("unexpected intent: %+v", intent)
	}

	if _, err := extractMergeIntent(buildZip(t, map[string]string{"bazaar-check.json": "{}"})); err == nil {
		t.Fatal("artifact without a merge intent must return an error")
	}
}

func TestApplyIntent(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "plugins.txt")
	if err := os.WriteFile(path, []byte("alice/a\nalice/c\nbob/b\n"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := applyIntent(root, addIntent("alice/b", "b-name")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 插入到字典序位置，而不是文件末尾
	if want := "alice/a\nalice/b\nalice/c\nbob/b\n"; string(data) != want {
		t.Fatalf("got %q, want %q", data, want)
	}

	if err := applyIntent(root, delistIntent("alice/b")); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "alice/a\nalice/c\nbob/b\n"; string(data) != want {
		t.Fatalf("got %q, want %q", data, want)
	}
}

func TestApplyIntentRejectsInvalidTargets(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "plugins.txt")
	if err := os.WriteFile(path, []byte("alice/a\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := applyIntent(root, addIntent("alice/a", "a")); err == nil {
		t.Fatal("adding an existing repo must fail instead of writing a duplicate line")
	}
	if err := applyIntent(root, delistIntent("alice/missing")); err == nil {
		t.Fatal("delisting a missing repo must fail")
	}
}

// TestApplyIntentRestoresCanonicalOrder 覆盖「main 上的文件不是字典序」的情形：
// 写回前统一重排，避免自动合并把乱序继续传下去（它的 push 不会触发 reorder-lists）。
func TestApplyIntentRestoresCanonicalOrder(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "plugins.txt")
	if err := os.WriteFile(path, []byte("bob/b\nalice/a\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := applyIntent(root, addIntent("carol/c", "c")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "alice/a\nbob/b\ncarol/c\n"; string(data) != want {
		t.Fatalf("got %q, want %q", data, want)
	}
}

func TestCommitMessage(t *testing.T) {
	t.Parallel()

	t.Run("add", func(t *testing.T) {
		subject, body := commitMessage(addIntent("alice/new", "new"), testPR(100, "alice", testHeadSHA))
		if subject != "Add alice/new (#100)" {
			t.Fatalf("subject=%q", subject)
		}
		// 关联 PR 与保留贡献者署名，两者都不能少。
		if !strings.Contains(body, "Closes #100") || !strings.Contains(body, "Co-authored-by: alice <42+alice@users.noreply.github.com>") {
			t.Fatalf("body=%q", body)
		}
	})

	t.Run("delist one", func(t *testing.T) {
		subject, _ := commitMessage(delistIntent("alice/a"), testPR(100, "alice", testHeadSHA))
		if subject != "Delist alice/a (#100)" {
			t.Fatalf("subject=%q", subject)
		}
	})

	t.Run("delist many", func(t *testing.T) {
		subject, _ := commitMessage(delistIntent("alice/a", "alice/b"), testPR(100, "alice", testHeadSHA))
		if subject != "Delist 2 packages (#100)" {
			t.Fatalf("subject=%q", subject)
		}
	})
}

func TestCommitChanges(t *testing.T) {
	t.Parallel()

	root, git := initGitRepo(t, map[string]string{"plugins.txt": "alice/a\n"})
	if err := os.WriteFile(filepath.Join(root, "plugins.txt"), []byte("alice/a\nalice/b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha, err := commitChanges(t.Context(), root, "Add alice/b (#7)", "Closes #7\n", []string{"plugins.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if head := git("rev-parse", "HEAD"); sha != head {
		t.Fatalf("sha=%q, want %q", sha, head)
	}
	// 提交必须落在 bot 名下，且只包含目标列表文件。
	if author := git("log", "-1", "--format=%an <%ae>"); !strings.Contains(author, "github-actions[bot]") {
		t.Fatalf("author=%q", author)
	}
	if files := git("show", "--name-only", "--format=", "HEAD"); files != "plugins.txt" {
		t.Fatalf("changed files=%q", files)
	}
}

func TestPushMainRejectsNonFastForward(t *testing.T) {
	t.Parallel()

	remote, root, git := setUpRemote(t)

	if err := os.WriteFile(filepath.Join(root, "plugins.txt"), []byte("alice/a\nalice/b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := commitChanges(t.Context(), root, "Add alice/b (#7)", "", []string{"plugins.txt"}); err != nil {
		t.Fatal(err)
	}
	// 别人抢先合并：推送必须被识别为可重放的拒绝，而不是硬失败。
	pushFromElsewhere(t, remote, "alice/c\n")

	if err := pushMain(t.Context(), root); !errors.Is(err, errPushRejected) {
		t.Fatalf("want errPushRejected, got %v", err)
	}
	if git("rev-parse", "HEAD") == "" {
		t.Fatal("local HEAD lost after rejected push")
	}
}

func TestPushMainSucceedsWhenFastForward(t *testing.T) {
	t.Parallel()

	_, root, git := setUpRemote(t)
	if err := os.WriteFile(filepath.Join(root, "plugins.txt"), []byte("alice/a\nalice/b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := commitChanges(t.Context(), root, "Add alice/b (#7)", "", []string{"plugins.txt"}); err != nil {
		t.Fatal(err)
	}
	if err := pushMain(t.Context(), root); err != nil {
		t.Fatalf("fast-forward push failed: %v", err)
	}
	if head, remoteMain := git("rev-parse", "HEAD"), git("rev-parse", "origin/main"); head != remoteMain {
		t.Fatalf("HEAD=%q, origin/main=%q", head, remoteMain)
	}
}

func TestSyncMainResetsToRemote(t *testing.T) {
	t.Parallel()

	_, root, git := setUpRemote(t)

	// 本地脏改动 + 本地提交都应被丢弃，回到 origin/main。
	if err := os.WriteFile(filepath.Join(root, "plugins.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("-c", "user.name=x", "-c", "user.email=x@example.com", "commit", "-aqm", "local")

	if err := syncMain(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if head, remoteMain := git("rev-parse", "HEAD"), git("rev-parse", "origin/main"); head != remoteMain {
		t.Fatalf("HEAD=%q, want %q", head, remoteMain)
	}
	data, err := os.ReadFile(filepath.Join(root, "plugins.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "alice/a\n" {
		t.Fatalf("worktree not reset: %q", data)
	}
}

// setUpRemote 建一个带 origin 的本地仓库，远程是临时目录里的裸仓库。
func setUpRemote(t *testing.T) (remote, root string, git func(args ...string) string) {
	t.Helper()
	remote = t.TempDir()
	if out, err := runGit(remote, "init", "--quiet", "--bare"); err != nil {
		t.Fatalf("init bare: %v\n%s", err, out)
	}
	root, git = initGitRepo(t, map[string]string{"plugins.txt": "alice/a\n"})
	git("remote", "add", "origin", remote)
	git("push", "--quiet", "origin", "HEAD:main")
	git("fetch", "--quiet", "origin")
	return remote, root, git
}

// pushFromElsewhere 模拟「别人抢先合并」：克隆远程、改列表、推回去。
func pushFromElsewhere(t *testing.T, remote, content string) {
	t.Helper()
	other := t.TempDir()
	// 必须显式 --branch main：裸仓库的 HEAD 仍指向 master，直接 clone 会得到空工作区。
	if out, err := runGit(other, "clone", "--quiet", "--branch", "main", remote, "."); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(other, "plugins.txt"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runGit(other, "-c", "user.name=x", "-c", "user.email=x@example.com", "commit", "-aqm", "other"); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	if out, err := runGit(other, "push", "--quiet", "origin", "main"); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
}
