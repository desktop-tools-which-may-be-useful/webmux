# Downstream Nix packaging and NixOS module

`webmux-acp` is built from this repository by the flake at the repo root. The
derivation lives here, not in the NUR; it is downstream feature `WM-DS-05` in
[`downstream/ownership.json`](../downstream/ownership.json) and follows the same
rebase and review rules as the Go overlay.

The cross-repository ACP requirements (`WM-ACP-*`, `PKG-*`) remain the single
source in the NUR:
<https://github.com/DataEraserC/nur-packages/blob/main/pkgs/uncategorized-DataEraserC/_docs/webmux-codebuddy-acp-requirements.md>.
Read them before changing the package or its consumers.

## Build

```sh
nix build -L .#webmux-acp
out=$(nix build --no-link --print-out-paths .#webmux-acp)
$out/bin/webmux --version
```

The source is `self`, so the build uses the checked-out commit. `nix-config`
consumes the flake input with `inputs.nixpkgs.follows = "nixpkgs"` and its own
pinned nixpkgs.

## Updating

- Bump `version` in [`webmux-acp.nix`](webmux-acp.nix) when the upstream base
  changes.
- `vendorHash` follows `go.mod` / `go.sum`; `webPnpmDepsHash` follows
  `web/pnpm-lock.yaml`. Take the new value from the build error rather than
  guessing.
- Keep every `go test -run` name in `checkPhase` existing. A renamed test makes
  the filter match nothing, and `go test` still exits 0; compare the names with
  `grep -rhoE '^func Test[A-Za-z0-9_]+' --include='*_test.go' .`.
- `TestDeclaredAgentOverForeignSignal` skips without a machine identity. A green
  Nix build only proves the pure logic; run it on a real host for switch
  evidence.
- The package exposes only the upstream `cmd/webmux` binary. The overlay's
  external ACP, hybrid-session and ownership behavior is covered by the
  `checkPhase` above.

## NixOS module

The flake exports [`nixos-module.nix`](nixos-module.nix) as `nixosModules.default`
(alias `nixosModules.webmux`) as a reference deployment for NixOS:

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
      };
    }
  ];
}
```

The module runs as an existing login account (sessions need its HOME and agent
logins), seeds `stateDir/config.toml` once with `webmux config init`, sets
`KillMode=process` so PTY Sidecars survive service restarts, and defaults to
loopback `127.0.0.1:7681`. External ACP declarations use the structured
`services.webmux.acpAgents` option, which renders `WEBMUX_ACP_AGENTS`; a direct
import without the flake wrapper requires `services.webmux.package`. It manages
a system `webmux.service`, not the user service written by
`webmux service install`. Deployment details and options are in
[docs/deployment/nix.md](../docs/deployment/nix.md#nixos-模块).
