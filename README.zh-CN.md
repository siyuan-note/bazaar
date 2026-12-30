# 思源社区集市 <a title="Hits" target="_blank" href="https://github.com/siyuan-note/bazaar"><img src="https://hits.b3log.org/siyuan-note/bazaar.svg"></a>

[English](./README.md) | **简体中文**

## 集市包开发示例

- [思源插件示例](https://github.com/siyuan-note/plugin-sample)，由思源官方维护，插件相关规范请参阅该仓库的 README。
- [思源插件示例（Vite & Svelte）](https://github.com/siyuan-note/plugin-sample-vite-svelte)，由社区维护
- [思源插件示例（Vite & Vue3）](https://github.com/siyuan-note/plugin-sample-vite-vue)，由社区维护
- [思源主题示例](https://github.com/siyuan-note/theme-sample)
- [思源图标示例](https://github.com/siyuan-note/icon-sample)
- [思源模板示例](https://github.com/siyuan-note/template-sample)
- [思源挂件示例](https://github.com/siyuan-note/widget-sample)

## 提交集市包

若你已开发好插件、主题、图标、模板、挂件，并希望将其加入思源社区集市，请按以下步骤提交集市包：

**授权要求**：提交者须是该集市包作者，或已获得作者授权——同意思源社区集市收录该包、展示其清单与说明文档，并缓存和分发 `package.zip`；该包使用的许可证须允许再分发。

1. **Fork 本仓库**

   在 GitHub 上 Fork 本仓库 [siyuan-note/bazaar](https://github.com/siyuan-note/bazaar)。如果已经 Fork 过了，需要先同步最新代码。

2. **修改集市包列表 TXT 文件**

   根目录下按类型有五个包列表文件：`plugins.txt`、`themes.txt`、`icons.txt`、`templates.txt`、`widgets.txt`。
   在**对应类型**的文件中新增一行，格式为：`owner/repo`（owner 是指 GitHub 用户名或组织名，repo 是指集市包仓库名）。

   - 每行一个 `owner/repo`，不要有多余逗号或空行，同一 `owner/repo` 不要重复出现。
   - 示例：`siyuan-note/plugin-sample`。
   - 请按 `owner/repo` 的字母顺序插入新行，尽量把同一作者的包放在一起。行的位置不影响检查结果。
   - 每个 PR 只做一类变更：上架一个新包、更换一个包的维护者，或下架一个或多个包。更换维护者时，在原列表中替换 `owner/repo`，保持 GitHub 仓库名不变。

3. **提交 PR**

   提交更改并创建 Pull Request 到本仓库的 `main` 分支。PR 正文请按仓库的 Pull Request 模板逐项确认。

4. **等待检查与合并**

   PR Check 会自动检查最新的 Release、必要文件和包清单等是否符合集市规范。

   如果集市中已有你名下的包，上架或下架自己的包通常可以自动合并。首次上架、更换维护者或代他人提交等情况需要人工审核。

   检查通过后，自动合并可能需要一些时间。请留意 PR 中的后续提示。

   如果检查未通过，请根据 PR 中的最新提示修改，无需新建 PR。向原 PR 推送修改后，系统会自动重新检查。如果只更新了包仓库的 Release 或 `package.zip`，请等待定时复检。

5. **成功上架**

   PR 合并后，集市通常会在几分钟内更新。若仍看不到新包，请重启思源笔记以刷新集市列表。

## 更新集市包

更新时，请先递增清单中的版本号（`version`），再到包仓库发布新版本并附上更新后的 `package.zip`。无需再向集市提交 PR。

集市会定期同步新版本。你可以在 [Stage 工作流页面](https://github.com/siyuan-note/bazaar/actions/workflows/stage.yml) 查看更新进度。

如果新版本迟迟未显示，请在 [Stage 检查失败 Issue](https://github.com/siyuan-note/bazaar/issues?q=is%3Aissue+is%3Aopen+label%3Astage-fail) 中查找你的仓库，或查看最近一次 Stage 运行的日志。

## 弃用集市包

如果包已停止维护，或已有持续维护的替代品，可以申请弃用。弃用后，集市不再向新用户推荐该包，但用户仍可安装、启用和更新它。

集市维护者负责维护集中的 [`deprecated.json`](./deprecated.json) 注册表，并对每项弃用做最终决定。包作者和社区成员可以通过独立 PR 提议变更，但包不得在 `plugin.json`、`theme.json` 或其他包清单中自行声明弃用元数据。

弃用 PR 只能修改 `deprecated.json`。在对应类型下，以列表中的 `owner/repo` 为键添加条目。例如：

```json
{
  "plugins": {
    "owner/old-plugin": {
      "reason": {
        "default": "This package is no longer maintained",
        "zh-CN": "该包已停止维护"
      },
      "alternatives": ["owner/new-plugin"]
    }
  },
  "themes": {},
  "icons": {},
  "templates": {},
  "widgets": {}
}
```

- 使用 `{}` 显示通用提示。如需说明弃用原因，请填写 `reason`，其中必须包含 `default`，也可提供其他语言的说明。
- 可在 `alternatives` 中按推荐顺序填写替代包的 `owner/repo`，允许跨类型推荐，例如用插件替代挂件。
- 原包和替代包都须保持上架，每个替代包只能出现在一个类型列表中。若替代包也已弃用，请确认它仍值得推荐。

要取消弃用，请从 `deprecated.json` 中删除对应条目。集市会自动更新，无需手动修改 `stage/*.json`。

## 更换维护者

若原作者无力继续维护，可由新维护者接手已上架的集市包。更换维护者需要单独提交 PR（一次只更换一个包），并经过原维护者确认后才会合并。

### 提交流程

1. **准备新仓库**

   新维护者应拥有可发布 Release 的 GitHub 仓库（常见做法是 Fork 原仓库，或原作者将仓库转移给新维护者）。仓库中需包含符合规范的集市包，并已发布带 `package.zip` 的 Latest Release。

2. **修改集市包列表 TXT 文件**

   在对应类型的列表中，将原来的 `owner/repo` 替换为新仓库的 `owner/repo`。

   - 示例：将 `alice/foo-plugin` 改为 `bob/foo-plugin`。
   - 清单中的 `name` 应与原先已上架的包名保持一致，以便用户侧仍识别为同一集市包；`url` 须改为新仓库地址。
   - 更换维护者视同包更新：清单 `version` 必须高于原先已上架版本，并发布带新 `package.zip` 的 Latest Release。

3. **提交 PR 并请求原维护者确认**

   向本仓库的 `main` 分支提交 PR。在 PR 中 `@` 原维护者，说明接手原因和后续维护计划，请原维护者回复确认。

4. **等待检查与合并**

   PR Check 会对新仓库按上架规范检查。原维护者确认、检查通过后，维护者才会合并 PR。合并后集市索引会更新为新的 `owner/repo`。

### 关于下载量等统计数据

集市包的统计数据目前按 `owner/repo` 区分。更换维护者后，**默认不继承**旧仓库的统计数据（如下载量）。

如需迁移统计数据：

1. 新维护者在 PR 中提出迁移请求，或在本仓库新建 [Issue](https://github.com/siyuan-note/bazaar/issues)。
2. 原作者回复确认同意迁移。
3. 思源维护者确认后迁移统计数据。

## 为什么仓库叫 bazaar？

仓库名灵感来自《[The Cathedral and the Bazaar](https://en.wikipedia.org/wiki/The_Cathedral_and_the_Bazaar)》一书。初衷并非标新立异，而是延续开源软件的传统。

## 其他疑问

需要集市维护者协助时，请在同一条留言中说明情况，并手动提及相关的维护者。如果已有相关 Issue 或 PR，请在原帖回复；否则请提交新的 [Issue](https://github.com/siyuan-note/bazaar/issues)。
