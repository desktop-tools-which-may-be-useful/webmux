<script lang="ts" module>
  import type {
    Branches,
    FetchRemotesResponse,
    Remotes,
  } from "../../contracts/schemas";

  /** Where the panel reads and fetches; stories pass fixtures. */
  export interface RepositorySource {
    branches(id: string, signal: AbortSignal): Promise<Branches>;
    remotes(id: string, signal: AbortSignal): Promise<Remotes>;
    fetch(id: string): Promise<FetchRemotesResponse>;
  }
</script>

<script lang="ts">
  import { usePanelMotion } from "../../hooks/shared/dock-motion.svelte";
  import { onDestroy, tick, untrack } from "svelte";
  import IconArrowLeft from "~icons/tabler/arrow-left";
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import * as Tabs from "$lib/components/ui/tabs";
  import {
    fetchRepositoryRemotes,
    repositoryBranches,
    repositoryRemotes,
  } from "../../platform/api";
  import {
    operationTitle,
    type BranchOperation,
  } from "../../domains/workspace/branch-actions";
  import { errorMessage } from "../../platform/error";
  import { LatestRequest } from "../../hooks/shared/remote-request.svelte";
  import { worktreeTitle } from "../../domains/workspace/home-worktrees";
  import type { WorktreePreset } from "../../domains/sessions/worktree-preset";
  import type {
    ArchivedSession,
    FetchResult,
    HomeWorktrees,
    Remote,
    Repository,
    SessionInfo,
    WorktreePins,
  } from "../../contracts/schemas";
  import type { RepositoryTab } from "../../hooks/shared/shell.svelte";
  import BranchOperationFlow from "./BranchOperationFlow.svelte";
  import RepositoryBranches from "./RepositoryBranches.svelte";
  import RepositoryOverview from "./RepositoryOverview.svelte";
  import RepositoryPanelHeaderActions from "./RepositoryPanelHeaderActions.svelte";
  import RepositoryRemotes from "./RepositoryRemotes.svelte";
  import RepositoryWorktrees from "./RepositoryWorktrees.svelte";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import SwitchBranch, { type SwitchSource } from "./SwitchBranch.svelte";
  import WorktreeDetails from "./WorktreeDetails.svelte";
  import { switchableWorktree } from "../../domains/workspace/worktree-sync";
  import { requestConflictResolverHandoff } from "../../domains/workspace/git-conflict-handoff";

  // The repository panel: overview, worktrees, branches and remotes as line
  // tabs in one dialog (a bottom drawer on phones). A worktree's details and
  // the switch of its branch open inside it as a stack of subviews with
  // "返回" instead of a second dialog; the tabs stay mounted underneath, so
  // their search, filters and scroll survive. While a section's request or
  // a switch is in flight (`busy`), going back, switching sections and
  // closing are all blocked. A branch operation (fast-forward, push, delete)
  // is a subview too, over the tabs or a worktree's details. "获取远程" in the title bar acts on the whole
  // repository from every section; its per-remote results stay below the
  // title until the panel closes or the next fetch.
  let {
    repository,
    sessions,
    records,
    home,
    pins,
    refreshing,
    refreshError,
    registryReady,
    initialTab = "overview",
    source = {
      branches: repositoryBranches,
      remotes: repositoryRemotes,
      fetch: fetchRepositoryRemotes,
    },
    switchSource,
    onunregister,
    onchange,
    onrefresh,
    onnewsession,
    onnewworktree,
    onrepository,
    onremoved,
    ongit,
    onclose,
  }: {
    repository: Repository;
    sessions: readonly SessionInfo[];
    records: readonly ArchivedSession[];
    home: HomeWorktrees;
    pins?: WorktreePins;
    /** The repositories are being read again; this is the last snapshot. */
    refreshing: boolean;
    /** The last read's failure; "" after a successful one. */
    refreshError: string;
    registryReady: boolean;
    initialTab?: RepositoryTab;
    source?: RepositorySource;
    /** Where the switch reads and writes; stories pass fixtures. */
    switchSource?: SwitchSource;
    onunregister: () => void;
    onchange: () => void;
    /** A switch ran: the repositories are read again at once. */
    onrefresh: () => void;
    /** Closes the panel and opens the new-session dialog for a worktree. */
    onnewsession?: (worktreeId: string) => void;
    /** Closes the panel and opens the new-worktree dialog with a preset. */
    onnewworktree: (preset: WorktreePreset) => void;
    /** A fetch read the repository again; replaces the listed snapshot. */
    onrepository?: (repository: Repository) => void;
    onremoved?: (removedIds: string[]) => void;
    ongit?: (worktreeId?: string, view?: "commit") => void;
    onclose: () => void;
  } = $props();

  const available = $derived(repository.availability === "available");
  let tab = $state<RepositoryTab>(untrack(() => initialTab));
  let panels = $state<HTMLDivElement | null>(null);
  const settleTabMotion = usePanelMotion(
    () => panels,
    () => tab,
  );
  let busy = $state(false);
  // The subviews over the tabs, the last one shown; empty for the tabs.
  type Subview =
    | { kind: "detail" | "switch"; id: string }
    | { kind: "operation"; operation: BranchOperation };
  let views = $state<Subview[]>([]);
  const top = $derived(views.at(-1));
  const topTree = $derived(
    top && top.kind !== "operation"
      ? repository.worktrees.find((tree) => tree.id === top.id)
      : undefined,
  );
  // Bumped after an operation so the branches section reads them again.
  let branchesVersion = $state(0);
  const tabs = $derived<{ id: RepositoryTab; label: string }[]>([
    { id: "overview", label: m.s8_repo_tab_overview() },
    { id: "worktrees", label: m.s8_repo_tab_worktrees() },
    { id: "branches", label: m.s8_repo_tab_branches() },
    { id: "remotes", label: m.s8_repo_tab_remotes() },
  ]);
  const descriptions = $derived<Record<RepositoryTab, string>>({
    overview: m.s8_repo_desc_overview(),
    worktrees: m.s8_repo_desc_worktrees(),
    branches: m.s8_repo_desc_branches(),
    remotes: m.s8_repo_desc_remotes(),
  });

  // Remotes are read once when the panel opens: the overview shows their
  // count and "获取远程" needs at least one.
  let remotes = $state<Remote[] | undefined>();
  let remotesError = $state("");
  const remoteRequests = new LatestRequest();
  onDestroy(() => remoteRequests.dispose());
  async function readRemotes() {
    const request = remoteRequests.begin();
    remotesError = "";
    try {
      const result = await source.remotes(repository.id, request.signal);
      if (request.current()) remotes = result.remotes;
    } catch (err) {
      if (request.reportable()) remotesError = errorMessage(err);
    }
  }
  let remotesAsked = false;
  $effect(() => {
    if (!available || remotesAsked) return;
    remotesAsked = true;
    untrack(() => void readRemotes());
  });

  // The server finishes a fetch even if this panel closes, so its reply
  // still replaces the repository snapshot then.
  let fetching = $state(false);
  let fetchResults = $state.raw<FetchResult[] | null>(null);
  let fetchError = $state("");
  // Bumped after a fetch so the branches section reads its upstreams again.
  let branchesRead = $state(0);
  const fetchBlocked = $derived(
    remotes === undefined && !remotesError
      ? m.s8_repo_reading_remotes()
      : remotes?.length === 0
        ? m.s8_repo_no_remotes_to_fetch()
        : "",
  );
  const failedFetches = $derived(
    fetchResults?.filter((result) => result.status !== "ok").length ?? 0,
  );
  async function fetchRemotes() {
    if (fetching || fetchBlocked) return;
    fetching = true;
    fetchResults = null;
    fetchError = "";
    try {
      const response = await source.fetch(repository.id);
      fetchResults = response.results;
      onrepository?.(response.repository);
      branchesRead++;
    } catch (err) {
      fetchError = errorMessage(err);
      // A conflict may mean the remotes changed since they were read.
      void readRemotes();
    } finally {
      fetching = false;
    }
  }

  // Scroll offsets of the tabs and the dialog body, restored on "返回".
  let body = $state<HTMLElement>();
  let tabsView = $state<HTMLElement>();
  let saved: [HTMLElement, number][] = [];
  function dialogScrollers(): HTMLElement[] {
    const out: HTMLElement[] = [];
    for (let el = body?.parentElement; el; el = el.parentElement) {
      out.push(el);
      if (el.getAttribute("role") === "dialog") break;
    }
    return out;
  }
  // Opens a subview; leaving the tabs saves their scroll for "返回".
  async function push(view: Subview) {
    if (busy) return;
    settleTabMotion();
    const outer = dialogScrollers();
    if (!views.length)
      saved = [
        ...(tabsView?.querySelectorAll<HTMLElement>("*") ?? []),
        ...outer,
      ]
        .filter((el) => el.scrollTop > 0)
        .map((el) => [el, el.scrollTop]);
    views = [...views, view];
    await tick();
    for (const el of outer) el.scrollTop = 0;
  }
  const openWorktree = (id: string) => void push({ kind: "detail", id });
  const openOperation = (operation: BranchOperation) =>
    void push({ kind: "operation", operation });
  function operated() {
    branchesVersion++;
    onrefresh();
  }
  function openPath(path: string) {
    const tree = repository.worktrees.find((w) => w.path === path);
    if (!tree) return;
    if (views.length) replaceTop({ kind: "detail", id: tree.id });
    else openWorktree(tree.id);
  }
  async function back() {
    if (busy) return;
    views = views.slice(0, -1);
    if (views.length) return;
    await tick();
    for (const [el, offset] of saved) el.scrollTop = offset;
    saved = [];
  }
  const replaceTop = (view: Subview) => (views = [...views.slice(0, -1), view]);
  function switched(id: string) {
    const below = views.at(-2);
    if (below?.kind === "detail" && below.id === id) views = views.slice(0, -1);
    else replaceTop({ kind: "detail", id });
  }
  const worktreePaths = $derived(
    new Set(repository.worktrees.map((t) => t.path)),
  );
