import { useEffect, useRef, useState } from "react";
import { ArenaService, LaneView, RacePhase, RaceView } from "../api";
import { clock, ms } from "../format";
import { LaneEvents, useNow } from "../store";
import { DiffViewer, RawLog } from "./Diff";
import { JudgePanel, Podium } from "./Judge";
import { Lane } from "./Lane";
import { TerminalTarget } from "./Terminal";

type Props = { race: RaceView; events: LaneEvents; onTerminal: (t: TerminalTarget) => void; onNewRace: () => void };

const phaseText: Record<string, string> = {
  [RacePhase.RaceRacing]: "Racing",
  [RacePhase.RaceJudging]: "Judging",
  [RacePhase.RaceFinished]: "Finished",
  [RacePhase.RaceCancelled]: "Cancelled",
};

export function Race({ race, events, onTerminal, onNewRace }: Props) {
  const now = useNow(500);
  const [diff, setDiff] = useState<LaneView | null>(null);
  const [rawLog, setRawLog] = useState<LaneView | null>(null);
  const [podium, setPodium] = useState(false);
  const shownPodium = useRef<string | null>(null);

  // Raise the podium once, when the verdict lands.
  useEffect(() => {
    if (race.verdict && shownPodium.current !== race.id) {
      shownPodium.current = race.id;
      setPodium(true);
    }
  }, [race.verdict, race.id]);

  const over = race.phase === RacePhase.RaceFinished || race.phase === RacePhase.RaceCancelled;
  const started = ms(race.startedAt) ?? now;
  const total = clock((ms(race.finishedAt) ?? now) - started);
  const showJudge = race.phase === RacePhase.RaceJudging || !!race.judgeText || !!race.judgeError;

  return (
    <div className="race">
      <section className="race-bar">
        <div className="race-phase">
          <span className={`live-dot ph-${race.phase}`} />
          <b>{phaseText[race.phase]}</b>
          <span className="mono">{total}</span>
        </div>
        <div className="race-task" title={race.config.task}>
          {race.config.task}
        </div>
        <div className="race-meta">
          {race.config.repo && <span className="tag">⎇ {race.config.repo}</span>}
          {race.config.verify && <span className="tag mono">✓ {race.config.verify}</span>}
          <span className="tag mono">race {race.id}</span>
        </div>
        <div className="race-actions">
          {race.verdict && (
            <button className="ghost" onClick={() => setPodium(true)}>
              🏆 Podium
            </button>
          )}
          {!over ? (
            <button className="danger" onClick={() => ArenaService.CancelRace()}>
              Cancel race
            </button>
          ) : (
            <button className="btn-start small" onClick={onNewRace}>
              New race
            </button>
          )}
        </div>
      </section>

      <div className="lanes" style={{ "--lanes": race.lanes.length } as React.CSSProperties}>
        {race.lanes.map((l) => (
          <Lane
            key={l.id}
            lane={l}
            events={events[l.id] ?? []}
            hasVerify={!!race.config.verify}
            now={now}
            winner={race.verdict?.winnerId === l.id}
            onDiff={setDiff}
            onRawLog={setRawLog}
            onTerminal={(lane) => onTerminal({ sandboxId: lane.sandboxId!, dir: lane.workDir || "/home/agent", title: `${lane.agent.name}'s sandbox`, color: lane.agent.color })}
          />
        ))}
      </div>

      {showJudge && <JudgePanel race={race} />}

      {podium && <Podium race={race} onClose={() => setPodium(false)} onDiff={(l) => (setPodium(false), setDiff(l))} />}
      {diff && <DiffViewer lane={race.lanes.find((l) => l.id === diff.id) ?? diff} onClose={() => setDiff(null)} />}
      {rawLog && <RawLog lane={rawLog} onClose={() => setRawLog(null)} />}
    </div>
  );
}
