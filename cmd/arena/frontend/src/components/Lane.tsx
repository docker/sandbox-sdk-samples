import { useState } from "react";
import { ArenaService, Event, LaneView, Phase } from "../api";
import { cx, elapsed, errorText, isTerminal, phaseIndex, phaseSteps, tokens } from "../format";
import { Timeline } from "./Timeline";

type Props = {
  lane: LaneView;
  events: Event[];
  hasVerify: boolean;
  now: number;
  winner: boolean;
  onTerminal: (lane: LaneView) => void;
  onDiff: (lane: LaneView) => void;
  onRawLog: (lane: LaneView) => void;
};

const phaseLabel: Record<string, string> = {
  [Phase.PhaseQueued]: "queued",
  [Phase.PhaseProvisioning]: "creating sandbox",
  [Phase.PhasePreparing]: "preparing workspace",
  [Phase.PhaseRunning]: "working",
  [Phase.PhaseVerifying]: "verifying",
  [Phase.PhaseCollecting]: "collecting diff",
  [Phase.PhaseDone]: "finished",
  [Phase.PhaseFailed]: "failed",
  [Phase.PhaseStopped]: "stopped",
};

export function Lane({ lane, events, hasVerify, now, winner, onTerminal, onDiff, onRawLog }: Props) {
  const [stopping, setStopping] = useState(false);
  const [error, setError] = useState("");
  const { agent, stats } = lane;
  const done = isTerminal(lane.phase);
  const steps = phaseSteps.filter((s) => hasVerify || s.phase !== Phase.PhaseVerifying);
  const current = phaseIndex(lane.phase);
  const running = lane.phase === Phase.PhaseRunning;

  const stop = async () => {
    setStopping(true);
    try {
      await ArenaService.StopLane(lane.id);
    } catch (e) {
      setError(errorText(e));
      setStopping(false);
    }
  };

  return (
    <article className={cx("lane", `p-${lane.phase}`, winner && "winner")} style={{ "--agent": agent.color } as React.CSSProperties}>
      <header className="lane-head">
        <div className="lane-id">
          <span className="agent-dot" />
          <div>
            <div className="lane-name">
              {agent.name}
              {winner && <span className="crown">👑</span>}
            </div>
            <div className="lane-sub">
              {agent.vendor} · {agent.model}
            </div>
          </div>
        </div>
        <div className="lane-clock">
          <div className="big">{elapsed(lane.agentStartedAt ?? lane.startedAt, lane.agentEndedAt ?? (done ? lane.finishedAt : null), now)}</div>
          <div className={cx("phase-badge", `b-${lane.phase}`)}>{phaseLabel[lane.phase]}</div>
        </div>
      </header>

      <ol className="stepper">
        {steps.map((s) => {
          const i = phaseIndex(s.phase);
          const state = lane.phase === Phase.PhaseFailed && i === current ? "bad" : i < current || lane.phase === Phase.PhaseDone ? "done" : i === current ? "now" : "todo";
          return (
            <li key={s.phase} className={cx("st", `st-${state}`)}>
              <span className="st-dot" />
              <span>{s.label}</span>
            </li>
          );
        })}
      </ol>

      <div className="stats">
        <Stat label="tools" value={stats.toolCalls} />
        <Stat label="commands" value={stats.commands} />
        <Stat label="files" value={stats.filesTouched?.length ?? 0} />
        <Stat label="tokens" value={tokens(stats.usage.inputTokens + stats.usage.outputTokens + stats.usage.cachedTokens)} />
        <Stat label="cost" value={stats.usage.costUSD ? `$${stats.usage.costUSD.toFixed(2)}` : "—"} />
      </div>

      {lane.phase === Phase.PhaseProvisioning && (
        <div className="provisioning">
          <div className="pulse" />
          <div>
            <div>Creating sandbox{lane.operationStatus ? ` · operation ${lane.operationStatus}` : ""}</div>
            <div className="mono muted small">{lane.sandboxId || "requesting…"}</div>
          </div>
        </div>
      )}

      <Timeline events={events} color={agent.color} />

      {(lane.verify || lane.diff || lane.score || lane.error) && (
        <div className="outcome">
          {lane.verify && (
            <div className={cx("verify", lane.verify.passed ? "pass" : "fail")} title={lane.verify.output}>
              {lane.verify.passed ? "✓ verification passed" : `✗ verification failed · exit ${lane.verify.exitCode}`}
            </div>
          )}
          {lane.diff && (
            <button className="diffstat" onClick={() => onDiff(lane)}>
              <span>{lane.diff.files?.length ?? 0} files</span>
              <span className="add">+{lane.diff.added}</span>
              <span className="del">−{lane.diff.removed}</span>
            </button>
          )}
          {lane.score && (
            <div className="score">
              <span className="rank">#{lane.score.rank}</span>
              <span className="points">{lane.score.points}</span>
              <span className="headline">{lane.score.headline}</span>
            </div>
          )}
          {lane.error && <div className="lane-error">{lane.error}</div>}
          {error && <div className="lane-error">{error}</div>}
        </div>
      )}

      <footer className="lane-foot">
        <button className="ghost" disabled={!lane.sandboxId || lane.phase === Phase.PhaseProvisioning} onClick={() => onTerminal(lane)}>
          ⌨ Jump in
        </button>
        <button className="ghost" onClick={() => onRawLog(lane)} disabled={!lane.processId}>
          Raw log
        </button>
        <button className="ghost" onClick={() => onDiff(lane)} disabled={!lane.diff}>
          Diff
        </button>
        <span className="spacer" />
        {running && (
          <button className="danger" onClick={stop} disabled={stopping}>
            {stopping ? "Calling time…" : "Call time"}
          </button>
        )}
      </footer>
    </article>
  );
}

function Stat({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="stat">
      <b>{value}</b>
      <span>{label}</span>
    </div>
  );
}
