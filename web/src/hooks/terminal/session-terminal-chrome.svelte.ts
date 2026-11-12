import { tick, untrack } from "svelte";
import { store, stored } from "../../platform/api";
import type { ChatScrollState } from "../../platform/capabilities";
import type { ChatCodeLinkHandler } from "../../domains/code/markdown-link";
import type { checkRevealTarget } from "../../domains/code/code-reveal";
import type { CodeReveal, SessionInfo } from "../../contracts/schemas";
import {
  captureFindReturnFocus,
  clearFindFocus,
  copySessionText,
  isEditableActiveElement,
  pasteFromSessionClipboard,
  type SessionClipboardContext,
  type SessionHybridView,
} from "../../domains/terminal/session-terminal-io";
import { parseTerminalExternalLink } from "../../domains/terminal/terminal-link";
import type {
  DraftOperation,
  TerminalDraft,
  TerminalDrafts,
  TextInsertion,
} from "../../domains/terminal/terminal-draft.svelte";
import { hasTouchInput } from "../../platform/touch-input";
import { createKeyboardSizeHold } from "./keyboard-size-hold";
import { keyboardSizeHold } from "./keyboard-size-hold-preference.svelte";
import type { KeyboardVisibility } from "../shared/viewport.svelte";
import { allowAutomaticInputFocus } from "../shared/input-focus";
import { m } from "$lib/paraglide/messages.js";

