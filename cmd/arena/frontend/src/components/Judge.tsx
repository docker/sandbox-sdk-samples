import { useMemo } from "react";
import { marked } from "marked";
import DOMPurify from "dompurify";
import { LaneView, RacePhase, RaceView } from "../api";
import { cx } from "../format";

function markdown(text: string): string {
  return DOMPurify.sanitize(marked.parse(text, { async: false, gfm: true, breaks: false }));
}

export function JudgePanel({ race }: { race: RaceView }) {
  const html = useMemo(() => markdown(race.judgeText || ""), [race.judgeText]);
  const judging = race.phase === RacePhase.RaceJudging;
  return (
    <section className={cx("judge", judging && "live")}>
      <header>
        <span className="gavel">⚖</span>
        <div>
          <div className="judge-title">{judging ? "The judge is deliberating" : "The judge's verdict"}</div>
          <div className="muted small">{race.judgeName}</div>
        </div>
        {judging && <span className="spinner big" />}
      </header>
      {race.judgeText ? <div className="judge-text prose" dangerouslySetInnerHTML={{ __html: html }} /> : <div className="muted">Reading every diff…</div>}
      {race.judgeError && <div className="error-text">{race.judgeError}</div>}
    </section>
  );
}

const medals = ["🥇", "🥈", "🥉"];

/** Places the top three on a podium, winner in the middle. */
export function Podium({ race, onClose, onDiff }: { race: RaceView; onClose: () => void; onDiff: (lane: LaneView) => void }) {
  const ranked = race.lanes.filter((l) => l.score).sort((a, b) => a.score!.rank - b.score!.rank);
  if (!ranked.length) return null;
  const top = ranked.slice(0, 3);
  const arranged = top.length === 3 ? [top[1], top[0], top[2]] : top.length === 2 ? [top[1], top[0]] : top;
  const winner = ranked[0];

  return (
    <div className="podium-overlay" onClick={onClose}>
      <div className="confetti" aria-hidden>
        {Array.from({ length: 60 }, (_, i) => (
          <i key={i} style={{ "--i": i, "--c": race.lanes[i % race.lanes.length].agent.color } as React.CSSProperties} />
        ))}
      </div>
      <div className="podium" onClick={(e) => e.stopPropagation()}>
        <div className="podium-kicker">Winner</div>
        <h2 style={{ color: winner.agent.color }}>{winner.agent.name}</h2>
        {race.verdict?.summary && <p className="podium-summary">{race.verdict.summary}</p>}
        <div className="steps">
          {arranged.map((l) => {
            const rank = l.score!.rank;
            return (
              <div key={l.id} className={cx("place", `place-${rank}`)} style={{ "--agent": l.agent.color } as React.CSSProperties}>
                <div className="place-who">
                  <span className="medal">{medals[rank - 1]}</span>
                  <b>{l.agent.name}</b>
                  <span className="place-points">{l.score!.points} pts</span>
                  <span className="place-headline">{l.score!.headline}</span>
                </div>
                <div className="block">{rank}</div>
              </div>
            );
          })}
        </div>
        <div className="scorecards">
          {ranked.map((l) => (
            <div key={l.id} className="scorecard" style={{ "--agent": l.agent.color } as React.CSSProperties}>
              <div className="scorecard-head">
                <span>#{l.score!.rank}</span>
                <b>{l.agent.name}</b>
                <span className="spacer" />
                <span className="points">{l.score!.points}</span>
              </div>
              {l.score!.strengths && <div className="plus">+ {l.score!.strengths}</div>}
              {l.score!.weaknesses && <div className="minus">− {l.score!.weaknesses}</div>}
            </div>
          ))}
        </div>
        <div className="podium-actions">
          <button className="btn-start" onClick={() => onDiff(winner)}>
            View the winning diff
          </button>
          <button className="ghost" onClick={onClose}>
            Back to the arena
          </button>
        </div>
      </div>
    </div>
  );
}
