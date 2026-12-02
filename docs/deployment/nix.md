# Nix 打包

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
