// SandboxView is the main pane for the selected sandbox: its header and
// actions, and the tabs. Terminal decks for every sandbox stay mounted here.
import { Activity, Bot, Clock, FolderOpen, LayoutDashboard, Pencil, Play, SquareTerminal, Square, Trash2 } from "lucide-react";
import { SandboxService, SandboxSummary } from "../api";
import { Tab, attempt, dialogs, useStore } from "../store";
import { Agent } from "./Agent";
import { Files } from "./Files";
import { Overview } from "./Overview";
import { Processes } from "./Processes";
import { TerminalDeck } from "./Terminals";
import { Button, StatusBadge, timeAgo, useTick } from "./ui";

const tabs: { id: Tab; label: string; icon: JSX.Element }[] = [
  { id: "overview", label: "Overview", icon: <LayoutDashboard size={14} /> },
  { id: "terminal", label: "Terminal", icon: <SquareTerminal size={14} /> },
  { id: "files", label: "Files", icon: <FolderOpen size={14} /> },
  { id: "processes", label: "Processes", icon: <Activity size={14} /> },
  { id: "agent", label: "Agent", icon: <Bot size={14} /> },
];

export function SandboxView({ box }: { box: SandboxSummary }) {
  useTick();
  const tab = useStore((s) => s.tabs[box.id]) ?? "overview";
  const setTab = useStore((s) => s.setTab);
  const decks = useStore((s) => s.terminals);
  const sandboxes = useStore((s) => s.sandboxes);
  const running = box.status === "running";
  const agentBusy = useStore((s) => s.conversations[box.id]?.busy);

  // Decks of every sandbox that has terminals, plus this one.
  const deckIds = [...new Set([...Object.keys(decks).filter((id) => decks[id].length > 0), box.id])];

  return (
    <div className="sandbox-view">
      <header className="sandbox-head">
        <div>
          <h1>{box.name}</h1>
          <div className="sandbox-sub">
            <StatusBadge status={box.status} />
            <span className="muted mono small">{box.id}</span>
            <span className="muted small">· {(box.kits ?? []).join(", ")} · created {timeAgo(box.created_at)}</span>
          </div>
        </div>
        <Actions box={box} />
      </header>
      <nav className="tabs">
        {tabs.map((t) => (
          <button key={t.id} className={`tab${tab === t.id ? " active" : ""}`} onClick={() => setTab(box.id, t.id)}>
            {t.icon}
            {t.label}
            {t.id === "agent" && agentBusy && <span className="dot dot-running pulse" />}
          </button>
        ))}
      </nav>
      <section className="tab-body">
        {tab === "overview" && <Overview sandboxId={box.id} status={box.status} />}
        {tab === "files" && (running ? <Files key={box.id} sandboxId={box.id} /> : <NotRunning />)}
        {tab === "processes" && <Processes key={box.id} sandboxId={box.id} running={running} />}
        {tab === "agent" && <Agent key={box.id} sandboxId={box.id} running={running} />}
        {deckIds.map((id) => (
          <TerminalDeck
            key={id}
            sandboxId={id}
            visible={id === box.id && tab === "terminal"}
            running={sandboxes.find((s) => s.id === id)?.status === "running"}
          />
        ))}
      </section>
    </div>
  );
}

function NotRunning() {
  return <div className="center muted">Start the sandbox to use this tab.</div>;
}

function Actions({ box }: { box: SandboxSummary }) {
  const running = box.status === "running";
  const stopped = box.status === "stopped";
  return (
    <div className="actions">
      {running && (
        <Button icon={<Square size={13} />} onClick={() => attempt(() => SandboxService.Stop(box.id), `${box.name} stopped`)}>
          Stop
        </Button>
      )}
      {stopped && (
        <Button variant="primary" icon={<Play size={13} />} onClick={() => attempt(() => SandboxService.Start(box.id), `${box.name} started`)}>
          Start
        </Button>
      )}
      <Button
        icon={<Clock size={13} />}
        title="Push the timeout back"
        disabled={!running}
        onClick={async () => {
          const v = await dialogs.prompt("Renew the timeout", "Minutes from now", "60");
          if (v) await attempt(() => SandboxService.RenewTimeout(box.id, Number(v)), `Timeout renewed for ${v} minutes`);
        }}
      >
        Renew
      </Button>
      <Button
        icon={<Pencil size={13} />}
        onClick={async () => {
          const name = await dialogs.prompt("Rename", "Display name", box.name);
          if (name && name !== box.name) await attempt(() => SandboxService.Rename(box.id, name), "Renamed");
        }}
      >
        Rename
      </Button>
      <Button
        variant="danger"
        icon={<Trash2 size={13} />}
        onClick={async () => {
          if (await dialogs.confirm(`Delete ${box.name}?`, "The sandbox and everything in it will be deleted. This cannot be undone.", true)) {
            await attempt(() => SandboxService.Delete(box.id), `${box.name} deleted`);
          }
        }}
      >
        Delete
      </Button>
    </div>
  );
}
