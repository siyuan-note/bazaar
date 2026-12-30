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

import "testing"

func TestReviewDecisions(t *testing.T) {
	t.Parallel()

	for _, verdict := range []reason{
		reasonAddOwnerMismatch, reasonAddOwnerUnlisted,
		reasonDelistOwnership, reasonDelistDeprecated,
	} {
		if verdict.action != actionReview {
			t.Errorf("%s must request manual review", verdict)
		}
		if _, ok := reviewExplanations[verdict]; !ok {
			t.Errorf("%s needs a bilingual explanation", verdict)
		}
	}
}

func TestMergeAndCloseDecisions(t *testing.T) {
	t.Parallel()

	if reasonAdd.action != actionMerge || reasonDelist.action != actionMerge {
		t.Error("approved additions and delistings must merge")
	}
	if reasonAlreadyApplied.action != actionClose {
		t.Error("already applied changes must only close the PR")
	}
}
