// store.ts holds what Go pushes (the agents, the conversation, each agent's
// activity) and the few things the UI decides (toasts).
import { create } from "zustand";
import { AgentState, EventNames, Message, ParleyService, Phase, Scenario, State, errorMessage, on } from "./api";

export interface ActivityLine {
  id: number;
  at: number;
  line: string;
}

export interface Toast {
  id: number;
  kind: "ok" | "error";
  text: string;
}

const maxActivity = 400;

interface Store {
  agents: AgentState[];
  scenarios: Scenario[];
  messages: Message[];
  state: State | null;
  activity: [ActivityLine[], ActivityLine[]];
  started: boolean; // a conversation exists: show it instead of the setup
  toasts: Toast[];
  toast(kind: Toast["kind"], text: string): void;
  newConversation(): void;
}

let seq = 0;

export const useStore = create<Store>((set, get) => ({
  agents: [],
  scenarios: [],
  messages: [],
  state: null,
  activity: [[], []],
  started: false,
  toasts: [],
  toast(kind, text) {
    const id = ++seq;
    set((s) => ({ toasts: [...s.toasts, { id, kind, text }] }));
    setTimeout(() => set((s) => ({ toasts: s.toasts.filter((t) => t.id !== id) })), kind === "error" ? 8000 : 3000);
  },
  // Back to the setup; the running conversation, if any, is stopped.
  newConversation() {
    if (isLive(get().state)) void ParleyService.Stop();
    set({ started: false, messages: [], state: null, activity: [[], []] });
  },
}));

export function isLive(s: State | null): boolean {
  return s?.phase === Phase.PhaseRunning || s?.phase === Phase.PhasePaused;
}

/** Runs an action, reporting a failure as a toast; returns whether it worked. */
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

/** Starts a conversation and switches to its view. */
export async function start(cfg: Parameters<typeof ParleyService.Start>[0]) {
  useStore.setState({ messages: [], state: null, activity: [[], []] });
  if (await attempt(() => ParleyService.Start(cfg))) useStore.setState({ started: true });
}

/** Loads what Go knows and subscribes to what it pushes. Call once. */
export function connect(): () => void {
  void ParleyService.Agents().then((a) => useStore.setState({ agents: a ?? [] }));
  void ParleyService.Scenarios().then((s) => useStore.setState({ scenarios: s ?? [] }));
  const offs = [
    on(EventNames.ParleyAgents, (agents) => useStore.setState({ agents: agents ?? [] })),
    on(EventNames.ParleyMessage, (m) =>
      useStore.setState((s) => (s.messages.some((x) => x.id === m.id) ? s : { messages: [...s.messages, m] })),
    ),
    on(EventNames.ParleyState, (state) => useStore.setState({ state })),
    on(EventNames.ParleyActivity, ({ seat, line }) =>
      useStore.setState((s) => {
        const activity: Store["activity"] = [s.activity[0], s.activity[1]];
        activity[seat] = [...activity[seat], { id: ++seq, at: Date.now(), line }].slice(-maxActivity);
        return { activity };
      }),
    ),
  ];
  return () => offs.forEach((off) => off());
}
