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
// `//go:embed` 取的是工作区文件的原始字节：仓库开了 core.autocrlf，Windows 上检出的
// .tpl 带 CRLF，而 CI 里是 LF。评论正文若直接来自模板，同一份代码在本地与 CI 会产出
// 不同的换行；解析模板前先归一化，输出就与平台无关。
func NormalizeNewlines(s string) string {
	return strings.ReplaceAll(s, "\r\n", "\n")
}
