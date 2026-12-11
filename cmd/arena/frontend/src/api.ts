// One import point for everything the Go side exposes.
export { ArenaService, FleetService, TerminalService } from "../bindings/github.com/docker/sandbox-sdk-samples/cmd/arena/services";
export type { LaneEventPayload, TerminalData, TerminalExit } from "../bindings/github.com/docker/sandbox-sdk-samples/cmd/arena/services";
export { EventKind, EventStatus, Phase, RacePhase } from "../bindings/github.com/docker/sandbox-sdk-samples/internal/arena";
export type {
  Agent,
  AgentReadiness,
  Config,
  DiffSummary,
  Event,
  LaneView,
  Preflight,
  ProcessRow,
  SandboxRow,
  Score,
  Verdict,
} from "../bindings/github.com/docker/sandbox-sdk-samples/internal/arena";
export { ArenaEvent, ArenaJudge, ArenaLane, ArenaRace, TerminalData as TerminalDataEvent, TerminalExit as TerminalExitEvent } from "../bindings/events";

import type { LaneView, RaceView as WireRaceView } from "../bindings/github.com/docker/sandbox-sdk-samples/internal/arena";

/** A race as the UI uses it: Go's nil slices, which arrive as null, are empty lists here. */
export type RaceView = Omit<WireRaceView, "lanes"> & { lanes: LaneView[] };

export function normalizeRace(v: WireRaceView): RaceView {
  return { ...v, lanes: v.lanes ?? [] };
}
