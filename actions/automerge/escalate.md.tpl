{{ .Marker }}
{{ if .Notified -}}
### 已转人工审查 / Sent for manual review

本 PR 通过了检查，但当前不满足自动合并条件，已转给维护者审阅。

This PR passed the checks but doesn't meet the automerge conditions right now, so it has been sent to maintainers for review.
{{- else -}}
### 需人工审查（未能通知到人）/ Manual review needed (nobody notified)

本 PR 通过了检查，但当前不满足自动合并条件，且未能自动请求到任何审查者。请在本 PR 中留言请求人工审查，并在同一条评论中手动提及相关的集市维护者。

This PR passed the checks but doesn't meet the automerge conditions right now, and the review request didn't reach anyone. Please request a manual review in a comment on this PR and mention the relevant bazaar maintainer directly in that same comment.
{{- end }}

原因：{{ .ReasonZH }}

Reason: {{ .ReasonEN }}
