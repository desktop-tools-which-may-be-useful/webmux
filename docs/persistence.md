# 配置与持久化清单

本页记录当前实现，不把 OpenSpec 的目标行为当成已实现功能。后续变更必须同步运行时描述符、清单和源码引用。

## 当前服务端存储

以下路径除 `config.toml` 外均相对于 `state_dir`；`none` 表示没有对应跨进程锁。TOML 位置由 `-config` 或默认配置目录决定。运行时目录中的 socket 不是持久化 JSON，不能用备份记录替代活进程身份验证。

<!-- persistence-inventory:start -->

| ID                  | 路径                     | 锁                            | 所有者                       | 损坏或冲突            | 网页可改 |
| ------------------- | ------------------------ | ----------------------------- | ---------------------------- | --------------------- | -------- |
| bootstrap           | config.toml              | none                          | internal/config + cmd/webmux | 配置错误阻止启动      | 否       |
| auth                | auth.json                | auth.json.lock                | internal/auth                | fail_closed           | 是       |
| launch              | launch-configs.json      | launch-configs.json.lock      | internal/launch              | unavailable           | 是       |
| repositories        | repositories.json        | repositories.json.lock        | internal/workspace           | unavailable           | 是       |
| projects            | projects.json            | projects.json.lock            | internal/workspace           | unavailable           | 是       |
| project-clones      | project-clones.json      | project-clones.json.lock      | internal/workspace           | unavailable           | 是       |
| git-operations      | git-operations.json      | git-operations.json.lock      | internal/workspace           | unavailable           | 是       |
| git-task-baselines  | git-task-baselines.json  | git-task-baselines.json.lock  | internal/workspace           | unavailable           | 是       |
| git-workbench-state | git-workbench-state.json | git-workbench-state.json.lock | internal/workspace           | unavailable           | 是       |
| tunnel              | tunnel-settings.json     | tunnel-settings.json.lock     | internal/tunnelsettings      | fail_closed           | 是       |
| tailscale-settings  | tailscale-settings.json  | tailscale-settings.json.lock  | internal/tailscalesettings   | fail_closed           | 是       |
| voice-settings      | voice-settings.json      | voice-settings.json.lock      | internal/voicesettings       | fail_closed           | 是       |
| p2p-settings        | p2p-settings.json        | p2p-settings.json.lock        | internal/p2psettings         | fail_closed           | 是       |
| relay               | relay-settings.json      | relay-settings.json.lock      | internal/relaysetting        | fail_closed           | 是       |
| relay-machine       | relay-machine.json       | relay-machine.json.lock       | internal/relaysetting        | pairing_unavailable   | 否       |
| tailscale-ownership | tailscale-ownership.json | tailscale-ownership.json.lock | cmd/webmux                   | block_start           | 否       |
| push                | push.json                | push.json.lock                | internal/push                | unavailable           | 是       |
| runtime             | run/server.json          | run/server.json.lock          | internal/runtime             | local_api_unavailable | 否       |
| settings            | settings.json            | settings.json.lock            | internal/settings            | unavailable           | 是       |
| hybrid              | hybrid-sessions.json     | hybrid-sessions.json.lock     | internal/hybrid              | unavailable           | 是       |
| agent-options       | agent-options.json       | agent-options.json.lock       | internal/hybrid              | unavailable           | 是       |

<!-- persistence-inventory:end -->

这份表的机器来源是 `internal/archtest/persistence_inventory.json`；`make persistence-check` 精确比较表格各单元格（允许 Markdown 对齐空格变化），拒绝遗漏、重复或过时条目。

项目克隆操作使用独立账本；提供幂等克隆提交、状态查询及登记失败后的恢复接口。
重启把未完成克隆标为 interrupted，把已发布但未登记的操作标为 registration_failed；保留目录，不自动重试或清理。

### 功能选择与数据保留

