# 维护者流程

## 上架集市包

上架指把作者仓库加入集市清单。作者或维护者都可以提 PR，流程相同。

1. 确认仓库已有 GitHub Release，且附件含 `package.zip`；缺失时 PR Check 必然失败
2. 确认 PR 正文已满足模板要求
3. 从 `main` 拉分支 `add-<type>-<name>`（插件 `add-plugin-<name>`，其他类型同理）
4. 只改对应的 `plugins.txt` / `themes.txt` / `icons.txt` / `templates.txt` / `widgets.txt`，插入一行 `owner/repo`，保持 LF（不要把新行与旧行隔开：空行只允许出现在文件末尾且最多一行，同一 `owner/repo` 不得重复出现）；文件按 `owner/repo` 字典序排列、同一作者相邻，位置插错不会失败，无需强求精确；一个 PR 只加一个包，不要夹带其他改动
5. 提交信息 `Add owner/repo`，推送到自己的 fork 后开 PR 到 `siyuan-note/bazaar:main`，标题同为 `Add owner/repo`
6. PR 正文用 `.github/PULL_REQUEST_TEMPLATE.md` 的内容，末尾附 `仓库：https://github.com/owner/repo`；Windows 上把正文写入 UTF-8 无 BOM 临时文件后用 `--body-file`，勿提交临时文件
7. 人工审阅通过后合并；Stage 会重建索引，无需手改 `stage/*.json`

## 维护包列表顺序

五个 `*.txt` 按 `owner/repo` 字典序排列（大小写不敏感），使同一作者的包聚成相邻区块。行序不影响任何语义：PR Check 的 diff、Stage 的增量判断都按集合比较，`stage/*.json` 的顺序由 `updated` 决定。

- 本地重排：`go run ./actions/sort-lists`；只检查：`go run ./actions/sort-lists -check`
- 写回统一为 LF + 末尾单个换行，已是规范形式时不写文件（可反复运行）
- `.github/workflows/reorder-lists.yml` 在 push 到 `main` 后自动重排并提交，提交信息为 `Reorder package lists`
- 重排不会引起 Stage 运行：reorder-lists 用 `GITHUB_TOKEN` 推送，而 `GITHUB_TOKEN` 触发的 push 不产生新的 workflow run
- PR Check **不**校验顺序，作者插错位置不会失败；需要逐行核对时不要把它当成硬约束

## 工作流工具与 PR 检查

- `.github/workflows/build-tools.yml` 在 main 的 Go 源码、模板、依赖或构建配置变化时预编译常用命令。只有该工作流写入工具缓存，业务任务按受信任检出的内容精确匹配；未命中时只编译本任务需要的命令，不写回。缓存被清理后可在 main 手动运行 Build Bazaar tools 重新预热。新增编译输入目录时同步修改构建触发路径与 `.github/actions/bazaar-tools/action.yml` 的缓存键。
- PR 事件直接进入只读分析，只有定时和手动复检才启动 prepare 筛选 PR。发布任务只读取本次运行对应的报告，并在最后清理触发用的 Check 标签；没有报告、分析失败或 ci-skip 时也要清理。不要合并分析和发布的权限。

## 自动合并

`.github/workflows/automerge.yml` 会跳过人工，直接把「已上架作者新增自己的包 / 下架自己的包」两类 PR 写入 `main`。判定不采信任何贡献者可写的内容（评论、PR 正文），只依据：

1. PR Check 上传的 artifact `bazaar-merge.json`（只能由本仓库 workflow 产生）
2. 实时的 PR 状态：head SHA 必须与 artifact 一致、非 draft、无 `Check` / `ci-skip` / `ci-failed` / `manual-review`、base 为 `main`
3. 当前的 `origin/main`：重新解析列表、重新加载 `stage/*.json` 的 `package.name` 占用集

自动合并条件：

| 形态 | 额外条件 |
| --- | --- |
| 新增 1 个包 | 新行 owner == PR 提交者登录名，且该 owner 已在列表中；`package.name` 未被占用；没有「已入列表但索引尚未生成」的仓库 |
| 纯下架 N 个包 | 每个被删行的 owner == PR 提交者登录名；且都不是 `deprecated.json` 中已登记的包 |

