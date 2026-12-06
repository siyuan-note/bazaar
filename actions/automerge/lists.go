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
	"strings"

	"github.com/siyuan-note/bazaar/actions/util"
	"github.com/siyuan-note/bazaar/rules"
)

// listSnapshot 是 origin/main 上五个包列表的只读视图。
// 判定（decide）与 Stage 窗口检查（staging）都读它，因此单独成文件。
type listSnapshot struct {
	repos  map[rules.PackageType][]string
	owners map[string]struct{} // 小写 owner
}

// loadListSnapshot 从工作区（已对齐到 origin/main）读取五个列表。
func loadListSnapshot(root string) (*listSnapshot, error) {
	repos, err := util.LoadReposByPackageType(root)
	if err != nil {
		return nil, err
	}
	owners := make(map[string]struct{})
	for _, list := range repos {
		for _, repo := range list {
			if owner := util.OwnerOf(repo); owner != "" {
				owners[strings.ToLower(owner)] = struct{}{}
			}
		}
	}
	return &listSnapshot{repos: repos, owners: owners}, nil
}

func (s *listSnapshot) hasRepo(typ rules.PackageType, repoPath string) bool {
	return util.HasRepoPath(s.repos[typ], repoPath)
}

func (s *listSnapshot) hasOwner(owner string) bool {
	_, ok := s.owners[strings.ToLower(owner)]
	return ok
}
