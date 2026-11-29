<script lang="ts" module>
  import type { BranchOperation } from "../../domains/workspace/branch-actions";

  export interface SidebarWorktreeActionProps {
    onnewsession?: (repositoryId: string, worktreeId: string) => void;
    onworktreedetails: (repositoryId: string, worktreeId: string) => void;
    onremoveworktree: (repositoryId: string, worktreeId: string) => void;
    onswitchbranch: (repositoryId: string, worktreeId: string) => void;
    ontoggletoppin?: (repositoryId: string, worktreeId: string) => void;
    onmovetoppin?: (
      repositoryId: string,
      worktreeId: string,
      offset: -1 | 1,
    ) => void;
    onbranchoperation?: (
      repositoryId: string,
      operation: BranchOperation,
    ) => void;
    onopengit?: (
      repositoryId: string,
      worktreeId?: string,
      view?: "commit",
    ) => void;
  }
</script>

<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import type {
    HomeWorktrees,
    Repository,
    SessionInfo,
    Worktree,
    WorktreePins,
  } from "../../contracts/schemas";
  import {
    homeLayout,
    setPinned,
  } from "../../domains/workspace/home-worktrees";
  import { homeWorktrees } from "../../domains/workspace/home-worktrees.svelte";
  import { switchableWorktree } from "../../domains/workspace/worktree-sync";
  import WorktreeMenuItems from "../workspace/WorktreeMenuItems.svelte";
  import SidebarRowMenu from "./SidebarRowMenu.svelte";
  import { treeWorktreePinMenuProps } from "./workbench-tree-labels";

  // The "⋯" action menu on a worktree row in the workbench tree.
  let {
    label,
    tabindex,
    repositoryId,
    worktreeId,
    worktree,
    removable = false,
    repositories,
    sessions,
    home,
    pins,
    onnewsession,
    onworktreedetails,
    onswitchbranch,
    onremoveworktree,
    ontoggletoppin,
    onmovetoppin,
    onbranchoperation,
    onopengit,
  }: {
    label: string;
    tabindex?: number;
    repositoryId: string;
    worktreeId: string;
    worktree?: Worktree;
    removable?: boolean;
    repositories: readonly Repository[];
    sessions: readonly SessionInfo[];
    home: HomeWorktrees;
    pins: WorktreePins;
  } & SidebarWorktreeActionProps = $props();

  const repo = $derived(repositories.find((item) => item.id === repositoryId));
  const pinned = $derived(
    repo &&
      homeLayout(home, repo, []).shown.some(
        ({ tree }) => tree.id === worktreeId,
      ),
  );
  const pinProps = $derived(
    treeWorktreePinMenuProps({
      repositories,
      sessions,
      home,
      pins,
      repositoryId,
      worktreeId,
      ontoggle: ontoggletoppin,
      onmove: onmovetoppin,
    }),
  );
</script>

<SidebarRowMenu ariaLabel={m.s1_worktree_actions({ label })} {tabindex}>
  <WorktreeMenuItems
    onnewsession={onnewsession &&
      (() => onnewsession(repositoryId, worktreeId))}
    ondetails={() => onworktreedetails(repositoryId, worktreeId)}
    onswitch={worktree && switchableWorktree(worktree)
      ? () => onswitchbranch(repositoryId, worktreeId)
      : undefined}
    onremove={removable
      ? () => onremoveworktree(repositoryId, worktreeId)
      : undefined}
    {worktree}
    {pinned}
    ontogglepin={repo &&
      (() => homeWorktrees.save(setPinned(home, repo, [worktreeId], !pinned)))}
    {...pinProps}
    onoperation={onbranchoperation &&
      ((operation) => onbranchoperation(repositoryId, operation))}
    ongit={onopengit && (() => onopengit(repositoryId, worktreeId))}
    oncommit={onopengit &&
      (() => onopengit(repositoryId, worktreeId, "commit"))}
  />
</SidebarRowMenu>
