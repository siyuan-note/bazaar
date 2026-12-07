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
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/go-github/v89/github"
)

func writeJSON(t *testing.T, w http.ResponseWriter, status int, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Errorf("encode response: %v", err)
	}
}

func TestHasLabel(t *testing.T) {
	t.Parallel()

	labels := []*github.Label{{Name: github.Ptr("stage-fail")}}
	if !HasLabel(labels, "Stage-Fail") {
		t.Fatal("label lookup should be case-insensitive")
	}
	if HasLabel(labels, "bug") {
		t.Fatal("unexpected label match")
	}
	if HasLabel(nil, "stage-fail") {
		t.Fatal("empty label list should not match")
	}
}

func TestEnsureRepoLabel(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	t.Run("existing label is left alone", func(t *testing.T) {
		t.Parallel()

		var created bool
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/labels/Auto-merge", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusOK, map[string]any{"name": "Auto-merge"})
		})
		mux.HandleFunc("/api/v3/repos/o/r/labels", func(w http.ResponseWriter, r *http.Request) {
			created = true
			writeJSON(t, w, http.StatusCreated, map[string]any{"name": "Auto-merge"})
		})

		got, err := EnsureRepoLabel(ctx, newTestGitHubClient(t, mux), "o", "r", "Auto-merge", "32f445", "desc")
		if err != nil {
			t.Fatalf("EnsureRepoLabel: %v", err)
		}
		if got || created {
			t.Fatalf("created=%v calledCreate=%v, want both false", got, created)
		}
	})

	t.Run("missing label is created with the given color and description", func(t *testing.T) {
		t.Parallel()

		var label github.Label
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/labels/Auto-merge", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusNotFound, map[string]any{"message": "Not Found"})
		})
		mux.HandleFunc("/api/v3/repos/o/r/labels", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				t.Errorf("unexpected method %s", r.Method)
			}
			if err := json.NewDecoder(r.Body).Decode(&label); err != nil {
				t.Errorf("decode label: %v", err)
			}
			writeJSON(t, w, http.StatusCreated, map[string]any{"name": label.GetName()})
		})

		got, err := EnsureRepoLabel(ctx, newTestGitHubClient(t, mux), "o", "r", "Auto-merge", "32f445", "auto merged")
		if err != nil {
			t.Fatalf("EnsureRepoLabel: %v", err)
		}
		if !got {
			t.Fatal("want created=true")
		}
		if label.GetName() != "Auto-merge" || label.GetColor() != "32f445" || label.GetDescription() != "auto merged" {
			t.Fatalf("created label = %q/%q/%q", label.GetName(), label.GetColor(), label.GetDescription())
		}
	})

	t.Run("empty description omits the field", func(t *testing.T) {
		t.Parallel()

		var raw map[string]any
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/labels/Auto-merge", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusNotFound, map[string]any{"message": "Not Found"})
		})
		mux.HandleFunc("/api/v3/repos/o/r/labels", func(w http.ResponseWriter, r *http.Request) {
			if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
				t.Errorf("decode label: %v", err)
			}
			writeJSON(t, w, http.StatusCreated, map[string]any{"name": "Auto-merge"})
		})

		if _, err := EnsureRepoLabel(ctx, newTestGitHubClient(t, mux), "o", "r", "Auto-merge", "32f445", ""); err != nil {
			t.Fatalf("EnsureRepoLabel: %v", err)
		}
		if _, ok := raw["description"]; ok {
			t.Fatalf("empty description should not be sent: %v", raw)
		}
	})

	t.Run("concurrent creation is not an error", func(t *testing.T) {
		t.Parallel()

		mux := http.NewServeMux()
		// 首次读不到（另一运行尚未建好），创建时报冲突，再读就有了。
		gets := 0
		mux.HandleFunc("/api/v3/repos/o/r/labels/Auto-merge", func(w http.ResponseWriter, r *http.Request) {
			gets++
			if gets == 1 {
				writeJSON(t, w, http.StatusNotFound, map[string]any{"message": "Not Found"})
				return
			}
			writeJSON(t, w, http.StatusOK, map[string]any{"name": "Auto-merge"})
		})
		mux.HandleFunc("/api/v3/repos/o/r/labels", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusUnprocessableEntity, map[string]any{"message": "already_exists"})
		})

		got, err := EnsureRepoLabel(ctx, newTestGitHubClient(t, mux), "o", "r", "Auto-merge", "32f445", "")
		if err != nil {
			t.Fatalf("EnsureRepoLabel: %v", err)
		}
		if got {
			t.Fatal("another run created the label, so created should be false")
		}
	})

	t.Run("read errors other than 404 bubble up", func(t *testing.T) {
		t.Parallel()

		var created bool
		mux := http.NewServeMux()
		mux.HandleFunc("/api/v3/repos/o/r/labels/Auto-merge", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(t, w, http.StatusInternalServerError, map[string]any{"message": "boom"})
		})
		mux.HandleFunc("/api/v3/repos/o/r/labels", func(w http.ResponseWriter, r *http.Request) {
			created = true
			writeJSON(t, w, http.StatusCreated, map[string]any{"name": "Auto-merge"})
		})

		if _, err := EnsureRepoLabel(ctx, newTestGitHubClient(t, mux), "o", "r", "Auto-merge", "32f445", ""); err == nil {
			t.Fatal("expected error")
		}
		if created {
			t.Fatal("must not create the label when the read failed for a non-404 reason")
		}
	})
}
