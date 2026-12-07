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

import "testing"

func TestParsePositiveInt(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"", "0", "-1", "abc", "  "} {
		if _, err := ParsePositiveInt("PR_NUMBER", raw); err == nil {
			t.Errorf("ParsePositiveInt(%q) should fail", raw)
		}
	}
	if n, err := ParsePositiveInt("ISSUE_NUMBER", " 42 "); err != nil || n != 42 {
		t.Fatalf("ParsePositiveInt(\" 42 \") = %d, %v", n, err)
	}
}
