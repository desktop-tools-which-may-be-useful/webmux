<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import * as AlertDialog from "$lib/components/ui/alert-dialog";
  import { m } from "$lib/paraglide/messages.js";
  import type { ViewChangeChoice } from "../../contracts/schemas";

  // A switch to chat may need a policy choice before any interrupt, or after
  // an interrupt did not stop the TUI. The variants share one dialog shell,
  // but keep the two situations and their available actions distinct.
  let {
    open = $bindable(false),
    kind,
    note,
    busy,
    onchoose,
  }: {
    open?: boolean;
    kind: "ambiguous" | "timeout";
    note: string;
    busy: boolean;
    onchoose: (choice: ViewChangeChoice) => void;
  } = $props();
</script>

<AlertDialog.Root bind:open>
  <AlertDialog.Content>
    <AlertDialog.Header>
      {#if kind === "ambiguous"}
        <AlertDialog.Title>{m.s3_switch_turn_title()}</AlertDialog.Title>
        <AlertDialog.Description>
          {m.s3_switch_turn_desc()}
        </AlertDialog.Description>
      {:else}
        <AlertDialog.Title>{m.s3_switch_choice_title()}</AlertDialog.Title>
        <AlertDialog.Description>
          {m.s3_switch_choice_desc()}
        </AlertDialog.Description>
      {/if}
    </AlertDialog.Header>
    {#if kind === "ambiguous"}
      <ul class="space-y-2 text-sm text-muted-foreground">
        <li>
          <strong class="text-foreground">{m.s3_cancel()}</strong
          >{m.s3_switch_choice_cancel_detail()}
        </li>
        <li>
          <strong class="text-foreground">{m.s3_switch_direct()}</strong
          >{note
            ? m.s3_switch_turn_force_detail_note({ note })
            : m.s3_switch_turn_force_detail()}
        </li>
        <li>
          <strong class="text-foreground"
            >{m.s3_switch_interrupt_first()}</strong
          >{m.s3_switch_turn_interrupt_detail()}
        </li>
      </ul>
    {:else}
      <ul class="space-y-2 text-sm text-muted-foreground">
        <li>
          <strong class="text-foreground">{m.s3_keep_waiting()}</strong
          >{m.s3_switch_choice_wait_detail()}
        </li>
        <li>
          <strong class="text-foreground">{m.s3_force_switch()}</strong>{note
            ? m.s3_switch_choice_force_detail_note({ note })
            : m.s3_switch_choice_force_detail()}
        </li>
        <li>
          <strong class="text-foreground">{m.s3_cancel()}</strong
          >{m.s3_switch_choice_cancel_detail()}
        </li>
      </ul>
    {/if}
    <AlertDialog.Footer>
      <Button
        variant="outline"
        disabled={busy}
        onclick={() => onchoose("cancel")}>{m.s3_cancel()}</Button
      >
      <Button
        variant="destructive"
        disabled={busy}
        onclick={() => onchoose("force")}>{kind === "ambiguous"
          ? m.s3_switch_direct()
          : m.s3_force_switch()}</Button
      >
      {#if kind === "ambiguous"}
        <Button disabled={busy} onclick={() => onchoose("interrupt")}
          >{m.s3_switch_interrupt_first()}</Button
        >
      {:else}
        <Button disabled={busy} onclick={() => onchoose("wait")}
          >{m.s3_keep_waiting()}</Button
        >
      {/if}
    </AlertDialog.Footer>
  </AlertDialog.Content>
</AlertDialog.Root>
