# 核对记录：2026-11-12

## 2026-11-12：移动网络 P2P 候选交换与切网恢复（US-H12）

- 范围：候选串行批量交换及空拉取、30 秒后台协商窗口、取消与迟到响应清理；切网后重建 PeerConnection，隔离旧探测；区分直连失败与已连通但收益不足。
- 定向验证：P2P session、传输与切换单测共 22 项通过；浏览器生命周期与设置组件共 8 项通过，覆盖晚到候选、12 秒握手、取消、连续切网、旧请求迟到、回到前台及停止 A/B 测速后的状态隔离。
- 静态检查：Svelte/TypeScript 生产与测试类型检查、Oxlint、前端架构守卫与文档治理通过。
- 实际浏览器：隔离实例 Chromium 与真实 Pion 建立 `prflx/host` IPv6 回环直连；关闭后退回 WebSocket，重新启用后再次直连；受控信令失败显示未建立直连。
- 限制：本次环境没有三大运营商的蜂窝接入或物理手机，未实测跨运营商成功率、真实 Wi-Fi/蜂窝切换及双方严格 NAT；未重新核验其他故事。部署页保留真机验收步骤，不以本机测试替代。
- 评审修复：分离只读状态更新与配置变更后的连接重建；打开设置页、端口映射轮询不再拆除活动直连或取消慢协商、A/B 测速。合并 main 的前端目录迁移，并同步新增测试的导入路径。
- 修复验证：22 项 P2P 单测与 11 项浏览器测试通过，新增回归覆盖页面加载保留连接与诊断更新、6 秒协商跨越多次轮询、轮询期间 A/B 测速；生产与测试类型、Oxlint、架构守卫及源码格式检查通过。
- 实例核验：隔离 Chromium 与真实 Pion 的 IPv6 回环直连在进入设置页后保持同一 peer ID，双路径测速完成；显式关闭后 peer 数为 0，重新开启后建立新 peer。没有修改布局或文案，仍未验证物理触屏、鼠标悬停及真实蜂窝网络。

## 2026-11-12：CI 暴露的 screen 硬截止判定（US-S10）

- 范围：持续输出到 1 秒硬截止时，按绝对截止时间判定快照不稳定，不再依赖 WebSocket 返回错误是否包装 `context.DeadlineExceeded`；静默窗口、退出码和已退出会话语义不变。
- 依据：PR #538 首次完整 CI 的 `TestScreenKeepsChangingPrintsUnstableSnapshot` 在 1 秒返回 `stable=true`；未通过重跑掩盖失败，也未放宽测试。
- 修复验证：静默、持续重绘、退出三项 screen 定向测试在 race 与跨包原子覆盖配置下以 `-count=20` 通过；未重新核验其他 CLI 行为。

## 2026-11-12：Handoff 历史 API 合并修复（US-Q05、US-Q12）

- 范围：适配 main 的前端目录迁移；键盘选择启动配置的回归等待输入框聚焦，再按名称搜索，不依赖初始选中项的时序。
- 验证：键盘选择定向浏览器测试、239 项历史游标与 wire 契约测试、API 与 Conversation Go race 测试通过；前端构建、生产/测试类型、Oxlint、架构守卫、文档与持久化守卫、Go vet 和固定版本 linter 通过。
- 实例：启动隔离服务，在桌面 Chromium 打开新建会话，键盘切换启动配置并观察确认文案；未启动真实外部 Agent，未重新核验移动设备。

## 2026-11-12：120 会话菜单的交互预算（US-C02；核验 US-C03、US-C15）

- 依据：PR #528 的 CI `43179450363` 在 4× CPU 下测得 320 ms，超过既有 300 ms；pointerdown 处理为 228.5 ms。未缩小 120 会话样本、放宽阈值或增加重试。
- CPU profile 热点位于 Floating UI 的 `offsetParent` 读取；仅会话卡片菜单设置 `preventScroll=false`，避免无用的全页滚动样式变更，不修改全局菜单组件或对话框。
- 本机同场景采样：修改前最大交互 104 ms、菜单处理 75.7 ms；修改后分别为 64 ms、44.5 ms。这不是 CI 320 ms 的同机复测。
- 未插桩的完整性能套件：18 通过、2 个既有移动端重绘用例跳过；120 会话桌面为 64 ms，移动端为 56 ms，CLS 均为 0。
- 独立实际服务：隔离 HOME/XDG/状态目录，通过认证 REST 创建 120 个真实 `/bin/cat` PTY；使用同一批会话与实时 WebSocket 比较旧版 `7ad0811` 静态资源和修改后内嵌资源，不模拟后端。
- 两次本机观察的菜单交互：桌面 136/176 → 64/72 ms，平板 120/136 → 64/64 ms，手机视口 104/112 → 56/64 ms；不是统计保证或真实设备验收。
- 两版原本都能滚动文档 40 px，菜单均跟随按钮；修改后不再写入 body overflow。方向键、Escape 焦点恢复和对话框 modal 语义保留，不宣称新增滚动能力或修复对话框滚动。
- 实际修改标题经 HTTP 保存并由列表同步，随后还原私有夹具；外部点击关闭菜单、筛选保留 120 个行节点均通过。
- 前后共 12 张截图，覆盖 1280×900、768×800、390×844 CSS 视口的明暗主题；实际 DPR 为 1.25，像素尺寸记录在证据中。截图等待有限主题动画结束；首次测量也保留，未择优丢弃。
- [完整观测与截图清单](../../../.github/pr-assets/session-menu-performance/proof.json)、[桌面浅色](../../../.github/pr-assets/session-menu-performance/after-desktop-light.png)、[手机深色](../../../.github/pr-assets/session-menu-performance/after-phone-dark.png)。
- [实际交互 GIF](../../../.github/pr-assets/session-menu-performance/interaction-after.gif)：960×675、6.6 秒，保持原速，展示滚动、键盘菜单与修改标题/取消。
- 旧资源经 DevTools 提供时，Chromium 155 要求额外的本机网络权限；权限仅在私有 loopback origin 的附着会话中生效，请求限制在 127.0.0.1，应用认证与 Origin 检查未绕过。
- 静态门禁：生产与测试类型检查 0 错误/警告、Oxlint、前端架构全部通过（40 项）。未连接真实 provider 或发出计费请求；未在物理手机、原生 macOS 或真实触屏上验收。

