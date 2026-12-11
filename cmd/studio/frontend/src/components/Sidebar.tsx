// Sidebar: navigation, search and the live sandbox list.
import { useState } from "react";
import { Boxes, Cloud, KeyRound, Laptop, Plus, Search } from "lucide-react";
import { Target, useStore } from "../store";
import { Spinner, StatusDot, timeAgo, useTick } from "./ui";

export function Sidebar() {
  useTick();
  const { sandboxes, loaded, selected, page, select, setPage, setCreating } = useStore();
  const unreachable = !!useStore((s) => s.backend?.error);
  const [query, setQuery] = useState("");
  const q = query.toLowerCase();
  const visible = sandboxes.filter((b) => b.name.toLowerCase().includes(q) || b.id.includes(q));
  const running = sandboxes.filter((b) => b.status === "running").length;

  return (
    <aside className="sidebar">
      <div className="brand">
        <span className="brand-logo">🐳</span>
        <span>Sandbox Studio</span>
      </div>
      <BackendSwitch />
      <button className="new-btn" disabled={unreachable} onClick={() => setCreating(true)}>
        <Plus size={15} /> New sandbox <kbd>⌘N</kbd>
      </button>
      <div className="search">
        <Search size={13} />
        <input placeholder="Filter" value={query} onChange={(e) => setQuery(e.target.value)} />
      </div>
      <div className="section-title">
        <Boxes size={12} /> Sandboxes
        <span className="count">
          {running}/{sandboxes.length}
        </span>
      </div>
      <div className="sandbox-list">
        {unreachable && <div className="muted pad small">Not connected</div>}
        {!loaded && !unreachable && (
          <div className="center pad">
            <Spinner />
          </div>
        )}
        {loaded && visible.length === 0 && <div className="muted pad small">{sandboxes.length ? "No match" : "No sandboxes yet"}</div>}
        {visible.map((b) => (
          <button
            key={b.id}
            className={`sandbox-item${page === "sandboxes" && selected === b.id ? " active" : ""}`}
            onClick={() => select(b.id)}
          >
            <StatusDot status={b.status} />
            <div className="sandbox-item-text">
              <span className="sandbox-name">{b.name}</span>
              <span className="sandbox-meta">
                {(b.kits ?? []).join(", ")} · {timeAgo(b.created_at)}
              </span>
            </div>
          </button>
        ))}
      </div>
      <div className="sidebar-foot">
        <button className={`nav-item${page === "secrets" ? " active" : ""}`} onClick={() => setPage("secrets")}>
          <KeyRound size={14} /> Secrets
        </button>
      </div>
    </aside>
  );
}

const backends: { target: Target; label: string; icon: JSX.Element }[] = [
  { target: "cloud", label: "Cloud", icon: <Cloud size={13} /> },
  { target: "local", label: "Local", icon: <Laptop size={13} /> },
];

/** Picks the backend: Docker Cloud or the sandbox daemon on this machine. */
function BackendSwitch() {
  const backend = useStore((s) => s.backend);
  const switching = useStore((s) => s.switching);
  const useBackend = useStore((s) => s.useBackend);
  return (
    <div className="backend">
      <div className="segmented" role="radiogroup" aria-label="Backend">
        {backends.map((b) => {
          const active = backend?.target === b.target;
          return (
            <button
              key={b.target}
              role="radio"
              aria-checked={active}
              className={`segment${active ? " active" : ""}`}
              disabled={!!switching}
              onClick={() => useBackend(b.target)}
            >
              {switching === b.target ? <Spinner size={12} /> : b.icon}
              {b.label}
              {active && <span className={`dot ${backend.ok ? "dot-running" : backend.error ? "dot-failed" : ""}`} />}
            </button>
          );
        })}
      </div>
      {backend?.error && <div className="backend-error">{backend.error}</div>}
    </div>
  );
}