这份清单列出二进制支持的全部存储。生产运行固定启用全部 13 项内置功能（旧配置遗留的 `[features]` / `[plugins]` 表直接忽略）；程序化功能隔离测试中未选择的模块不构造服务、不取得锁、不写默认值、不迁移或启动清扫。
`launch` 拥有启动配置；`workspace` 拥有仓库登记及独立项目目录清单（可经项目 API 登记，尚无网页入口），Git 工作台存储需 `workspace` + `code`；`chat` 拥有 hybrid 与 agent-options；其余专属设置随对应功能打开。
禁用不删除既有数据，重新选择并重启后仍按原来的版本、锁与故障规则读取。只有启用 `launch` 且文件不存在时才写预设，已存在空列表也不补写。
核心 `settings.json` 继续保存 inactive 字段；API 拒绝写入禁用功能拥有的字段，不把它们重置为空。字段所有权见 [偏好协议](protocol/settings.md#原子更新)。
`files` 开启而 `chat` 关闭时，无法确认归属的旧会话产物保守保留，不通过读取禁用的聊天数据库推断清理资格。
停服先取消并等待创建、恢复和 handoff 等生产者，再停止 PTY/连接，最后释放存储锁。选择配置见 [内置功能选择](deployment/configuration.md#内置功能选择)。

## 旧会话数据库与升级

新版使用 Agent 原生历史和进程内交接预览。`conversations.sqlite`、journal、WAL、SHM 与旧生命周期锁保留为离线原件。
普通聊天与原生恢复使用 `hybrid-sessions.json` 中已有的身份、命令与目录记录。
启动提示说明旧草稿、独立快照和回执可通过旧版本读取。

升级前停止旧进程，备份完整 `state_dir`；仅保存在旧数据库的正文可先通过旧版本检查和导出。
回滚时停止新进程，再恢复旧版本及匹配的完整备份。
新版交接预览限五分钟、32 项，manifest、文本及图片表示共同计入 64 MiB；结果缓存限 256 项、完成十五分钟后失效。
原生 SQLite 仍由对应的 Agent history 读取器只读访问。
接口与生命周期见[交接协议](protocol/http-handoff.md)。

## 统一行为与故障隔离

- 每个 JSON 存储通过 `statefile.Open[T]` 取得注册 handle 和独立生命周期锁；数据与锁均为 0600、目录 0700。正常关闭显式解锁但不删除锁文件。`state_dir` 可为指向真实目录的符号链接；数据文件与锁自身仍拒绝符号链接。
- 每个 JSON 存储都有条数与字节双重上限：写入前用 `Handle.Fits` 判断，超限时淘汰可丢弃的记录（hybrid 记录、agent 选项缓存、已终结的 Git 操作记录）或以无效输入拒绝（启动配置、仓库登记），不会让存储进入 `TooLarge` 失败。延迟合并写入失败时记录错误日志，I/O 类失败每 30 秒重试。
- 暂存与取消暂存遇到锁竞争时，WebMux 查询 Git 管理的 `index.lock`，锁释放后重新校验快照。
- `git-operations.json` 记录受控 Git 写操作的实例状态、幂等键与脱敏输出摘要：
  - 覆盖基础与序列操作（`commit`、`push`、`fetch`、`fast_forward`、`switch`、`merge`、`rebase`、`cherry_pick`、`revert`、`continue`、`abort`）；
  - 覆盖贮藏、受控丢弃与智能切换等操作（`stash_push`、`stash_apply`、`stash_pop`、`stash_drop`、`discard`、`smart_checkout`、`branch_rename`、`branch_upstream`、`tag_create`、`tag_delete`、`remote_add`、`remote_update`、`remote_remove`）；
  - 单条输出上限 4 KiB，单库最多 100 条、全局最多 1000 条、已终结记录保留 7 天，且整体受 2 MiB `Fits` 上界约束；
  - 移除仓库登记时同步清理该仓库记录，不保存环境变量、原始凭据、Diff 或文件正文；
  - 服务启动时对遗留的 `pending`/`running` 条目结合本地 reflog、分支/标签/`refs/stash` 引用、远程配置、`.git/MERGE_HEAD` / `rebase-merge` / `CHERRY_PICK_HEAD` / `REVERT_HEAD` 与恢复锚点 `refs/webmux/recovery/<worktreeId>/<kind>` 执行只读对账，绝不自动重试或 `git reset`。
- `git-task-baselines.json` 记录各工作树的固定任务审阅基线（`baselineId`、`repositoryId`、`worktreeId`、`worktreePath`、`baseOid` / `unborn`、`capturedAt`、`source`、`cleanAtStart` 与启动前脏改动计数摘要）：
  - 新建工作树或显式设定任务起点时写入并同步维护仓库私有保护引用 `refs/webmux/baselines/<worktreeId>`（`unborn` 基线不伪造空 OID 且不保留旧引用），全局最多 2000 条并受 2 MiB `Fits` 上界约束；
  - 归档单个会话不删除基线；工作树移除（`remove`、`batch-remove`、`release`）、仓库取消登记（`DELETE /api/repositories/{id}`）或显式清除（`DELETE .../task-baseline`）时同步清理记录与私有引用，不保存文件或 Diff 正文。
- `git-workbench-state.json` 记录各工作树的跨设备提交草稿与绑定内容身份的已审阅标记（整体受 2 MiB `Fits` 上界约束）：
  - 提交草稿保存 `revision`、`subject`、`body` 与 `updatedAt`（单工作树草稿上限 32 KiB）；已审阅标记保存 `scope`、`area`、`path`、`oldPath`、两侧模式与 blob OID / SHA-256 摘要（单工作树最多 1000 条标记、全局最多 500 个工作树）；
  - 提交草稿仅在真实提交成功落盘（`ExecuteCommit` 或启动对账确认为 `matched` / `needs_review`）后清空，预览过期、钩子报错、`uncertain` 或取消推送均保留草稿，且应用日志从不记录草稿正文；
  - 工作树移除（`remove`、`batch-remove`、`release`）或仓库取消登记（`DELETE /api/repositories/{id}`）时同步清理该工作树或仓库的草稿与审阅记录。
- 读取有大小限制，拒绝符号链接、非普通文件、重复/未知/大小写变体键、缺失必需字段、非法 UTF-8、错误版本、尾随值与过深嵌套。损坏原文件保留。
- Commit 和 Remove 强制目录同步。发布前失败保留旧状态；发布后同步失败报告 `commit_uncertain` 并冻结写入，不广播成功、不用旧内存覆盖已发布文件。
- `unavailable` 只禁用对应功能；push 不再改名重建密钥。首次确认文件不存在时仍可初始化。
- `fail_closed` 表示覆盖文件异常时关闭对应入口，不能从 TOML 回退为启用；紧急关闭仍可停止当前入口，但写盘失败必须报告未持久化。
- `tunnel-settings.json`、`tailscale-settings.json`、`voice-settings.json` 与 `p2p-settings.json` 共用 `internal/settingsstore` 的打开、读取、提交与 fail-closed 骨架；文件结构、校验与关闭方式由各自包注入，盘点中登记为 `entry-settings` 例外。
- `tailscale-settings.json` 保存用户希望的 mode/port/provider；`tailscale-ownership.json` 保存本实例实际创建的外部入口（精确目标、端口、pending/active），供撤销和重启对账。它们的职责、权限和失败策略不同。
- `relay-settings.json` 只接受并写入 v3，不再读取或迁移 v1/v2；旧格式 fail-closed 并保留原文件，不恢复旧身份或启用意图。破坏性升级先备份清理旧绑定状态，再全新配对；其他状态文件的版本门禁不变。
- `frp-runtime` 只属于当前 Relay 连接代际：受管 `frpc` 位于私有目录；活动和候选注册各有独立的 0700 目录，保存配置、短期 JWT，以及 QUIC 注册使用的节点叶证书。令牌以 0600 临时文件原子替换。注册结束后清理所属目录，重启后从管理通道取得新授权。
- `relay-machine.json` 使用严格 v1 格式，首次配对前才生成并提交 32 字节随机机器 ID；打开服务只取得生命周期锁，不创建身份。删除绑定或删除 `relay-settings.json` 均保留该文件，机器 ID 不能恢复旧绑定或代替 GitHub 授权。
- 机器 ID 只用于同账号配对判重，不是凭据，也不来自硬件指纹；不会进入状态响应、URL 或日志。身份损坏、锁冲突或 I/O 失败时保留原件、阻止新配对，不生成替代 ID，不影响本地 PTY；修复后重启服务再配对。
- 旧 `tailscale.json` 即使损坏或与新文件并存，也在监听前阻止启动。先停止旧版本并核实/撤销其精确外部入口，再整理旧文件；不执行全局 reset。旧 `tunnel.json` 使 Cloudflare 保持关闭。新版不自动迁移文件或旧浏览器偏好。
- `run/server.json.lock` 仅保护运行时记录和本机控制面；锁冲突退化为 TCP 服务，不能与 Tailscale 安全阻止启动混淆。
- `<state_dir>/run/pty/`（超长路径时回退至 `$XDG_RUNTIME_DIR` 或私密临时目录）存放每会话轻量 PTY Sidecar（`webmux ptyd`）的 `0600` Unix 域套接字与无锁纯文本 `.pid` 辅助标记；属于运行时进程通信面，非业务持久化 JSON 存储，以 `pty-sidecar-runtime` 例外登记。
- 升级前停止全部旧进程并备份；新旧版本不得共用状态目录并发运行，改名后的锁无法与旧锁互斥。
- Windows 托盘、日志、下载缓存、会话临时文件夹（含上传文件与快速开始的暂存上传）、代码树文件操作（写入用户工作区或临时文件夹）、`webmux repo settings --edit` 交给编辑器的临时文件与 baseline 结果属于独立生命周期，保持逐项登记的例外。
- 按需开启的本地性能剖析日志（`state_dir/perf/` 中的每日 JSONL 与可选 FlightRecorder trace）按容量上限与保留天数自动裁剪，不记录终端输入输出、prompt 或凭据，以 `perf-logs` 例外登记。
- `state_dir/hybrid-history/` 为每个 ACP 会话保存一份由 ACP 事件归一化的 append-only JSONL，作为通用交接来源；文件名取会话 ID 的摘要，目录 0700、文件 0600，按回合批量追加，由 `internal/agent/acp/history` 用有界读取与指纹校验访问，不参与偏好同步，以 `hybrid-history` 例外登记。
- 外部 agent 的锁与 Claude 进程注册记录不属于 WebMux 存储；适配器只进行有界只读核对，不创建或修改这些文件，也不把路径、记录正文或进程事实写入 WebMux 状态。
- Kimi ACP 会话切到 TUI 前是写入例外：适配器只把当前会话 `wire.jsonl` 的 `acp:<会话ID>` 环境绑定改为 `local`，避免 2.5.2 工具注册丢失。首次修改保留 `wire.jsonl.before-local-binding` 备份，临时文件原子替换，其他事件不变；这不属于 WebMux 存储。
- 例外是选择 `launch` 启动集成后的 `agent_pretrust`（默认开启），见 [CLI agent 接入](cli-agents.md#文件夹信任预写)；未选择时不写入这些记录：
  - 启动 Claude Code、Codex、Copilot CLI、Antigravity CLI、Qoder、QoderCN 或 Devin 会话前，`internal/agenttrust` 在该 agent 自己的配置文件里追加启动目录的“信任此文件夹”记录；Devin 的文件缺失时连父目录一起创建为最小 JSON。
  - 启动 Kimi 时改为注入进程级 `KIMI_CODE_TRUST_WORKSPACE=1`。
  - 配置写入走临时文件加改名，保留原权限与其他内容。
  - 不触碰 WebMux 状态目录；Kimi 不写持久信任记录。
  - 主目录、其上级目录和文件系统根永不写入或注入。

## 磁盘与活进程诊断

`webmux config show [--json]` 只读展示磁盘解析结果：不创建目录/锁、不 chmod、不修复。

- `--live` 经同 UID socket 查询已验证进程的内存快照；磁盘漂移不改变该快照，不可达则报错。
- 字段来源为 default/toml/web/cli/generated；凭据只返回是否配置。
- 存储健康另有状态、提交阶段与观察时间；离线锁标为 not_checked，不能据此声称可写。

## 机械校验

```sh
make persistence-check
```

守卫位于现有 `internal/archtest`，直接解析 `cmd/` 与 `internal/` 所有平台的生产 Go 文件，不受本机 GOOS 限制。测试文件、testdata 和前端输出不参与生产扫描。

- 每个 `.json` / `.lock` 字符串及选定的文件创建、替换、删除、底层打开和锁函数引用，都登记到具体文件、函数、符号与出现次数。
- 解析导入别名；引用函数值也计数；拒绝对受检查包使用点导入。新增入口、重复调用、删除后遗留登记、无主登记、无理由例外或缺失来源文件都会失败。
- 每个存储的数据路径、派生锁名、所有者与失败策略必须匹配运行时 descriptor；数据路径必须出现在登记引用中。临时 JSON 模式与设备文件也需要登记，不能凭命名自动豁免。
- 负向样例验证新存储、旧函数中的新增调用、别名、函数值、Windows 文件、清单漏行及错误策略漂移确实被拒绝。
- `make check` 和 CI 的格式/构建 job 显式执行，常规 Go 测试也会运行。失败时根据诊断更新具体登记与本表，不能扩大目录级白名单。

## 校验边界

这是当前架构的防漂移入口守卫，不是完整的数据流证明。它无法推断已经登记函数内部任意动态路径的新含义，也不能证明 chmod、fsync、锁时序、错误策略描述与所有执行路径一致；外部进程和反射写文件不在扫描能力内。更换未覆盖的 I/O 库必须扩展扫描规则与负向样例。

所有领域使用已注册 typed handle；除本机 socket 清理外，领域原始写/锁入口已经撤销。逐 descriptor 契约测试覆盖权限、锁与重开；共享故障注入覆盖创建、chmod、短写、写入、Sync、Close、rename 和目录同步阶段，以及删除后同步不确定。领域与 API 测试进一步验证广播时机、降级与脱敏。

## 变更流程

新增存储前明确所属层、生命周期、数据/锁名、所有者、敏感性、失败后果和网页可编辑边界。登记真实读写入口及对应测试后同步清单；仍在规划的能力只写 OpenSpec，不登记为已实现。

详细目标、破坏性改名和分阶段验收见 [配置与状态治理提案](../openspec/changes/archive/2026-10-29-govern-config-state/proposal.md)。部署总览保留在 [部署指南](deployment.md)，架构分层见 [架构说明](architecture.md)。
