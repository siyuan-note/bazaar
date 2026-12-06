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
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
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

const (
	testHeadSHA = "0123456789abcdef0123456789abcdef01234567"
	testBaseSHA = "89abcdef0123456789abcdef0123456789abcdef"
)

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

func TestDecideAdd(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{
		"plugin": {"alice/existing", "bob/other"},
	})

	t.Run("happy path", func(t *testing.T) {
		ok, reason := decide(addIntent("alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if !ok || reason != reasonAdd {
			t.Fatalf("want add, got %v %s", ok, reason)
		}
	})

	t.Run("owner mismatch", func(t *testing.T) {
		ok, reason := decide(addIntent("bob/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonAddOwnerMismatch {
			t.Fatalf("want owner mismatch, got %v %s", ok, reason)
		}
	})

	t.Run("owner not listed yet", func(t *testing.T) {
		ok, reason := decide(addIntent("carol/new", "siyuan-new"), testPR(100, "carol", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonAddOwnerUnlisted {
			t.Fatalf("want unlisted owner, got %v %s", ok, reason)
		}
	})

	t.Run("repo already listed", func(t *testing.T) {
		ok, reason := decide(addIntent("alice/existing", "siyuan-existing"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonAddRepoExists {
			t.Fatalf("want repo exists, got %v %s", ok, reason)
		}
	})

	t.Run("package name taken by concurrent PR", func(t *testing.T) {
		occupied := map[string]struct{}{"siyuan-new": {}}
		ok, reason := decide(addIntent("alice/new", "SiYuan-New"), testPR(100, "alice", testHeadSHA), lists, occupied, decideOptions{})
		if ok || reason != reasonAddNameOccupied {
			t.Fatalf("want name occupied (case-insensitive), got %v %s", ok, reason)
		}
	})

	t.Run("case-insensitive owner match", func(t *testing.T) {
		ok, reason := decide(addIntent("Alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if !ok || reason != reasonAdd {
			t.Fatalf("want add, got %v %s", ok, reason)
		}
	})

	t.Run("staging window still open", func(t *testing.T) {
		// 列表已写入但 Stage 未跑完：占用集滞后，允许 add 会放过同名包并发。
		ok, reason := decide(addIntent("alice/new", "siyuan-new"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{stagingPending: true})
		if ok || reason != reasonAddStagePending {
			t.Fatalf("want staging pending, got %v %s", ok, reason)
		}
	})
}

func TestDecideDelist(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{
		"plugin": {"alice/existing", "alice/second", "bob/other"},
	})

	t.Run("happy path", func(t *testing.T) {
		ok, reason := decide(delistIntent("alice/existing", "alice/second"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if !ok || reason != reasonDelist {
			t.Fatalf("want delist, got %v %s", ok, reason)
		}
	})

	t.Run("one repo belongs to someone else", func(t *testing.T) {
		ok, reason := decide(delistIntent("alice/existing", "bob/other"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonDelistOwnership {
			t.Fatalf("want ownership failure, got %v %s", ok, reason)
		}
	})

	t.Run("repo vanished from main", func(t *testing.T) {
		ok, reason := decide(delistIntent("alice/gone"), testPR(100, "alice", testHeadSHA), lists, nil, decideOptions{})
		if ok || reason != reasonDelistMissing {
			t.Fatalf("want missing repo, got %v %s", ok, reason)
		}
	})

	t.Run("repo is deprecated", func(t *testing.T) {
		// deprecated.json 由维护者维护，自动合并不碰；下架已弃用的包必须转人工。
		opts := decideOptions{deprecated: map[string]struct{}{"plugin/alice/existing": {}}}
		ok, reason := decide(delistIntent("alice/existing"), testPR(100, "alice", testHeadSHA), lists, nil, opts)
		if ok || reason != reasonDelistDeprecated {
			t.Fatalf("want delist-deprecated, got %v %s", ok, reason)
		}
	})

	t.Run("deprecated entry of another type does not block", func(t *testing.T) {
		opts := decideOptions{deprecated: map[string]struct{}{"theme/alice/existing": {}}}
		ok, reason := decide(delistIntent("alice/existing"), testPR(100, "alice", testHeadSHA), lists, nil, opts)
		if !ok || reason != reasonDelist {
			t.Fatalf("want delist, got %v %s", ok, reason)
		}
	})
}

func TestDecideGuards(t *testing.T) {
	t.Parallel()

	lists := testLists(t, map[string][]string{"plugin": {"alice/existing"}})

	cases := []struct {
		name   string
		intent *util.MergeIntent
		mutate func(*github.PullRequest)
		want   string
	}{
		{name: "stale head", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Head.SHA = github.Ptr(testBaseSHA)
		}, want: reasonStaleHead},
		{name: "draft", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Draft = github.Ptr(true)
		}, want: reasonDraft},
		{name: "closed", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.State = github.Ptr("closed")
		}, want: reasonNotOpen},
		{name: "wrong base", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Base.Ref = github.Ptr("dev")
		}, want: reasonBaseNotMain},
		{name: "manual review", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: github.Ptr("manual-review")}}
		}, want: reasonManualReview},
		{name: "ci skip", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Labels = []*github.Label{{Name: github.Ptr("ci-skip")}}
		}, want: reasonCISkip},
		{name: "number mismatch", intent: addIntent("alice/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.Number = github.Ptr(101)
		}, want: reasonNumberMismatch},
		{name: "bot author", intent: addIntent("dependabot[bot]/new", "n"), mutate: func(pr *github.PullRequest) {
			pr.User.Login = github.Ptr("dependabot[bot]")
		}, want: reasonBotAuthor},
		{name: "add with two entries", intent: &util.MergeIntent{
			V: util.MergeIntentSchemaV, Number: 100, HeadSHA: testHeadSHA, Kind: util.MergeIntentAddKind,
			Entries: []util.MergeIntentEntry{
				{Type: "plugin", Repo: "alice/a", PackageName: "a"},
				{Type: "plugin", Repo: "alice/b", PackageName: "b"},
			},
		}, mutate: func(*github.PullRequest) {}, want: reasonInvalidIntent},
		{name: "unknown package type", intent: &util.MergeIntent{
			V: util.MergeIntentSchemaV, Number: 100, HeadSHA: testHeadSHA, Kind: util.MergeIntentDelistKind,
			Entries: []util.MergeIntentEntry{{Type: "extension", Repo: "alice/existing"}},
		}, mutate: func(*github.PullRequest) {}, want: reasonInvalidIntent},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pr := testPR(100, "alice", testHeadSHA)
			c.mutate(pr)
			ok, reason := decide(c.intent, pr, lists, nil, decideOptions{})
			if ok || reason != c.want {
				t.Fatalf("want %s, got ok=%v reason=%s", c.want, ok, reason)
			}
		})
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

func TestApplyIntentRejectsDuplicates(t *testing.T) {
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
