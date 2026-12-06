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
	"slices"
	"testing"
)

func TestParseLoginList(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
		want []string
	}{
		{name: "empty", raw: "", want: nil},
		{name: "spaces only", raw: "  , , ", want: nil},
		{name: "single", raw: "TCOTC", want: []string{"TCOTC"}},
		{name: "trim and split", raw: " alice, bob ,carol ", want: []string{"alice", "bob", "carol"}},
		{name: "dedupe case", raw: "Alice,alice,BOB,bob", want: []string{"Alice", "BOB"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ParseLoginList(tt.raw)
			if !slices.Equal(got, tt.want) {
				t.Fatalf("ParseLoginList(%q)=%v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestFilterLogin(t *testing.T) {
	t.Parallel()

	got := FilterLogin([]string{"Alice", "bob"}, "alice")
	if !slices.Equal(got, []string{"bob"}) {
		t.Fatalf("got %v", got)
	}
	if got := FilterLogin([]string{"bob"}, ""); !slices.Equal(got, []string{"bob"}) {
		t.Fatalf("empty exclude should keep list, got %v", got)
	}
}

// TestPlanReviewRequest 覆盖请求审查者的两条排除规则：
// 跳过 PR 作者本人，并区分「本次要请求」与「已在等待」。
func TestPlanReviewRequest(t *testing.T) {
	t.Parallel()

	already := map[string]struct{}{"alice": {}}

	fresh, pending := planReviewRequest([]string{"Alice", "bob", "carol"}, "carol", already)
	if !slices.Equal(fresh, []string{"bob"}) {
		t.Fatalf("fresh=%v, want [bob]", fresh)
	}
	if !slices.Equal(pending, []string{"Alice"}) {
		t.Fatalf("pending=%v, want [Alice]", pending)
	}

	// 名单里只有作者自己：既没有新请求，也没有人在等。
	fresh, pending = planReviewRequest([]string{"carol"}, "carol", nil)
	if len(fresh) != 0 || len(pending) != 0 {
		t.Fatalf("fresh=%v pending=%v, want both empty", fresh, pending)
	}

	// 空名单不应产生任何请求。
	if fresh, pending = planReviewRequest(nil, "carol", nil); len(fresh)+len(pending) != 0 {
		t.Fatalf("fresh=%v pending=%v, want both empty", fresh, pending)
	}
}

func TestReviewRequestNotified(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		r    ReviewRequest
		want bool
	}{
		{name: "fresh request", r: ReviewRequest{Requested: []string{"bob"}}, want: true},
		{name: "already pending", r: ReviewRequest{Pending: []string{"bob"}}, want: true},
		{name: "nobody", r: ReviewRequest{}, want: false},
	}
	for _, c := range cases {
		if got := c.r.Notified(); got != c.want {
			t.Errorf("%s: Notified()=%v, want %v", c.name, got, c.want)
		}
	}
}
