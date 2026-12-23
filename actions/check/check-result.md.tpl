<!-- bazaar-check-result -->
{{- if .MetaJSON }}
<!-- bazaar-check-meta
{{ .MetaJSON }}
-->

{{- end }}
## 拉取请求自动化检查 / Pull Request Automated Check

{{- if .ParseError }}

### 包列表解析错误 / Package list parse error
{{- range .ParseError }}

#### `{{ .File }}` — {{ .Source.Title }}

{{ .Issue.MessageZh }}

{{ .Issue.MessageEn }}

{{ .Source.Hint }}
{{ end }}

---
{{- end }}

{{- if .FlowError }}

### 流程规则未通过 / Flow rule failed

{{ .FlowError }}
---
{{- end }}

{{- if .Deprecation }}

### 弃用注册表 / Deprecation Registry
{{- if .Deprecation.Changes }}

{{ range .Deprecation.Changes }}- [`{{ .OwnerRepo }}`](https://github.com/{{ .OwnerRepo }})（{{ .PackageType.Plural }}）：{{ .ActionLabel }}
{{ end }}
{{- end }}

  {{- if .Deprecation.Issues }}

检测到以下问题，请修正 `deprecated.json` 后推送新提交：

We found the following issues. Please fix `deprecated.json` and push a new commit:

    {{- $issues := .Deprecation.Issues }}
    {{- range $j, $issue := $issues }}

[{{ issueIndex $j (len $issues) }}]

{{ $issue.MessageZh }}

{{ $issue.MessageEn }}

---
    {{- end }}
  {{- else }}

自动校验通过。弃用状态、原因和替代包仍需由集市维护者审阅确认。

Automated validation passed. Bazaar maintainers still need to review and confirm the deprecation status, reason, and alternatives.

---
  {{- end }}
{{- end }}

{{- define "repoCheck" }}
#### [{{ .RepoInfo.Path }}]({{ .RepoInfo.Home }}){{ if .MaintainerChanged }} (更换维护者 / Change Maintainer){{ end }}

  {{- if .MaintainerChanged }}

检测到更换维护者。请阅读流程说明，并在本 PR 中 `@` 原维护者请求确认后才会合并：

[更换维护者]({{ bazaarDocURL "README.zh-CN.md" "更换维护者" }})

This PR changes the package maintainer. Please read the process guide and `@` the original maintainer in this PR for confirmation before merge:

[Changing maintainers]({{ bazaarDocURL "README.md" "changing-maintainers" }})

  {{- end }}

  {{- if .Release.URL }}

最新 Release / Latest Release: [{{ .Release.Tag }}]({{ .Release.URL }})
  {{- end }}

  {{- if .Issues }}

检测到以下问题，请在修复之后重新打包 `package.zip` 发布新的 Release，并将 Release 标记为 Latest。

We found the following issues. Please fix them, rebuild `package.zip`, publish a new Release, and mark that Release as Latest.

如果对检查结果有疑问或需要协助，请在本 PR 中留言说明，并在同一条评论中手动提及相关的集市维护者。

If you have questions about the check result or need help, please explain the situation in a comment on this PR and mention the relevant bazaar maintainer directly in that same comment.

---
  {{- end }}

  {{- $issues := .Issues }}
  {{- range $j, $issue := $issues }}

[{{ issueIndex $j (len $issues) }}]

{{ $issue.MessageZh }}

{{ $issue.MessageEn }}

---
  {{- end }}

  {{- if not .Issues }}

检查通过。

Check passed.
  {{- if .Release.URL }}

<sub>[在思源中试用本次 Release]({{ installPageURL .RepoInfo.Path .Release.Tag "zh-CN" }}) / [Try this Release in SiYuan]({{ installPageURL .RepoInfo.Path .Release.Tag "en" }})</sub>
  {{- end }}

---
  {{- end }}
{{- end }}

{{- /* 流程失败时不展示下架列表；通过时下架放在新增前面便于审阅 */ -}}
{{- if not .FlowError }}
{{- if .PluginsDeleted }}

### 下架插件仓库 / Delist Plugin Repo
  {{- range .PluginsDeleted }}
- [{{ . }}](https://github.com/{{ . }})
  {{- end }}
{{- end }}
{{- if .ThemesDeleted }}

### 下架主题仓库 / Delist Theme Repo
  {{- range .ThemesDeleted }}
- [{{ . }}](https://github.com/{{ . }})
  {{- end }}
{{- end }}
{{- if .IconsDeleted }}

### 下架图标仓库 / Delist Icon Repo
  {{- range .IconsDeleted }}
- [{{ . }}](https://github.com/{{ . }})
  {{- end }}
{{- end }}
{{- if .TemplatesDeleted }}

### 下架模板仓库 / Delist Template Repo
  {{- range .TemplatesDeleted }}
- [{{ . }}](https://github.com/{{ . }})
  {{- end }}
{{- end }}
{{- if .WidgetsDeleted }}

### 下架挂件仓库 / Delist Widget Repo
  {{- range .WidgetsDeleted }}
- [{{ . }}](https://github.com/{{ . }})
  {{- end }}
{{- end }}
{{- end }}

{{- if .Plugins }}

### 新增插件仓库 / Add Plugin Repo

  {{- range .Plugins }}
{{ template "repoCheck" . }}
  {{- end }}
{{- end }}

{{- if .Themes }}

### 新增主题仓库 / Add Theme Repo

  {{- range .Themes }}
{{ template "repoCheck" . }}
  {{- end }}
{{- end }}

{{- if .Icons }}

### 新增图标仓库 / Add Icon Repo

  {{- range .Icons }}
{{ template "repoCheck" . }}
  {{- end }}
{{- end }}

{{- if .Templates }}

### 新增模板仓库 / Add Template Repo

  {{- range .Templates }}
{{ template "repoCheck" . }}
  {{- end }}
{{- end }}

{{- if .Widgets }}

### 新增挂件仓库 / Add Widget Repo

  {{- range .Widgets }}
{{ template "repoCheck" . }}
  {{- end }}
{{- end }}

{{- if and (not .ParseError) (not .FlowError) (not .Deprecation) (not .Plugins) (not .Themes) (not .Icons) (not .Templates) (not .Widgets) (not .PluginsDeleted) (not .ThemesDeleted) (not .IconsDeleted) (not .TemplatesDeleted) (not .WidgetsDeleted) }}

集市包列表或弃用注册表无实际变更（或变更已在 main 中），请检查你的提交。

There's no actual change to the bazaar package list or deprecation registry (or the change is already on main). Please double-check your commit.
{{- end }}
