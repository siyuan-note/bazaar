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
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/go-github/v89/github"
	"github.com/siyuan-note/bazaar/actions/internal/githubtest"
)

func TestAddAutoMergeLabel(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("label already exists", func(t *testing.T) {
		t.Parallel()

		var added bool
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/labels", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("unexpected method %s", r.Method)
			}
			var names []string
			_ = json.NewDecoder(r.Body).Decode(&names)
			if len(names) != 1 || names[0] != autoMergeLabel {
				t.Errorf("posted labels = %v", names)
			}
			added = true
			githubtest.WriteJSON(t, w, http.StatusOK, []any{map[string]any{"name": autoMergeLabel}})
		})
		if err := addPRLabel(ctx, githubtest.NewClient(t, mux), "o", "r", 7, autoMergeLabel, autoMergeLabelColor); err != nil {
			t.Fatalf("addPRLabel: %v", err)
		}
		if !added {
			t.Fatal("label was not posted")
		}
	})

	t.Run("creates the label when the repo lacks it", func(t *testing.T) {
		t.Parallel()

		var created, added bool
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/labels", func(w http.ResponseWriter, r *http.Request) {
			if !created {
				// 首次打标：仓库没有该标签
				githubtest.WriteJSON(t, w, http.StatusNotFound, map[string]any{"message": "Label does not exist"})
				return
			}
			added = true
			githubtest.WriteJSON(t, w, http.StatusOK, []any{map[string]any{"name": autoMergeLabel}})
		})
		mux.HandleFunc("/api/v3/repos/o/r/labels", func(w http.ResponseWriter, r *http.Request) {
			var label github.Label
			_ = json.NewDecoder(r.Body).Decode(&label)
			if label.GetName() != autoMergeLabel || label.GetColor() != autoMergeLabelColor {
				t.Errorf("created label = %q/%q", label.GetName(), label.GetColor())
			}
			created = true
			githubtest.WriteJSON(t, w, http.StatusCreated, map[string]any{"name": autoMergeLabel})
		})
		if err := addPRLabel(ctx, githubtest.NewClient(t, mux), "o", "r", 7, autoMergeLabel, autoMergeLabelColor); err != nil {
			t.Fatalf("addPRLabel: %v", err)
		}
		if !created || !added {
			t.Fatalf("created=%v added=%v", created, added)
		}
	})

	t.Run("tolerates a concurrent label creation", func(t *testing.T) {
		t.Parallel()

		posts := 0
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/labels", func(w http.ResponseWriter, r *http.Request) {
			posts++
			if posts == 1 {
				// 首次打标：仓库还没有该标签
				githubtest.WriteJSON(t, w, http.StatusNotFound, map[string]any{"message": "Label does not exist"})
				return
			}
			githubtest.WriteJSON(t, w, http.StatusOK, []any{map[string]any{"name": autoMergeLabel}})
		})
		// 并发场景：创建时发现已被别的运行建好
		mux.HandleFunc("/api/v3/repos/o/r/labels", func(w http.ResponseWriter, r *http.Request) {
			githubtest.WriteJSON(t, w, http.StatusUnprocessableEntity, map[string]any{"message": "already_exists"})
		})
		mux.HandleFunc("/api/v3/repos/o/r/labels/"+autoMergeLabel, func(w http.ResponseWriter, r *http.Request) {
			githubtest.WriteJSON(t, w, http.StatusOK, map[string]any{"name": autoMergeLabel})
		})
		if err := addPRLabel(ctx, githubtest.NewClient(t, mux), "o", "r", 7, autoMergeLabel, autoMergeLabelColor); err != nil {
			t.Fatalf("addPRLabel: %v", err)
		}
		if posts != 2 {
			t.Fatalf("want a retry after creating the label, posts=%d", posts)
		}
	})

	t.Run("other errors bubble up without creating", func(t *testing.T) {
		t.Parallel()

		var created bool
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/issues/7/labels", func(w http.ResponseWriter, r *http.Request) {
			githubtest.WriteJSON(t, w, http.StatusInternalServerError, map[string]any{"message": "boom"})
		})
		mux.HandleFunc("/api/v3/repos/o/r/labels", func(w http.ResponseWriter, r *http.Request) {
			created = true
			githubtest.WriteJSON(t, w, http.StatusCreated, map[string]any{"name": autoMergeLabel})
		})
		if err := addPRLabel(ctx, githubtest.NewClient(t, mux), "o", "r", 7, autoMergeLabel, autoMergeLabelColor); err == nil {
			t.Fatal("expected error")
		}
		if created {
			t.Fatal("must not create the label on a non-404 failure")
		}
	})
}
