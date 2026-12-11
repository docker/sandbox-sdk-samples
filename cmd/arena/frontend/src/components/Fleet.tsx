import { Fragment, useCallback, useEffect, useState } from "react";
import { FleetService, ProcessRow, SandboxRow } from "../api";
import { ago, cx, errorText } from "../format";
import { useNow } from "../store";
import { TerminalTarget } from "./Terminal";

/** Every sandbox the arena created, across races, with what you can do to each. */
export function Fleet({ onClose, onTerminal, colorOf }: { onClose: () => void; onTerminal: (t: TerminalTarget) => void; colorOf: (agentId: string) => string }) {
  const [rows, setRows] = useState<SandboxRow[] | null>(null);
  const [busy, setBusy] = useState<Record<string, string>>({});
  const [open, setOpen] = useState<string | null>(null);
  const [procs, setProcs] = useState<ProcessRow[] | null>(null);
  const [error, setError] = useState("");
  const now = useNow(10000);

  const refresh = useCallback(() => FleetService.List().then(setRows, (e) => setError(errorText(e))), []);
  useEffect(() => {
    refresh();
    const t = setInterval(refresh, 5000);
    return () => clearInterval(t);
  }, [refresh]);

  useEffect(() => {
    setProcs(null);
    if (open) FleetService.Processes(open).then(setProcs, (e) => setError(errorText(e)));
  }, [open]);

  const act = async (id: string, label: string, fn: () => Promise<unknown>) => {
    setBusy((b) => ({ ...b, [id]: label }));
    setError("");
    try {
      await fn();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy((b) => {
        const { [id]: _, ...rest } = b;
        return rest;
      });
      refresh();
    }
  };

  const all = rows ?? [];
  return (
    <aside className="fleet">
      <header>
        <div>
          <div className="modal-title">Fleet</div>
          <div className="muted small">{rows ? `${all.length} arena sandboxes` : "loading…"}</div>
        </div>
        <span className="spacer" />
        <button className="ghost danger-text" disabled={!all.length} onClick={() => act("*", "deleting", () => FleetService.Delete(all.map((r) => r.id)))}>
          Delete all
        </button>
        <button className="icon" onClick={onClose}>
          ✕
        </button>
      </header>
      {error && <div className="error-text pad">{error}</div>}
      <div className="fleet-list">
        {all.map((r) => {
          const running = r.status === "running";
          const working = busy[r.id] || busy["*"];
          return (
            <Fragment key={r.id}>
              <div className={cx("fleet-row", open === r.id && "open")} style={{ "--agent": colorOf(r.agentId) } as React.CSSProperties}>
                <button className="fleet-main" onClick={() => setOpen(open === r.id ? null : r.id)}>
                  <span className="agent-dot" />
                  <div>
                    <div className="fleet-name">{r.agentId || r.name}</div>
                    <div className="muted small mono">
                      race {r.raceId} · {ago(r.createdAt, now)} · {r.kits?.join(" + ")}
                    </div>
                  </div>
                  <span className={cx("pill", `pill-${r.status}`)}>{working || r.status}</span>
                </button>
                <div className="fleet-actions">
                  <button className="ghost" disabled={!running} onClick={() => onTerminal({ sandboxId: r.id, dir: "/home/agent", title: r.name, color: colorOf(r.agentId) })}>
                    ⌨
                  </button>
                  {running ? (
                    <button className="ghost" disabled={!!working} onClick={() => act(r.id, "stopping", () => FleetService.Stop(r.id))}>
                      Stop
                    </button>
                  ) : (
                    <button className="ghost" disabled={!!working || r.status !== "stopped"} onClick={() => act(r.id, "starting", () => FleetService.Start(r.id))}>
                      Start
                    </button>
                  )}
                  <button className="ghost" disabled={!running || !!working} title="Keep it alive for 2 more hours" onClick={() => act(r.id, "renewing", () => FleetService.Renew(r.id, 120))}>
                    +2h
                  </button>
                  <button className="ghost danger-text" disabled={!!working} onClick={() => act(r.id, "deleting", () => FleetService.Delete([r.id]))}>
                    Delete
                  </button>
                </div>
              </div>
              {open === r.id && (
                <div className="procs">
                  {procs === null && <div className="muted small">loading processes…</div>}
                  {procs?.length === 0 && <div className="muted small">no processes</div>}
                  {procs?.map((p) => (
                    <div key={p.id} className="proc">
                      <span className={cx("pill", `pill-${p.status}`)}>{p.status}</span>
                      <span className="mono">{p.tag || "—"}</span>
                      <span>{p.label}</span>
                      <span className="spacer" />
                      {p.exitCode != null && <span className="mono muted">exit {p.exitCode}</span>}
                      <span className="muted small">{ago(p.createdAt, now)}</span>
                    </div>
                  ))}
                </div>
              )}
            </Fragment>
          );
        })}
        {rows && !all.length && <div className="muted pad">No arena sandboxes. They appear here once a race starts.</div>}
      </div>
    </aside>
  );
}
