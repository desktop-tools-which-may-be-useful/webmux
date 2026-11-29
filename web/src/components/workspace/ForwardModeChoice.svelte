<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import type { ForwardMode } from "../../contracts/schemas";
  let { mode = $bindable() }: { mode: ForwardMode } = $props();
</script>

<SegmentedControl
  size="form"
  wrap
  bind:value={mode}
  aria-label={m.forward_mode()}
>
  <SegmentedControlItem value="webmux"
    >{m.forward_mode_webmux()}</SegmentedControlItem
  >
  <SegmentedControlItem value="cloudflare"
    >{m.forward_mode_cloudflare()}</SegmentedControlItem
  >
</SegmentedControl>
