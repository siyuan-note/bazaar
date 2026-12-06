// SiYuan community bazaar.
// Copyright (c) 2021-present, b3log.org
//
// Bazaar is licensed under Mulan PSL v2.
// You can use this software according to the terms and conditions of the Mulan PSL v2.
// You may obtain a copy of Mulan PSL v2 at:
//         http://license.coscl.org.cn/MulanPSL2
// THIS SOFTWARE IS PROVIDED ON AN "AS IS" BASIS, WITHOUT WARRANTIES OF ANY KIND, EITHER EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO NON-INFRINGEMENT, MERCHANTABILITY OR FIT FOR A PARTICULAR PURPOSE.
// See the Mulan PSL v2 for more details.

package util

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCompareRepoPaths(t *testing.T) {
	t.Parallel()

	cases := []struct {
		a, b string
		want int
	}{
		{"alice/foo", "alice/bar", 1},
		{"alice/bar", "alice/foo", -1},
		{"alice/foo", "alice/foo", 0},
		{"Alice/foo", "alice/foo", -1},   // 折叠后相同，退回字节序：大写在前
		{"alice/Foo", "alice/foo", -1},   // 同上，比较 repo 段
		{"alice/foo", "bob/aaa", -1},     // owner 优先于 repo
		{"TCOTC/zzz", "tcoto/aaa", -1},   // 大小写不敏感比较 owner
		{"alice/a", "alice/a/b", -1},     // 非法路径不应崩，按字节序比较
	}
	for _, c := range cases {
		if got := CompareRepoPaths(c.a, c.b); got != c.want {
			t.Errorf("CompareRepoPaths(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestSortRepoPaths(t *testing.T) {
	t.Parallel()

	in := []string{
		"bob/zeta",
		"alice/plugin-b",
		"Alice/plugin-a",
		"alice/plugin-a",
		"bob/alpha",
		"alice/Plugin-c",
	}
	want := []string{
		"Alice/plugin-a",
		"alice/plugin-a",
		"alice/plugin-b",
		"alice/Plugin-c", // 折叠后 "plugin-c" > "plugin-b"
		"bob/alpha",
		"bob/zeta",
	}
	got := SortRepoPaths(in)
	if !slices.Equal(got, want) {
		t.Fatalf("sorted=%v, want %v", got, want)
	}
	// 不得修改入参
	if in[0] != "bob/zeta" {
		t.Fatalf("input mutated: %v", in)
	}
}

func TestRepoListSorted(t *testing.T) {
	t.Parallel()

	if !RepoListSorted([]string{"alice/a", "alice/b", "bob/a"}) {
		t.Fatal("want sorted")
	}
	if !RepoListSorted(nil) || !RepoListSorted([]string{"alice/a"}) {
		t.Fatal("empty and single lists are sorted")
	}
	if RepoListSorted([]string{"bob/a", "alice/b"}) {
		t.Fatal("descending list must be reported as unsorted")
	}
	if RepoListSorted([]string{"alice/a", "alice/a"}) {
		t.Fatal("duplicates must be reported as unsorted")
	}
}

func TestFormatRepoList(t *testing.T) {
	t.Parallel()

	if got := FormatRepoList(nil); got != nil {
		t.Fatalf("empty list should format to nil, got %q", got)
	}
	got := FormatRepoList([]string{"alice/a", "bob/b"})
	want := "alice/a\nbob/b\n"
	if string(got) != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got[len(got)-1] != '\n' || string(got[len(got)-2:]) == "\n\n" {
		t.Fatalf("want exactly one trailing LF, got %q", got)
	}
}

func TestSortRepoListFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "plugins.txt")

	// CRLF + 乱序 + 末尾换行：应被规范为 LF 升序
	if err := os.WriteFile(path, []byte("bob/zeta\r\nalice/plugin-b\r\nalice/plugin-a\r\n"), 0644); err != nil {
		t.Fatal(err)
	}
	changed, err := SortRepoListFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("want changed on unsorted input")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "alice/plugin-a\nalice/plugin-b\nbob/zeta\n"; string(data) != want {
		t.Fatalf("got %q, want %q", data, want)
	}

	// 已排序：不再写入，供工作流反复运行而不产生新提交
	changed, err = SortRepoListFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("want no change on already sorted input")
	}
}

func TestSortRepoListFileMissingTailNewline(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "plugins.txt")
	if err := os.WriteFile(path, []byte("alice/b\nalice/a"), 0644); err != nil {
		t.Fatal(err)
	}
	changed, err := SortRepoListFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("want changed when ordering and trailing newline both differ")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := "alice/a\nalice/b\n"; string(data) != want {
		t.Fatalf("got %q, want %q", data, want)
	}
}

func TestRepoListNeedsSort(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "plugins.txt")

	// 内容有序但末尾缺换行：仍需要规范化
	if err := os.WriteFile(path, []byte("alice/a\nalice/b"), 0644); err != nil {
		t.Fatal(err)
	}
	needs, err := RepoListNeedsSort(path)
	if err != nil {
		t.Fatal(err)
	}
	if !needs {
		t.Fatal("missing trailing newline should be reported")
	}

	if err := os.WriteFile(path, []byte("alice/a\nalice/b\n"), 0644); err != nil {
		t.Fatal(err)
	}
	needs, err = RepoListNeedsSort(path)
	if err != nil {
		t.Fatal(err)
	}
	if needs {
		t.Fatal("canonical file should not need reordering")
	}
}
