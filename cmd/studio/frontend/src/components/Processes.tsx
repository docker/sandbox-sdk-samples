// Processes lists what runs in a sandbox, starts background jobs, and shows
// a process's output live (in a read-only terminal, so colours survive).
import { useEffect, useRef, useState } from "react";
import { Activity, Play, Skull, Square } from "lucide-react";
import { ProcessService, ProcessView, decodeBase64, errorMessage } from "../api";
import { attempt, useStore } from "../store";
import { XTerm, XTermHandle } from "./XTerm";
import { Button, Empty, timeAgo, usePoll } from "./ui";

export function Processes({ sandboxId, running }: { sandboxId: string; running: boolean }) {
  const [procs, setProcs] = useState<ProcessView[] | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [command, setCommand] = useState("");
  const toast = useStore((s) => s.toast);

  const refresh = async () => {
    try {
      setProcs(await ProcessService.List(sandboxId));
    } catch (e) {
      if (procs === null) setProcs([]);
      toast("error", errorMessage(e));
    }
  };
  usePoll(refresh, 3000, running);

  const start = async () => {
    if (!command.trim()) return;
    try {
      const p = await ProcessService.Start(sandboxId, command);
      setCommand("");
      setSelected(p.id);
      void refresh();
    } catch (e) {
      toast("error", errorMessage(e));
    }
  };

  const proc = procs?.find((p) => p.id === selected);
  if (!running) {
    return <Empty icon={<Activity size={28} />} title="The sandbox is not running" />;
  }
  return (
    <div className="procs">
      <div className="procs-list">
        <form
          className="toolbar"
          onSubmit={(e) => {
            e.preventDefault();
            void start();
          }}
        >
          <input
            className="grow mono"
            placeholder="Start in the background, e.g. python3 -m http.server"
            value={command}
            onChange={(e) => setCommand(e.target.value)}
          />
          <Button type="submit" small variant="primary" icon={<Play size={13} />} disabled={!command.trim()}>
            Start
          </Button>
        </form>
        <div className="table-scroll">
          <table className="table table-fixed">
            <thead>
              <tr>
                <th>Command</th>
                <th>Status</th>
                <th>Tag</th>
                <th>Started</th>
              </tr>
            </thead>
            <tbody>
              {procs?.map((p) => (
                <tr key={p.id} className={p.id === selected ? "active" : ""} onClick={() => setSelected(p.id)}>
                  <td className="mono ellipsis" title={p.label || p.id}>
                    {p.label || p.id}
                  </td>
                  <td>
                    {p.status === "running" ? (
                      <span className="badge badge-running">running</span>
                    ) : (p.exit_code ?? 0) < 0 ? (
                      <span className="badge badge-stopped" title="ended by a signal">signalled</span>
                    ) : (
                      <span className={`badge ${p.exit_code ? "badge-failed" : "badge-stopped"}`}>exit {p.exit_code ?? "?"}</span>
                    )}
                  </td>
                  <td className="muted">{p.tag}</td>
                  <td className="muted">{timeAgo(p.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {procs?.length === 0 && <div className="muted pad">No processes yet.</div>}
        </div>
      </div>
      <div className="procs-output">
        {proc ? (
          <>
            <div className="editor-head">
              <span className="mono ellipsis">{proc.label || proc.id}</span>
              <span className="spacer" />
              {proc.status === "running" && (
                <>
                  <Button small icon={<Square size={12} />} onClick={() => attempt(() => ProcessService.Signal(sandboxId, proc.id, "term"), "SIGTERM sent")}>
                    Terminate
                  </Button>
                  <Button small variant="danger" icon={<Skull size={12} />} onClick={() => attempt(() => ProcessService.Signal(sandboxId, proc.id, "kill"), "SIGKILL sent")}>
                    Kill
                  </Button>
                </>
              )}
            </div>
            <ProcessOutput key={proc.id} sandboxId={sandboxId} processId={proc.id} />
          </>
        ) : (
          <Empty icon={<Activity size={28} />} title="Select a process">
            <p className="muted">Its output streams here while it runs.</p>
          </Empty>
        )}
      </div>
    </div>
  );
}

/** Reads a process's output from the last position, every second, until it exits. */
function ProcessOutput({ sandboxId, processId }: { sandboxId: string; processId: string }) {
  const term = useRef<XTermHandle>();
  const position = useRef(0);
  const [done, setDone] = useState(false);
  const busy = useRef(false);

  usePoll(
    async () => {
      if (busy.current || !term.current) return;
      busy.current = true;
      try {
        const chunk = await ProcessService.Output(sandboxId, processId, position.current);
        if (chunk.data) term.current.write(decodeBase64(chunk.data));
        position.current = chunk.position;
        if (chunk.exited) {
          term.current.write(`\r\n\x1b[2m— exited with code ${chunk.exit_code}\x1b[0m\r\n`);
          setDone(true);
        }
      } catch (e) {
        term.current?.write(`\r\n\x1b[31m${errorMessage(e)}\x1b[0m\r\n`);
        setDone(true);
      } finally {
        busy.current = false;
      }
    },
    1000,
    !done,
  );
  useEffect(() => () => void (term.current = undefined), []);

  return <XTerm visible readOnly onReady={(t) => (term.current = t)} />;
}
