<script lang="ts">
  import type { BranchOperation } from "../../domains/workspace/branch-actions";
  import { requestConflictResolverHandoff } from "../../domains/workspace/git-conflict-handoff";
  import { homeWorktrees } from "../../domains/workspace/home-worktrees.svelte";
  import { worktreePins } from "../../domains/workspace/worktree-pins.svelte";
  import {
    homeLayout,
    setPinned,
    worktreeTitle,
  } from "../../domains/workspace/home-worktrees";
  import type {
    ArchivedSession,
    Repository,
    Worktree,
  } from "../../contracts/schemas";
  import {
    openGitWorkbench,
    type RepositoryTab,
    type Shell,
  } from "../../hooks/shared/shell.svelte";
  import LazyDialog from "../shared/LazyDialog.svelte";
  import { featureAvailable } from "../../platform/feature-host.svelte";
  import UnregisterRepositoryDialog from "../workspace/UnregisterRepositoryDialog.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    shell,
    removingWorktree = $bindable(null),
    choosingHome = $bindable(null),
    viewingRepository = $bindable(null),
    viewingWorktree = $bindable(null),
    switchingBranch = $bindable(null),
    releasingWorktree = $bindable(null),
    operating = $bindable(null),
    adding = $bindable(false),
    configuring = $bindable(null),
    onrefreshworktrees,
  }: {
    shell: Shell;
    removingWorktree: {
      worktree: Worktree;
      onremoved?: () => void;
      forgetRecords?: readonly ArchivedSession[];
    } | null;
    choosingHome: Repository | null;
    viewingRepository: { repository: Repository; tab: RepositoryTab } | null;
    viewingWorktree: Worktree | null;
    switchingBranch: {
      worktree: Worktree;
      initialBranch?: string;
      initialMode?: "existing" | "new";
      initialStartPoint?: string;
    } | null;
    releasingWorktree: Worktree | null;
    operating: { repositoryId: string; operation: BranchOperation } | null;
    adding: boolean;
    configuring: Repository | null;
    onrefreshworktrees: () => void;
  } = $props();

  // Kept after closing so the confirmation still names the repository.
  let unregistering = $state<Repository | null>(null);
  let unregisterOpen = $state(false);

  // Unpins a worktree from the home page; absent when its repository is gone.
  function hideFromHome(tree: Worktree) {
    const repo = shell.repositories?.list.find(
      (r) => r.id === tree.repositoryId,
    );
    // Already off the home page: nothing to hide.
    const pinned = repo
      ? homeLayout(homeWorktrees.value, repo, [], new Map()).shown.some(
          (w) => w.tree.id === tree.id && w.pinned,
        )
      : false;
    return repo && pinned
      ? () =>
          homeWorktrees.save(
            setPinned(homeWorktrees.value, repo, [tree.id], false),
          )
      : undefined;
  }

  function resolveWorktreeDialogTarget(target: Worktree) {
    const repo = shell.repositories?.list.find(
      (r) => r.id === target.repositoryId,
    );
    const current = repo?.worktrees.find((w) => w.id === target.id) ?? target;
    return { repo, current };
  }
</script>

