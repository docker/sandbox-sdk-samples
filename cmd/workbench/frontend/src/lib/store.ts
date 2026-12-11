import { create } from "zustand";
import { Events } from "@wailsio/runtime";
import {
  WorkbenchItems,
  WorkbenchReset,
  WorkbenchService,
  WorkbenchSession,
  type Agent,
  type Item,
  type ProjectView,
  type State,
  type TargetStatus,
} from "./api";

type Target = "cloud" | "local";

type Store = {
  agents: Agent[];
  projects: ProjectView[];
  sessions: Record<string, State>;
  items: Record<string, Item[]>;
  selected: string | null;
  target: Target;
  targets: Record<Target, TargetStatus | undefined>;

  load: () => Promise<void>;
  refreshProjects: () => Promise<void>;
  select: (id: string | null) => Promise<void>;
  setTarget: (t: Target) => Promise<void>;
  checkTargets: () => Promise<void>;
};

/** Upserts items by id: a later form of an item (a tool call completing) replaces it in place. */
function upsert(list: Item[], changed: Item[]): Item[] {
  const next = list.slice();
  for (const item of changed) {
    const i = next.findIndex((x) => x.id === item.id);
    if (i >= 0) next[i] = item;
    else next.push(item);
  }
  return next;
}

export const useWorkbench = create<Store>((set, get) => ({
  agents: [],
  projects: [],
  sessions: {},
  items: {},
  selected: null,
  target: "cloud",
  targets: { cloud: undefined, local: undefined },

  load: async () => {
    const [agents, target] = await Promise.all([WorkbenchService.Agents(), WorkbenchService.Target()]);
    set({ agents: agents ?? [], target: (target as Target) || "cloud" });
    await get().refreshProjects();
    void get().checkTargets();
  },

  refreshProjects: async () => {
    const projects = (await WorkbenchService.Projects()) ?? [];
    const sessions = { ...get().sessions };
    for (const p of projects) for (const s of p.sessions ?? []) sessions[s.id] = sessions[s.id] ?? s;
    set({ projects, sessions });
  },

  select: async (id) => {
    set({ selected: id });
    if (!id) return;
    const view = await WorkbenchService.OpenSession(id);
    set((s) => ({ sessions: { ...s.sessions, [id]: view.state }, items: { ...s.items, [id]: view.items ?? [] } }));
  },

  setTarget: async (t) => {
    await WorkbenchService.SetTarget(t);
    set({ target: t });
  },

  checkTargets: async () => {
    const [cloud, local] = await Promise.all([WorkbenchService.CheckTarget("cloud"), WorkbenchService.CheckTarget("local")]);
    set({ targets: { cloud, local } });
  },
}));

/** Feeds the store from the Go side's events. Call once. */
export function subscribe(): () => void {
  const offs = [
    Events.On(WorkbenchSession, (ev) => {
      const st = ev.data;
      useWorkbench.setState((s) => {
        const known = s.projects.some((p) => (p.sessions ?? []).some((x) => x.id === st.id));
        if (!known) void s.refreshProjects();
        return {
          sessions: { ...s.sessions, [st.id]: st },
          projects: s.projects.map((p) => ({ ...p, sessions: (p.sessions ?? []).map((x) => (x.id === st.id ? st : x)) })),
        };
      });
    }),
    Events.On(WorkbenchItems, (ev) => {
      const { sessionId, items } = ev.data;
      useWorkbench.setState((s) => ({ items: { ...s.items, [sessionId]: upsert(s.items[sessionId] ?? [], items ?? []) } }));
    }),
    Events.On(WorkbenchReset, (ev) => {
      const { sessionId, items } = ev.data;
      useWorkbench.setState((s) => ({ items: { ...s.items, [sessionId]: items ?? [] } }));
    }),
  ];
  return () => offs.forEach((off) => off());
}

export function useSelectedSession() {
  return useWorkbench((s) => (s.selected ? s.sessions[s.selected] : undefined));
}

export function errorText(e: unknown): string {
  if (e instanceof Error) return e.message;
  if (typeof e === "string") return e;
  try {
    return JSON.stringify(e);
  } catch {
    return String(e);
  }
}
