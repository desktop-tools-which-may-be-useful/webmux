# 混合会话支持的 agent 与连接器

本页说明哪些 agent 能在聊天视图与终端之间切换、启动命令要满足什么条件，以及 Codex CLI 与 Claude Code 聊天端连接器的安装方法。

日常的开启、切换与恢复操作见 [混合会话](../hybrid-sessions.md)。

## 支持的 agent 与已验证版本

| Agent                    | 聊天端                                                                  | 已验证版本                                   |
| ------------------------ | ----------------------------------------------------------------------- | -------------------------------------------- |
| OpenCode                 | 无需另装                                                                | 2.1.4（2.2.0 参数相同）                      |
| omp                      | 无需另装                                                                | 18.13.1                                      |
| Codex CLI                | 需另装第三方适配器 [codex-acp](#codex-cli-与-codex-acp)                 | Codex CLI 0.165.0，codex-acp 2.3.0           |
| Claude Code              | 需另装第三方连接器 [claude-agent-acp](#claude-code-与-claude-agent-acp) | Claude Code 2.1.316，claude-agent-acp 0.99.1 |
| Antigravity CLI（`agy`） | 无需另装                                                                | 1.4.12                                       |
| Qoder 与 QoderCN         | 内置 `--acp` 标志启动 ACP，无需额外连接器                               | —                                            |
| Kimi Code CLI            | 内置 `acp` 子命令启动 ACP，无需额外连接器                               | 2.5.2                                        |
| Devin CLI                | 内置 `acp` 子命令启动 ACP，无需额外连接器                               | 3000.12.57                                   |

- 更低版本只在聊天视图显示提示，不阻止切换。
- 更高版本不自动视为已验证。
- 连接器未安装时，“聊天 | 终端”控件的聊天端禁用并显示原因，终端端照常使用。

## 外部 ACP agent

没有内置适配器的 ACP agent 可以通过 `WEBMUX_ACP_AGENTS` 声明。WebMux 把每条声明当作不透明的完整 argv：它不会拆解包装器语义，也不会在其它参数中扫描 agent 名。

- JSON 顶层键是稳定的 agent ID，与启动命令、ACP 命令和进程名相互独立。
- `processExecutables` 必须明确列出 TUI 实际运行的原生进程 basename；稳定 ID 不会隐式成为进程名或可执行文件名。
- `commands` 中每项同时声明：
  - `match`：允许开启混合模式的完整内层启动 argv；第一个 token 按 basename 匹配，因此 `/opt/bin/acme-run` 可匹配 `acme-run`，其余 token 与数组长度必须完全相同；
  - `acp`：启动 stdio ACP server 的完整 argv；
  - `resume`：恢复 TUI 的完整 argv 前缀，WebMux 在末尾追加 session ID；
  - `launcher`：可选；仅当包装器保持为 PTY 根进程、原生 agent 是它唯一匹配的直接子进程时填写；
  - `connector`：可选；仅用于单独安装的 ACP 程序之存在性检查、安装提示与版本提示，不改写 `acp` argv；
  - `pretrust`：可选；该 agent 自己的幂等文件夹信任命令。`agent_pretrust` 开启时 WebMux 在 ACP 启动前于会话目录执行一次。
    WebMux 不知道任何存储格式；失败只记日志，agent 保留自己的信任提示或报错；主目录、其上级与根被拒绝。
    CodeArts 一类非 TTY 下直接以 `Folder not trusted` 退出的内核靠它接入；沙箱化多实例把 `multi-instance <app> <n>` 前缀写进该 argv，命令即在实例沙箱内执行。
- argv 以结构化数组执行，不拼接 shell 字符串；普通参数可以是空字符串、含空格或以 `-` 开头。
- 终端信号播报其它 agent 的身份时，本会话以声明进程运行的 agent 判定：切换资格继续按该声明的 argv 计算，会话 ID 取 `session/list` 结果，信号里的会话 ID 不采用。
- “加载 shell 启动文件”的 Bash/Zsh 外层不写入 `match`。WebMux 精确匹配其内层 argv，并在 TUI、ACP 与 resume 之间保留原来的外层形式；ACP 仍通过 fd 3 隔离启动文件输出。
- 额外参数、不同的包装器参数或不同的实例值都不会前缀匹配；需要另加一条完整 binding。
- 声明 agent 与内置适配器一样，在 initialize response 顶层 `_meta.steering.supported` 为 true 时通过 `_session/steering` 支持插话，并收到 `_meta.steering.idleBehavior=promptRequired` 的竞态约定；不支持或未声明的 agent 不显示插话能力。

例如：

```json
{
  "acme": {
    "title": "Acme Agent",
    "icon": "terminal",
    "processExecutables": ["acme-native"],
    "commands": [
      {
        "match": ["acme-run", "--profile", "work"],
        "acp": ["acme-bridge", "serve", "--stdio"],
        "resume": ["acme-run", "--profile", "work", "--resume"],
        "connector": {
          "executable": "acme-bridge",
          "title": "Acme ACP bridge",
          "installCommand": "npm install -g acme-bridge",
          "docsUrl": "https://example.com/acme-bridge",
          "verifiedVersion": "1.2.0"
        }
      }
    ]
  }
}
```

`connector` 为 `null` 或省略表示 `acp` 命令不需要 WebMux 检测另装程序。完整配置、加载规则和服务安装注意事项见[配置](../deployment/configuration.md#外部-acp-agent)。

## 启动命令兼容要求

能开启混合模式的命令需满足以下全部条件：

- 直接执行 `opencode …` / `omp …` / `codex …` / `claude …` / `agy …` / `qodercli …` / `kimi …` / `devin …`，或用“加载 shell 启动文件”保存的 Bash/Zsh 包装。
  - 其他 shell 包装与 `env` 前缀不受支持。
- 不能在命令里指定工作目录，请在新建会话时选择目录。受影响的参数：
  - OpenCode 的位置参数；
  - omp 的 `--cwd`；
  - Codex 的 `-C`/`--cd` 与 `--worktree`；
  - Claude Code 的 `-w`/`--worktree` 与 `--tmux`；
  - Kimi 的 `--environment-cwd`；
  - Devin 在 `--` 之前的位置参数（`--` 之后的文本是初始提示，允许保留）。
- 不能使用让两端看到不同会话库的参数：
  - omp 的 `--session-dir`、`--no-session`；
  - OpenCode 的 `--server`；
  - Codex 的 `--remote`；
  - Claude Code 的 `--no-session-persistence`、`--environment`；
  - Antigravity CLI 的 `--project`、`--new-project`；
  - Kimi 的 `--environment`；
  - Devin 的 `--cloud` 与 `--config`。
- 不能使用不启动交互界面的参数（`-p`/`--print`、`--version`、非交互子命令等）。
- 不能使用打开已有会话的参数（`codex resume`/`fork`、Claude Code 的 `--continue`/`--resume`/`--session-id`、Devin 的 `-c`/`--continue` 与 `-r`/`--resume` 等）。
- Claude Code 的 `CLAUDE_CONFIG_DIR` 与 Kimi 的 `KIMI_CODE_HOME` 可在启动配置环境中设置，两端会使用同一个配置目录。
- Kimi 的 `-c`/`--continue`、`-S`/`--session` 会作为旧会话选择参数丢弃，不会进入新的恢复或 ACP 命令；`--agent`/`--agent-file` 也不会与恢复参数一起保留。

## 识别 agent 会话

切到聊天前，webmux 需要得到 agent 会话 ID，并确认 agent 的会话列表能查到它。

- OpenCode、omp、Codex、Claude Code、Antigravity CLI、Qoder、QoderCN、Kimi 与 Devin 都要在发出首条消息后，`session/list` 才包含可加载的会话。
- 各 agent 的会话 ID 来源：
  - Codex：它打开的写锁文件（`$CODEX_HOME/thread-writer-locks/`）；
  - Claude Code：进程注册记录，见 [会话识别与占用检测](#会话识别与占用检测)；
  - Antigravity CLI：注入的会话级 `--settings` `title` 钩子向控制终端上报 `OSC 7501` 子记录与 `conversation_title` 对应的 `OSC 2` 窗口标题；
  - Kimi：不把 OSC 7501 子记录当作会话 ID，使用同一 cwd 下的 `session/list` 候选；根记录 `app=kimi-code` 或原生 `kimi` 根进程用于识别 agent。
  - Devin：OSC 7501 根记录 `app=devin` 只上报状态、不含会话 ID，使用同一 cwd 下的 `session/list` 候选；该记录用于识别 agent。
- 读不到时按本次 TUI 启动后更新过的会话判定，有多个候选时让你选择。
- 只在 TUI 中使用、尚未切到聊天便归档的记录，恢复时按原记录创建时间重新判定候选：唯一候选直接恢复，多个候选先由你选择，没有候选才开始新对话。
- 由 webmux 切换或恢复打开的 TUI 直接沿用它恢复的会话 ID，不必先发消息就能切回。
- 为了核对，webmux 会短暂启动一次 agent 只列出会话，在会话 ID 变化后、切换前以及有限次的标题/瞬时错误补探时进行。这次启动的副作用：
  - omp 每次启动会写 presence 文件并可能检查更新；
  - OpenCode 会拉起私有服务；
  - Codex 的 codex-acp 冷启动约 2.5 秒。

## Antigravity CLI（agy）

- 每次启动或恢复 `agy` TUI 时，WebMux 注入会话级 `--settings` `title` 钩子：在向控制终端上报 `OSC 7501` 会话 UUID 的同时，将 `conversation_title` 作为 `OSC 2` 窗口标题写入控制终端（为空时清空上一会话标题，不向标准输出打印内容）。
- 切换与恢复期间沿用当前 agent 会话标题，直到终端再次上报新标题；若新对话（含 `/new`）的钩子未携带 `conversation_title`，WebMux 在首轮进入运行以及已列出但仍为占位标题时执行有限次 `session/list` 补探以同步会话标题。
- agy 在后台命令完成后，可能要到下一次 prompt 才补发工具状态与结果。WebMux 在本回合新启动的进程退出且连续两次静默轮询后，自动发送英文消息，要求 agy 检查并汇报最新后台状态，通过正常 ACP 更新刷新工具行与回复。
- 这个自动检查只用于 agy，会产生一次额外模型调用；Kimi 和其他 agent 在进程退出后直接按提醒策略完成，不额外发起回合。

## Kimi Code CLI

- 聊天端直接运行同一服务用户的 `kimi acp`，复用其登录状态和 `KIMI_CODE_HOME`，不自动登录或注销；命令菜单隐藏 `/login` 与 `/logout`。
- 启动参数不会透传给 ACP 子命令。`-m`/`--model` 映射模型，`--auto`、`--yolo`、`--plan` 映射同名模式，同时给出多个时 `--plan` 优先；`--skills-dir` 与 `--add-dir` 会列为聊天端不生效。
- 冷 `session/load` 与 `session/resume` 后，模型与思考等级由 Kimi 保留，WebMux 只重应用记录的模式。底层模式已生效时，无论冷恢复还是手动选择，`Already in <mode> mode` 都按幂等成功处理并显示目标模式，其他配置错误照常提示。
- Kimi 2.5.2 从聊天切到终端时会保留 ACP 环境绑定，导致恢复后丢失 Bash、Edit 等工具。WebMux 在启动终端前进行以下兼容处理：
  - 只把当前会话事件日志中的 `acp:<会话ID>` 绑定改为 `local`，其他事件保持不变；
  - 在 `wire.jsonl` 旁保存首次修改前的 `wire.jsonl.before-local-binding` 备份；
  - 没有事件日志的旧实现保持原行为，更新失败则取消终端启动并回滚。
- 崩溃重连使用无历史回放的 `session/resume`；Kimi 不支持插话，回合中发送的消息进入通用队列。
- 浏览器草稿和 API 向任何终端提交文本与 Enter 时，都在同一回执内至少分隔 200ms（见 [会话输入](../protocol/http-sessions.md#输入与中断)），Kimi 档案也声明了这一间隔，避免连续写入被当作粘贴内容；延迟期间输入锁继续阻止其他输入交错，空正文只发 Enter 时不等待。
- `agent_pretrust` 开启时为首次启动注入 `KIMI_CODE_TRUST_WORKSPACE=1`，恢复 TUI 与 ACP 继承同一环境；它只信任当前工作区，不写持久配置，详见 [文件夹信任预写](../cli-agents.md#文件夹信任预写)。

## Devin CLI

- 聊天端直接运行同一服务用户的 `devin acp`，复用其登录状态与配置，不自动登录或注销；命令菜单隐藏 `/login` 与 `/logout`。
- 首次进入聊天端时按启动参数设置模型与模式：`--model` 映射模型；`--permission-mode accept-edits`/`smart`/`dangerous` 映射同名模式（`dangerous` 对应 `bypass`），`auto` 没有对应会话模式、与其他不可映射参数一起列为“聊天端不生效”。
- Devin 会话按进程持锁：`session/load` 可能返回 `session_locked` 错误并附带持锁进程 PID。持锁进程已退出时 WebMux 发送带 `cognition.ai/force` 的 `session/close` 释放锁后重试；进程仍存活时按“会话已被其他写入端打开”提示，PID 只用于本端判断不进入界面。
- Devin 不支持 `session/resume`（返回方法不存在），崩溃重连使用完整回放的 `session/load`。
- 版本核对使用 `devin --version` 输出；ACP 握手返回的 `agentInfo.version` 恒为 `0.0.0-dev`，不代表已安装版本。
- `agent_pretrust` 开启时预写 `$XDG_DATA_HOME/devin/cli/trusted_workspaces.json`，详见 [文件夹信任预写](../cli-agents.md#文件夹信任预写)。

## Codex CLI 与 codex-acp

Codex CLI 没有自己的 ACP 模式，聊天端由第三方适配器 [codex-acp](https://github.com/agentclientprotocol/codex-acp) 提供，需要在服务器上另外安装（需要 Node）：

```sh
npm install -g @agentclientprotocol/codex-acp
```

### 安装检测

- webmux 不会自动安装或临时下载它。
- 每次启动聊天端之前（从聊天开始、切到聊天、恢复到聊天与重连）都按启动配置的写法检查它能否找到：
  - 直接执行时查启动配置环境的 `PATH`；
  - “加载 shell 启动文件”时经同一 Bash/Zsh 包装执行 `command -v`。
- 没有安装时不启动任何聊天端进程，终端端照常使用。
  - 页面显示“未安装 Codex ACP 适配器（codex-acp）”、可复制的安装命令与说明链接。
  - 安装后 30 秒内自动重新检测，无需刷新。

### 与终端端的对应

- 聊天端通过 `CODEX_PATH` 使用终端端同一个 `codex`，并设置 `NO_BROWSER=1`；启动配置已设置同名变量时以配置为准。
- 首次切到聊天时，按启动参数设置模式、模型与推理强度，之后每次加载都重新应用：
  - `--dangerously-bypass-approvals-and-sandbox` → 完全访问，`--approve-for-me` → 自动审查，`-s read-only` / `-s workspace-write` → 同名模式；
  - `-m` → 模型，`-c model_reasoning_effort=…` → 推理强度；
  - `--search`、`--profile`、`--enable` 等参数在聊天端不生效，页面会列出。
- 聊天视图的命令菜单不提供 `/logout`（它会注销服务用户的全局 Codex 登录）。

## Claude Code 与 claude-agent-acp

Claude Code 没有原生 ACP 模式，聊天端由第三方连接器 [claude-agent-acp](https://github.com/agentclientprotocol/claude-agent-acp) 提供。服务器需要 Node.js 22 或更高版本，并另外安装连接器：

```sh
npm install -g @agentclientprotocol/claude-agent-acp
```

### 安装检测与版本

- webmux 不会自动安装 Node 或连接器，也不会用 `npx` 临时下载。
- 每次启动聊天端之前都按启动配置的 PATH 与 Bash 包装检查 `claude-agent-acp`。
- 未安装时不启动 ACP 进程，终端端照常使用，页面显示可复制的安装命令；安装后 30 秒内自动重新检测。
- 安装命令跟随 npm `latest`，不是固定版本。
- 本次实测基线是 Claude Code 2.1.316 与连接器 0.99.1，不代表最低版本或对未来 `latest` 的兼容承诺；旧版只提示，新版仍需重新验证。
- WebMux 与连接器使用 ACP v1，不启用实验性的 v2。
- 行为基线来自 Linux 原生 Claude Code 与当前 API key/第三方 provider 的真实探测。
- npm 启动器、macOS 与订阅登录未在该基线中实测，不应视为已完成这些平台或账号矩阵的验收。

### 登录与凭据

- 聊天端通过 `CLAUDE_CODE_EXECUTABLE` 使用终端端同一个 `claude`；启动配置已设置该变量时以配置为准。
- 两端还复用同一服务用户、`HOME`、`CLAUDE_CONFIG_DIR` 与环境优先级。
- 现有订阅登录、API key、OAuth token 与第三方 provider 可继续由 Claude Code 自己使用。
- webmux 不新增或保存凭据，不在聊天端登录或注销，命令菜单隐藏 `/login` 与 `/logout`。认证失败时切到终端登录。

> [!WARNING]
> 技术上复用现有登录不等于授予其他分发形态的订阅使用权。
> 部署者应确认服务账号对 Linux 凭据文件或 macOS Keychain 的访问权限，并自行确认实际使用方式符合 Claude 订阅与服务条款；webmux 不作法律或许可判断。

### 模型、推理强度与模式

- 首次进入聊天端时，从 `--model`、`--effort` 与权限参数设置模型、推理强度和模式。
  - `--permission-mode manual` 对应 ACP 的 `default`；
  - `--dangerously-skip-permissions` 优先映射为 `bypassPermissions`；
  - 其他保留但不能映射的参数会列为“聊天端不生效”。
- 冷 `session/load` 与 `session/resume` 后都重新应用记录的模型和推理强度。
- 模式以连接器从会话恢复的实际值为准，不用旧启动参数覆盖；连接器回退 `auto` 或 `bypassPermissions` 时，界面显示实际模式与通知。
- 0.99.1 声明图片、嵌入资源和插话能力，沿用通用附件与队列管线。
- 空闲时插话返回 `promptRequired`，消息回到队列而不会启动 webmux 未跟踪的回合。

### 会话识别与占用检测

- Claude Code 的主身份来源是 `<CLAUDE_CONFIG_DIR>/sessions/<pid>.json`（未设置时为 `~/.claude`），不是 transcript JSONL。
- 该注册格式未文档化，因此采用前会核对实际 agent 的 PID、UUID、规范化 cwd、进程启动标识与 PID domain：
  - 原生 Linux 直接核对根进程；
  - npm `node` 启动器核对直接 Claude 子进程。
- 原生安装器的磁盘可执行文件可能以版本号命名（例如 `2.1.316`），进程匹配覆盖这种名称，但启动命令仍按 `claude` 识别。
- 注册记录随身份观察重读，以跟踪 TUI 内的 `/new` 与 `/resume`。首条消息前即使已有 UUID，也仍受 `session/list` 门槛限制。
- 注册记录缺失、不可读或验证失败时，改用同一 cwd 下、本次 TUI 启动后更新的 `session/list` 候选；没有候选时不能切换，多个候选时由你选择。
- webmux 也会扫描同配置目录的有效注册记录，尽力发现其他仍在运行的 Claude 进程是否持有同一会话。
  - 当前进程、已退出进程与启动标识不匹配的陈旧记录不算占用。
- 注册记录只由声明该能力的混合会话按既有观察节奏读取，普通 Shell 中手动运行 Claude 不会触发扫描。
- 读取有频率、64 KiB 单条与 256 条扫描上限。
- 注册路径、PID、进程启动标识、记录正文与凭据不进入 REST/WebSocket 负载、混合记录或日志，客户端只看到解释后的 agent 名、会话 ID 与通用错误。