{#if configuring}
  {@const target = configuring}
  <LazyDialog
    load={() => import("../workspace/RepositorySettingsDialog.svelte")}
    label={m.s1_repository_settings()}
    onclose={() => (configuring = null)}
  >
    {#snippet children(page)}<page.default
        repository={target}
        onchange={() => void shell.repositories?.refresh(true)}
        onclose={() => (configuring = null)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if adding}
  <LazyDialog
    load={() => import("../workspace/AddRepositoryDialog.svelte")}
    label={m.s1_repository_form()}
    onclose={() => (adding = false)}
  >
    {#snippet children(page)}<page.default
        defaultCwd={shell.setup.value.cwd}
        onchange={() => void shell.repositories?.refresh(true)}
        onclose={() => (adding = false)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if removingWorktree}
  {@const target = removingWorktree}
  <LazyDialog
    load={() => import("../workspace/RemoveWorktreeDialog.svelte")}
    label={m.s1_remove_confirmation()}
    onclose={() => (removingWorktree = null)}
  >
    {#snippet children(page)}<page.default
        worktree={target.worktree}
        forgetRecords={target.forgetRecords ?? []}
        onremoved={() => {
          worktreePins.remove(target.worktree.repositoryId, [
            target.worktree.id,
          ]);
          target.onremoved?.();
        }}
        onhide={hideFromHome(target.worktree)}
        onchange={onrefreshworktrees}
        onclose={() => (removingWorktree = null)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if choosingHome}
  {@const target = choosingHome}
  {@const currentRepo =
    shell.repositories?.list.find((r) => r.id === target.id) ?? target}
  <LazyDialog
    load={() => import("../workspace/HomeWorktreeDialog.svelte")}
    label={m.s1_home_worktrees()}
    onclose={() => (choosingHome = null)}
  >
    {#snippet children(page)}<page.default
        repository={currentRepo}
        sessions={shell.sessions.sessions}
        records={shell.archived?.records ?? []}
        home={homeWorktrees.value}
        pins={worktreePins.value}
        ontoggle={(worktreeId, pinned) =>
          homeWorktrees.save(
            setPinned(homeWorktrees.value, currentRepo, [worktreeId], pinned),
          )}
        onmanage={() => {
          choosingHome = null;
          shell.repositoryDetails(currentRepo, "worktrees");
        }}
        onclose={() => (choosingHome = null)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if viewingRepository}
  {@const target = viewingRepository}
  {@const currentRepo =
    shell.repositories?.list.find((r) => r.id === target.repository.id) ??
    target.repository}
  <LazyDialog
    load={() => import("../workspace/RepositoryPanel.svelte")}
    label={m.s1_repository_details()}
    onclose={() => (viewingRepository = null)}
  >
    {#snippet children(page)}<page.default
        repository={currentRepo}
        initialTab={target.tab}
        sessions={shell.sessions.sessions}
        records={shell.archived?.records ?? []}
        home={homeWorktrees.value}
        pins={worktreePins.value}
        refreshing={shell.repositories?.refreshing ?? false}
        refreshError={shell.repositories?.error ?? m.s1_workspace_unavailable()}
        registryReady={shell.setup.value.registryReady}
        onunregister={() => {
          unregistering = currentRepo;
          unregisterOpen = true;
          viewingRepository = null;
        }}
        onremoved={(removedIds) => {
          homeWorktrees.save(
            setPinned(homeWorktrees.value, currentRepo, removedIds, false),
          );
          worktreePins.remove(currentRepo.id, removedIds);
        }}
        onchange={onrefreshworktrees}
        onrefresh={() => void shell.repositories?.refresh(true)}
        onnewsession={(worktreeId) => {
          shell.start({
            kind: "worktree",
            repositoryId: currentRepo.id,
            worktreeId,
          });
          viewingRepository = null;
        }}
        onnewworktree={(preset) => {
          // Read the panel's repository before closing the panel clears it.
          shell.start({
            kind: "new-worktree",
            repositoryId: currentRepo.id,
            preset,
          });
          viewingRepository = null;
        }}
        onrepository={(repo) => shell.repositories?.replace(repo)}
        ongit={featureAvailable("workspace.git-workbench")
          ? (worktreeId, view) => {
              viewingRepository = null;
              openGitWorkbench({
                repositoryId: currentRepo.id,
                worktreeId,
                view,
              });
            }
          : undefined}
        onclose={() => (viewingRepository = null)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if viewingWorktree}
  {@const { repo, current } = resolveWorktreeDialogTarget(viewingWorktree)}
  <LazyDialog
    load={() => import("../workspace/WorktreeDetailsDialog.svelte")}
    label={m.s1_worktree_details()}
    onclose={() => (viewingWorktree = null)}
  >
    {#snippet children(page)}<page.default
        title={worktreeTitle(current)}
        path={current.path}
        worktree={current}
        sessions={shell.sessions.sessions.filter(
          (s) => s.workspace?.worktreeId === current.id,
        )}
        lastFetchedAt={repo?.lastFetchedAt}
        onoperation={(operation) =>
          shell.branchOperation(current.repositoryId, operation)}
        onclose={() => (viewingWorktree = null)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if switchingBranch}
  {@const target = switchingBranch}
  {@const { repo, current } = resolveWorktreeDialogTarget(target.worktree)}
  {#if repo}
    <LazyDialog
      load={() => import("../workspace/SwitchBranchDialog.svelte")}
      label={m.s1_switch_branch()}
      onclose={() => (switchingBranch = null)}
    >
      {#snippet children(page)}<page.default
          repository={repo}
          worktree={current}
          initialBranch={target.initialBranch}
          initialMode={target.initialMode}
          initialStartPoint={target.initialStartPoint}
          onchange={() => void shell.repositories?.refresh(true)}
          onnewworktree={(preset) =>
            shell.start({
              kind: "new-worktree",
              repositoryId: repo.id,
              preset,
            })}
          ongoto={(path) => {
            const tree = repo.worktrees.find((w) => w.path === path);
            if (tree) shell.worktreeDetails(tree);
          }}
          onopenconflict={(tree, path) => {
            requestConflictResolverHandoff(repo.id, tree.id, path);
            openGitWorkbench({
              repositoryId: repo.id,
              worktreeId: tree.id,
              view: "commit",
            });
          }}
          onclose={() => (switchingBranch = null)}
        />{/snippet}
    </LazyDialog>
  {/if}
{/if}
<UnregisterRepositoryDialog
  repository={unregistering}
  bind:open={unregisterOpen}
  onchange={async () => {
    if (unregistering) worktreePins.removeRepository(unregistering.id);
    await shell.repositories?.refresh(true);
  }}
/>
{#if releasingWorktree}
  {@const target = releasingWorktree}
  <LazyDialog
    load={() => import("../workspace/ReleaseWorktreeDialog.svelte")}
    label={m.s1_release_worktree_preview()}
    onclose={() => (releasingWorktree = null)}
  >
    {#snippet children(page)}<page.default
        worktree={target}
        onreleased={() => {
          worktreePins.remove(target.repositoryId, [target.id]);
        }}
        onchange={onrefreshworktrees}
        onclose={() => (releasingWorktree = null)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if operating}
  {@const target = operating}
  <LazyDialog
    load={() => import("../workspace/BranchOperationDialog.svelte")}
    label={m.s1_branch_operation()}
    onclose={() => (operating = null)}
  >
    {#snippet children(page)}<page.default
        repositoryId={target.repositoryId}
        operation={target.operation}
        onchange={onrefreshworktrees}
        onclose={() => (operating = null)}
      />{/snippet}
  </LazyDialog>
{/if}
