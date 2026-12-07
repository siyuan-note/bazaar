// SiYuan community bazaar.
// Copyright (c) 2021-present, b3log.org
//
// Bazaar is licensed under Mulan PSL v2.
// You can use this software according to the terms and conditions of the Mulan PSL v2.
// You may obtain a copy of Mulan PSL v2 at:
//         http://license.coscl.org.cn/MulanPSL2
// THIS SOFTWARE IS PROVIDED ON AN "AS IS" BASIS, WITHOUT WARRANTIES OF ANY KIND, EITHER EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO NON-INFRINGEMENT, MERCHANTABILITY OR FIT FOR A PARTICULAR PURPOSE.
// See the Mulan PSL v2 for more details.

// Package githubtest 提供 GitHub Actions 相关 action 的测试脚手架：
// 用 httptest 起一个假的 GitHub API 服务，并返回指向它的客户端。
//
// 放在 internal 下，只有 actions/ 内的包能引用；这里只被 _test.go 使用，
// 不会进入任何 action 的正式二进制。
package githubtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-github/v89/github"
)

// NewClient 启动 httptest 服务器并把 handler 挂上去，返回指向该服务器的 GitHub 客户端。
// 服务器在测试结束时自动关闭。
func NewClient(t *testing.T, handler http.Handler) *github.Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client, err := github.NewClient(github.WithEnterpriseURLs(srv.URL, srv.URL))
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return client
}

// WriteJSON 按 JSON 写回响应；编码失败直接记为测试错误。
//
// 必须传 t：各测试包原先的副本有的会吞掉编码错误，统一后不再静默失败。
// 处理器在 httptest 的 goroutine 里执行，这里只用 Errorf，不用 Fatalf。
func WriteJSON(t *testing.T, w http.ResponseWriter, status int, v any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Errorf("encode JSON response: %v", err)
	}
}
