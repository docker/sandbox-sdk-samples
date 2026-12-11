// Setup picks what the agents will do: a scenario, its topic, how many
// turns, who opens, and for the free form, each agent's instructions.
import { useEffect, useState } from "react";
import { Hammer, Lightbulb, MessagesSquare, Play, Scale, Sparkles } from "lucide-react";
import { seats } from "../api";
import { start, useStore } from "../store";
import { Button } from "./ui";

const icons: Record<string, JSX.Element> = {
  debate: <Scale size={18} />,
  build: <Hammer size={18} />,
  brainstorm: <Lightbulb size={18} />,
  custom: <Sparkles size={18} />,
};

export function Setup() {
  const scenarios = useStore((s) => s.scenarios);
  const agents = useStore((s) => s.agents);
  const [id, setId] = useState("debate");
  const scenario = scenarios.find((s) => s.id === id);
  const [topic, setTopic] = useState("");
  const [turns, setTurns] = useState(6);
  const [first, setFirst] = useState(0);
  const [briefs, setBriefs] = useState(["", ""]);
  useEffect(() => {
    if (scenario) setTurns(scenario.default_turns);
  }, [scenario]);

  const ready = agents.length === 2 && agents.every((a) => a.status === "ready");
  const go = () =>
    start({ scenario: id, topic: topic.trim() || scenario?.topic_placeholder || "", turns, first, custom_briefs: briefs });

  return (
    <div className="setup">
      <div className="setup-hero">
        <MessagesSquare size={30} />
        <h1>Put Claude and Codex in a room</h1>
        <p className="muted">Each runs in its own sandbox, with its own tools and files. You set the scene and moderate.</p>
      </div>

      <div className="scenarios">
        {scenarios.map((s) => (
          <button key={s.id} className={`scenario${s.id === id ? " active" : ""}`} onClick={() => setId(s.id)}>
            <span className="scenario-icon">{icons[s.id]}</span>
            <span className="scenario-title">{s.title}</span>
            <span className="scenario-summary">{s.summary}</span>
            {s.shared && <span className="chip">shared workspace</span>}
          </button>
        ))}
      </div>

      {scenario && (
        <div className="setup-form">
          <label className="field">
            <span>{scenario.topic_label}</span>
            <textarea rows={2} placeholder={scenario.topic_placeholder} value={topic} onChange={(e) => setTopic(e.target.value)} />
          </label>
          {scenario.custom && (
            <div className="briefs">
              {seats.map((seat, i) => (
                <label key={seat.name} className={`field brief tone-${seat.tone}`}>
                  <span>
                    {seat.mark} {seat.name}'s instructions
                  </span>
                  <textarea
                    rows={3}
                    placeholder={i === 0 ? "You are a skeptical senior engineer…" : "You are an enthusiastic product designer…"}
                    value={briefs[i]}
                    onChange={(e) => setBriefs(briefs.map((b, j) => (j === i ? e.target.value : b)))}
                  />
                </label>
              ))}
            </div>
          )}
          <div className="setup-row">
            <label className="field inline">
              <span>Turns</span>
              <input type="range" min={2} max={20} value={turns} onChange={(e) => setTurns(Number(e.target.value))} />
              <b>{turns}</b>
            </label>
            <div className="field inline">
              <span>Opens</span>
              <div className="segmented">
                {seats.map((seat, i) => (
                  <button key={seat.name} className={`segment tone-${seat.tone}${first === i ? " active" : ""}`} onClick={() => setFirst(i)}>
                    {seat.mark} {seat.name}
                  </button>
                ))}
              </div>
            </div>
            <span className="spacer" />
            <Button variant="primary" icon={<Play size={14} />} disabled={!ready} onClick={go} title={ready ? "" : "Waiting for both sandboxes"}>
              {ready ? "Start the conversation" : "Waiting for the sandboxes…"}
            </Button>
          </div>
          {scenario.shared && (
            <p className="muted small">
              Their workspaces are emptied at the start, then after every turn the speaker's workspace is copied over the other's: the code moves
              from one sandbox to the other.
            </p>
          )}
        </div>
      )}
    </div>
  );
}