export function useSessionTerminalChrome(options: {
  id: () => string;
  code?: {
    codePanelState: { shown(): boolean; setShown(value: boolean): void };
    checkRevealTarget: typeof checkRevealTarget;
  };
  draft: TerminalDraft;
  drafts: TerminalDrafts;
  isMounted: () => boolean;
  isActiveAndVisible: () => boolean;
  isTerminalView: () => boolean;
  isTerminalVisible: () => boolean;
  isDesktop: () => boolean;
  focusFindBar: () => void;
  focusComposer: () => void;
  clearTerminalFind: () => void;
  focusFallback: () => void;
  fitTerminal: () => void;
  viewportHeight: () => number;
  keyboardVisibility: () => KeyboardVisibility;
  keyboardDismissed: () => boolean;
  releaseChatEditing: () => void;
  isCodePanelPoppedOut: () => boolean;
  insertText: (text: string, operation?: DraftOperation) => TextInsertion;
  uploadFiles: (
    files: FileList | File[],
    operation?: DraftOperation,
  ) => Promise<void>;
  setError: (message: string) => void;
  oninfo: (info: SessionInfo, connection: string) => void;
  onscrollstate?: (state: ChatScrollState) => void;
}) {
  let findOpen = $state(false);
  let findReturnFocus: HTMLElement | null = null;
  let sizeLocked = $state(stored("sizeLocked") === "1");
  let keyboardHeld = $state(false);
  let pasteOperation = $state<DraftOperation | undefined>();
  let pasteOpen = $state(false);
  let pasteText = $state("");
  let copyOpen = $state(false);
  let copyText = $state("");
  let linkOpen = $state(false);
  let linkUrl = $state("");
  let pendingCopy = $state<string | null>(null);
  // codeShown retains the workspace's sidebar visibility and persisted size
  // contract; choosing another panel does not collapse that sidebar.
  let codeShown = $state(options.code?.codePanelState.shown() ?? false);
  let panelView = $state<"picker" | "code" | "split">("code");
  $effect(() => options.code?.codePanelState.setShown(codeShown));
  let codeTarget = $state<CodeReveal>();
  let chatEditing = $state(false);
  let choiceClosed = $state(false);
  let choiceKind = $state<"ambiguous" | "timeout" | null>(null);

  const hold = createKeyboardSizeHold({
    canHold: () => keyboardSizeHold.enabled && hasTouchInput(),
    keyboardStays: isEditableActiveElement,
    onActive: (value) => (keyboardHeld = value),
    release: () => void tick().then(() => options.fitTerminal()),
  });

  $effect(() => {
    options.viewportHeight();
    hold.update(options.keyboardVisibility());
  });
  $effect(() => {
    if (!keyboardSizeHold.enabled) hold.cancel();
  });
  $effect(() => () => hold.dispose());

  function showFind() {
    if (!options.isTerminalView()) return;
    if (!findOpen) findReturnFocus = captureFindReturnFocus();
    if (!options.isDesktop()) codeShown = false;
    findOpen = true;
    void tick().then(() => {
      if (options.isActiveAndVisible()) options.focusFindBar();
    });
  }

  function closeFind() {
    findOpen = false;
    clearFindFocus(
      options.clearTerminalFind,
      hasTouchInput(),
      options.isActiveAndVisible,
      findReturnFocus,
      options.focusFallback,
      (fn) => void tick().then(fn),
    );
  }

  function restoreInputFocus(event?: Event) {
    event?.preventDefault();
    if (!allowAutomaticInputFocus()) return;
    void tick().then(() => {
      if (!options.isMounted() || !options.isActiveAndVisible()) return;
      if (findOpen) options.focusFindBar();
      else options.focusFallback();
    });
  }

  function setSizeLocked(value: boolean) {
    sizeLocked = value;
    store("sizeLocked", value ? "1" : "0");
    void tick().then(() => options.fitTerminal());
  }

  function showCode() {
    panelView = "code";
    codeShown = true;
  }

  function review(path: string) {
    if (!options.code) return;
    panelView = "code";
    if (!options.isCodePanelPoppedOut()) codeShown = true;
    codeTarget = { path, mode: "diff", key: (codeTarget?.key ?? 0) + 1 };
  }

  const openCodeLocation: ChatCodeLinkHandler = async (target) => {
    if (!options.code) return m.s4_code_feature_disabled();
    const failure = await options.code.checkRevealTarget(
      `/sessions/${options.id()}/code`,
      target,
    );
    if (failure) return failure;
    panelView = "code";
    if (!options.isCodePanelPoppedOut()) codeShown = true;
    codeTarget = { ...target, mode: "file", key: (codeTarget?.key ?? 0) + 1 };
  };

  const clipboardCtx: SessionClipboardContext = {
    get id() {
      return options.id();
    },
    isMounted: options.isMounted,
    isActiveAndVisible: options.isActiveAndVisible,
    isTerminalVisible: options.isTerminalVisible,
    draft: options.draft,
    drafts: options.drafts,
    insertText: options.insertText,
    uploadFiles: options.uploadFiles,
    focusComposer: options.focusComposer,
    setPendingCopy: (text) => (pendingCopy = text),
    openCopyDialog: (text) => {
      copyText = text;
      copyOpen = true;
    },
    openPasteDialog: (operation) => {
      pasteOperation = operation;
      pasteText = "";
      pasteOpen = true;
    },
    setError: options.setError,
  };

  function copyToClipboard(text: string, userGesture = false) {
    return copySessionText(text, userGesture, clipboardCtx);
  }

  function copyPending() {
    const text = pendingCopy;
    pendingCopy = null;
    if (text !== null) void copyToClipboard(text, true);
  }

  function syncSessionEffects(
    hybrid: SessionHybridView & {
      info?: SessionInfo | null;
      known: boolean;
      missing: boolean;
      awaitingTurnChoice: boolean;
      awaitingChoice: boolean;
    },
    terminalConnection: () => string,
    terminalGeneration: () => string | undefined,
  ) {
    $effect(() => {
      const current = hybrid.info;
      const connection =
        hybrid.view === "chat" ? hybrid.chat.connection : terminalConnection();
      if (current) untrack(() => options.oninfo(current, connection));
    });
    $effect(() => {
      if (hybrid.view !== "chat") chatEditing = false;
    });
    // The dismissal flag latches until the IME reopens or the page unlocks
    // into document scroll. Fixed shells (tablet, standalone, split panes,
    // code panel) never unlock, so react only to a newly observed dismissal:
    // otherwise the stale flag would keep releasing every later chat focus.
    let dismissalObserved = false;
    $effect(() => {
      const dismissed = options.keyboardDismissed();
      const observed = dismissed && !dismissalObserved;
      dismissalObserved = dismissed;
      if (observed && chatEditing) {
        chatEditing = false;
        options.releaseChatEditing();
      }
    });
    $effect(() => {
      const state = {
        chatView: hybrid.view === "chat",
        desktop: options.isDesktop(),
        codeShown,
        editing: chatEditing || options.keyboardVisibility() === "visible",
      };
      untrack(() => options.onscrollstate?.(state));
    });
    $effect(() => {
      if (hybrid.known && hybrid.missing) options.drafts.remove(options.id());
    });
    $effect(() => {
      const nextKind = hybrid.awaitingTurnChoice
        ? "ambiguous"
        : hybrid.awaitingChoice
          ? "timeout"
          : null;
      if (nextKind === choiceKind) return;
      choiceKind = nextKind;
      choiceClosed = false;
    });
    $effect(() => {
      const generation = terminalGeneration();
      if (generation) options.drafts.bindGeneration(options.draft, generation);
    });
  }

  return {
    get findOpen() {
      return findOpen;
    },
    get sizeLocked() {
      return sizeLocked;
    },
    get keyboardHeld() {
      return keyboardHeld;
    },
    get pasteOperation() {
      return pasteOperation;
    },
    get pasteOpen() {
      return pasteOpen;
    },
    set pasteOpen(value: boolean) {
      pasteOpen = value;
    },
    get pasteText() {
      return pasteText;
    },
    set pasteText(value: string) {
      pasteText = value;
    },
    get copyOpen() {
      return copyOpen;
    },
    set copyOpen(value: boolean) {
      copyOpen = value;
    },
    get copyText() {
      return copyText;
    },
    get linkOpen() {
      return linkOpen;
    },
    set linkOpen(value: boolean) {
      linkOpen = value;
    },
    get linkUrl() {
      return linkUrl;
    },
    openLinkDialog(url: string) {
      const href = parseTerminalExternalLink(url);
      if (!href) return;
      linkUrl = href;
      linkOpen = true;
    },
    get pendingCopy() {
      return pendingCopy;
    },
    set pendingCopy(value: string | null) {
      pendingCopy = value;
    },
    get codeShown() {
      return codeShown;
    },
    set codeShown(value: boolean) {
      codeShown = value;
    },
    get panelView() {
      return panelView;
    },
    set panelView(value: "picker" | "code" | "split") {
      panelView = value;
    },
    get codeTarget() {
      return codeTarget;
    },
    get chatEditing() {
      return chatEditing;
    },
    set chatEditing(value: boolean) {
      chatEditing = value;
    },
    get choiceClosed() {
      return choiceClosed;
    },
    set choiceClosed(value: boolean) {
      choiceClosed = value;
    },
    beginHold: (target: EventTarget) => hold.begin(target),
    showFind,
    closeFind,
    restoreInputFocus,
    setSizeLocked,
    showCode,
    review,
    openCodeLocation,
    copyToClipboard,
    copyPending,
    paste: () => pasteFromSessionClipboard(clipboardCtx),
    syncSessionEffects,
  };
}

