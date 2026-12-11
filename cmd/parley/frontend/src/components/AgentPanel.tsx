// AgentPanel is one agent: its sandbox, what it is doing right now, and
// the files in its workspace.
import { useEffect, useRef, useState } from "react";
import { Activity as ActivityIcon, ArrowLeft, File, Folder, FolderOpen, RefreshCw, RotateCw } from "lucide-react";
import { AgentState, Entry, ParleyService, errorMessage, seats } from "../api";
import { attempt, useStore } from "../store";
import { Button, Spinner, clock } from "./ui";

const workspace = "/home/agent/workspace";

export function AgentPanel({ seat }: { seat: number }) {
  const agent = useStore((s) => s.agents[seat]);
  const state = useStore((s) => s.state);
  const [tab, setTab] = useState<"activity" | "files">("activity");
  const look = seats[seat];
  const speaking = state?.speaker === seat && !!state.step;

  return (
    <aside className={`agent tone-${look.tone}${speaking ? " speaking" : ""}`}>
      <header className="agent-head">
        <div className={`agent-mark tone-${look.tone}${speaking ? " pulse" : ""}`}>{look.mark}</div>
        <div className="agent-id">
          <h2>{look.name}</h2>
          <Status agent={agent} speaking={speaking} step={state?.step} />
        </div>
      </header>
      {agent && (
        <dl className="agent-facts">
          <dt>kit</dt>
          <dd className="mono">{agent.kit.replace("oci://", "")}</dd>
          <dt>sandbox</dt>
          <dd className="mono">{agent.sandbox_id || "—"}</dd>
          <dt>credential</dt>
          <dd>{agent.credential || "—"}</dd>
        </dl>
      )}
      {agent?.status === "failed" && (
        <div className="agent-error">
          {agent.error}
          <Button icon={<RotateCw size={12} />} onClick={() => attempt(() => ParleyService.Retry())}>
            Try again
          </Button>
        </div>
      )}
      <nav className="agent-tabs">
        <button className={tab === "activity" ? "active" : ""} onClick={() => setTab("activity")}>
          <ActivityIcon size={13} /> Activity
        </button>
        <button className={tab === "files" ? "active" : ""} onClick={() => setTab("files")} disabled={agent?.status !== "ready"}>
          <FolderOpen size={13} /> Workspace
        </button>
      </nav>
      {tab === "activity" ? <ActivityLog seat={seat} /> : <Files seat={seat} />}
    </aside>
  );
}

function Status({ agent, speaking, step }: { agent?: AgentState; speaking: boolean; step?: string }) {
  if (!agent || agent.status === "provisioning") {
    return (
      <span className="status">
        <Spinner size={11} /> creating its sandbox…
      </span>
    );
  }
  if (agent.status === "failed") return <span className="status status-failed">● unavailable</span>;
  if (speaking) return <span className="status status-speaking">● {step === "syncing" ? "handing over files" : "speaking"}</span>;
  return <span className="status status-ready">● ready</span>;
}

function ActivityLog({ seat }: { seat: number }) {
  const lines = useStore((s) => s.activity[seat]);
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => end.current?.scrollIntoView({ block: "end" }), [lines.length]);
  return (
    <div className="activity">
      {lines.length === 0 && <div className="muted small pad">What the agent reports while it works shows up here.</div>}
      {lines.map((l) => (
        <div key={l.id} className="activity-line">
          <span className="activity-time">{clock(l.at)}</span>
          <span className="activity-text">{l.line}</span>
        </div>
      ))}
      <div ref={end} />
    </div>
  );
}

/** Browses the agent's workspace; refreshed after each message. */
function Files({ seat }: { seat: number }) {
  const messages = useStore((s) => s.messages.length);
  const [dir, setDir] = useState(workspace);
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [file, setFile] = useState<{ path: string; text: string } | null>(null);
  const [error, setError] = useState("");

  const load = async (d: string) => {
    try {
      setEntries((await ParleyService.Files(seat, d)) ?? []);
      setDir(d);
      setError("");
    } catch (e) {
      setError(errorMessage(e));
    }
  };
  useEffect(() => void load(dir), [messages]); // eslint-disable-line react-hooks/exhaustive-deps

  const open = async (path: string) => {
    try {
      setFile({ path, text: await ParleyService.ReadFile(seat, path) });
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  if (file) {
    return (
      <div className="files">
        <div className="files-bar">
          <button className="icon-btn" onClick={() => setFile(null)}>
            <ArrowLeft size={14} />
          </button>
          <span className="mono ellipsis">{file.path.replace(workspace + "/", "")}</span>
        </div>
        <pre className="file-view">{file.text || "(empty)"}</pre>
      </div>
    );
  }
  return (
    <div className="files">
      <div className="files-bar">
        <button className="icon-btn" disabled={dir === workspace} onClick={() => load(dir.replace(/\/[^/]+$/, "") || "/")}>
          <ArrowLeft size={14} />
        </button>
        <span className="mono ellipsis">{dir.replace("/home/agent", "~")}</span>
        <button className="icon-btn" onClick={() => load(dir)}>
          <RefreshCw size={13} />
        </button>
      </div>
      {error && <div className="agent-error">{error}</div>}
      {entries === null && <Spinner />}
      {entries?.length === 0 && <div className="muted small pad">Empty: nothing written yet.</div>}
      {entries?.map((e) => (
        <button key={e.name} className="file-row" onClick={() => (e.dir ? load(`${dir}/${e.name}`) : open(`${dir}/${e.name}`))}>
          {e.dir ? <Folder size={13} className="folder" /> : <File size={13} />}
          <span className="ellipsis">{e.name}</span>
          {!e.dir && <span className="muted small">{e.size} B</span>}
        </button>
      ))}
    </div>
  );
}
