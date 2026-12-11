import { Status, Steering, type State } from "./api";

export function ago(t: string | Date | null | undefined, now = Date.now()): string {
  if (!t) return "";
  const ms = new Date(t).getTime();
  if (!Number.isFinite(ms) || ms <= 0) return "";
  const s = Math.round((now - ms) / 1000);
  if (s < 45) return "just now";
  if (s < 3600) return `${Math.round(s / 60)}m ago`;
  if (s < 86400) return `${Math.round(s / 3600)}h ago`;
  return `${Math.round(s / 86400)}d ago`;
}

const statusText: Record<string, string> = {
  [Status.StatusIdle]: "Idle",
  [Status.StatusProvisioning]: "Creating sandbox",
  [Status.StatusCloning]: "Cloning repository",
  [Status.StatusConnecting]: "Starting agent",
  [Status.StatusReady]: "Ready",
  [Status.StatusWorking]: "Working",
  [Status.StatusDisconnected]: "Disconnected",
  [Status.StatusFailed]: "Failed",
  [Status.StatusGone]: "Sandbox deleted",
};

export function statusLabel(s: State): string {
  return statusText[s.status] ?? s.status;
}

/** The one place color means something in the sidebar: what a session is doing. */
export function statusTone(s: State): "busy" | "ok" | "bad" | "idle" {
  switch (s.status) {
    case Status.StatusWorking:
    case Status.StatusProvisioning:
    case Status.StatusCloning:
    case Status.StatusConnecting:
      return "busy";
    case Status.StatusReady:
      return "ok";
    case Status.StatusFailed:
    case Status.StatusGone:
    case Status.StatusDisconnected:
      return "bad";
  }
  return "idle";
}

export function isStarting(s: State): boolean {
  return s.status === Status.StatusProvisioning || s.status === Status.StatusCloning || s.status === Status.StatusConnecting;
}

export function canPrompt(s: State): boolean {
  return s.status === Status.StatusReady || s.status === Status.StatusWorking || s.status === Status.StatusDisconnected;
}

/** What sending while the agent works does, in the words of the button. */
export function steerVerb(s: Steering): { label: string; hint: string } {
  switch (s) {
    case Steering.SteerInline:
      return { label: "Steer", hint: "Folds your message into the running turn" };
    case Steering.SteerQueue:
      return { label: "Queue", hint: "Runs your message once this turn ends" };
    case Steering.SteerInterrupt:
      return { label: "Interrupt", hint: "Stops this turn and takes up your message" };
  }
  return { label: "Send", hint: "" };
}

export function shortPath(path: string): string {
  return path.replace(/^\/project\//, "");
}
