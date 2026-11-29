<script lang="ts">
  import { StripNotice } from "$lib/components/ui/strip-notice";
  import ForwardModeChoice from "../workspace/ForwardModeChoice.svelte";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { onDestroy, untrack, type Snippet } from "svelte";
  import { SvelteSet, SvelteMap } from "svelte/reactivity";
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import { copyText } from "../../platform/clipboard";
  import { errorMessage } from "../../platform/error";
  import {
    addForward,
    forwardLink,
    forwards,
    ignorePort,
    isIgnored,
    isPromptedPort,
    pruneIgnored,
  } from "../../domains/workspace/forwards.svelte";
  import type { ListeningPort, ForwardMode } from "../../contracts/schemas";

  // Strips for the ports this session listens on that are neither forwarded
  // nor ignored: at most two, then one summary that opens the dialog.
  let {
    session,
    listening,
    onshowall,
  }: {
    /** The session ID the ports belong to (the source of new forwards). */
    session: string;
    /**
     * The session's current listening ports; undefined while they are not
     * known (before the session info arrives, or off the terminal side).
     */
    listening: readonly ListeningPort[] | undefined;
    /** Opens the port-forwarding dialog. */
    onshowall?: () => void;
  } = $props();

  let choice = $state<{ entry: ListeningPort; open: boolean } | null>(null);
  let mode = $state<ForwardMode>("webmux");
  const pendingTabs = new SvelteSet<Window>();
  const waitingTabs = new SvelteMap<number, Window>();
  $effect(() => {
    for (const [port, tab] of waitingTabs) {
      const f = forwards.list.find((entry) => entry.port === port);
      if (f?.previewState === "starting") continue;
      if (f?.previewState === "running" && f.previewUrl)
        tab.location.href = f.previewUrl;
      else tab.close();
      waitingTabs.delete(port);
    }
  });
  onDestroy(() => {
    for (const tab of pendingTabs) tab.close();
    pendingTabs.clear();
    for (const tab of waitingTabs.values()) tab.close();
  });

  function chooseMode(entry: ListeningPort, open: boolean) {
    mode = "webmux";
    choice = { entry, open };
  }
  // Forwards made with "转发", announced until "知道了"; in memory only.
  let announced = $state.raw<{ port: number; path: string }[]>([]);
  let failed = $state<Record<number, string>>({});
  let copied = $state<number | null>(null);
  const busy = new SvelteSet<number>();

  // A port that stops listening leaves the ignore set, so a restarted server
  // prompts again. Unknown ports prune nothing: a remount must not forget
  // what the user ignored before the session info arrives.
  $effect(() => {
    const ports = listening;
    if (ports) untrack(() => pruneIgnored(session, ports));
  });

  const forwarded = $derived(new Set(forwards.list.map((entry) => entry.port)));
  // Until the forward list is known, any port might be forwarded already.
  const eligible = $derived(
    forwards.ready && listening
      ? listening
          .filter(
            (entry) =>
              isPromptedPort(entry.port) &&
              !forwarded.has(entry.port) &&
              !isIgnored(session, entry.port),
          )
          .sort((a, b) => a.port - b.port)
      : [],
  );
  let promptOrder = $state.raw<number[]>([]);
  let promptSession: string | undefined;
  // Keep a visible port in place when a later discovery has a lower number.
  $effect.pre(() => {
    const owner = session;
    if (!forwards.ready || !listening) return;
    const ports = eligible.map((entry) => entry.port);
    untrack(() => {
      const previous = promptSession === owner ? promptOrder : [];
      const current = new Set(ports);
      const known = new Set(previous);
      promptOrder = [
        ...previous.filter((port) => current.has(port)),
        ...ports.filter((port) => !known.has(port)),
      ];
      promptSession = owner;
    });
  });
  const prompts = $derived.by(() => {
    const byPort = new Map(eligible.map((entry) => [entry.port, entry]));
    return promptOrder.flatMap((port) => {
      const entry = byPort.get(port);
      return entry ? [entry] : [];
    });
  });

  function forward(entry: ListeningPort, open: boolean) {
    // A tab opened after the request returns is no longer inside the click,
    // and browsers block it; open a blank one now and point it there later.
    const tab = open ? window.open("", "_blank") : null;
    choice = null;
    if (tab) tab.opener = null;
    void create(entry, open, tab, mode);
  }
  async function create(
    entry: ListeningPort,
    open: boolean,
    tab: Window | null,
    selectedMode: ForwardMode,
  ) {
    if (busy.has(entry.port)) {
      tab?.close();
      return;
    }
    if (tab && selectedMode === "cloudflare") pendingTabs.add(tab);
    busy.add(entry.port);
    delete failed[entry.port];
    try {
      const created = await addForward({
        port: entry.port,
        session,
        mode: selectedMode,
        process: entry.process,
      });
      if (selectedMode === "cloudflare") {
        if (tab) {
          if (!pendingTabs.delete(tab)) return;
          waitingTabs.set(created.port, tab);
        }
        onshowall?.();
      } else if (open && tab) {
        // Absolute: the blank tab has no address of its own to resolve from.
        tab.location.href = forwardLink(created.path);
      } else {
        // Also after a blocked pop-up, so the forward can still be opened.
        announced = [
          ...announced.filter((item) => item.port !== created.port),
          { port: created.port, path: created.path },
        ];
      }
    } catch (err) {
      tab?.close();
      failed[entry.port] = m.s4_forward_failed({ error: errorMessage(err) });
    } finally {
      if (tab) pendingTabs.delete(tab);
      busy.delete(entry.port);
    }
  }
  async function copy(port: number, path: string) {
    copied = (await copyText(forwardLink(path))) ? port : null;
  }