批量下架时，Automerge 核对原始意图中的仓库所有者，再按当前列表筛选仍在架的目标。写入列表、生成提交和审计评论均使用筛选结果。全部目标都已下架时，按已生效处理并关闭 PR。推送被拒时，从原始意图和最新列表重新计算。

- **Stage 窗口**：列表里有 6 小时内加入、尚未入库的仓库时，暂缓新增，避免索引滞后放过同名包。仅豁免本轮已成功推送且已保留包名的同类型同仓库；每次对齐 main 后检查实际列表，合并判断同时使用索引和本轮保留的包名。未推送的候选、其他来源的新增和前一轮的新增都不享有豁免
- **已弃用包的下架**：`deprecated.json` 由维护者维护，自动合并不碰该文件；直接下架会留下指向不存在源包的过期条目，所以转人工处理

**永远不会自动合并**：首次上架的 owner、组织型 owner（提交者是成员，登录名 ≠ 组织名，如 `TCOTC/`）、更换维护者、`deprecated.json`、任何混改或带 Issue 的 PR。

合并方式：从 `origin/main` 重新解析列表、按字典序插入新仓库或删除仍在架的目标后写回（不复制 PR 的字节，写回前统一规范排序），推送成功后评论、关闭 PR。整批合并结束后只 `workflow_dispatch` 唤醒**一次** Stage（`mode=incremental`、`before_sha` 取本轮开跑时的 main）。感谢评论由 automerge 直接发出（`actions/automerge/thanks.md.tpl`）：用 `GITHUB_TOKEN` 关闭 PR 不会产生 `closed` 事件，而 `pr-thanks.yml` 的 `workflow_dispatch` 触发被仓库的 Actions 事件策略拒绝，dispatch 只会得到一个 `startup_failure`。

