import { Phase } from "./api";

/** Go's time.Time arrives as an RFC 3339 string; absent pointers as null or undefined. */
export type When = string | Date | null | undefined;

export function ms(t: When): number | null {
  if (!t) return null;
  const v = new Date(t).getTime();
  return Number.isFinite(v) && v > 0 ? v : null;
}

export function clock(millis: number): string {
  const s = Math.max(0, Math.floor(millis / 1000));
  const m = Math.floor(s / 60);
  const h = Math.floor(m / 60);
  const pad = (n: number) => String(n).padStart(2, "0");
  return h > 0 ? `${h}:${pad(m % 60)}:${pad(s % 60)}` : `${pad(m)}:${pad(s % 60)}`;
}

export function elapsed(from: When, to: When, now: number): string {
  const a = ms(from);
  if (a == null) return "--:--";
  return clock((ms(to) ?? now) - a);
}

export function ago(t: When, now: number): string {
  const a = ms(t);
  if (a == null) return "";
  const s = Math.round((now - a) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function tokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

export const phaseSteps: { phase: Phase; label: string }[] = [
  { phase: Phase.PhaseProvisioning, label: "Sandbox" },
  { phase: Phase.PhasePreparing, label: "Workspace" },
  { phase: Phase.PhaseRunning, label: "Agent" },
  { phase: Phase.PhaseVerifying, label: "Verify" },
  { phase: Phase.PhaseCollecting, label: "Diff" },
];

const order = [Phase.PhaseQueued, ...phaseSteps.map((s) => s.phase), Phase.PhaseDone];

export function phaseIndex(p: Phase): number {
  const i = order.indexOf(p);
  return i < 0 ? order.length : i;
}

export function isTerminal(p: Phase): boolean {
  return p === Phase.PhaseDone || p === Phase.PhaseFailed || p === Phase.PhaseStopped;
}

export function cx(...names: (string | false | null | undefined)[]): string {
  return names.filter(Boolean).join(" ");
}

export function errorText(e: unknown): string {
  if (e instanceof Error) return e.message;
  if (typeof e === "string") return e;
  return JSON.stringify(e);
}
