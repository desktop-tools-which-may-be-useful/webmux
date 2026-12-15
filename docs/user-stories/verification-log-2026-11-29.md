# 核对记录：2026-11-29 起

承接 [verification-log-2026-11-19](verification-log-2026-11-19.md)，收录 2026-11-29 起的局部核对记录；索引见 [WebMux User Stories](../user-stories.md#核对记录)。

## 2026-11-29：会话已读与未读状态（US-C19）

### 范围

- 新增 `US-C19`，故事总数由 267 增至 268，并同步更新 `docs/user-stories.md`、`docs/user-stories/access-and-sessions/workspace.md` 与 `docs/user-stories/coverage.md`：
  - 后端在 `session.Info` 与 `contract.SessionInfo` 增加 `unread` 字段，并新增 `PUT /api/sessions/{id}/unread` 接口；
  - 后台触发或更新关注信号、聊天回合结束或进程自然退出时自动标为未读；用户输入或显式关闭不标为未读；状态随 `/ws/sessions` 与终端状态帧跨设备实时同步，并在移除会话时自动清理；
  - 前端新增 `sessionUnread` 领域状态与 `useActiveSessionRead` 自动已读钩子：打开或切入未读会话的可见窗格、切回标签页时自动标为已读，对当前正查看会话手动点击「标记为未读」则保持未读；
  - 侧栏会话行、窄栏与按分支树展示未读蓝点与加粗标题，首页队列行与会话卡片展示蓝色「未读」徽章，侧栏「按会话」筛选、首页状态筛选与核心会话首页提供「未读」筛选入口及实时计数；
  - 侧栏会话行、首页队列行、首页会话卡片的「⋯」菜单以及会话页顶栏菜单统一复用 `SessionUnreadMenuItem`，提供「标记为未读 / 标记为已读」。

### 已执行验证与局限

- Go 竞态测试：`go test -race ./internal/session -run "TestSessionUnread|TestRaiseAttention"`、`go test -race ./internal/api -run "TestSessionUnreadEndpoint|TestWireSnapshots"` 与 `go test -race ./internal/hybrid -run "TestChat|TestAttention|TestTurn"` 全部通过。
- Go 契约与分层测试：`go test ./internal/featurewire ./internal/archtest` 通过。
- 静态、格式与文档守卫：`go vet ./...`、`make go-lint`（0 issues）、`make persistence-check`、`make docs-check`、`make format-check`、`pnpm --dir web check`、`check:test`、`check:storybook`、`lint` 与 `check:arch`（49 项）全部通过。
- 前端单元测试：`session-status`、`session-unread`、`session-list`、`archived` 与 `terminal-layout`（5 个文件共 31 项）全部通过；全量 `pnpm --dir web test:unit` 通过 95/96 文件（1331/1332 项，仅 `test/base64url.test.ts` 因本机 Node v24.20.0 缺少 Node 26 的 `Uint8Array.prototype.toBase64` 失败）。
- 浏览器组件测试：`SessionRow.test.ts`（17 项）、`AppShell.test.ts`（22 项）、`WorkbenchTree.test.ts`（17 项）、`SessionList.test.ts`（1 项）通过。
- 端到端测试：`playwright test test/e2e/app-shell.spec.ts` 通过 24 项、按设备条件跳过 10 项，覆盖跨设备同步、侧栏未读筛选、打开自动已读、会话顶栏与侧栏菜单手动切换。
- 隔离实例多视口视觉核对：在 `1280×720`、`390×844`、`375×667`、`320×568`、`667×375` 五种视口的浅色与深色主题下（共 10 组）验证页面无横向溢出且展开菜单完整落在视口内。
- 局限：无头 Linux Chromium 的 `hover` 与 `any-pointer: coarse` 默认未激活，真实鼠标悬停显现、实体触屏常驻及真机浏览器未验证。

## 2026-11-30 手机切换会话后阅读聊天历史（US-H06、US-Q05）

- `pnpm --dir web exec vp test run --config vitest.browser.config.ts test/browser/Viewport.test.ts test/browser/ChatView.test.ts` 通过 51 项，覆盖前后台交接、缓存卸载与输入框聚焦。
- `pnpm --dir web exec playwright test test/e2e/hybrid.spec.ts --project=chromium-mobile -g "cached session leaves" --repeat-each=3` 通过 3 次。用快速切换进入另一会话后，滚轮上滑并增大视口高度，阅读位置保持稳定。
- 隔离实例中，在 390×844 和 768×800 视口触发视口尺寸事件，修复前阅读位置从 600px 回到 0，修复后保持在 600px。桌面 1280×900 的消息容器在两版均保持 600px。以上使用 Chromium 模拟，未做 iOS Safari 真机验证。

## 2026-12-03 交接原文分页补查（US-Q20）

- `go test -count=1 ./internal/threadread -run TestReaderPreservesFrozenScope` 在修复前复现分页请求携带空 `itemId`。
- 修复后，`go test -race -count=1 ./internal/threadread ./internal/transport ./internal/handoff` 通过。分页请求省略 `itemId`，按条目补查时保留指定 ID。

## 2026-12-09：同源多主机聚合与前端多主机切换（US-A12）

### 范围

- 新增 `US-A12`，故事总数由 268 增至 269，并更新 `docs/user-stories.md` 与 `docs/user-stories/access-and-sessions/connection-and-launch.md`。
- 将 `docs/user-stories/coverage.md` 的 K–R 组拆分至 `docs/user-stories/coverage/operations-and-clients.md`，同步更新 `docs/architecture.md`、`docs/architecture/layers.md` 与 `docs/deployment/configuration.md`。
- 阶段 1（后端同源聚合层）：
  - 新增 `[[hosts]]` 回环配置校验、`GET /api/hosts`、`GET /ws/hosts` 与 `internal/hostproxy` 远端会话观察器；
  - 实现 `/hosts/<id>/*` HTTP/WS 反向代理、下游凭据自动注入、`/local/*` 及控制面阻断、`/hosts/<id>/forward/{port}/` Cookie/前缀隔离，以及接入主入口单 Origin Web Push 的远端注意力转发。
- 阶段 2（前端多主机切换）：
  - 支持相对 `baseUrl`、`primaryApi` 与同源聚合认证继承、`/h/<hostId>/*` 路由前缀（本机保留 `/` 并兼容 `/h/local/...`）；
  - 新增 `HostSwitcher` 侧栏切换器与跨主机待关注徽章、离线主机恢复视图，以及 `web/public/sw.js` 的 `hostId` 通知跳转。

### 已执行验证与局限

- Go 竞态与契约测试：`go test -race ./internal/config ./internal/push ./internal/hostproxy ./internal/archtest`、`go test -race ./internal/api -run "TestMultiHost|TestWireSnapshots"` 与 `go test -race ./cmd/webmux -run "TestConfig|TestServe"` 全部通过。
- 全量静态、格式、架构与文档门禁：`make check`（含 `web build`、`format-check`、`docguard`、`persistence-check`、`check:test`、`vp lint`、`check:arch` 49/49、`go vet` 与 `golangci-lint` 0 issues）全部通过。
- 前端单元与浏览器组件测试：`pnpm --dir web test:unit` 98/98 文件共 1345 项通过；Chromium 浏览器测试 `HostSwitcher.test.ts`（2 项）与 `AppShell.test.ts`（23 项）通过。
- 局限：阶段 0（Windows 原生后端 `#874`）与阶段 3（`cmd/webmux-tray` 双后端联动）不在本次范围内；未执行原生 Windows + WSL 真机与实体移动设备点击验证。

## 2026-12-09：Markdown 裸 URL 自动链接边界修正（US-Q05、US-I16）

### 范围

- 对应更新 `US-Q05`（`docs/user-stories/hybrid-sessions/mode-and-timeline.md`）与 `US-I16`（`docs/user-stories/code-and-worktrees.md`），不新增或重编号故事，索引与总数不变：
  - 在 `web/src/domains/code/markdown-link.ts` 新增 `trimAutolinkUrl`，在 `web/src/domains/code/code-markdown.ts` 改用独立 `Marked` 实例自定义 GFM `url` 分词器，使聊天消息与 Markdown 文档预览共享同一套裸 URL 边界判定；
  - 裸 URL（`http(s)://`、`ftp://`、`www.`）在相邻的非 ASCII 字符（含中文标点、全角括号、中文正文与零宽空格）、非 RFC 3986 ASCII 分隔符（`` ` ``、`"`、`<`、`>`、`\`、`^`、`|`）前截断；
  - 同时截断未配对括号（`)`、`]`、`}` 及未闭合的 `(`、`[`、`{`）与 GFM 末尾标点/HTML 实体；保留 URL 内成对括号、显式 Markdown 链接与 `<...>` 自动链接，并恢复紧跟中文时的同源会话链接识别。

### 已执行验证与局限

- 前端单元测试：`pnpm --dir web test:unit` 98/98 文件共 1352 项通过（含 `test/markdown-link.test.ts` 新增 3 组 `trimAutolinkUrl` 用例）。
- 浏览器组件测试：`pnpm --dir web exec vp test run --config vitest.browser.config.ts test/browser/CodeMarkdownPreview.test.ts test/browser/CodeMarkdownDocument.test.ts test/browser/CodePanelMarkdown.test.ts test/browser/ChatView.test.ts` 4/4 文件共 67 项通过。
- 端到端测试：`pnpm --dir web exec playwright test test/e2e/markdown-preview.spec.ts` 2/2 通过（桌面与 iPhone SE）。
- 静态、构建、格式与文档守卫：`pnpm --dir web check`、`check:test`、`check:storybook`、`lint`、`check:arch`（49/49）、`make build`、`make docs-check` 与 `make format-check` 全部通过。
- 隔离实机视觉核对：分别以 `origin/main` 与本分支构建的独立 `webmux` 渲染同一 `PR-summary.md` 示例，在 `1280×900`、`768×800`、`390×844` 的深色与浅色主题采集前后对比截图（`.github/pr-assets/markdown-autolink-boundary/`），并在 `1280×720`、`390×844`、`375×667`、`320×568` 核对无横向溢出。
- 局限：仅在无头 Linux Chromium 中核对渲染与 DOM `href`/`target`/`rel`，未在真机浏览器中实际触发新标签页跳转或鼠标悬停/触屏交互。

## 2026-12-11：页面提示音与设备本地自定义音频（US-C06、US-C12、US-C20）

### 范围

- 新增 `US-C20`，更新 `US-C06` 与 `US-C12`，故事总数由 269 增至 270（C 组 20 条）；
- 同步更新 `docs/user-stories.md`、`docs/user-stories/access-and-sessions/workspace.md`、`docs/user-stories/coverage.md`、`docs/usage/attention.md`、`docs/deployment/pwa-and-push.md` 与 `docs/usage/sessions.md`：
  - 新增 `web/src/platform/audio-playback.ts`（Web Audio 懒创建、一次性交互解锁、统一 `GainNode` 音量控制、4 种 ≤ 2 秒零网络请求内置合成音色与连点试听停止上一段）；
  - 新增 `web/src/platform/attention-sound-store.ts`（IndexedDB 本地自定义音频 Blob 存储）；
  - 新增 `web/src/domains/notifications/attention-sound.ts`（关注分组、Zod 校验与逐项回退、1 秒批次紧急优先、32 条去重表裁剪、上传校验）；
  - 新增 `web/src/domains/notifications/attention-sound.svelte.ts`（跨标签页 `localStorage` + `BroadcastChannel` 按主机去重、未解锁标签页不抢占去重键、缺失回退默认音色）；
  - 接入 `attention-toast.svelte.ts`（新关注判定后、弹窗开关前触发，支持暂缓到期唤醒）、`features/entries/notifications.ts`（随 `notifications` 功能启停）及 `platform/storage.ts`（`attentionSound` 归入 `deviceScopedKeys`，去重键按主机隔离）；
  - 新增 `web/src/components/settings/AttentionSoundSettings.svelte` 并嵌入 `PushSettings.svelte`，补齐中英文 Paraglide 文案与 `web/stories/PushSettings.stories.ts`。

### 已执行验证与局限

- 全量静态、格式、架构与文档门禁：`make format`、`make check`（含 `web build`、`format-check`、`docguard`、`persistence-check`、`check:test`、`vp lint`、`check:arch` 49/49、`go vet`、`golangci-lint` 0 issues）通过。
- 前端单元与浏览器组件全量套件：`make test-frontend` 通过（Node 单元测试 99/99 文件共 1359 项、Chromium 浏览器测试 129/129 文件共 1077 项，含新增 `attention-sound.test.ts`、`AttentionSound.test.ts`、`AttentionSoundSettings.test.ts` 与扩展的 `AttentionToasts.test.ts`、`PushSettings.test.ts`）。
- Storybook 与端到端测试：`pnpm --dir web test:storybook` 143/143 通过；`playwright test test/e2e/push.spec.ts` 2 通过、2 按 iPhone SE iOS 规则跳过。
- 隔离实机多视口视觉核对：分别以 `origin/main` 与本分支构建的独立 `webmux` 在 `1280×900`、`768×800`、`390×844` 的浅色与深色主题采集前后对比截图（`.github/pr-assets/attention-sound/`），在 `320×568` 核对无横向溢出，并录制上传/选择/试听/删除完整交互 GIF。
- 局限：无头 Linux Chromium 无物理扬声器输出且 `hover` / `any-pointer: coarse` 默认未激活，实际人耳听感、真机 iOS Safari 锁屏/后台音频挂起及悬停/实体触屏交互未验证。

## 2026-12-11：轻量每会话 PTY Sidecar 跨重启保活（US-D03、US-K05–US-K07、US-K21、US-M07、US-M08）

### 范围

- 更新 `US-D03`、`US-K05`–`US-K07`、`US-K21`、`US-M07`、`US-M08` 以及 `docs/user-stories.md`、`docs/overview.md`、`docs/architecture.md`、`docs/persistence.md`、`docs/deployment/services.md` 与 `docs/deployment/configuration.md`，故事编号与总数（270）保持不变：
  - 抽取共享内核 `internal/ptycore` 与协议层 `internal/ptyproto`，实现轻量每会话托管进程 `internal/ptyd` 与隐藏子命令 `webmux ptyd`；
  - 新增 `pty_backend`（`"sidecar"` / `"inproc"`，Linux/macOS 默认 `"sidecar"`，Windows 固定 `"inproc"`），并将前端嵌入资源改为 `sync.OnceValue(s)` 懒加载；
  - 在 `internal/session` 实现 `runBackend` / `ptydBackend` 与 `Manager.ReattachAll`（含 15 秒控制权宽限、只读预览重建、运行期自动重连、停服前同步刷写侧信道摘要及 `ptydPID`+`ChildPID` 进程树识别）；
  - 重构 `cmd/webmux` 两阶段 `localRuntime` 与跨功能启动协同（持锁主实例在开放监听前完成接管与 `workspace.Reassociate`，降级实例回退 `inproc` 并跳过 `artifacts` 初始清扫与 `hybrid` 孤儿清理）；
  - 扩展停服契约（`killSessions`、`preservedSessions`）、`webmux stop --kill-sessions`（含在线/离线清理）与托盘停止/重启分离，更新 Linux `KillMode=process`、macOS `AbandonProcessGroup` 与 `launchctl bootout` 卸载轮询。

### 已执行验证与局限

- Go 竞态测试：`internal/ptycore`、`internal/ptyproto`、`internal/runtime`、`internal/config`、`cmd/internal/assemble`、`internal/ptyd`、`internal/session`（含 `TestPtyd` 5x 压力回归）全部通过。
- 服务与集成竞态测试：`internal/api`、`internal/client`、`internal/localclient`、`internal/tray`、`internal/service`、`internal/artifacts`、`internal/workspace`、`internal/hybrid`、`cmd/webmux` 通过。
- 跨进程重启与基线测试：`go test -race ./cmd/webmux -run TestPTYSidecar` 7/7 通过，10 会话 `ptyd` 平均 RSS 24.60 MiB、4 MiB 输出吞吐 21.66 MiB/s。
- 跨平台编译：`GOOS=windows GOARCH=amd64 go build`（`cmd/webmux`、`cmd/webmux-tray`、`cmd/webmux-windows`）与 `GOOS=darwin GOARCH=arm64 go build ./cmd/webmux` 通过。
- 端到端测试：`playwright test test/e2e/pty-sidecar-restart.spec.ts --project=chromium-desktop` 1/1 通过（首帧列表含工作树归属、`append` 增量续接、原控制端保留、无历史提醒误报、代码与上传目录完好）。
- 回归端到端测试：`playwright test test/e2e/worktrees.spec.ts --project=chromium-desktop -g "external"` 2/2 通过。
- 静态、格式、架构、持久化、文档与 OpenSpec 门禁：`make format`、`make check`、`openspec validate pty-sidecar-persistence --strict` 通过（`golangci-lint` 0 issues、`check:arch` 49/49、`docguard` 与 `persistence-check` 全绿）。
- 局限：真实 macOS launchd 与真实 systemd `--user` 会话内 cgroup 逃逸仅在单元测试与模拟夹具中验证，未在物理 macOS 宿主机或带用户级 systemd 守护进程的机器上实测。

## 2026-12-12：网页单屏初始化、本机免码直连与混合凭据认证（US-A02、US-A03、US-A11）

### 范围

- 重构 `internal/auth`、`internal/api`、`internal/contract`、`internal/wire`、`cmd/webmux` 与前端认证流程，更新 `US-A02`、`US-A03`、`US-A11` 与 `README.md`（故事编号与总数不变）：
  - `internal/auth`：引入 `uninitialized` / `local_only` / `ready` 三态、Argon2id 访问密码认证（锁外有界并发哈希与校验）、密码 Step-Up 与遗留 v1 `auth.json`（含 `onboardingCompleted`）兼容加载；
  - `internal/api`：新增 `loopback.go` 实现 `isDirectLoopback`（拦截代理转发头、`Via`、`X-Forwarded-*`、Relay 与公网 Host）和 `sameOriginLoopbackAllowed`（强制回环同源 `Origin` 与 `Sec-Fetch-Site`）；
  - `internal/api`：`127.0.0.1`/`[::1]`→`localhost` 无感 307 重定向（`no-store`），Step-Up 凭据错误返回 403 `invalid_step_up` 并保留会话；
  - `cmd/webmux`：新增 `--require-setup-code`（`[auth] require_setup_code`），统一启动输出 `http://localhost:<port>`，本机回环默认不要求终端抄码；
  - 前端：以单屏 `SetupPage.svelte` 替换 4 步 `OnboardingPage.svelte`（支持访问密码、Passkey、仅本机使用一步进入工作台）；
  - 前端：更新 `ConnectionGate.svelte` 支持混合凭据登录与 `local_only` 门禁提示，拆分 `SecuritySettings` 子组件支持 `local_only` 一键升级、密码管理与密码 Step-Up 回退。

### 已执行验证与局限

- 静态、格式、文档、持久化与架构门禁：`make format && make check` 通过（`svelte-check` 0 errors、`vp lint` 0 warnings、`check:arch` 49/49、`docguard` 通过、`golangci-lint run ./...` 0 issues）。
- 后端竞态测试：`go test -race ./internal/auth ./internal/config ./internal/archtest ./internal/docguard`、`go test -race ./internal/api -run "TestPasskey|TestLocalOnly|TestRemoteSetup|TestWireSnapshots"` 与 `go test -race ./cmd/webmux -run "TestAuthCLI|TestStart"` 全部通过。
- 前端单元测试：`pnpm --dir web exec vp test run --config vitest.config.ts` 99/99 文件（1360/1360 用例）通过。
- 端到端测试：`pnpm --dir web exec playwright test test/e2e/passkey-onboarding.spec.ts` 6/6 用例通过（覆盖 `127.0.0.1`→`localhost` 自动跳转、免码 Passkey 一键初始化、仅本机一键进入与设置页升级、密码初始化与输错 Step-Up 密码保留会话重试）。
- 多视口视觉核对：采集 `origin/main` 与本分支在 `1280×900`、`768×800`、`390×844` 浅/深色主题的前后对比截图（`.github/pr-assets/web-first-setup/`），并在 `320×568` 核对零横向溢出。
- 局限：无头 Linux Chromium 下 `hover` 与 `any-pointer: coarse` 为 false，悬停态、真机生物识别（Touch ID / Face ID / Windows Hello）及物理触屏未验证。

## 2026-12-15：NixOS 参考模块（US-K05）

### 范围

- 新增 `nix/nixos-module.nix`，flake 导出 `nixosModules.default`（别名 `nixosModules.webmux`），更新 `docs/deployment/nix.md`、`nix/README.md`、`downstream/README.md` 与 `downstream/ownership.json`，并更新 `US-K05` 的验收要点；故事编号与总数（270）保持不变。
- 模块选项为 `services.webmux`：
  - 默认包取 flake 的 `packages.<system>.webmux-acp`；
  - 以已存在的登录用户运行系统服务；
  - 首次启动用 `webmux config init` 生成 `stateDir/config.toml`，不重写已有文件；
  - 设置 `KillMode=process`、`TimeoutStopSec=15s`、`UMask=0077`；
  - 解析 `$SHELL` 与系统/用户 profile 到 PATH，并支持 `/var/lib/<name>` 与其他 `stateDir` 路径；
  - `acpAgents` 结构化声明外部 ACP agent，过滤空 `connector`/`launcher`/`pretrust` 字段后渲染为 `WEBMUX_ACP_AGENTS`。

### 已执行验证与局限

- 模块评估：以最小 NixOS 配置评估 `services.webmux`。
  - 默认值：`KillMode=process`、`TimeoutStopSec=15s`、`UMask=0077`、`Type=exec`、`User=alice`。
  - 环境：`HOME=/home/alice`、`SHELL=/run/current-system/sw/bin/bash`、`XDG_STATE_HOME=/var/lib/webmux`。
  - 状态目录：`StateDirectory=["webmux"]`、`StateDirectoryMode=0700`；`ExecStart` 监听 `127.0.0.1:7681`。
  - 自定义 `stateDir=/persistent/var/lib/webmux` 时得到 `ReadWritePaths=["/persistent/var/lib/webmux"]`。
  - `acpAgents.connector-test` 渲染出 `WEBMUX_ACP_AGENTS`，命令保留 `match`/`acp`/`resume` 与 `connector` 字段，未设置 `acpAgents` 时环境不含该变量。
- flake 评估：通过 `builtins.getFlake` 评估 `nixosModules.default`，确认模块导出名 `default`/`webmux`，服务包为 `webmux-acp`，`KillMode=process`；`ExecStart` 使用 flake 包的 store 路径。
- 门禁：`nixfmt --check nix/nixos-module.nix flake.nix`、`go test ./internal/docguard ./downstream`、`go run ./downstream` 与 `git diff --check` 通过。
- 局限：未在本机执行 `nixos-rebuild switch` 或真实 systemd 服务重启验证，也未重新构建未改动的 `webmux-acp` 包；模块仅完成评估与静态门禁。
