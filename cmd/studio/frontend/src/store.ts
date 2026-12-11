// store.ts holds the app state that outlives a component: the sandbox list
// pushed by Go, the navigation, open terminals and agent conversations
// (both keep going while you look elsewhere), toasts and modal dialogs.
import { create } from "zustand";
import {
  AgentEventKind,
  AgentService,
  BackendService,
  BackendStatus,
  EventNames,
  SandboxSummary,
  TerminalService,
  decodeBase64,
  errorMessage,
  on,
  terminalBus,
} from "./api";

export type Tab = "overview" | "terminal" | "files" | "processes" | "agent";
export type Target = "cloud" | "local";
export type Page = "sandboxes" | "secrets";

export interface Term {
  id: string;
  title: string;
  exited?: { code: number; error?: string };
}

export type AgentItem =
  | { kind: "user"; text: string }
  | { kind: "text"; text: string }
  | { kind: "tool"; toolId: string; tool: string; summary: string; result?: string; isError?: boolean }
  | { kind: "error"; text: string };

export interface Conversation {
  items: AgentItem[];
  busy: boolean;
}

export interface Toast {
  id: number;
  kind: "ok" | "error";
  text: string;
}

export type Dialog =
  | { kind: "confirm"; title: string; message: string; danger?: boolean; resolve: (ok: boolean) => void }
  | { kind: "prompt"; title: string; label: string; value: string; resolve: (v: string | null) => void };

interface State {
  backend: BackendStatus | null;
  switching: Target | null;
  sandboxes: SandboxSummary[];
  loaded: boolean;
  page: Page;
  selected: string | null;
  tabs: Record<string, Tab>;
  creating: boolean;
  terminals: Record<string, Term[]>;
  activeTerm: Record<string, string>;
  openingTerm: Record<string, boolean>;
  conversations: Record<string, Conversation>;
  toasts: Toast[];
  dialog: Dialog | null;

  useBackend(target: Target): Promise<void>;
  select(id: string | null): void;
  setPage(p: Page): void;
  setTab(sandboxId: string, tab: Tab): void;
  setCreating(v: boolean): void;
  openTerminal(sandboxId: string, rows: number, cols: number): Promise<void>;
  closeTerminal(sandboxId: string, termId: string): void;
  setActiveTerm(sandboxId: string, termId: string): void;
  ask(sandboxId: string, prompt: string): Promise<void>;
  resetAgent(sandboxId: string): void;
  toast(kind: Toast["kind"], text: string): void;
  dismiss(id: number): void;
}

let toastSeq = 0;

export const useStore = create<State>((set, get) => ({
  backend: null,
  switching: null,
  sandboxes: [],
  loaded: false,
  page: "sandboxes",
  selected: null,
  tabs: {},
  creating: false,
  terminals: {},
  activeTerm: {},
  openingTerm: {},
  conversations: {},
  toasts: [],
  dialog: null,

  async useBackend(target) {
    if (get().switching || get().backend?.target === target) return;
    set({ switching: target });
    try {
      const status = await BackendService.Use(target);
      applyBackend(status);
      get().toast("ok", target === "local" ? "Using the local sandbox daemon" : "Using Docker Cloud");
    } catch (e) {
      get().toast("error", errorMessage(e));
    } finally {
      set({ switching: null });
    }
  },

  select: (id) => set({ selected: id, page: "sandboxes" }),
  setPage: (page) => set({ page }),
  setTab: (sandboxId, tab) => set((s) => ({ tabs: { ...s.tabs, [sandboxId]: tab } })),
  // Every way in (button, ⌘N, the app menu) goes through here: a backend
  // that does not answer cannot create anything.
  setCreating: (creating) => set({ creating: creating && !get().backend?.error }),

  async openTerminal(sandboxId, rows, cols) {
    if (get().openingTerm[sandboxId]) return;
    const setOpening = (v: boolean) => set((s) => ({ openingTerm: { ...s.openingTerm, [sandboxId]: v } }));
    setOpening(true);
    try {
      const n = (get().terminals[sandboxId] ?? []).length + 1;
      const t = await TerminalService.Open(sandboxId, `bash ${n}`, rows, cols);
      set((s) => ({
        terminals: { ...s.terminals, [sandboxId]: [...(s.terminals[sandboxId] ?? []), { id: t.id, title: t.title }] },
        activeTerm: { ...s.activeTerm, [sandboxId]: t.id },
      }));
    } catch (e) {
      get().toast("error", errorMessage(e));
    } finally {
      setOpening(false);
    }
  },

  closeTerminal(sandboxId, termId) {
    void TerminalService.Close(termId);
    set((s) => {
      const list = (s.terminals[sandboxId] ?? []).filter((t) => t.id !== termId);
      const active = s.activeTerm[sandboxId] === termId ? list.at(-1)?.id ?? "" : s.activeTerm[sandboxId];
      return { terminals: { ...s.terminals, [sandboxId]: list }, activeTerm: { ...s.activeTerm, [sandboxId]: active } };
    });
  },

  setActiveTerm: (sandboxId, termId) => set((s) => ({ activeTerm: { ...s.activeTerm, [sandboxId]: termId } })),

  async ask(sandboxId, prompt) {
    updateConversation(sandboxId, (c) => ({ items: [...c.items, { kind: "user", text: prompt }], busy: true }));
    try {
      await AgentService.Ask(sandboxId, prompt);
    } catch (e) {
      updateConversation(sandboxId, (c) => ({ items: [...c.items, { kind: "error", text: errorMessage(e) }], busy: false }));
    }
  },

  resetAgent(sandboxId) {
    void AgentService.Reset(sandboxId);
    set((s) => ({ conversations: { ...s.conversations, [sandboxId]: { items: [], busy: false } } }));
  },

  toast(kind, text) {
    const id = ++toastSeq;
    set((s) => ({ toasts: [...s.toasts, { id, kind, text }] }));
    setTimeout(() => get().dismiss(id), kind === "error" ? 8000 : 3500);
  },
  dismiss: (id) => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })),
}));