</script>

{#snippet subviewHeader(heading: string)}
  <div class="flex min-w-0 items-center gap-2">
    <Button
      variant="ghost"
      size="sm"
      class="-ml-2"
      disabled={busy}
      onclick={() => void back()}
      ><IconArrowLeft aria-hidden="true" />{m.s8_back()}</Button
    >
    <h3 class="min-w-0 text-sm font-medium break-all">{heading}</h3>
  </div>
{/snippet}

{#snippet fetchAction()}
  <RepositoryPanelHeaderActions
    mode="actions"
    {fetching}
    {fetchBlocked}
    onfetch={() => void fetchRemotes()}
    ongit={ongit ? () => ongit() : undefined}
  />
{/snippet}

<ResponsiveDialog
  title={repository.name}
  description={available ? descriptions[tab] : descriptions.overview}
  class="sm:max-w-2xl"
  drawerDescription={m.s8_repo_drawer_desc()}
  pinDrawerHeader
  truncateDrawerTitle
  actions={available ? fetchAction : undefined}
  {busy}
  {onclose}
>
  <div bind:this={body} class="min-w-0 space-y-3">
    <RepositoryPanelHeaderActions
      mode="notices"
      {refreshing}
      {refreshError}
      checkedAt={repository.checkedAt}
      {fetchError}
      {fetchResults}
      {failedFetches}
    />
    <div bind:this={tabsView} hidden={!!top}>
      {#if available}
        <Tabs.Root
          value={tab}
          onValueChange={(value) => {
            const next = tabs.find((item) => item.id === value);
            if (next && !busy) tab = next.id;
          }}
        >
          <!-- Wraps instead of overflowing with large text on a narrow phone. -->
          <Tabs.List
            variant="line"
            class="max-w-full flex-wrap group-data-horizontal/tabs:h-auto"
            aria-label={m.s8_repo_panel_sections_aria()}
          >
            {#each tabs as item (item.id)}
              <Tabs.Trigger value={item.id} disabled={busy && tab !== item.id}
                >{item.label}</Tabs.Trigger
              >
            {/each}
          </Tabs.List>
          <div bind:this={panels}>
            <Tabs.Content value="overview" class="pt-2">
              <RepositoryOverview
                {repository}
                {sessions}
                {records}
                {home}
                remoteCount={remotes?.length}
                {registryReady}
                {onunregister}
              />
            </Tabs.Content>
            <Tabs.Content value="worktrees" class="pt-2">
              <RepositoryWorktrees
                {repository}
                {sessions}
                archived={records}
                {home}
                {pins}
                bind:busy
                {onnewsession}
                onopen={openWorktree}
                onswitch={(id) => void push({ kind: "switch", id })}
                onoperation={openOperation}
                {ongit}
                {onchange}
                {onremoved}
              />
            </Tabs.Content>
            <Tabs.Content value="branches" class="pt-2">
              {#key branchesRead}
                <RepositoryBranches
                  active={tab === "branches"}
                  load={(signal) => source.branches(repository.id, signal)}
                  {worktreePaths}
                  onopen={openPath}
                  {onnewworktree}
                  onoperation={openOperation}
                  version={branchesVersion}
                />
              {/key}
            </Tabs.Content>
            <Tabs.Content value="remotes" class="pt-2">
              <RepositoryRemotes
                repositoryId={repository.id}
                {remotes}
                error={remotesError}
                onretry={() => void readRemotes()}
                onRemotesUpdated={(next) => {
                  remotes = next;
                  branchesRead++;
                  onrefresh();
                }}
              />
            </Tabs.Content>
          </div>
        </Tabs.Root>
      {:else}
        <RepositoryOverview
          {repository}
          {sessions}
          {records}
          {home}
          remoteCount={undefined}
          {registryReady}
          {onunregister}
        />
      {/if}
    </div>
    {#if top?.kind === "operation"}
      {@const heading = operationTitle(top.operation)}
      <section class="min-w-0 space-y-3" aria-label={heading}>
        {@render subviewHeader(heading)}
        {#key top}
          <BranchOperationFlow
            repositoryId={repository.id}
            operation={top.operation}
            bind:busy
            onchange={operated}
            onclose={() => void back()}
          />
        {/key}
      </section>
    {:else if top}
      {@const title = topTree
        ? worktreeTitle(topTree)
        : m.s8_repo_tab_worktrees()}
      <section
        class="min-w-0 space-y-3"
        aria-label={top.kind === "switch"
          ? m.s8_switch_branch_heading({ title })
          : topTree
            ? m.s8_worktree_details_heading({ title })
            : m.s8_worktree_details_plain()}
      >
        {@render subviewHeader(
          top.kind === "switch" ? m.s8_switch_branch_heading({ title }) : title,
        )}
        {#if top.kind === "detail" && topTree && switchableWorktree(topTree)}
          {@const id = topTree.id}
          <Button
            variant="outline"
            size="sm"
            disabled={busy}
            onclick={() => void push({ kind: "switch", id })}
            >{m.s8_menu_switch_branch()}</Button
          >
        {/if}
        {#if !topTree}
          <p class="text-xs text-muted-foreground">
            {m.s8_worktree_no_longer_exists()}
          </p>
        {:else if top.kind === "switch"}
          {@const id = topTree.id}
          {#key id}<SwitchBranch
              {repository}
              worktree={topTree}
              source={switchSource}
              bind:busy
              onchange={onrefresh}
              ondone={() => switched(id)}
              {onnewworktree}
              ongoto={openPath}
              onopenconflict={ongit
                ? (tree, path) => {
                    requestConflictResolverHandoff(
                      repository.id,
                      tree.id,
                      path,
                    );
                    ongit(tree.id, "commit");
                  }
                : undefined}
              oncancel={() => void back()}
            />{/key}
        {:else}
          <WorktreeDetails
            path={topTree.path}
            worktree={topTree}
            sessions={sessions.filter(
              (s) => s.workspace?.worktreeId === topTree.id,
            )}
            lastFetchedAt={repository.lastFetchedAt}
            onoperation={openOperation}
          />
        {/if}
      </section>
    {/if}
  </div>
</ResponsiveDialog>
