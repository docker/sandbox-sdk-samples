// api.ts is the frontend's only door to Go: the generated bindings and
// typed event subscriptions.
import { Events } from "@wailsio/runtime";
import * as Ev from "../bindings/events";

export { ParleyService } from "../bindings/github.com/docker/sandbox-sdk-samples/cmd/parley/services";
export type { AgentState, Activity } from "../bindings/github.com/docker/sandbox-sdk-samples/cmd/parley/services/models";
export type { Config, Message, Scenario, State } from "../bindings/github.com/docker/sandbox-sdk-samples/internal/parley/models";
export { Phase } from "../bindings/github.com/docker/sandbox-sdk-samples/internal/parley/models";
export type { Entry } from "../bindings/github.com/docker/sandbox-sdk-samples/internal/remote/models";
export const EventNames = Ev;

type Events_ = Events.CustomEvents;

/** Subscribes to a typed event pushed by Go; returns the unsubscribe function. */
export function on<E extends keyof Events_>(name: E, fn: (data: Events_[E]) => void): () => void {
  return Events.On(name, (ev) => fn(ev.data as Events_[E]));
}

export function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message;
  if (typeof err === "string") return err;
  return JSON.stringify(err);
}

/** The look of each seat: Claude on the left, Codex on the right. */
export const seats = [
  { name: "Claude", mark: "✳", tone: "claude" },
  { name: "Codex", mark: "◎", tone: "codex" },
] as const;
