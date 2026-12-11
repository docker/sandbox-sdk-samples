import { useEffect, useState } from "react";
import { Agent, ArenaService, Preflight, RacePhase } from "./api";
import { Fleet } from "./components/Fleet";
import { Race } from "./components/Race";
import { Setup } from "./components/Setup";
import { Terminal, TerminalTarget } from "./components/Terminal";
import { cx } from "./format";
import { useRace } from "./store";

export default function App() {
  const { race, events, start, clear } = useRace();
  const [agents, setAgents] = useState<Agent[]>([]);
  const [preflight, setPreflight] = useState<Preflight | null>(null);
  const [judge, setJudge] = useState("");
  const [fleet, setFleet] = useState(false);
  const [terminal, setTerminal] = useState<TerminalTarget | null>(null);

  useEffect(() => {
    ArenaService.Catalog().then((a) => setAgents(a ?? []));
    ArenaService.JudgeName().then(setJudge);
    ArenaService.Preflight().then(setPreflight);
  }, []);

  const colorOf = (id: string) => agents.find((a) => a.id === id)?.color ?? "#8b8fa8";
  const racing = race && (race.phase === RacePhase.RaceRacing || race.phase === RacePhase.RaceJudging);

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand" onClick={() => !racing && clear()}>
          <span className="logo">⚔</span>
          <span className="wordmark">
            AGENT <b>ARENA</b>
          </span>
          <span className="powered">on Docker Sandboxes</span>
        </div>
        <span className="spacer" />
        <span className={cx("status-chip", preflight?.connected ? "ok" : preflight ? "bad" : "wait")}>
          <span className="dot" />
          {preflight ? (preflight.connected ? "connected" : "offline") : "connecting"}
        </span>
        {judge && <span className="status-chip">⚖ {judge}</span>}
        <button className="ghost" onClick={() => setFleet(!fleet)}>
          ☰ Fleet
        </button>
      </header>

      <main>
        {race ? (
          <Race race={race} events={events} onTerminal={setTerminal} onNewRace={clear} />
        ) : (
          <Setup agents={agents} preflight={preflight} onStart={start} />
        )}
      </main>

      {fleet && <Fleet onClose={() => setFleet(false)} onTerminal={setTerminal} colorOf={colorOf} />}
      {terminal && <Terminal target={terminal} onClose={() => setTerminal(null)} />}
    </div>
  );
}