Stage 侧有一条自愈不变式：增量与定时 heal 都把「列表」与「stage/*.json」的差异补上——两个方向都管：列表有索引无就补入库，索引有列表无就重建去掉。Stage 的 concurrency 只保留一个 running 与一个 pending，更晚入队的运行会把 pending 顶掉；被顶掉那轮的新增不会出现在后续轮的 `before_sha` diff 里，靠这条不变式可以收敛。`stage.yml` 每小时还以 `mode=heal` 跑一次，索引与列表一致时约等于空转。

同一轮里还会比对「索引里的弃用字段」与 `deprecated.json`：把现有索引重走一遍写盘后处理，按同一格式序列化后与磁盘字节比较，不一致就只重建该类（不打仓库 API）。这条专门兜住「只改了 `deprecated.json` 的那轮 Stage 失败」——集合差异看不出来，否则错误的弃用信息会留到下一次有人改列表。

操作面：

- 全局刹车：仓库 Variables 的 `AUTOMERGE_ENABLED`，非 `true` 时直接退出（默认关闭，首次上线前需显式开启）
- 单个 PR 刹车：打 `manual-review` 或 `ci-skip`，或转为 draft
- 每轮最多合并 15 个 PR，同一作者最多 10 个；仅成功推送计数
- 自动合并的 PR 会被打上 `Auto-merge` 标签：不经过 GitHub 的 merge，这类 PR 最终是 closed 而非 merged，标签是唯一的筛选依据
- 合并内容可以在 PR 的审计评论里核对（判定原因、head SHA、写入的 commit SHA）
- 撤销：对自动合并提交 `git revert`，或提交相反方向的 PR（新增对应下架，下架对应重新上架）

审查请求：

- 有自动合并意图的 PR：PR Check 不请求审查者（`actions/check/reviewer.go` 的 `automergeWillHandle`，要求 `AUTOMERGE_ENABLED` 为真且意图文件的 head 与 PR 一致）。`main` 上的 Stage 构建成功且仍有潜在候选时，单独的任务通过 `workflow_dispatch` 唤醒 automerge，用仍有效的意图重新判定（无需重跑 PR Check）。不再同时监听 Stage 的 `workflow_run`；没有新推送就不再触发 Stage，每 30 分钟的定时任务仍兜底。此前转人工的 PR 若后来符合条件，也可重新参与判定；`manual-review` 标签仍会阻止自动合并
- Stage 和 Automerge 共用 `.github/actions/merge-candidates/action.yml` 预筛：只排除草稿和带 `ci-skip`、`ci-failed`、`manual-review` 的 PR；查询失败或满页时照常扫描。预筛不能授权合并，也不要求已有 `ci-passed` 标签。
- 包名冲突：本轮保留但尚未入库的包名等 Stage 更新后再判定。若当前列表与索引确认包名已被占用，Automerge 添加 `Check` 标签并暂停处理该 PR。定时 PR Check 优先复检带 `Check` 的 PR，包括已标记 `ci-passed` 的 PR，由检查结果更新评论和标签。
- 首次上架、代为上下架或下架已弃用包：automerge 请求 `BAZAAR_REVIEWERS` 并留一条注明原因的评论，同一 head 只提示一次。评论会如实反映通知结果：没请求到任何人（名单为空、只有作者本人、API 失败）时改说「需人工审查（未能通知到人）」而不是「已转给维护者」
- 其余 PR：仍由 PR Check 在检查通过后请求审查者
- 不触发 PR Check 的 PR（改 `actions/`、工作流、文档等）：由 `pr-review.yml` 请求审查者（见下）

## 非包列表 PR 的审查请求

`.github/workflows/pr-review.yml` 在 `pull_request_target` 的 `opened` / `ready_for_review` / `reopened` / `synchronize` 时运行 `actions/request-review`，给**不触发 PR Check** 的 PR 请求 `BAZAAR_REVIEWERS`。

判定依据是「PR 是否触及 PR Check 的 `paths`」：五个列表、`deprecated.json`、`stage/**`、`config/themes-theme-js-allowlist.txt` 任一命中就让路，因为这些 PR 的审查请求由 PR Check 统一决定——否则会给「会被自动合并的 add PR」也请求审查，与抑制设计冲突。路径分类集中在 `actions/util/prpaths.go`（`IsPRCheckOwnedPath`），PR Check 的 filescope 也复用它。

- 跳过：草稿、已关闭/合并、带 `ci-skip` 标签；作者与已请求者由 `util.RequestReviewers` 排除
- **只做初始分配**：PR 上只要已有待审者（`requested_reviewers` 非空），或 timeline 出现过 `review_request_removed`，就完全不动。维护者手动增删 reviewer 后，之后的 `synchronize` 不会把名单加回去。**是否有人提交过 review 不参与判断**：提交 review 会让该用户从 `requested_reviewers` 消失，若据此跳过，维护者给出 `CHANGES_REQUESTED` 后作者推修复提交就等不到复检请求
- 复用 `BAZAAR_REVIEWERS`（没有单独的名单）；`util.RequestReviewers` 会跳过 PR 作者与仍在等待的审查者
- 只能在 `pull_request_target` 下做：`pull_request` 对 fork PR 是只读令牌，无法请求审查者。因此本文件**不能**加 `workflow_dispatch`（含 `pull_request_target` 的工作流上 dispatch 会被 Actions 事件策略拒绝），回填旧 PR 只能手动请求或推一次提交
- 检出固定 `ref: main`：`pull_request_target` 下绝不执行 PR 自己的代码

意图产物只在 `retention-days`（7 天）内可取，这是「检查通过后仍会被自动合并」的上限，也是 `artifactMaxAge` 的取值来源。它与 Stage 窗口必须满足「产物保留期 ≥ 窗口期」：窗口内的 add 会被暂态跳过（不评论、不转人工），若产物先于窗口过期，PR 就会既不合并不再复检（常规复检跳过未带 `Check` 的 `ci-passed` PR）。作者推新提交或维护者打 `Check` 标签会重跑检查并续期。关闭 `AUTOMERGE_ENABLED` 时同理：此前已按「会合并」跳过审查请求的 PR，要么重新启用自动合并，要么人工打一次 `Check`。

意图只绑 PR head SHA，而包仓库的 Release 可以在 PR 不变的情况下更换。因此只要 PR 最近一次检查是失败的（带 `ci-failed`），即使保留期内仍有旧意图也拒绝合并，等新的通过结论——否则「通过一次、后来换了个不合规的 Release」会被旧意图放行。

## 自动指派 issue 维护者

`.github/workflows/assign-issue.yml` 在 issue `opened` / `reopened` 时运行 `actions/assign-issue`，从仓库 Variables 的 `BAZAAR_MAINTAINERS`（未设置时回退 `BAZAAR_REVIEWERS`）按名单 assign 维护者。

- 带 `stage-fail` 标签的 issue 不处理：那是 Stage 为单个包创建的 Issue，正文已 @ 包作者，再 assign 维护者只会制造重复通知
- 已有 assignee 的 issue 不处理，不覆盖人工指派
- 不跳过 issue 作者：维护者自己提的 issue 正是要 assign 给自己的；PR 那边「跳过作者」是因为自己审自己没意义，不适用于 issue
- 名单里混入非仓库协作者时，整批指派失败会退回逐个添加，只跳过无效用户名
- 单个 issue 最多 10 个 assignee（GitHub 限制），名单超出部分会被截断
- 回填已有 issue 用手动触发（`workflow_dispatch` + `issue` 输入）：`issues` 事件不会为旧 issue 重放

GitHub 的 Issue Statuses（预览）会自行维护 status：新 issue 是 `Backlog`，**指派真人时从「无 status / Backlog」提到 `Todo`**，关闭时按结束原因置 `Done` / `Not planned`。自动指派因此会让被指派的 issue 显示为 Todo；本 action 不写 status，这是 GitHub 侧的行为，不要当成 bug（也无需在代码里回避）。

限制：用 `GITHUB_TOKEN` 创建 issue 不会触发 `issues` 事件（GitHub 防递归规则）。其它工作流若要用 `GITHUB_TOKEN` 创建需要指派的 issue，须在创建后直接执行同一 action（设置 `ISSUE_NUMBER` 后 `go run ./actions/assign-issue`），或改用 PAT 创建。

## 弃用集市包

弃用用于仍上架、仍可安装和更新，但已不建议新用户选用的包。它不承担安全封禁或下架职责；需要移除分发时走下方「下架集市包」流程。

`deprecated.json` 由集市维护者集中维护。作者或社区成员可以提议，但维护者负责核实停止维护、替代关系等事实并做最终决定。弃用变更使用独立 PR，只能修改根目录的 `deprecated.json`，不得同时修改包列表、Stage 索引或其他文件。

- 根对象固定包含 `plugins` / `themes` / `icons` / `templates` / `widgets`
- 每项键使用对应 TXT 列表中精确的 `owner/repo`；键存在即表示弃用，空对象表示使用通用原因
- `reason` 可省略；存在时必须包含非空 `default`，其他键为 locale，内容应简洁、可验证
- `alternatives` 可省略；存在时填写仍上架的 `owner/repo`，可以跨类型（例如挂件指向插件），按推荐顺序排列，不得包含自身或重复项；同一 `owner/repo` 只能属于一个类型列表
- 不要在包清单中加入 `deprecated`、`deprecatedReason`、`alternatives` 或 `choices`，也不要手改 `stage/*.json`
- 跨类型替代包依靠 Stage 写出的 `choices`（类型 + 包名）生效：Stage 会同时输出 `alternatives`（仅同类型目标包名，供旧客户端按源包类型跳转，跨类型目标写进去只会查到「未找到集市包」）与 `choices`（全部目标，含类型）；`deprecated.json` 侧始终只写 `alternatives`
- 恢复普通状态时删除注册表条目（例如作者取消归档并恢复维护）；Stage 会先清空所有旧生成字段再重新覆盖

PR Check 只验证结构与引用关系；检查通过后仍须人工审阅弃用结论、原因及替代包。合并后 Stage 会在不访问包仓库 API 的情况下重建五类索引。

## 巡检已归档仓库

作者归档仓库后不会再发 Release，Stage 的「asset id 未变」快路径与 `deprecated.json` 变更路径都不会再打仓库 API，因此「仓库已归档」不会自动反映到集市里，需要偶尔人工巡检。

1. 在仓库根目录运行 `go run ./actions/audit-archived -out report.md`（需 GitHub 令牌；未设置 `GITHUB_TOKEN` / `PAT` 时回退到 `gh auth token`，已登录 `gh` 即可直接跑）
2. 查看报告「已归档但未登记弃用」表中的条目，逐个核实是否确已停止维护
3. 需要弃用时按上方「弃用集市包」流程提独立 PR，只改 `deprecated.json`；`reason` 写明作者已归档仓库并停止维护
4. 查看报告「已登记弃用但仓库未归档」表：归档可被作者取消，取消后作者可能已恢复维护，此时原弃用条目已陈旧，应按「弃用集市包」流程提独立 PR 删除该条目；表中「最后推送」时间可辅助判断是否已恢复维护
5. 报告中的「仓库不存在」按「下架集市包」流程处理；「清单条目 owner/repo 已过期」只是仓库改名，GitHub 会自动重定向，不影响 PR Check，必要时单独提 PR 修正列表行

注意：

- 归档状态可增可减，本工具只是**当下的一次快照**，不记录历史，也不能当作长期结论
- 归档时间只能取自 GraphQL 的 `Repository.archivedAt`；REST 的 `archived_at` 已被 GitHub 废弃，`go-github` v89 中已无该字段，故脚本必须走 GraphQL
- GraphQL 把「仓库不存在」与「无权查看（私有）」都返回为 `null`，令牌看不到的私有仓库会被误报为不存在
- 每个条目约消耗 1 个 GraphQL 配额点，按 80 个一批提交
- 该脚本不参与任何 CI 工作流，不会自动修改 `deprecated.json`；Windows 上不要用 `> report.md` 重定向，改用 `-out`，否则 PowerShell 会按控制台代码页重编码并损毁中文

## 下架集市包

维护者主动下架集市包时，**先开 issue，再直接提交到 `main`**。不要开 PR。作者自己提的下架 PR 不走本流程。

### 1. 开 issue

在 [siyuan-note/bazaar](https://github.com/siyuan-note/bazaar/issues) 创建 issue。

- 标题：插件用 `Delist owner/repo`；其他类型用 `Delist <type> owner/repo`（`theme` / `icon` / `template` / `widget`）
- 正文用中英双语，说明原因，附证据（截图、链滴帖、插件仓 issue、404 等）
- `cc @作者用户名`
- Windows 上不要用 bash heredoc；把正文写入临时文件，用 `gh issue create --body-file`，创建后删除临时文件，勿提交

正文模板：

```markdown
### 下架插件 / Delist Package

**插件 / Package**: [`owner/repo`](https://github.com/owner/repo)

**下架原因 / Reason**:

中文原因，因此从社区集市下架。

English reason, so it will be delisted from the community bazaar.

cc @author
```

非插件时把「插件 / Package」改成对应类型（主题 / Theme 等）。

参考：[样式冲突 #2106](https://github.com/siyuan-note/bazaar/issues/2106)、[破坏界面 #1983](https://github.com/siyuan-note/bazaar/issues/1983)、[仓库 404 #1992](https://github.com/siyuan-note/bazaar/issues/1992)

### 2. 改列表并提交到 main

确认 issue 已创建并记下编号，再改对应列表：`plugins.txt` / `themes.txt` / `icons.txt` / `templates.txt` / `widgets.txt`。只删目标 `owner/repo` 那一行，保持 LF，不要夹带新增或其他下架。

若目标包已在 `deprecated.json` 中，同一维护动作还需删除对应弃用条目，避免留下过期注册表数据；除此之外不要夹带其他变更。

提交信息（第一行用 `because` 写清英文原因，不要只写 `Delist owner/repo`）：

```
Delist owner/repo, because <英文原因>

close https://github.com/siyuan-note/bazaar/issues/<编号>
```

推送到 `origin/main`。Stage 随后会更新索引，issue 会因 `close` 自动关闭。