</script>

{#snippet strip(text: string, actions: Snippet, error = "")}
  <StripNotice {error} {actions}>{text}</StripNotice>
{/snippet}

{#each announced as item (item.port)}
  {#snippet done()}
    <Button
      href={item.path}
      target="_blank"
      rel="noopener"
      variant="outline"
      size="sm"
      class="any-pointer-coarse:min-h-11">{m.s4_open()}</Button
    >
    <Button
      variant="ghost"
      size="sm"
      class="any-pointer-coarse:min-h-11"
      onclick={() => void copy(item.port, item.path)}
      >{copied === item.port ? m.s4_copied() : m.s4_copy_link()}</Button
    >
    <Button
      variant="ghost"
      size="sm"
      class="any-pointer-coarse:min-h-11"
      onclick={() =>
        (announced = announced.filter((entry) => entry.port !== item.port))}
      >{m.s4_got_it()}</Button
    >
  {/snippet}
  {@render strip(
    m.s4_port_forwarded_to({ port: String(item.port), path: item.path }),
    done,
  )}
{/each}

{#each prompts.slice(0, 2) as entry (entry.port)}
  {#snippet choose()}
    <Button
      variant="outline"
      size="sm"
      class="any-pointer-coarse:min-h-11"
      disabled={busy.has(entry.port)}
      onclick={() => chooseMode(entry, true)}>{m.s4_forward_and_open()}</Button
    >
    <Button
      variant="ghost"
      size="sm"
      class="any-pointer-coarse:min-h-11"
      disabled={busy.has(entry.port)}
      onclick={() => chooseMode(entry, false)}>{m.s4_forward()}</Button
    >
    <Button
      variant="ghost"
      size="sm"
      class="any-pointer-coarse:min-h-11"
      onclick={() => ignorePort(session, entry.port)}>{m.s4_ignore()}</Button
    >
  {/snippet}
  {@render strip(
    entry.process
      ? m.s4_port_listening_with_proc({
          port: String(entry.port),
          process: entry.process,
        })
      : m.s4_port_listening({ port: String(entry.port) }),
    choose,
    failed[entry.port] ?? "",
  )}
{/each}

{#if prompts.length > 2}
  {#snippet more()}
    {#if onshowall}<Button
        variant="ghost"
        size="sm"
        class="any-pointer-coarse:min-h-11"
        onclick={() => onshowall()}>{m.s4_view_all()}</Button
      >{/if}
  {/snippet}
  {@render strip(m.s4_more_ports({ count: String(prompts.length - 2) }), more)}
{/if}

{#if choice}
  <ResponsiveDialog
    title={m.forward_choose_port({ port: String(choice.entry.port) })}
    description={m.s8_fwd_desc()}
    onclose={() => (choice = null)}
  >
    <ForwardModeChoice bind:mode />
    <div class="mt-4 flex justify-end gap-2">
      <Button variant="outline" onclick={() => (choice = null)}
        >{m.s8_cancel()}</Button
      >
      <Button onclick={() => choice && forward(choice.entry, choice.open)}
        >{m.s8_fwd_add_btn()}</Button
      >
    </div>
  </ResponsiveDialog>
{/if}
