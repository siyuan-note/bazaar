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
	"testing"
)

func TestShouldEscalateReviewer(t *testing.T) {
	t.Parallel()

	escalate := []string{
		reasonAddOwnerMismatch,
		reasonAddOwnerUnlisted,
		reasonAddRepoExists,
		reasonAddNameOccupied,
		reasonDelistOwnership,
		reasonDelistMissing,
	}
	for _, reason := range escalate {
		if !shouldEscalateReviewer(reason) {
			t.Errorf("%s should escalate to reviewers", reason)
		}
	}

	// 下一轮会自行恢复、或维护者已接手的情形不应打扰审查者。
	quiet := []string{
		reasonNotOpen,
		reasonDraft,
		reasonStaleHead,
		reasonManualReview,
		reasonCISkip,
		reasonNumberMismatch,
		reasonInvalidIntent,
		reasonInvalidInput,
		reasonUnknownKind,
		reasonAlreadyApplied,
	}
	for _, reason := range quiet {
		if shouldEscalateReviewer(reason) {
			t.Errorf("%s should not escalate to reviewers", reason)
		}
	}
}
