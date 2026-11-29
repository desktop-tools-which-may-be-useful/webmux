<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import IconDots from "~icons/tabler/dots";
  import type { WorktreeListActionProps } from "../../domains/workspace/branch-actions";
  import {
    MAX_BATCH_WORKTREES,
    type Repository,
    type WorktreePins,
  } from "../../contracts/schemas";
  import {
    lockedStaleReason,
    type WorktreeBatchEntry,
  } from "../../domains/workspace/worktree-batch";
  import { worktreePins } from "../../domains/workspace/worktree-pins.svelte";
  import { switchableWorktree } from "../../domains/workspace/worktree-sync";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { Label } from "$lib/components/ui/label";
  import { ListButton } from "$lib/components/ui/list-button";
  import WorktreeMenuItems from "./WorktreeMenuItems.svelte";
  import WorktreeSyncSummary from "./WorktreeSyncSummary.svelte";

  let {
    repository,
    pins,
    stage,
    entries,
    filteredEntries,
    selectedIds,
    busy,
    ontoggle,
    onnewsession,
    onopen,
    onswitch,
    onoperation,
    ongit,
  }: {
    repository?: Repository;
    pins?: WorktreePins;
    stage: "browse" | "select";
    entries: readonly WorktreeBatchEntry[];
    filteredEntries: readonly WorktreeBatchEntry[];
    selectedIds: readonly string[];
    busy: boolean;
    ontoggle: (id: string, checked: boolean) => void;
  } & WorktreeListActionProps = $props();

  const selectedSet = $derived(new Set(selectedIds));
  const filteredTrees = $derived(filteredEntries.map((entry) => entry.tree));
</script>

{#snippet badges(entry: WorktreeBatchEntry)}
  <div class="flex flex-wrap items-center gap-1.5">
    <span class="font-medium break-all">{entry.title}</span>
    {#if entry.tree.head}
      <span class="font-mono text-xs text-muted-foreground"
        >{entry.tree.head.slice(0, 8)}</span
      >
    {/if}
    {#if entry.tree.kind === "main"}
      <Badge variant="secondary">{m.s8_badge_main_worktree()}</Badge>
    {:else if entry.tree.kind === "bare"}
      <Badge variant="secondary">bare</Badge>
    {/if}
    {#if entry.topPinned}
      <Badge variant="secondary">{m.s8_badge_pinned_worktree()}</Badge>
    {/if}
    {#if !entry.pinned && entry.tree.kind === "linked"}
      <Badge variant="outline">{m.s8_badge_unpinned_home()}</Badge>
    {/if}
    {#if entry.tree.locked}
      <Badge variant="outline">{m.s8_badge_locked()}</Badge>
    {/if}
    {#if entry.tree.prunable && !entry.tree.available}
      <Badge variant="outline">{m.s8_badge_git_prunable()}</Badge>
    {:else if !entry.tree.available}
      <Badge variant="destructive">{m.s8_badge_unavailable()}</Badge>
    {:else if entry.category === "safe"}
      <Badge variant="secondary">{m.s8_badge_safe_clean()}</Badge>
    {/if}
    {#if entry.tree.dirty === true}
      <Badge variant="warning">{m.s8_badge_dirty()}</Badge>
    {/if}
    {#if entry.tree.hasUntracked}
      <Badge variant="outline">{m.s8_batch_untracked_files()}</Badge>
    {/if}
    {#if entry.tree.hasIgnored}
      <Badge variant="outline">{m.s8_badge_has_ignored()}</Badge>
    {/if}
    {#if entry.activeSessionCount > 0}
      <Badge variant="warning"
        >{m.s8_batch_running_sessions({
          count: String(entry.activeSessionCount),
        })}</Badge
      >
    {/if}
    {#if entry.archivedCount > 0}
      <Badge variant="secondary"
        >{m.s8_badge_archived_chats({
          count: String(entry.archivedCount),
        })}</Badge
      >
    {/if}
  </div>
  <p class="font-mono text-xs break-all text-muted-foreground">
    {entry.tree.path}
  </p>
  <WorktreeSyncSummary worktree={entry.tree} />
  {#if entry.reason === lockedStaleReason()}
    <p class="text-xs text-muted-foreground">{lockedStaleReason()}</p>
  {/if}
{/snippet}

{#if filteredEntries.length === 0}
  <p
    class="rounded-lg border bg-muted/30 px-4 py-6 text-center text-sm text-muted-foreground"
  >
    {entries.length === 0
      ? m.s8_batch_list_empty_repo()
      : m.s8_batch_list_empty_filtered()}
  </p>
{:else}
  <ul class="space-y-2" aria-label={m.s8_batch_list_aria()}>
    {#each filteredEntries as entry (entry.tree.id)}
      {@const isProtected = entry.category === "protected"}
      {@const isChecked = !isProtected && selectedSet.has(entry.tree.id)}
      {#if stage === "select"}
        <li
          class={[
            "rounded-lg border p-3 text-sm",
            isProtected && "bg-muted/30",
          ]}
        >
          <Label class="w-full items-start">
            <Checkbox
              data-worktree-checkbox={entry.tree.id}
              checked={isChecked}
              disabled={isProtected ||
                busy ||
                (!isChecked && selectedIds.length >= MAX_BATCH_WORKTREES)}
              aria-label={entry.title}
              onCheckedChange={(value) =>
                ontoggle(entry.tree.id, value === true)}
              class="mt-0.5"
            />
            <div class="min-w-0 flex-1 space-y-1">
              {@render badges(entry)}
              {#if isProtected && entry.reason !== lockedStaleReason()}
                <p class="text-xs break-all text-muted-foreground">
                  {entry.reason}
                </p>
              {/if}
            </div>
          </Label>
        </li>
      {:else}
        <li class="flex min-w-0 items-start gap-1 text-sm">
          <ListButton
            variant="option"
            class="min-w-0 flex-1"
            aria-haspopup="dialog"
            onclick={() => onopen(entry.tree.id)}
          >
            <div class="min-w-0 space-y-1">{@render badges(entry)}</div>
          </ListButton>
          <DropdownMenu.Root>
            <DropdownMenu.Trigger>
              {#snippet child({ props })}
                <Button
                  {...props}
                  variant="ghost"
                  size="icon-sm"
                  aria-label={m.s8_batch_wt_actions_for({ title: entry.title })}
                  title={m.s8_batch_wt_actions_for({ title: entry.title })}
                  ><IconDots aria-hidden="true" /></Button
                >
              {/snippet}
            </DropdownMenu.Trigger>
            <DropdownMenu.Content align="end" class="min-w-48">
              <WorktreeMenuItems
                onnewsession={onnewsession
                  ? () => onnewsession(entry.tree.id)
                  : undefined}
                ondetails={() => onopen(entry.tree.id)}
                onswitch={switchableWorktree(entry.tree)
                  ? () => onswitch(entry.tree.id)
                  : undefined}
                {...worktreePins.menuProps(
                  repository,
                  entry.tree.id,
                  filteredTrees,
                  pins,
                )}
                worktree={entry.tree}
                {onoperation}
                ongit={ongit ? () => ongit(entry.tree.id) : undefined}
                oncommit={ongit
                  ? () => ongit(entry.tree.id, "commit")
                  : undefined}
              />
            </DropdownMenu.Content>
          </DropdownMenu.Root>
        </li>
      {/if}
    {/each}
  </ul>
{/if}
