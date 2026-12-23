{{ .Marker }}
{{ if .AlreadyApplied -}}
### 已存在于 main，已关闭 / Already applied, PR closed

{{ else if .DryRun -}}
### 自动合并预演 / Automerge dry run

{{ else -}}
### 已自动合并 / Merged automatically

{{ end -}}
- 判定 / Decision: `{{ .Verdict }}`
- PR head: `{{ .HeadSHA }}`
{{ if .CommitSHA -}}
- 合并提交 / Commit: `{{ .CommitSHA }}`
{{ end }}
{{ range .Entries -}}
- `{{ .Type }}`: `{{ .Repo }}`
{{ end }}
{{ if .AlreadyApplied -}}
这些改动已经体现在 `main` 上（此前一轮推送成功，但收尾时中断），因此本次只关闭 PR，未产生新提交。

These changes are already on `main` (an earlier run pushed them but was interrupted before closing the PR), so this run only closed the PR and created no new commit.
{{ else if .DryRun -}}
本 PR 满足自动合并条件，但当前为预演模式，未写入 `main`。

This PR meets the automerge conditions, but this run was a dry run — nothing was written to `main`.
{{ else -}}
本 PR 属于「已上架作者新增自己的包 / 下架自己的包」，检查通过后由工作流直接写入 `main`，未经过人工审阅。索引随后会自动重建。若需要维护者撤销此提交，请在本 PR 中留言说明原因，并在同一条评论中手动提及相关的集市维护者。也可以提交相反方向的 PR（新增对应下架，下架对应重新上架）。

This PR adds or delists packages owned by an already-listed author. It was written to `main` by a workflow after checks passed, without manual review. The index rebuilds automatically. To request a revert, explain why in a comment on this PR and mention the relevant bazaar maintainer directly in that same comment. You can also open a PR in the opposite direction (delist an addition, re-list a delisting).
{{ end -}}
