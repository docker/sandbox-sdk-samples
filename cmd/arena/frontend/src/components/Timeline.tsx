import { useEffect, useRef, useState } from "react";
import { Event, EventKind, EventStatus } from "../api";
import { cx } from "../format";

const icons: Record<string, string> = {
  [EventKind.EventMessage]: "💬",
  [EventKind.EventThinking]: "🧠",
  [EventKind.EventTool]: "🔧",
  [EventKind.EventCommand]: "❯",
  [EventKind.EventFile]: "✎",
  [EventKind.EventPlan]: "☰",
  [EventKind.EventResult]: "🏁",
  [EventKind.EventError]: "⚠",
  [EventKind.EventSystem]: "◆",
};

/** The agent's steps as they happen, following the newest unless the reader scrolled back. */
export function Timeline({ events, color }: { events: Event[]; color: string }) {
  const box = useRef<HTMLDivElement>(null);
  const [follow, setFollow] = useState(true);

  useEffect(() => {
    if (follow && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [events, follow]);

  const onScroll = () => {
    const el = box.current;
    if (el) setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 40);
  };

  return (
    <div className="timeline-wrap">
      <div className="timeline" ref={box} onScroll={onScroll} style={{ "--agent": color } as React.CSSProperties}>
        {events.length === 0 && <div className="timeline-empty">Waiting for the agent's first move…</div>}
        {events.map((e) => (
          <Step key={e.id} event={e} />
        ))}
      </div>
      {!follow && (
        <button className="follow" onClick={() => setFollow(true)}>
          ↓ live
        </button>
      )}
    </div>
  );
}

function Step({ event: e }: { event: Event }) {
  const [open, setOpen] = useState(false);
  const body = [e.detail && e.detail !== e.title ? e.detail : "", e.output].filter(Boolean);
  const expandable = body.length > 0;
  return (
    <div className={cx("step", `k-${e.kind}`, e.status && `s-${e.status}`, open && "open")}>
      <button className="step-head" onClick={() => expandable && setOpen(!open)} disabled={!expandable}>
        <span className="step-icon">{icons[e.kind] ?? "•"}</span>
        <span className="step-title">{e.title}</span>
        {e.status === EventStatus.StatusRunning && <span className="spinner" />}
        {e.status === EventStatus.StatusFailed && <span className="step-fail">failed</span>}
      </button>
      {open && (
        <div className="step-body">
          {e.detail && e.detail !== e.title && <pre className={cx(e.kind === EventKind.EventMessage && "prose")}>{e.detail}</pre>}
          {e.output && <pre className="output">{e.output}</pre>}
        </div>
      )}
    </div>
  );
}
