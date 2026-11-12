import { m } from "$lib/paraglide/messages.js";
import { onDestroy, untrack } from "svelte";
import { SvelteSet } from "svelte/reactivity";
import { api } from "../../platform/api";
import { setBrowserChrome } from "../../platform/browser-chrome";
import { answerSwitch, changeView, chatActions } from "../../platform/chat-api";
import { errorMessage } from "../../platform/error";
import {
  buildHybridNotices,
  deriveHybridHeaderInfo,
  eligibilityText,
  hybridEndKey,
  resolveHybridView,
  resolveSwitchProgressPhase,
  switchConfirmations,
  switchSteps,
  switchTarget,
  type HybridAmbiguous,
  type HybridConfirm,
  type SwitchTarget,
} from "../../domains/sessions/hybrid";
export type { HybridNotice, HybridView } from "../../domains/sessions/hybrid";
export type { HybridSession } from "./hybrid-types";
import {
  returnQueuedDraft,
  type HybridSession,
  type HybridTerminal,
} from "./hybrid-types";
import { lookupSessionRecord } from "../../domains/sessions/recoverable";
import { sessionConflict } from "../../domains/sessions/session-conflict";
import {
  SessionInfoSchema,
  type AgentConnector,
  type ArchivedSession,
  type ChatEvent,
  type SessionInfo,
} from "../../contracts/schemas";
import type {
  TerminalDraft,
  TerminalDrafts,
} from "../../domains/terminal/terminal-draft.svelte";
import { createChatSocket } from "../chat/chat-socket.svelte";
import type { SessionCacheTier } from "../../domains/sessions/session-cache";

// A switch to the terminal stays on the progress until the new run has
// drawn on this page, at most this long; the progress stays at least
// minimumProgress so a fast switch does not flash.
const arrivalTimeout = 10_000;
const minimumProgress = 400;

