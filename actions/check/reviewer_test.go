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
	"os"
	"path/filepath"
	"testing"
)

func TestAutomergeWillHandle(t *testing.T) {
	head := "0123456789abcdef0123456789abcdef01234567"
	intent := `{"v":1,"number":7,"head_sha":"` + head + `","kind":"delist","entries":[{"type":"plugin","repo":"alice/a"}]}`

	write := func(t *testing.T, content string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "bazaar-merge.json")
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	setEnv := func(t *testing.T, enabled, path, headSHA string) {
		t.Helper()
		t.Setenv("PR_HEAD_SHA", headSHA)
		AUTOMERGE_ENABLED, MERGE_INTENT_INPUT = enabled, path
		t.Cleanup(func() { AUTOMERGE_ENABLED, MERGE_INTENT_INPUT = "", "" })
	}

	t.Run("enabled with matching intent", func(t *testing.T) {
		setEnv(t, "true", write(t, intent), head)
		if !automergeWillHandle() {
			t.Fatal("want automerge to handle this PR")
		}
	})

	t.Run("automerge disabled", func(t *testing.T) {
		setEnv(t, "", write(t, intent), head)
		if automergeWillHandle() {
			t.Fatal("reviewers must still be requested when automerge is off")
		}
	})

	t.Run("head mismatch", func(t *testing.T) {
		setEnv(t, "true", write(t, intent), "89abcdef0123456789abcdef0123456789abcdef")
		if automergeWillHandle() {
			t.Fatal("stale intent must not suppress reviewers")
		}
	})

	t.Run("missing intent file", func(t *testing.T) {
		setEnv(t, "true", filepath.Join(t.TempDir(), "absent.json"), head)
		if automergeWillHandle() {
			t.Fatal("missing intent must not suppress reviewers")
		}
	})

	t.Run("invalid intent", func(t *testing.T) {
		setEnv(t, "true", write(t, `{"v":9}`), head)
		if automergeWillHandle() {
			t.Fatal("invalid intent must not suppress reviewers")
		}
	})
}
