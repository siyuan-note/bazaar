{{ .Marker }}
{{ if .Notified -}}
### 已转人工审查 / Sent for manual review

本 PR 通过了检查，但当前不满足自动合并条件，已转给维护者审阅。

This PR passed the checks but doesn't meet the automerge conditions right now, so it has been sent to maintainers for review.
{{ else -}}
### 需人工审查（未能通知到人）/ Manual review needed (nobody notified)

本 PR 通过了检查，但当前不满足自动合并条件，需要维护者处理。本次未能自动请求到任何审查者（名单为空，或请求失败），请维护者手动接手。

This PR passed the checks but doesn't meet the automerge conditions right now and needs a maintainer. Requesting reviewers didn't reach anyone (the list is empty or the request failed), so a maintainer has to pick this up manually.
{{ end -}}
- 原因 / Reason: `{{ .Reason }}`
- 规则版本 / Rules: `{{ .RuleTag }}`
