# 核对记录：2026-11-11 Handoff 批次

## 2026-11-11：Handoff 01 持久身份与事务基础（US-Q12）

- 范围：新旧混合记录的 Conversation / ProviderThread 身份、Run ordinal、handoff / delivery / receipt 原子提交、迁移与关联删除；本层不开放交接或保存完整 Activity。
- 依据：新增存储与迁移测试的 Go race 检查、子进程事务提交前崩溃回滚、ID 冲突、并发与重启、淘汰与 worktree 释放/重建保留测试通过。
- 集成：`make check` 通过，含文档、持久化、架构、前端检查、vet 与 golangci-lint；前端生产构建通过。
- 兼容：Go 1.26.10 / modernc.org/sqlite v1.62.0；Linux amd64 与 macOS arm64 均以 `CGO_ENABLED=0` 交叉编译通过。
- 体积：相同前端与 `-trimpath -ldflags='-s -w'` 下，Linux amd64 从 50,610,338 到 54,853,794 字节，增加 4,243,456 字节（约 4.05 MiB）。
- 限制：未在原生 macOS 运行 SQLite；完整端到端交接尚未实现；本机继承的 `CODEX_PATH` 会覆盖 fake agent，回归测试需清除此变量。

本次局部核对（2026-11-10）：Kimi 2.5.2 从 ACP 聊天切到 TUI 时恢复本地工具注册，对应更新 US-Q04、US-Q12，不新增故事或改变覆盖索引。

- 范围：新增 agent 的 TUI 恢复准备钩子；Kimi 在切换、归档恢复和回滚启动 TUI 前，按会话环境定位 `wire.jsonl`，只把当前会话的 `acp:<会话ID>` 环境绑定改为 `local`，首次修改保留备份并原子替换，其他事件保持不变；没有事件日志的旧实现不变，补丁失败取消终端启动并回滚。
- 依据：
  - `go test -race ./internal/agentprofile/... ./internal/hybrid` 通过，覆盖精确绑定修改、备份、幂等、损坏日志、重复日志、切换、重复切换、归档恢复和失败回滚；
  - `make test-fast` 通过，包含 Go race 全仓测试、前端单元测试与 78 个浏览器测试文件共 648 项；
  - `make persistence-check`、`make docs-check` 与 `git diff --check` 通过；
  - 使用真实 Kimi 2.5.2 和隔离 WebMux 实例，经 API 创建 ACP 会话、启动后台任务并切到 TUI，确认绑定改为 `local` 且真实 Bash 工具调用成功输出标记。
- 限制：真实端到端覆盖聊天切终端，未单独点击归档恢复；未运行完整 Storybook、全量 E2E 与性能套件，未重新核验其余故事能力。

本次局部核对（2026-11-11）：默认 STUN 列表增加小米与 Bilibili，保留 Cloudflare 与 Google，对应更新 US-H12，不新增故事或改变覆盖索引。

- 范围：同步配置示例、部署说明与 P2P 变更规格；已保存的 TOML 或网页自定义列表不变。
- 依据：`go test -race ./internal/config ./internal/p2psettings ./cmd/webmux -run 'TestP2P|Test.*Store|TestConfiguredViewCorruptP2P'` 通过；`go test ./internal/api -run TestWireSnapshotsP2P -update` 通过并更新 P2P 默认列表快照。
- 网络探测：当前环境通过 IPv4 UDP 向四个节点各发送 3 次 STUN Binding 请求，Google 与 Bilibili 均成功 3 次，小米与 Cloudflare 均成功 2 次、超时 1 次；成功响应包含映射地址。
- 限制：探测结果仅代表当前出站网络，不保证各地运营商可达性；未重新核验全部 P2P 行为或其他故事。

本次局部核对（2026-11-11）：修复正式版与 dev 发版安装 NSIS 时依赖 runner 默认 Ubuntu 镜像列表的问题，对应更新 US-L04，不新增故事或改变覆盖索引。

- 范围：两条发版流程共用 `.github/scripts/install-nsis.sh`，只为该次安装使用独立的 kernel.org HTTPS 源与临时索引目录，仍以 Ubuntu 归档密钥验证签名，索引失败停止安装。
- 依据：Ubuntu 26.04 干净容器内真实安装 NSIS 3.10 并编译 Windows 安装程序成功，验证全局 `ubuntu.sources` 摘要不变；`bash -n`、受影响文件 Oxfmt、文档治理及 `TestAgents` 检查通过。
- 限制：本地容器通过宿主代理与显式 CA 包配置联网；不能代替 GitHub runner 的实际发版验收，未重新核验其他故事。

## 2026-11-11：Handoff 02 完整 Activity 与 replay 对账（US-Q05、US-Q12）

- 范围：UI 截断前的规范化消息、命令输入/退出码/输出、文件修改、计划、压缩、权限结果、错误、回合与切换；附件只存元数据和来源引用。
- 存储：64 KiB 分块追加，快照保留相同前缀；完成后事务发布 position；长项按 UTF-8 字节分页；半条崩溃尾部保持未提交并标 gap。
- 对账：ProviderThread + provider item ID，以及无 ID 的完整项有序前缀；native ID 改变、乱序、缺失或未知无 ID 内容保持 reconcile_required，TUI 缺口不被猜测性删除。
- 验证：存储与 recorder 的针对性 Go race 测试通过，含大于 256 KiB 的消息/工具、重复文本、快照尾部、后台工具跨回合归属、v1 升级和实际 fake-agent 冷 load 去重。
- 基准：Linux amd64 / Go 1.26.10，128 次 4 KiB 追加约 67.9 μs/op、60.31 MB/s、7,279 B/op；这是临时目录中的单次样本，不代表生产磁盘或全套性能验收。
- 限制：当前提供服务层读取，REST 与浏览器历史查询在下一层接入；未在原生 macOS 执行本层测试，未验证真实 provider 的完整回放能力。
- 评审补充：工具标题、命令输入与退出码独立分块保存，metadata-only patch 不改写累计输出；省略初始工具状态按 pending 处理，跨回合完成保持原 Run。新增回归覆盖这两种情况和输出零改写。
- 插话补充：接受插话后切断无 native ID 的消息连续段，显式 failed 丢弃未消费草稿；实际 ACP 调用、关闭和重开数据库的回归测试验证顺序正确且不产生伪崩溃缺口。

