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

type mergeAction uint8

const (
	actionSkip mergeAction = iota
	actionMerge
	actionClose
	actionReview
	actionRecheck
)

type reason struct {
	code   string
	action mergeAction
}

func (r reason) String() string {
	return r.code
}

var (
	reasonAdd            = reason{"add", actionMerge}
	reasonDelist         = reason{"delist", actionMerge}
	reasonAlreadyApplied = reason{"already-applied", actionClose}

	reasonAddOwnerMismatch = reason{"add-owner-mismatch", actionReview}
	reasonAddOwnerUnlisted = reason{"add-owner-not-listed", actionReview}
	reasonDelistOwnership  = reason{"delist-owner-mismatch", actionReview}
	reasonDelistDeprecated = reason{"delist-deprecated", actionReview}

	reasonAddNameOccupied = reason{"add-name-occupied", actionRecheck}
	reasonCheckPending    = reason{"check-pending", actionSkip}
	reasonInvalidInput    = reason{"invalid-input", actionSkip}
	reasonInvalidIntent   = reason{"invalid-intent", actionSkip}
	reasonNumberMismatch  = reason{"number-mismatch", actionSkip}
	reasonNotOpen         = reason{"not-open", actionSkip}
	reasonDraft           = reason{"draft", actionSkip}
	reasonBaseNotMain     = reason{"base-not-main", actionSkip}
	reasonStaleHead       = reason{"stale-head", actionSkip}
	reasonManualReview    = reason{"label-manual-review", actionSkip}
	reasonCISkip          = reason{"label-ci-skip", actionSkip}
	reasonCIFailed        = reason{"label-ci-failed", actionSkip}
	reasonMissingAuthor   = reason{"missing-author", actionSkip}
	reasonBotAuthor       = reason{"bot-author", actionSkip}
	reasonAddStagePending = reason{"add-stage-pending", actionSkip}
)
