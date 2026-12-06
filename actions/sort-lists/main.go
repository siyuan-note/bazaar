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

// 把五个包列表文件按 `owner/repo` 字典序重排，使同一作者的条目聚成相邻区块。
//
// 目的：新增包不再一律追加到文件末尾，而是落到该作者自己的区块内，不同作者的 PR
// 不再因为抢同一个末尾位置而必然冲突。行序不影响任何语义：PR Check 的 diff、
// Stage 的增量判断（reposSetEqual / reposAdded）都按集合比较，stage/*.json 的顺序
// 由 Updated 决定，与 TXT 行序无关。
//
// 用法：
//
//	go run ./actions/sort-lists            # 就地重排五个文件
//	go run ./actions/sort-lists -check     # 只检查，有需重排的文件时退出码 1
//	go run ./actions/sort-lists -root DIR  # 指定仓库根目录
//
// 写回统一为 LF + 末尾单个换行；已是规范形式时不写文件，因此可在工作流里反复运行。

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/88250/gulu"
	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

var logger = gulu.Log.NewLogger(os.Stdout)

func main() {
	root := flag.String("root", ".", "bazaar repository root")
	check := flag.Bool("check", false, "only report lists that need reordering; exit 1 when any does")
	flag.Parse()

	var needs, changed int
	for _, packageType := range rules.AllPackageTypes() {
		path := filepath.Join(*root, packageType.ReposListFile())
		if *check {
			ok, err := util.RepoListNeedsSort(path)
			if err != nil {
				logger.Fatalf("check [%s] failed: %s", path, err)
			}
			if ok {
				needs++
				logger.Errorf("[%s] is not in canonical order (owner/repo ascending, LF, single trailing newline)", path)
			}
			continue
		}
		ok, err := util.SortRepoListFile(path)
		if err != nil {
			logger.Fatalf("sort [%s] failed: %s", path, err)
		}
		if ok {
			changed++
			logger.Infof("reordered [%s]", path)
		}
	}

	if *check {
		if needs > 0 {
			fmt.Fprintf(os.Stderr, "%d list file(s) need reordering; run `go run ./actions/sort-lists` and commit the result.\n", needs)
			os.Exit(1)
		}
		logger.Infof("all package list files are in canonical order")
		return
	}
	if changed == 0 {
		logger.Infof("all package list files are already in canonical order")
		return
	}
	logger.Infof("reordered %d list file(s)", changed)
}
