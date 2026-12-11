// api.ts is the frontend's only door to Go: the generated service bindings,
// typed event subscriptions, and the routing of terminal output to the
// terminal that owns it.
import { Events } from "@wailsio/runtime";
import * as Ev from "../bindings/events";

export {
  AgentService,
  BackendService,
  FileService,
  KitService,
  ProcessService,
  SandboxService,
  SecretService,
  TerminalService,
} from "../bindings/github.com/docker/sandbox-sdk-samples/cmd/studio/services";
export type * from "../bindings/github.com/docker/sandbox-sdk-samples/cmd/studio/services";
export type { Entry } from "../bindings/github.com/docker/sandbox-sdk-samples/internal/remote/models";
export type { Event as AgentEvent } from "../bindings/github.com/docker/sandbox-sdk-samples/internal/agent/models";
export { EventKind as AgentEventKind } from "../bindings/github.com/docker/sandbox-sdk-samples/internal/agent/models";
export const EventNames = Ev;

type Events_ = Events.CustomEvents;

/** Subscribes to a typed event pushed by Go; returns the unsubscribe function. */
export function on<E extends keyof Events_>(name: E, fn: (data: Events_[E]) => void): () => void {
  return Events.On(name, (ev) => fn(ev.data as Events_[E]));
}

export function decodeBase64(b64: string): Uint8Array {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export function errorMessage(err: unknown): string {
  if (err instanceof Error) return err.message;
  if (typeof err === "string") return err;
  return JSON.stringify(err);
}

/**
 * terminalBus routes output events to the terminal that owns them. Output
 * that arrives before its terminal mounted is kept and replayed.
 */
class TerminalBus {
  private sinks = new Map<string, (data: Uint8Array) => void>();
  private pending = new Map<string, Uint8Array[]>();

  attach(id: string, sink: (data: Uint8Array) => void) {
    this.sinks.set(id, sink);
    for (const chunk of this.pending.get(id) ?? []) sink(chunk);
    this.pending.delete(id);
    return () => this.sinks.delete(id);
  }

  write(id: string, data: Uint8Array) {
    const sink = this.sinks.get(id);
    if (sink) sink(data);
    else this.pending.set(id, [...(this.pending.get(id) ?? []), data]);
  }
}

export const terminalBus = new TerminalBus();
