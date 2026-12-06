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

import "strings"

// NormalizeNewlines 把 CRLF 折叠为 LF。
//
// `.gitattributes` 已让 `*.tpl` 一律按 LF 检出，正常情况下拿到就是 LF。这里留一层折叠，
// 是因为 `//go:embed` 读的是「工作区」原始字节：贡献者用会写 CRLF 的编辑器改过模板、
// 或本地 core.autocrlf 重新检出之前，工作区仍可能是 CRLF。评论正文会直接贴到 GitHub，
// 多出的 \r 会让同一份模板在本地与 CI 产出不同文本，因此解析前统一折叠。
func NormalizeNewlines(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}