/**
 * Records the backend in use. Moving to another backend drops everything
 * that belonged to the old one: its sandboxes, terminals and chats.
 */
function applyBackend(status: BackendStatus) {
  useStore.setState((s) => {
    if (s.backend && s.backend.target === status.target) return { backend: status };
    return {
      backend: status,
      sandboxes: [],
      loaded: false,
      selected: null,
      tabs: {},
      terminals: {},
      activeTerm: {},
      openingTerm: {},
      conversations: {},
    };
  });
}

/** Reads the backend in use, at startup. */
export async function loadBackend() {
  applyBackend(await BackendService.Current());
}

function updateConversation(sandboxId: string, fn: (c: Conversation) => Conversation) {
  useStore.setState((s) => {
    const c = s.conversations[sandboxId] ?? { items: [], busy: false };
    return { conversations: { ...s.conversations, [sandboxId]: fn(c) } };
  });
}

/** Promise-based modal dialogs, rendered by <Dialogs/>. */
export const dialogs = {
  confirm(title: string, message: string, danger = false): Promise<boolean> {
    return new Promise((resolve) => useStore.setState({ dialog: { kind: "confirm", title, message, danger, resolve } }));
  },
  prompt(title: string, label: string, value = ""): Promise<string | null> {
    return new Promise((resolve) => useStore.setState({ dialog: { kind: "prompt", title, label, value, resolve } }));
  },
};

/** Runs an action and reports its failure as a toast; returns whether it succeeded. */
export async function attempt(action: () => Promise<unknown>, success?: string): Promise<boolean> {
  try {
    await action();
    if (success) useStore.getState().toast("ok", success);
    return true;
  } catch (e) {
    useStore.getState().toast("error", errorMessage(e));
    return false;
  }
}

/**
 * Takes back the terminals Go still has open, after a reload of the page:
 * their shells kept running, and new output shows up in them again.
 */
export async function adoptTerminals() {
  const open = (await TerminalService.List()) ?? [];
  const terminals: Record<string, Term[]> = {};
  const activeTerm: Record<string, string> = {};
  for (const t of open) {
    (terminals[t.sandbox_id] ??= []).push({ id: t.id, title: t.title });
    activeTerm[t.sandbox_id] = t.id;
  }
  useStore.setState({ terminals, activeTerm });
}

/** Wires the events Go pushes into the store. Call once. */
export function connectEvents(): () => void {
  const offs = [
    on(EventNames.SandboxesChanged, (list) => {
      const sandboxes = list ?? [];
      useStore.setState((s) => ({
        sandboxes,
        loaded: true,
        selected: s.selected && !sandboxes.some((b) => b.id === s.selected) ? null : s.selected,
      }));
    }),
    on(EventNames.TerminalOutput, (e) => terminalBus.write(e.id, decodeBase64(e.data))),
    on(EventNames.TerminalExit, (e) =>
      useStore.setState((s) => {
        const terminals = Object.fromEntries(
          Object.entries(s.terminals).map(([sid, list]) => [
            sid,
            list.map((t) => (t.id === e.id ? { ...t, exited: { code: e.exit_code, error: e.error } } : t)),
          ]),
        );
        return { terminals };
      }),
    ),
    on(EventNames.AgentEvent, ({ sandbox_id, event }) =>
      updateConversation(sandbox_id, (c) => {
        switch (event.kind) {
          case AgentEventKind.EventText:
            return { ...c, items: [...c.items, { kind: "text", text: event.text ?? "" }] };
          case AgentEventKind.EventToolCall:
            return {
              ...c,
              items: [...c.items, { kind: "tool", toolId: event.tool_id ?? "", tool: event.tool ?? "", summary: event.summary ?? "" }],
            };
          case AgentEventKind.EventToolResult:
            return {
              ...c,
              items: c.items.map((it) =>
                it.kind === "tool" && it.toolId === event.tool_id ? { ...it, result: event.text ?? "", isError: event.is_error } : it,
              ),
            };
          default:
            return c;
        }
      }),
    ),
    on(EventNames.AgentDone, ({ sandbox_id, error }) =>
      updateConversation(sandbox_id, (c) => ({
        items: error ? [...c.items, { kind: "error", text: error }] : c.items,
        busy: false,
      })),
    ),
    on(EventNames.BackendChanged, (status) => applyBackend(status)),
    on(EventNames.AppNavigate, ({ sandbox_id }) => useStore.getState().select(sandbox_id)),
    on(EventNames.AppCommand, (cmd) => {
      if (cmd === "new-sandbox") {
        useStore.setState({ page: "sandboxes" });
        useStore.getState().setCreating(true);
      }
      if (cmd === "show-secrets") useStore.setState({ page: "secrets" });
    }),
  ];
  return () => offs.forEach((off) => off());
}
