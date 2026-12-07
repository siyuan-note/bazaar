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
	"testing"

	"github.com/siyuan-note/bazaar/rules"
)

func TestNormalizeRepoRelPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in, want string
	}{
		{"", ""},
		{"  plugins.txt  ", "plugins.txt"},
		{`stage\plugins.json`, "stage/plugins.json"},
		{"./plugins.txt", "plugins.txt"},
		{"./stage/./themes.json", "stage/./themes.json"},
	}
	for _, tt := range tests {
		if got := NormalizeRepoRelPath(tt.in); got != tt.want {
			t.Errorf("NormalizeRepoRelPath(%q)=%q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestIsPRCheckOwnedPath(t *testing.T) {
	t.Parallel()

	owned := []string{
		"plugins.txt",
		"themes.txt",
		"icons.txt",
		"templates.txt",
		"widgets.txt",
		DeprecatedRegistryRelPath,
		ThemeJsAllowlistRelPath,
		"stage",
		"stage/plugins.json",
		"stage/themes.json",
	}
	for _, p := range owned {
		if !IsPRCheckOwnedPath(p) {
			t.Errorf("%q should be owned by PR Check", p)
		}
	}

	notOwned := []string{
		"",
		"plugins.json",
		"README.md",
		"AGENTS.md",
		"actions/check/main.go",
		".github/workflows/pr-check.yml",
		"config/other.txt",
		"config/deprecated.json",
		"plugins.txt.bak",
		"staging/plugins.json",
	}
	for _, p := range notOwned {
		if IsPRCheckOwnedPath(p) {
			t.Errorf("%q should not be owned by PR Check", p)
		}
	}
}

// 新增包类型时 IsPRCheckOwnedPath 必须自动跟随，不能漏掉新的列表文件。
func TestIsPRCheckOwnedPathCoversEveryPackageType(t *testing.T) {
	t.Parallel()

	for _, typ := range rules.AllPackageTypes() {
		listFile := typ.ReposListFile()
		if !IsPackageListPath(listFile) {
			t.Errorf("%q should be a package list path", listFile)
		}
		if !IsPRCheckOwnedPath(listFile) {
			t.Errorf("%q should be owned by PR Check", listFile)
		}
	}
}
