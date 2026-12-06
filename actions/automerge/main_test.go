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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

const (
	testHeadSHA = "0123456789abcdef0123456789abcdef01234567"
	testBaseSHA = "89abcdef0123456789abcdef0123456789abcdef"
)

// buildZip 构造测试用 artifact zip。
func buildZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// testPR 构造一个「可通过前置检查」的 PR，测试再按需修改具体字段。
func testPR(number int, login, headSHA string) *github.PullRequest {
	base := "main"
	return &github.PullRequest{
		Number: github.Ptr(number),
		State:  github.Ptr("open"),
		Draft:  github.Ptr(false),
		User:   &github.User{Login: github.Ptr(login), ID: github.Ptr(int64(42))},
		Base:   &github.PullRequestBranch{Ref: &base},
		Head:   &github.PullRequestBranch{SHA: github.Ptr(headSHA)},
	}
}

func testLists(t *testing.T, repos map[string][]string) *listSnapshot {
	t.Helper()
	s := &listSnapshot{repos: map[rules.PackageType][]string{}, owners: map[string]struct{}{}}
	for name, paths := range repos {
		typ, ok := rules.ParsePackageType(name)
		if !ok {
			t.Fatalf("bad type %q", name)
		}
		s.repos[typ] = paths
		for _, p := range paths {
			s.owners[strings.ToLower(util.OwnerOf(p))] = struct{}{}
		}
	}
	return s
}

func addIntent(repo, name string) *util.MergeIntent {
	return &util.MergeIntent{
		V:       util.MergeIntentSchemaV,
		Number:  100,
		HeadSHA: testHeadSHA,
		Kind:    util.MergeIntentAddKind,
		Entries: []util.MergeIntentEntry{{Type: "plugin", Repo: repo, PackageName: name}},
	}
}

func delistIntent(repos ...string) *util.MergeIntent {
	m := &util.MergeIntent{
		V:       util.MergeIntentSchemaV,
		Number:  100,
		HeadSHA: testHeadSHA,
		Kind:    util.MergeIntentDelistKind,
	}
	for _, repo := range repos {
		m.Entries = append(m.Entries, util.MergeIntentEntry{Type: "plugin", Repo: repo})
	}
	return m
}

// initGitRepo 在临时目录里建一个已提交的 git 仓库。
func initGitRepo(t *testing.T, files map[string]string) (root string, git func(args ...string) string) {
	t.Helper()
	root = t.TempDir()
	git = func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet", "--initial-branch=main")
	// 显式关掉换行转换：syncMain/commitChanges 用的是包级 git 帮助函数，不走上面的环境变量，
	// 否则 Windows 上 checkout 出来会是 CRLF，把断言弄脏。
	git("config", "core.autocrlf", "false")
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-m", "base")
	return root, git
}

// runGit 在任意目录执行 git，失败时把输出交给调用方判断。
func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}
