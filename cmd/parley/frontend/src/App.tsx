import { useEffect } from "react";
import { Download, Pause, Play, Plus, Square } from "lucide-react";
import { ParleyService, Phase } from "./api";
import { attempt, connect, isLive, useStore } from "./store";
import { AgentPanel } from "./components/AgentPanel";
import { Conversation } from "./components/Conversation";
import { Setup } from "./components/Setup";
import { Button, Toasts } from "./components/ui";

export default function App() {
  const started = useStore((s) => s.started);
  useEffect(() => connect(), []);
  return (
    <div className="app">
      <Header />
      <div className="stage">
        <AgentPanel seat={0} />
        <main className="center">{started ? <Conversation /> : <Setup />}</main>
        <AgentPanel seat={1} />
      </div>
      <Toasts />
    </div>
  );
}

function Header() {
  const state = useStore((s) => s.state);
  const started = useStore((s) => s.started);
  const newConversation = useStore((s) => s.newConversation);
  const live = isLive(state);
  const phaseLabel: Record<string, string> = {
    [Phase.PhaseRunning]: "live",
    [Phase.PhasePaused]: "paused",
    [Phase.PhaseFinished]: "finished",
    [Phase.PhaseStopped]: "stopped",
  };
  return (
    <header className="header">
      <div className="brand">
        <span className="brand-mark">⇄</span> Parley
      </div>
      {started && state && (
        <div className="progress">
          <span className={`phase phase-${state.phase}`}>{phaseLabel[state.phase] ?? "starting"}</span>
          <span className="muted">
            turn {Math.min(state.turn + (live && state.speaker >= 0 ? 1 : 0), state.max_turns)} / {state.max_turns}
          </span>
          <div className="bar">
            <div style={{ width: `${(100 * state.turn) / Math.max(state.max_turns, 1)}%` }} />
          </div>
        </div>
      )}
      <span className="spacer" />
      {started && (
        <div className="controls">
          {state?.phase === Phase.PhaseRunning && (
            <Button icon={<Pause size={13} />} onClick={() => ParleyService.Pause()} title="Let the current turn finish, then wait">
              Pause
            </Button>
          )}
          {state?.phase === Phase.PhasePaused && (
            <Button variant="primary" icon={<Play size={13} />} onClick={() => ParleyService.Resume()}>
              Resume
            </Button>
          )}
          {live && (
            <Button variant="danger" icon={<Square size={12} />} onClick={() => ParleyService.Stop()} title="Interrupt the agent speaking">
              Stop
            </Button>
          )}
          <Button
            icon={<Download size={13} />}
            onClick={async () => {
              const path = await ParleyService.Export().catch((e) => {
                useStore.getState().toast("error", String(e));
                return "";
              });
              if (path) useStore.getState().toast("ok", `Saved to ${path}`);
            }}
          >
            Export
          </Button>
          <Button variant="ghost" icon={<Plus size={13} />} onClick={() => attempt(async () => newConversation())}>
            New
          </Button>
        </div>
      )}
    </header>
  );
}
