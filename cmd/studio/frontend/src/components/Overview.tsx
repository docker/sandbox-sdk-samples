// Overview shows everything about a sandbox and runs quick commands in it.
import { useEffect, useRef, useState } from "react";
import { CornerDownLeft, KeyRound, Box, HardDrive, Tag, Variable } from "lucide-react";
import { SandboxDetail, SandboxService, errorMessage } from "../api";
import { Spinner, timeAgo } from "./ui";

interface Run {
  command: string;
  stdout: string;
  stderr: string;
  exitCode?: number;
  ms?: number;
  error?: string;
}

export function Overview({ sandboxId, status }: { sandboxId: string; status: string }) {
  const [detail, setDetail] = useState<SandboxDetail | null>(null);
  const [error, setError] = useState("");

  // Read again when the status changes: bindings and failures come with it.
  useEffect(() => {
    let live = true;
    SandboxService.Get(sandboxId)
      .then((d) => live && setDetail(d))
      .catch((e) => live && setError(errorMessage(e)));
    return () => void (live = false);
  }, [sandboxId, status]);

  if (error) return <div className="error-box">{error}</div>;
  if (!detail)
    return (
      <div className="center">
        <Spinner />
      </div>
    );

  return (
    <div className="overview">
      <div className="cards">
        <Card icon={<Box size={14} />} title="Sandbox">
          <Row k="ID" v={<span className="mono">{detail.id}</span>} />
          <Row k="Created" v={`${new Date(detail.created_at).toLocaleString()} (${timeAgo(detail.created_at)})`} />
          <Row k="On timeout" v={detail.on_timeout || "—"} />
          <Row k="Image" v={<span className="mono small ellipsis" title={detail.image_ref}>{detail.image_ref || "—"}</span>} />
          {detail.failure && <Row k="Failure" v={<span className="danger">{detail.failure}</span>} />}
        </Card>
        <Card icon={<HardDrive size={14} />} title="Kits">
          {(detail.kit_details ?? []).map((k) => (
            <Row key={k.ref} k={k.kind} v={<span><b>{k.name}</b> <span className="muted mono small">{k.ref}</span></span>} />
          ))}
        </Card>
        <Card icon={<KeyRound size={14} />} title="Bindings">
          {(detail.credentials ?? []).length + (detail.volumes ?? []).length === 0 && <div className="muted">No credentials or volumes bound.</div>}
          {(detail.credentials ?? []).map((c) => (
            <Row key={c.target} k={c.target} v={<span>{c.source || "—"} <span className={`pill pill-${c.outcome}`}>{c.outcome}</span></span>} />
          ))}
          {(detail.volumes ?? []).map((v) => (
            <Row key={v.target} k={v.target} v={<span>{v.source || "—"} <span className="pill">{v.outcome}</span></span>} />
          ))}
        </Card>
        <Card icon={<Tag size={14} />} title="Labels">
          <KV map={detail.labels ?? {}} />
        </Card>
        <Card icon={<Variable size={14} />} title="Environment">
          <KV map={detail.environment ?? {}} />
        </Card>
      </div>
      {status === "running" && <QuickRun sandboxId={sandboxId} />}
    </div>
  );
}

function QuickRun({ sandboxId }: { sandboxId: string }) {
  const [command, setCommand] = useState("");
  const [runs, setRuns] = useState<Run[]>([]);
  const [busy, setBusy] = useState(false);
  const end = useRef<HTMLDivElement>(null);
  useEffect(() => end.current?.scrollIntoView({ block: "nearest" }), [runs]);

  const run = async () => {
    const c = command.trim();
    if (!c || busy) return;
    setBusy(true);
    setCommand("");
    try {
      const r = await SandboxService.Exec(sandboxId, c);
      setRuns((rs) => [...rs, { command: c, stdout: r.stdout, stderr: r.stderr, exitCode: r.exit_code, ms: r.duration_ms }]);
    } catch (e) {
      setRuns((rs) => [...rs, { command: c, stdout: "", stderr: "", error: errorMessage(e) }]);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="quickrun">
      <div className="card-title">Quick run</div>
      <div className="quickrun-log">
        {runs.length === 0 && <div className="muted">Run a one-off command; use the Terminal tab for anything interactive.</div>}
        {runs.map((r, i) => (
          <div key={i} className="run">
            <div className="run-cmd">
              <span className="prompt">$</span> {r.command}
              {r.exitCode !== undefined && (
                <span className={`run-meta ${r.exitCode ? "danger" : "muted"}`}>
                  exit {r.exitCode} · {r.ms}ms
                </span>
              )}
            </div>
            {r.stdout && <pre>{r.stdout}</pre>}
            {r.stderr && <pre className="danger">{r.stderr}</pre>}
            {r.error && <pre className="danger">{r.error}</pre>}
          </div>
        ))}
        <div ref={end} />
      </div>
      <form
        className="quickrun-input"
        onSubmit={(e) => {
          e.preventDefault();
          void run();
        }}
      >
        <span className="prompt">$</span>
        <input className="mono" placeholder="uname -a && df -h /" value={command} onChange={(e) => setCommand(e.target.value)} disabled={busy} />
        {busy ? <Spinner /> : <CornerDownLeft size={14} className="muted" />}
      </form>
    </div>
  );
}

function Card({ icon, title, children }: { icon: JSX.Element; title: string; children: React.ReactNode }) {
  return (
    <div className="card">
      <div className="card-title">
        {icon} {title}
      </div>
      {children}
    </div>
  );
}

function Row({ k, v }: { k: string; v: React.ReactNode }) {
  return (
    <div className="row">
      <span className="row-k">{k}</span>
      <span className="row-v">{v}</span>
    </div>
  );
}

function KV({ map }: { map: Record<string, string | undefined> }) {
  const entries = Object.entries(map).sort(([a], [b]) => a.localeCompare(b));
  if (entries.length === 0) return <div className="muted">None</div>;
  return (
    <>
      {entries.map(([k, v]) => (
        <Row key={k} k={k} v={<span className="mono small">{v}</span>} />
      ))}
    </>
  );
}
