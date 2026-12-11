// Conversation shows the transcript as it grows, who is speaking, and the
// moderator's composer.
import { useEffect, useRef, useState } from "react";
import { ArrowDown, FastForward, Gavel, RotateCcw, Send } from "lucide-react";
import { Message, ParleyService, Phase, seats } from "../api";
import { attempt, isLive, useStore } from "../store";
import { Button, Markdown, clock } from "./ui";

export function Conversation() {
  const messages = useStore((s) => s.messages);
  const state = useStore((s) => s.state);
  const newConversation = useStore((s) => s.newConversation);
  const log = useRef<HTMLDivElement>(null);
  const [stuck, setStuck] = useState(true); // follow new messages unless scrolled up

  useEffect(() => {
    if (stuck) log.current?.scrollTo({ top: log.current.scrollHeight, behavior: "smooth" });
  }, [messages.length, state?.step, state?.speaker, stuck]);

  const ended = state?.phase === Phase.PhaseFinished || state?.phase === Phase.PhaseStopped;
  return (
    <div className="conversation">
      <div
        className="log"
        ref={log}
        onScroll={(e) => {
          const el = e.currentTarget;
          setStuck(el.scrollHeight - el.scrollTop - el.clientHeight < 80);
        }}
      >
        {messages.map((m) => (
          <Bubble key={m.id} m={m} />
        ))}
        {state && state.speaker >= 0 && state.step && <Typing seat={state.speaker} step={state.step} />}
        {ended && (
          <div className="ended">
            <span>{state?.reason}</span>
            <div className="ended-actions">
              <Button icon={<FastForward size={13} />} onClick={() => attempt(() => ParleyService.More(2))}>
                Two more turns
              </Button>
              <Button variant="ghost" icon={<RotateCcw size={13} />} onClick={newConversation}>
                New conversation
              </Button>
            </div>
          </div>
        )}
      </div>
      {!stuck && (
        <button className="jump" onClick={() => setStuck(true)}>
          <ArrowDown size={13} /> latest
        </button>
      )}
      <Composer live={isLive(state)} />
    </div>
  );
}

function Bubble({ m }: { m: Message }) {
  if (m.seat < 0) {
    return (
      <div className={`moderator${m.speaker === "System" ? " system" : ""}`}>
        <div className="moderator-head">
          <Gavel size={12} /> {m.speaker} · {clock(m.at)}
        </div>
        <Markdown text={m.text} />
      </div>
    );
  }
  const seat = seats[m.seat];
  return (
    <div className={`bubble-row side-${m.seat}`}>
      <div className={`avatar tone-${seat.tone}`}>{seat.mark}</div>
      <div className={`bubble tone-${seat.tone}`}>
        <div className="bubble-head">
          <b>{m.speaker}</b>
          <span className="muted">
            {clock(m.at)}
            {m.seconds ? ` · ${m.seconds.toFixed(1)}s` : ""}
          </span>
        </div>
        <Markdown text={m.text} />
      </div>
    </div>
  );
}

function Typing({ seat, step }: { seat: number; step: string }) {
  const s = seats[seat];
  return (
    <div className={`bubble-row side-${seat}`}>
      <div className={`avatar tone-${s.tone} pulse`}>{s.mark}</div>
      <div className={`bubble typing tone-${s.tone}`}>
        <span className="dots">
          <i />
          <i />
          <i />
        </span>
        <span className="muted">{step === "syncing" ? `copying ${s.name}'s workspace across…` : `${s.name} is thinking in its sandbox…`}</span>
      </div>
    </div>
  );
}

function Composer({ live }: { live: boolean }) {
  const [text, setText] = useState("");
  const send = async () => {
    const t = text.trim();
    if (!t) return;
    if (await attempt(() => ParleyService.Interject(t))) setText("");
  };
  return (
    <form
      className="composer"
      onSubmit={(e) => {
        e.preventDefault();
        void send();
      }}
    >
      <Gavel size={15} className="muted" />
      <textarea
        rows={1}
        placeholder={live ? "Step in as the moderator: the next agent to speak reads it…" : "Say something to restart the conversation for two more turns…"}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey) {
            e.preventDefault();
            void send();
          }
        }}
      />
      <Button type="submit" variant="primary" icon={<Send size={13} />} disabled={!text.trim()} />
    </form>
  );
}