// The hybrid side of the session page: the chat channel, where the session
// is, switching (with the D21 choice and the confirmation before a running
// turn is interrupted), switch notices, and the record fallback once the
// session is gone. Ordinary sessions only ever see view "terminal".
export function useHybrid(
  id: string,
  terminal: HybridTerminal,
  drafts: TerminalDrafts,
  draft: TerminalDraft,
  manageChrome = true,
  subscribeRemoved?: (listener: (id: string) => void) => () => void,
  available: () => boolean = () => true,
  cacheTier: () => SessionCacheTier = () => "active",
): HybridSession {
  const chat = createChatSocket(id, live);
  const actions = chatActions(id);
  onDestroy(() => {
    chat.dispose();
    clearTimeout(lingerTimer);
  });

  let record = $state.raw<ArchivedSession>();
  let lookup = $state<"none" | "found" | "present" | "absent" | "failed">(
    "none",
  );
  // The session as last read: from a terminal frame while the stream is
  // attached, otherwise from the server whenever the chat channel or the
  // stream reports a change. The latest of the two wins.
  let current = $state.raw<SessionInfo>();
  // Whether `current` was read from the server rather than the stream.
  let fromServer = $state(false);
  let requesting = $state<SwitchTarget | null>(null);
  let confirming = $state<HybridConfirm | null>(null);
  let answering = $state(false);
  let error = $state("");
  let notice = $state("");
  let dropped = $state.raw<string[]>([]);
  const dismissed = new SvelteSet<string>();
  let ambiguous = $state.raw<HybridAmbiguous | null>(null);
  // The connector a switch to chat reported missing.
  let switchConnector = $state.raw<AgentConnector>();
  // The install banner was closed on this page view.
  let connectorDismissed = $state(false);
  // The view before the current switch, for a switch first seen mid-way.
  let settled: SwitchTarget | undefined;
  // The session read that last reattached the terminal; one try per read.
  let reattachedFor: SessionInfo | undefined;

  const state = $derived(chat.state);
  // The session's streams exist: its terminal reported a chat view, or moved.
  const streaming = $derived(
    !!terminal.info?.views.includes("chat") || terminal.connection === "moved",
  );
  const known = $derived(available() && (streaming || !!state || !!record));
  const where = $derived(current?.view);
  const phase = $derived(current?.transition?.phase);
  const side = $derived<SwitchTarget | null>(phase ? null : (where ?? null));
  // A switch to the terminal seen on this page: the progress stays up until
  // the reattached stream drew the new run (terminalDrawn below).
  let arriving = $state(false);
  // The run on screen when the switch began; the new run must differ.
  let leftRun: string | undefined;
  // A switch keeps its progress on screen for minimumProgress.
  let lingering = $state(false);
  let lingerTimer: ReturnType<typeof setTimeout> | undefined;
  // Where the switch on screen goes, kept while its progress lingers.
  let movingTo = $state<SwitchTarget | null>(null);
  const moving = $derived(
    !!phase || (!!requesting && where !== requesting) || arriving,
  );
  const view = $derived(
    resolveHybridView({
      known,
      terminalConnection: terminal.connection,
      chatConnection: chat.connection,
      hasChatState: !!state,
      hasRecord: !!record,
      moving,
      lingering,
      where,
    }),
  );
  const target = $derived(
    view === "switching"
      ? (requesting ??
          (phase
            ? (current?.transition?.to ?? switchTarget(phase, settled))
            : arriving
              ? "terminal"
              : movingTo))
      : requesting,
  );
  const terminalDrawn = $derived.by(() => {
    const run = terminal.info?.generation;
    if (terminal.info?.status === "exited") return true;
    return (
      terminal.connection === "connected" &&
      !terminal.restoring &&
      !!run &&
      run !== leftRun &&
      terminal.drawn === run
    );
  });
  const endKey = $derived(
    hybridEndKey({
      terminalConnection: terminal.connection,
      chatConnection: chat.connection,
      state: current?.state,
      hasRecovery: !!state?.recovery,
    }),
  );
  const ended = $derived(endKey !== undefined);
  const info = $derived(
    record ??
      deriveHybridHeaderInfo(where, fromServer, current, terminal.info, state),
  );
  // While the stream is not attached, the session's view, transition and
  // header are read from the server on every change the chat channel or the
  // stream reports. The model's title re-reads the session so the server's
  // name precedence still applies.
  const readKey = $derived.by(() => {
    if (!known || terminal.connection === "connected") return undefined;
    return [
      state,
      chat.model.title,
      terminal.connection,
      chat.connection,
    ] as const;
  });

  $effect(() => {
    if (!streaming || !available()) return;
    untrack(() => chat.open());
    return () => chat.dispose();
  });
  $effect(() => {
    const tier = cacheTier();
    untrack(() => (tier === "cool" ? chat.suspend() : chat.resume()));
  });
  // Every terminal frame is the newest description of the session.
  $effect(() => {
    const next = terminal.info;
    if (!next) return;
    untrack(() => {
      current = next;
      fromServer = false;
    });
  });
  $effect(() => {
    if (side) settled = side;
  });
  // Each switch keeps its progress up for at least minimumProgress.
  $effect(() => {
    if (!moving) return;
    untrack(() => {
      lingering = true;
      clearTimeout(lingerTimer);
      lingerTimer = setTimeout(() => (lingering = false), minimumProgress);
    });
  });
  $effect(() => {
    if (view === "switching" && target) movingTo = target;
  });
  // A switch to the terminal, by this device or another, holds the progress
  // until the new run has drawn here; a switch that stays on the chat side,
  // a session that ended, or arrivalTimeout lets it go.
  $effect(() => {
    const toTerminal =
      (!!phase && target === "terminal") ||
      (requesting === "terminal" && where !== "terminal");
    if (arriving || !toTerminal) return;
    leftRun = untrack(() => terminal.info?.generation);
    arriving = true;
  });
  $effect(() => {
    if (!arriving) return;
    if (ended) arriving = false;
    else if (!phase && !requesting) {
      if (where === "chat") arriving = false;
      else if (where === "terminal" && terminalDrawn) arriving = false;
    }
  });
  $effect(() => {
    if (!arriving) return;
    const timer = setTimeout(() => (arriving = false), arrivalTimeout);
    return () => clearTimeout(timer);
  });
  // One read at a time: changes during a read ask for one more afterwards.
  let reading = false;
  let readAgain = false;
  let disposed = false;
  onDestroy(() => (disposed = true));
  function read() {
    if (reading) {
      readAgain = true;
      return;
    }
    reading = true;
    api(`/sessions/${id}`, SessionInfoSchema, "GET")
      .then((value) => {
        if (disposed) return;
        current = value;
        fromServer = true;
      })
      .catch(() => {
        // The next change reads it again; the page keeps the last one.
      })
      .finally(() => {
        reading = false;
        if (readAgain && !disposed) {
          readAgain = false;
          read();
        }
      });
  }
  $effect(() => {
    if (readKey === undefined) return;
    untrack(read);
  });
  $effect(() => {
    if (!manageChrome || cacheTier() !== "active" || view !== "chat" || !info)
      return;
    setBrowserChrome(`${info.title} · WebMux`, info.status === "running");
  });
  // Back on the terminal view, the stream that 4409 closed attaches again.
  $effect(() => {
    if (
      where !== "terminal" ||
      phase ||
      terminal.connection !== "moved" ||
      !fromServer ||
      !current ||
      reattachedFor === current
    )
      return;
    reattachedFor = current;
    terminal.reconnect();
  });
  let recordEpoch = 0;
  let recordController: AbortController | undefined;
  function refreshRecord() {
    if (!available()) return;
    recordController?.abort();
    const controller = new AbortController();
    recordController = controller;
    const epoch = ++recordEpoch;
    lookup = "none";
    lookupSessionRecord(id, controller.signal).then(
      (result) => {
        if (disposed || controller.signal.aborted || epoch !== recordEpoch)
          return;
        record = result.kind === "record" ? result.record : undefined;
        lookup =
          result.kind === "missing"
            ? "absent"
            : result.kind === "record"
              ? "found"
              : "present";
      },
      () => {
        if (!disposed && !controller.signal.aborted && epoch === recordEpoch) {
          record = undefined;
          lookup = "failed";
        }
      },
    );
  }
  const unsubscribeRemoved = subscribeRemoved?.((removed) => {
    if (removed === id) refreshRecord();
  });
  onDestroy(() => {
    unsubscribeRemoved?.();
    ++recordEpoch;
    recordController?.abort();
  });
  $effect(() => {
    if (!available() || !endKey) return;
    untrack(refreshRecord);
    return () => {
      ++recordEpoch;
      recordController?.abort();
    };
  });

  // Notices reaching this device off-timeline (e.g. returned prompts).
  function live(events: ChatEvent[]) {
    if (view === "chat") return;
    for (const event of events)
      if (event.kind === "notice" && event.notice.level !== "error")
        notice = event.notice.text;
  }

  async function run(to: SwitchTarget, agentSessionId?: string) {
    requesting = to;
    error = "";
    dropped = [];
    ambiguous = null;
    for (const key of dismissed)
      if (key.startsWith("failure:")) dismissed.delete(key);
    try {
      const result = await changeView(id, to, agentSessionId);
      if (result.draft) notice = returnQueuedDraft(drafts, draft, result.draft);
      dropped = result.dropped;
    } catch (err) {
      const conflict = sessionConflict(err);
      if (conflict?.reason === "session_ambiguous" && conflict.candidates)
        ambiguous = {
          message: conflict.error,
          candidates: conflict.candidates,
        };
      else if (conflict?.reason === "connector_missing" && conflict.connector) {
        switchConnector = conflict.connector;
        connectorDismissed = false;
      } else error = errorMessage(err);
    } finally {
      requesting = null;
    }
  }

  const progressPhase = $derived(
    resolveSwitchProgressPhase({ view, phase, where, target }),
  );
  const steps = $derived(
    progressPhase ? switchSteps(target, progressPhase) : [],
  );
  const chatUnavailable = $derived(
    side !== "terminal"
      ? ""
      : state
        ? eligibilityText(state.eligibility)
        : m.s3_connecting_chat_channel(),
  );
  const connector = $derived.by(() => {
    if (connectorDismissed) return undefined;
    const eligibility = state?.eligibility;
    if (side === "terminal" && eligibility?.reason === "connector_missing")
      return eligibility.connector ?? switchConnector;
    return switchConnector;
  });

  const notices = $derived(
    buildHybridNotices(state, where, error, notice, dropped, dismissed),
  );

  return {
    get known() {
      return known;
    },
    get view() {
      return view;
    },
    chat,
    actions,
    get info() {
      return info;
    },
    get side() {
      return side;
    },
    get target() {
      return target;
    },
    get steps() {
      return steps;
    },
    get chatUnavailable() {
      return chatUnavailable;
    },
    get confirming() {
      return confirming;
    },
    get awaitingTurnChoice() {
      return phase === "awaiting_turn_choice";
    },
    get awaitingChoice() {
      return phase === "awaiting_choice";
    },
    get answering() {
      return answering;
    },
    get notices() {
      return notices;
    },
    get recoverable() {
      return record;
    },
    get missing() {
      return lookup === "absent";
    },
    get checkingRecord() {
      return available() && ended && lookup === "none";
    },
    get connector() {
      return connector;
    },
    get ambiguous() {
      return ambiguous;
    },
    request(to) {
      if (requesting || view === "switching" || !side || to === side) return;
      notice = "";
      if (to === "chat" && chatUnavailable) {
        notice = m.s3_cannot_switch_to_chat_now({ reason: chatUnavailable });
        return;
      }
      const running =
        to === "terminal"
          ? !!state?.turn.running
          : terminal.info?.status === "running";
      if (running) confirming = { to, ...switchConfirmations[to] };
      else void run(to);
    },
    confirm() {
      const pending = confirming;
      confirming = null;
      if (pending) void run(pending.to);
    },
    cancelConfirm() {
      confirming = null;
    },
    async choose(choice) {
      answering = true;
      try {
        await answerSwitch(id, choice);
      } catch (err) {
        error = errorMessage(err);
      } finally {
        answering = false;
      }
    },
    pick(agentSessionId) {
      if (requesting || !agentSessionId) return;
      void run("chat", agentSessionId);
    },
    cancelPick() {
      ambiguous = null;
    },
    dismissConnector() {
      connectorDismissed = true;
    },
    dismiss(key) {
      if (key.startsWith("notice:")) notice = "";
      else if (key.startsWith("dropped:")) dropped = [];
      else {
        if (key.startsWith("failure:")) error = "";
        dismissed.add(key);
      }
    },
  };
}
