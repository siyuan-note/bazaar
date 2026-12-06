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
	"slices"
	"testing"
)

func TestReasonClasses(t *testing.T) {
	t.Parallel()

	accepts := []reason{reasonAdd, reasonDelist}
	escalates := []reason{
		reasonAddOwnerMismatch,
		reasonAddOwnerUnlisted,
		reasonAddNameOccupied,
		reasonDelistOwnership,
		reasonDelistDeprecated,
	}
	// 可能是「上一轮收尾中断」：先尝试补关闭，不成立才转人工。
	recoverable := []reason{reasonAddRepoExists, reasonDelistMissing}
	transient := []reason{
		reasonInvalidInput,
		reasonInvalidIntent,
		reasonNumberMismatch,
		reasonNotOpen,
		reasonDraft,
		reasonBaseNotMain,
		reasonStaleHead,
		reasonManualReview,
		reasonCISkip,
		reasonCIFailed,
		reasonMissingAuthor,
		reasonBotAuthor,
		reasonAddStagePending,
		reasonUnknownKind,
		reasonAlreadyApplied,
	}

	check := func(group string, reasons []reason, wantAccept, wantEscalate, wantRecoverable bool) {
		t.Helper()
		for _, r := range reasons {
			if r.accepts() != wantAccept {
				t.Errorf("%s: %s accepts()=%v", group, r, r.accepts())
			}
			if r.escalates() != wantEscalate {
				t.Errorf("%s: %s escalates()=%v", group, r, r.escalates())
			}
			if r.recoverable() != wantRecoverable {
				t.Errorf("%s: %s recoverable()=%v", group, r, r.recoverable())
			}
			if r.code == "" {
				t.Errorf("%s: empty reason code", group)
			}
		}
	}
	check("accept", accepts, true, false, false)
	check("escalate", escalates, false, true, false)
	check("recoverable", recoverable, false, true, true)
	check("transient", transient, false, false, false)

	// 每个原因只能出现在一个分组里，否则某一组漏登记也能蒙混过关。
	var seen []reason
	for _, group := range [][]reason{accepts, escalates, recoverable, transient} {
		for _, r := range group {
			if slices.Contains(seen, r) {
				t.Errorf("%s appears in more than one group", r)
			}
			seen = append(seen, r)
		}
	}
	if len(seen) != len(allReasons) {
		t.Fatalf("groups cover %d reasons, allReasons has %d", len(seen), len(allReasons))
	}
	for _, r := range allReasons {
		if !slices.Contains(seen, r) {
			t.Errorf("%s is missing from every group", r)
		}
	}
}