## 2026-11-11：Handoff 03 历史投影与分页 API（US-Q05、US-Q12）

- 范围：归档或运行中的 Conversation 分页读取、长项 UTF-8 字节余文、类型化 portable projection；游标使用十进制 int64 字符串，独立于 chat generation/seq。
- 验证：API Go race 测试覆盖认证/恶意 Origin、非法和重复游标、跨 Conversation、单页/聚合上限、并发追加和中文/emoji 拼接；wire snapshots 与 Zod 契约/游标测试共 232 项通过。
- 隐私：只返回规范化可导出内容与必要来源，控制项显式标不可导出；响应 no-store，读取限时 10 秒。
- 集成：`make check` 通过，包含前端架构检查、文档与持久化守卫、vet 和 linter；无可见 UI 改动。
- 限制：尚无浏览器历史选择 UI，本层提供供后续 selector、preview 与 thread_read 复用的读取契约；未在真实 provider 上验证历史完整度。

## 2026-11-11：Handoff 04 选择、预算与持久预览（US-Q20、US-K04）

- 范围：新增 US-Q20，两个索引同步；整项 selector、UTF-8/JSON 成本、provider 用量与估算、目标变化失效、持久草稿、revision 冲突及 stale；配置上限对应 US-K04。
- 验证：`make check`、完整 Go race 测试、238 项历史/预览 Zod 与 wire 测试通过；涵盖 64 KiB 边界、转义与计数位数、重复 ID、超大项、小窗口、附件预算、编辑重启与并发冲突。
- 成本：1 万条候选、500 次 selector 基准约 1.13 ms/op、3.81 MB/op；选择阶段只加载成本元数据，之后读取被选中的完整项。这是本机单次样本。
- 选择语义：按优先级逐项尝试，超大项跳过；预算缩小时总选择成本单调，所选集合可能变化，不承诺严格子集关系。
- 隐私与边界：预览只存配置摘要和附件引用，不持久化 argv/env/blob；手工文本与用户新请求分开，原生注入与 MCP 工具能力保持禁用。
- 限制：没有可见 UI 改动，本层不投递 prompt 或创建 worktree/session；尚未运行真实 provider 或原生 macOS 验收。
- 失效补充：启动配置摘要包含聊天能力开关；目标选项基线与显式覆盖值单独保存，不依赖预算总数判断。禁用聊天后保留编辑、未知窗口下 model 漂移、明确覆盖前后及相同 POST 重试的 Go race 回归通过。

## 2026-11-11：Handoff 05 inline 投递与持久幂等（US-Q20）

- 范围：fork 到新 Conversation，cwd/已有或新 worktree，持久 receipt、资源 checkpoint、actor dispatch gate、独立用户请求与 inline coverage；US-Q20 和覆盖索引同步。
- 验证：`make check`、完整 Go race 测试、242 项 Zod/wire 测试通过；API 覆盖认证/Origin、归档来源、connector 缺失、首次失败结果、显式重试与 payload 冲突。
- 故障注入：receipt 后、worktree 创建后、session 创建后、调用前与调用后分别模拟中断并重开服务，保持资源与命令身份；未进入 actor 的阶段可继续，可能调用过的 unknown 不自动重发。
- 实际协议回归：fake-agent 仅保存用户消息后退出，自动 load 失败时保留 unknown；显式恢复后以精确 native ID 和 payload hash 确认消费，未发送第二个 prompt。正常结果、明确 auth refusal 和后续错误不会混淆消费事实。
- 展示边界：本地 Activity、时间线和标题只使用用户新请求，回放验证后恢复相同显示；历史内容不成为新的用户消息。
- 限制：当前只执行 fork inline；同一 Conversation 切换、原生历史注入、MCP 工具和浏览器交接入口属于后续 stack 层，未宣称真实 provider 验收。

- Handoff 05 评审补充：附件以持久 copy intention/hash 原子发布到目标私有 uploads，明确归目标会话所有；对账 hash 在 capability fallback 后与 dispatch gate 一起提交。新增回归覆盖来源文件消失、忘记来源、服务重启、fallback unknown/load、UI 与 Activity 附件元数据恢复，且未再发送 prompt。
- Handoff 05 删除补充：目标拥有用户新请求、native/hash 与附件引用的回放 receipt，不依赖来源预览。v5 升级、忘记来源后重启/load、不同稳定 item ID 不改写、忘记目标级联删除测试通过；不会保存额外来源历史副本。attention 投影竞态测试改为等待实际 shell idle，连续 20 次 Go race 通过。

## 2026-11-11：Handoff 06 同一对话切换与原生继续（US-Q12、US-Q20）

本节验证记录已原文迁入[交接核对记录](../verification-log-2026-11-handoff.md)，包含切换、来源恢复与原生继续的依据及限制。