## 2026-11-12：页脚主机名夹具隔离（US-L12；核验 US-C01）

- CI `43200347123` 的页脚短名称断言直接使用宿主机名 `runnervmccnms`，该运行环境发生裁切；宿主机名与字体宽度不受测试控制，不能将其视作固定短名称。
- 夹具明确使用 `devbox` 和原有长名称，并等待字体就绪；保留不重叠、同一行对齐、短名不裁切及长名裁切的原断言，未修改生产布局或放宽断言。
- 定向桌面 E2E 在禁用重试时通过。独立私有实际服务只控制配置响应中的 hostname，其余 API/WebSocket 真实：短名 gap 54.25 px、offset 0、不裁切；长名 gap 4 px、offset 0、裁切。
- 同一真实界面中 CI 名称的本机测量为不裁切，进一步说明不能依赖宿主环境宽度；不把本机结果冒充 CI 复现。无可见产品变更，不新增故事或改变覆盖计数。

## 2026-11-12：终端切聊天的未知回合状态（US-Q03）

- 范围：
  - 终端状态改为 `idle` / `busy` / `unknown` 三态；未结构化的 `waiting` 且无 attention 只在首次切到聊天时进入 `awaiting_turn_choice`；此时尚未发送中断键，使用者可取消、直接切换或中断后切换；
  - 已确认 busy 仍先中断；OSC 7501 `blocked` 即使 `attention.mode = "off"` 也保留为内部权威 busy；
  - 中断超时继续使用独立的 `awaiting_choice`；两个阶段只接受各自的选择，多个设备同时回答时只有第一个生效；
  - 混合版本兼容：当前客户端仅在初始 `/view` 请求以 `?turnChoice=1` 声明新选择阶段，回答请求保持原路径与严格 JSON；未声明能力的旧客户端按旧语义先中断，永远不收到 `awaiting_turn_choice`。
- 依据：
  - 新增真实未结构化 TUI 回归，覆盖选择前不修改终端、取消保留 PID 与会话身份、直接切换不写中断、选择中断后进入超时对话框；
  - 新增 `attention.mode = "off"` 下的结构化 blocked 回归，以及两个选择阶段的并发 first-answer-wins race 回归；
  - CLI 回归覆盖无 `--force` 自动取消、有 `--force` 自动强制；
  - 前端单元与 Chromium 组件回归覆盖 `choice: "interrupt"` 请求、风险文案、四步进度和 unknown → timeout 对话框重新打开；
  - 混合版本回归覆盖无 capability 的 actor 仍进入既有中断超时选择、真实 HTTP query 进入新选择阶段、CLI 初始/回答路径、浏览器严格请求体，以及 P2P RPC 对查询参数的原样转发。
- 已运行：
  - `go test -race ./internal/session -run '^TestAttentionPolicyModesAndSources$' -count=1`；
  - 完整 `internal/hybrid` race（仅排除下面三项既有非 FHS 路径用例）与 `internal/clicmd` race；
  - `internal/archtest`、`internal/docguard`、`make docs-check`、受影响文件 Oxfmt 与 `git diff --check`；
  - 前端聚焦回归 9 项单元、11 项 Chromium 组件；全量 Chromium 82 个文件 720 项；Node 单元排除下面的环境用例后 62 个文件 800 项；
  - Vite production build、两套 Svelte diagnostics（0 error / 0 warning）、Oxlint、ESLint、Dependency Cruiser、Knip 与 9 项前端架构测试。
- 限制：
  - 本机 Node 24.21.0 低于仓库要求的 26.13.0；完整 Node 单元仅有 `base64url.test.ts` 因缺少目标 typed-array Base64 API 失败；`svelte-check --tsgo` 也因当前依赖树未安装 `@typescript/native` 而不可用，改用已安装的 TypeScript 检查通过；
  - NixOS 非 FHS 环境中 `TestCodexStartupConnectorCheck/bash`、`TestTerminalInput`、`TestTerminalInputUsesSessionSubmitDelay` 的既有 `/bin/bash` 或 `/bin/cat` 假设失败，因此相关完整 hybrid race 明确排除这三项；仓库级 Go race 还受其他同类路径假设及 Vite 产物与已提交 embed archive 差异影响；
  - `make format-check` 发现 11 个本次未修改文件的既有格式差异，受影响文件单独格式检查通过；
  - 未连接真实 CodeBuddy TUI 或做真机浏览器核对，未激活、重启或替换当前 WebMux 服务。
