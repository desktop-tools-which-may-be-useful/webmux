# Downstream Overlay

This directory isolates fork policy from upstream WebMux files. The overlay is one reviewed commit range from the pinned upstream base in [`ownership.json`](ownership.json) to `HEAD`.

## Features

| ID         | Feature                           | Status             | Removal condition                                                                                               |
| ---------- | --------------------------------- | ------------------ | --------------------------------------------------------------------------------------------------------------- |
| `WM-DS-01` | External ACP agent declarations   | `active`           | Upstream includes an equivalent supported declaration mechanism and regressions.                                |
| `WM-DS-02` | Tri-state terminal→chat switching | `pending-upstream` | Upstream includes equivalent behavior and regressions.                                                          |
| `WM-DS-03` | Downstream ownership governance   | `active`           | The repository no longer carries a downstream overlay.                                                          |
| `WM-DS-04` | Generic ACP history source        | `active`           | Upstream provides an equivalent generic ACP handoff source backed by its own bounded history, with regressions. |
| `WM-DS-05` | Downstream Nix packaging          | `active`           | Upstream ships an equivalent flake/package that this repository can consume directly.                           |

## WM-DS-01

**External ACP agent declarations.**

The committed overlay adds strict, bounded `WEBMUX_ACP_AGENTS` declarations for ACP agents without built-in adapters. It owns the declaration parser, the external-agent profile, and their process regressions. Integration still patches upstream command wiring, the launch and hybrid services, their tests, and the user documentation.

Declared agents use the same `_session/steering` extension as the built-in adapters when their initialize response advertises `_meta.steering.supported`, with the `promptRequired` idle-race convention.

A command binding may declare an optional `pretrust` argv: the agent's own idempotent folder-trust command. When `agent_pretrust` is on, the hybrid service runs it once in the session's directory and launch environment before an ACP sidecar starts (create, switch probe, options probe, reconnect). WebMux owns only the decision and the execution — never the storage format; a failure is logged and the agent keeps its own trust prompt or error. The same home/ancestor/root guard as the built-in pre-launch records applies.

## WM-DS-02

**Tri-state terminal→chat switching.**

The committed fix distinguishes a busy terminal turn, an idle turn, and an unknown heuristic wait. It preserves structured blocked/question/permission interventions during startup quiet, serializes switch answers through the actor so the first answer wins, and keeps CLI and frontend choice phases aligned. Current clients opt in to the new unknown-state choice phase on the initial switch request; clients without that capability retain the interrupt-first flow and never receive an unknown phase. Its `pending-upstream` status means the behavior is active downstream while an equivalent upstream implementation is still absent.

Its fork-owned files and every upstream-owned integration path are classified under `WM-DS-02` in `ownership.json`: `switch_choice.go` holds the new state and answer handling, `session_view_test.go` covers the CLI, and `switch_interrupt.go` is upstream's terminal-interrupt half of `switch.go` since the v0.20.0 base, where the overlay re-applies only the tri-state answer validation in `choose`. A mixed path may be listed by several features when the classification agrees.

Remove this feature only when upstream includes equivalent behavior and regressions, then delete its overlay hunks and drop the manifest entry in the same rebase or commit.

## WM-DS-03

**Downstream ownership governance.**

The governance feature owns this directory and its independent CI workflow, and carries the pointer to this guide in [docs/agent-rules.md](../docs/agent-rules.md). `AGENTS.md` keeps a hard 10 KiB budget for upstream rules with only tens of bytes free, so the pointer lives in the index it already links instead of the root guide. Downstream lifecycle and ownership rules stay outside upstream-owned architecture and documentation guards.

## WM-DS-04

**Generic ACP history source.**

WebMux already translates ACP `session/update` events into its chat timeline, but keeps them only in memory. For agents without a native store reader — externally declared ACP agents and WebMux's own bridges — the handoff preview failed with `native history source unavailable`.

The overlay buffers the exportable part of each turn (user/agent text with attachments, merged tool calls, the latest plan; replay and thoughts excluded) and appends it once per turn to one append-only JSONL per agent session under `state_dir/hybrid-history/`. The file name is a digest of the agent session ID. `internal/agent/acp/history` reads that file through `historysource.ReadJSONL`, so the generic source gets the same cursor, fingerprint and byte/record bounds as native readers. `historyimport` uses it only when the agent has no native reader, and its discovery results are filtered to the requested agent.

`internal/hybridhistory` owns the isolated file writes; `internal/hybrid` only translates events. The storage is a reviewed persistence exception, not a versioned JSON preference store.

Remove this feature when upstream ships an equivalent generic ACP handoff source with regressions.

## WM-DS-05

**Downstream Nix packaging.**

`webmux-acp` is built from this repository by the root `flake.nix` and `nix/webmux-acp.nix`. The derivation builds the frontend bundle and the Go binary from `self`, applies the curated downstream check phase, and is consumed by nix-config as a flake input with its own nixpkgs. It used to live in the NUR as an override of the base `webmux` package; keeping it here makes the package version follow the overlay commit and keeps packaging changes under the same ownership check as the Go diff.

The flake also exports `nix/nixos-module.nix` as `nixosModules.default` (alias `nixosModules.webmux`) for NixOS deployments. It runs as an existing login user, seeds the config once, resolves the user's shell and profiles, sets `KillMode=process` so ordinary PTY Sidecar sessions survive a service restart, and renders external ACP agent declarations from `services.webmux.acpAgents` into `WEBMUX_ACP_AGENTS`.

Remove this feature when upstream ships an equivalent flake/package and nix-config can consume it directly.

## Ownership model

[`ownership.json`](ownership.json) classifies every path changed between `upstreamBase` and `HEAD`:

- `ownedFiles` names files absent at the pinned upstream base and maintained by this fork; `ownedPrefixes` covers a reserved downstream namespace.
- `mixedFiles` names files that exist upstream and contain downstream changes. The file remains upstream-owned; only the overlay hunk is downstream-specific.

The manifest tracks committed history, not the working tree. During this initial bootstrap, the repository-level check is expected to fail until the governance files and manifest are committed together because `HEAD` has no manifest. After bootstrap, dirty edits remain intentionally invisible; their path classifications become enforceable as soon as they are committed.

## Update workflow

1. Read [`AGENTS.md`](AGENTS.md) before changing an owned or mixed path.
2. Keep feature prose and lifecycle decisions in this file. Keep the agent guide short.
3. Add or remove manifest paths atomically with the commit that changes the overlay path set. Keep feature IDs and path arrays sorted.
4. Run `go test ./downstream`. These tests use temporary Git repositories and also prove that dirty files are ignored while an unclassified committed file fails.
5. Run `go run ./downstream` against committed history. A clean result means the pinned base belongs to the trusted `refs/remotes/upstream/main` history, is an ancestor of `HEAD`, and every committed overlay path has one consistent classification.

## Rebase workflow

1. Decide whether each downstream feature remains, moves upstream, or is removed under its stated condition.
2. Rebase onto the new upstream commit and update `upstreamBase`.
3. Resolve `mixedFiles` as upstream-owned files; reapply only the downstream behavior that remains necessary.
4. Reconcile every added/modified path in `ownership.json`, then run both checks.
5. Review the resulting upstream-base-to-HEAD diff. Do not use broad globs, whole-file hashes, or merge drivers that hide upstream changes.
