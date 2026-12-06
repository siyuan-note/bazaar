{{ if eq .Reason "pass" -}}
本轮 Stage 已成功重新索引该包，问题已修复，因此关闭本 Issue。

This package was successfully re-indexed in this Stage run, so this issue is being closed as fixed.
{{ else if eq .Reason "skip" -}}
本轮 Stage 已能正常获取该包的 Latest Release，且入库内容未变化（package hash 未变），视为已恢复，因此关闭本 Issue。

This Stage run could fetch the package's Latest Release successfully, and the staged content is unchanged (package hash unchanged), so this issue is being closed as recovered.
{{ else if eq .Reason "duplicate" -}}
关闭重复的 stage-fail Issue；请以同仓库的主 Issue 为准。

Closing a duplicate stage-fail issue; please follow the primary issue for this repository.
{{ else if eq .Reason "delisted" -}}
该仓库已不在集市包列表中（已下架或更换维护者），因此关闭本 Issue。

This repository is no longer in the bazaar package lists (delisted or maintainer changed), so this issue is being closed.
{{ end -}}
{{ if .ReleaseURL }}
检查的 Release / Checked release: [{{ .ReleaseTag }}]({{ .ReleaseURL }})
{{ end -}}
{{ if .WorkflowRunURL }}
工作流日志 / Workflow log: {{ .WorkflowRunURL }}
{{ end -}}
