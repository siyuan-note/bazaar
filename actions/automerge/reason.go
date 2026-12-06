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

// reasonClass 决定某个判决原因在日志之外的副作用。
//
// 把分类与原因绑在同一个值上，是为了避免「新增一个原因，却忘了更新另一个 switch」这种
// 静默错误：以前 escalates 的判定在 reviewer.go 里是独立的 switch 与独立的测试枚举，
// 新增原因不登记也不会失败，行为会无声地变成「不转人工」。
type reasonClass uint8

const (
	// classAccept 表示允许合并。
	classAccept reasonClass = iota
	// classTransient 表示等下一轮即可：草稿、head 已变、维护者已接手等，不需要任何动作。
	classTransient
	// classEscalate 表示内容本身需要人看：API 无法判断，必须交回人工。
	classEscalate
	// classRecoverable 表示可能是上一轮的收尾中断（内容已在 main）：先尝试补关闭，
	// 不成立时再转人工。
	classRecoverable
)

// reason 是准入判决的稳定原因码，code 会写进日志与 PR 审计评论。
type reason struct {
	code  string
	class reasonClass
}

func newReason(code string, class reasonClass) reason {
	return reason{code: code, class: class}
}

// String 让 %s / %q 直接给出稳定原因码，日志与评论无需再取字段。
func (r reason) String() string {
	return r.code
}

// accepts 报告是否允许合并。
func (r reason) accepts() bool {
	return r.class == classAccept
}

// escalates 报告本轮放弃时是否要交回人工（请求审查者并留言）。
func (r reason) escalates() bool {
	return r.class == classEscalate || r.class == classRecoverable
}

// recoverable 报告是否应先检查「意图是否已体现在 main 上」。
func (r reason) recoverable() bool {
	return r.class == classRecoverable
}

// 准入判决的全部原因码。新增一条时必须在此选定分类，否则不会编译。
var (
	reasonAdd              = newReason("add", classAccept)
	reasonDelist           = newReason("delist", classAccept)
	reasonInvalidInput     = newReason("invalid-input", classTransient)
	reasonInvalidIntent    = newReason("invalid-intent", classTransient)
	reasonNumberMismatch   = newReason("number-mismatch", classTransient)
	reasonNotOpen          = newReason("not-open", classTransient)
	reasonDraft            = newReason("draft", classTransient)
	reasonBaseNotMain      = newReason("base-not-main", classTransient)
	reasonStaleHead        = newReason("stale-head", classTransient)
	reasonManualReview     = newReason("label-manual-review", classTransient)
	reasonCISkip           = newReason("label-ci-skip", classTransient)
	reasonCIFailed         = newReason("label-ci-failed", classTransient)
	reasonMissingAuthor    = newReason("missing-author", classTransient)
	reasonBotAuthor        = newReason("bot-author", classTransient)
	reasonAddOwnerMismatch = newReason("add-owner-mismatch", classEscalate)
	reasonAddOwnerUnlisted = newReason("add-owner-not-listed", classEscalate)
	reasonAddRepoExists    = newReason("add-repo-exists", classRecoverable)
	reasonAddNameOccupied  = newReason("add-name-occupied", classEscalate)
	reasonDelistOwnership  = newReason("delist-owner-mismatch", classEscalate)
	reasonDelistMissing    = newReason("delist-repo-missing", classRecoverable)
	reasonDelistDeprecated = newReason("delist-deprecated", classEscalate)
	reasonAddStagePending  = newReason("add-stage-pending", classTransient)
	reasonUnknownKind      = newReason("unknown-kind", classTransient)
	// reasonAlreadyApplied 不是判决结果，而是「上轮推送成功、收尾前中断」的补关闭标记，
	// 因此不需要再转人工。
	reasonAlreadyApplied = newReason("already-applied", classTransient)
)

// allReasons 供测试遍历；新增原因时同步加入。
var allReasons = []reason{
	reasonAdd, reasonDelist,
	reasonInvalidInput, reasonInvalidIntent, reasonNumberMismatch, reasonNotOpen, reasonDraft,
	reasonBaseNotMain, reasonStaleHead, reasonManualReview, reasonCISkip, reasonMissingAuthor,
	reasonBotAuthor, reasonAddOwnerMismatch, reasonAddOwnerUnlisted, reasonAddRepoExists,
	reasonAddNameOccupied, reasonDelistOwnership, reasonDelistMissing, reasonDelistDeprecated,
	reasonAddStagePending, reasonUnknownKind, reasonAlreadyApplied, reasonCIFailed,
}