export function createSessionUploadHandlers(options: {
  id: string;
  draft: TerminalDraft;
  drafts: TerminalDrafts;
  isMounted: () => boolean;
  isFilesAvailable: () => boolean;
  insertText: (text: string, operation?: DraftOperation) => TextInsertion;
  setError: (message: string) => void;
  onUploadNotice: (message: string) => void;
}) {
  return {
    uploadClipboardFiles(
      getUploads: () =>
        | {
            uploadFiles: (
              files: File[],
              operation?: DraftOperation,
            ) => Promise<void>;
          }
        | undefined,
    ) {
      return async (files: FileList | File[], operation?: DraftOperation) => {
        const uploads = getUploads();
        if (!uploads || !options.isFilesAvailable())
          throw new Error(m.s4_file_upload_unavailable());
        await uploads.uploadFiles(Array.from(files), operation);
      };
    },
    sendChatFile<R>(
      uploadFile: (
        id: string,
        file: File,
        progress: (fraction: number) => void,
        signal: AbortSignal,
      ) => Promise<R>,
    ) {
      return (
        file: File,
        progress: (fraction: number) => void,
        signal: AbortSignal,
      ) => {
        if (!options.isFilesAvailable())
          return Promise.reject(new Error(m.s4_file_upload_unavailable()));
        return uploadFile(options.id, file, progress, signal);
      };
    },
    attachments: {
      get: () => options.draft.attachments,
      set: (next: TerminalDraft["attachments"]) =>
        options.drafts.setAttachments(options.draft, next),
    },
    notifyUploadError(message: string) {
      if (options.isMounted()) options.setError(message);
      else if (message)
        options.onUploadNotice(
          m.s4_session_upload_notice({ id: options.id, message }),
        );
    },
    draftBridge: {
      begin: () => options.drafts.begin(options.draft),
      destination: (operation?: DraftOperation) =>
        options.drafts.destination(options.draft, operation),
      insert: options.insertText,
    },
  };
}
