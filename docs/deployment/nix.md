# Nix 打包与 NixOS 模块

`webmux-acp` 由本仓库根目录的 flake 构建，derivation 位于 `nix/webmux-acp.nix`，不再由 NUR 提供。它属于下游特性 `WM-DS-05`，与 Go overlay 一样受 [`downstream/ownership.json`](../../downstream/ownership.json) 治理。

## 构建

在本仓库：

```sh
nix build -L .#webmux-acp
out=$(nix build --no-link --print-out-paths .#webmux-acp)
$out/bin/webmux --version
```

源码取 flake 的 `self`，因此构建的是当前检出的提交。`nix-config` 通过 flake input 使用它，并设置 `inputs.nixpkgs.follows = "nixpkgs"`，与系统共用同一份 nixpkgs。

## 升级

- upstream 基线变化时更新 [`nix/webmux-acp.nix`](../../nix/webmux-acp.nix) 中的 `version`。
- `vendorHash` 跟随 `go.mod` / `go.sum`，`webPnpmDepsHash` 跟随 `web/pnpm-lock.yaml`；从构建报错里取新值，不要猜。
- `checkPhase` 的每个 `go test -run` 名称都必须仍存在；测试改名后过滤器会匹配不到任何用例，而 `go test` 仍然退出 0。用 `grep -rhoE '^func Test[A-Za-z0-9_]+' --include='*_test.go' .` 与包内名称求差集。
- `TestDeclaredAgentOverForeignSignal` 在没有 machine identity 的环境会 skip；Nix 构建通过只证明纯逻辑，切换证据要在真实主机上运行。
- 产物仍只有上游 `cmd/webmux` 主程序；包名差异不改变 CLI 接口。

## NixOS 模块

flake 通过 `nixosModules.default`（别名 `nixosModules.webmux`）导出 [`nix/nixos-module.nix`](../../nix/nixos-module.nix)，作为 NixOS 部署参考。模块把部署约束写进选项与服务单元：

- 服务以已存在的登录账户运行（`services.webmux.user`），不创建专用系统账户；会话继承该账户的 HOME、agent 登录与 profile。
- 首次启动执行 `webmux config init` 生成含凭据的 `config.toml`，之后的激活不重写该文件；重置凭据需要手动删除 `stateDir/config.toml`。
- `KillMode=process` 让 systemd 只停止 `webmux serve`，普通 PTY Sidecar 会话在服务重启后继续存活并被新进程接管；`TimeoutStopSec=15s`、`UMask=0077` 与上游服务模板一致。
- 默认监听 `127.0.0.1:7681`；改为 `0.0.0.0` 时用防火墙或可信 VPN 限制来源，访问凭据仍是唯一认证。
- 服务 PATH 包含 git、ssh、系统与用户 profile 以及 `/run/wrappers`，`$SHELL` 从 NixOS 用户配置解析为可执行路径。
- `services.webmux.acpAgents` 用结构化选项声明外部 ACP agent（`title`、`icon`、`processExecutables`、`commands[].{match,acp,resume,launcher,connector,pretrust}`），模块过滤空字段后渲染为 `WEBMUX_ACP_AGENTS`；已有 `environment.WEBMUX_ACP_AGENTS` 时不要同时设置 `acpAgents`。

flake 使用示例：

```nix
{
  inputs.webmux.url = "github:desktop-tools-which-may-be-useful/webmux/<branch-or-commit>";
  # ...
  modules = [
    inputs.webmux.nixosModules.default
    {
      services.webmux = {
        enable = true;
        user = "alice";
        # host = "0.0.0.0";
        # port = 1109;
        # openFirewall = true;
        # acpAgents.example-acp = { ... };
      };
    }
  ];
}
```

主要选项：`package`、`user`（必填）、`group`、`host`、`port`、`stateDir`、`extraArgs`、`environment`、`acpAgents`、`openFirewall`。

直接导入 `nix/nixos-module.nix` 而不经过 flake 包装时，需要显式设置 `services.webmux.package`。

模块管理的是系统级 `webmux.service`，不是 `webmux service install` 写入的用户服务。
用 `systemctl status webmux` 与 `journalctl -u webmux` 查看状态，状态目录位于 `stateDir`（默认 `/var/lib/webmux`）。
