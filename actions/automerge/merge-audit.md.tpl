{{ .Marker }}
{{ if .DryRun -}}
### 自动合并预演 / Automerge dry run

{{ else -}}
### 已自动合并 / Merged automatically

{{ end -}}
- 判定 / Decision: `{{ .Verdict }}`
- 规则版本 / Rules: `{{ .RuleTag }}`
- PR head: `{{ .HeadSHA }}`
{{ if .CommitSHA -}}
- 合并提交 / Commit: `{{ .CommitSHA }}`
{{ end }}
{{ range .Entries -}}
- `{{ .Type }}`: `{{ .Repo }}`
{{ end }}
{{ if .DryRun -}}
本 PR 满足自动合并条件，但当前为预演模式，未写入 `main`。

This PR meets the automerge conditions, but this run was a dry run — nothing was written to `main`.
{{ else -}}
本 PR 属于「已上架作者新增自己的包 / 下架自己的包」，检查通过后由工作流直接写入 `main`，未经过人工审阅。索引随后会自动重建；如需撤销，请提一个下架 PR 或由维护者 revert 该提交。

This PR adds or delists packages owned by an already-listed author. It was written to `main` by a workflow after checks passed, without manual review. The index rebuilds automatically; to undo, open a delisting PR or ask a maintainer to revert the commit.
{{ end -}}
