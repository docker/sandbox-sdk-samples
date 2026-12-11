import { useEffect, useMemo, useState } from "react";
import { Agent, AgentReadiness, Config, Preflight } from "../api";
import { cx, errorText } from "../format";

const presets: { name: string; task: string; verify: string }[] = [
  {
    name: "LRU cache",
    task: "Implement an LRU cache in Python in lru.py: a class LRUCache(capacity) with O(1) get(key, default=None) and put(key, value), eviction of the least recently used entry, and __len__. Write thorough unittest tests in test_lru.py covering eviction order, updates of existing keys and capacity edge cases.",
    verify: "python3 -m unittest -v",
  },
  {
    name: "Expression evaluator",
    task: "Write calc.py: a safe arithmetic expression evaluator that never uses eval. Support + - * / ^ (right-associative), parentheses, unary minus, floats, and named variables passed as a dict. Raise clear errors with the position of the problem. Add a CLI (python3 calc.py 'expr') and unittest tests in test_calc.py.",
    verify: "python3 -m unittest -v",
  },
  {
    name: "Markdown → HTML",
    task: "Write md2html.py, a dependency-free Markdown to HTML converter supporting headings, paragraphs, emphasis and strong, inline code, fenced code blocks, links, and nested ordered and unordered lists. HTML-escape text correctly. Include unittest tests in test_md2html.py.",
    verify: "python3 -m unittest -v",
  },
  {
    name: "Game of Life",
    task: "Build life.py: Conway's Game of Life on a toroidal grid, with a pure step(grid) function, parsing of the RLE pattern format, and a terminal animation mode (python3 life.py --rle glider.rle --steps 50). Ship a glider.rle and unittest tests in test_life.py for still lifes, oscillators and the glider.",
    verify: "python3 -m unittest -v",
  },
];

type Props = {
  agents: Agent[];
  preflight: Preflight | null;
  onStart: (cfg: Config) => Promise<void>;
};

export function Setup({ agents, preflight, onStart }: Props) {
  const [task, setTask] = useState(presets[0].task);
  const [verify, setVerify] = useState(presets[0].verify);
  const [repo, setRepo] = useState("");
  const [picked, setPicked] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const readiness = useMemo(() => new Map((preflight?.agents ?? []).map((r) => [r.agentId, r])), [preflight]);

  // Default to one contestant per vendor that is ready, for an instant head-to-head.
  useEffect(() => {
    if (!preflight || picked.length) return;
    const ready = agents.filter((a) => readiness.get(a.id)?.ready);
    const firstPerVendor = ready.filter((a, i) => ready.findIndex((b) => b.vendor === a.vendor) === i);
    setPicked(firstPerVendor.map((a) => a.id));
  }, [preflight, agents, readiness, picked.length]);

  const toggle = (id: string) => setPicked((p) => (p.includes(id) ? p.filter((x) => x !== id) : [...p, id]));

  const start = async () => {
    setBusy(true);
    setError("");
    try {
      await onStart({ task, verify, repo, agentIds: agents.filter((a) => picked.includes(a.id)).map((a) => a.id) });
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  const blocked = !preflight?.connected || (preflight?.missingActions?.length ?? 0) > 0;

  return (
    <div className="setup">
      <section className="hero">
        <h1>
          Pit coding agents <span className="glow">against each other.</span>
        </h1>
        <p>
          Every contestant gets its own cloud sandbox and the same challenge. Watch them work live, jump into any sandbox with a
          terminal, then let the judge read every diff and crown a winner.
        </p>
      </section>

      <div className="setup-grid">
        <section className="panel challenge">
          <div className="panel-title">
            <span>The challenge</span>
            <div className="presets">
              {presets.map((p) => (
                <button
                  key={p.name}
                  className={cx("chip", task === p.task && "chip-on")}
                  onClick={() => {
                    setTask(p.task);
                    setVerify(p.verify);
                    setRepo("");
                  }}
                >
                  {p.name}
                </button>
              ))}
            </div>
          </div>
          <textarea value={task} onChange={(e) => setTask(e.target.value)} rows={7} spellCheck={false} placeholder="What should they build?" />
          <div className="fields">
            <label>
              <span>GitHub repository</span>
              <input value={repo} onChange={(e) => setRepo(e.target.value)} placeholder="owner/name (optional)" spellCheck={false} />
            </label>
            <label>
              <span>Verification command</span>
              <input value={verify} onChange={(e) => setVerify(e.target.value)} placeholder="make test (optional)" spellCheck={false} className="mono" />
            </label>
          </div>
        </section>

        <section className="panel contestants">
          <div className="panel-title">
            <span>Contestants</span>
            <span className="muted">{picked.length} selected</span>
          </div>
          <div className="agent-list">
            {agents.map((a) => (
              <AgentCard key={a.id} agent={a} readiness={readiness.get(a.id)} loading={!preflight} picked={picked.includes(a.id)} onToggle={() => toggle(a.id)} />
            ))}
          </div>
        </section>
      </div>

      <div className="start-bar">
        {error && <div className="error-text">{error}</div>}
        {preflight?.error && <div className="error-text">Cannot reach Docker Sandboxes: {preflight.error}</div>}
        {!!preflight?.missingActions?.length && <div className="error-text">This deployment does not serve {preflight.missingActions.join(", ")}.</div>}
        <button className="btn-start" disabled={busy || blocked || !picked.length || !task.trim()} onClick={start}>
          {busy ? "Starting…" : picked.length > 1 ? `Start the race · ${picked.length} agents` : "Start"}
        </button>
      </div>
    </div>
  );
}

function AgentCard({ agent, readiness, loading, picked, onToggle }: { agent: Agent; readiness?: AgentReadiness; loading: boolean; picked: boolean; onToggle: () => void }) {
  const ready = !!readiness?.ready;
  return (
    <button className={cx("agent-card", picked && "picked", !loading && !ready && "unready")} style={{ "--agent": agent.color } as React.CSSProperties} disabled={loading || !ready} onClick={onToggle}>
      <div className="agent-card-head">
        <span className="agent-dot" />
        <span className="agent-name">{agent.name}</span>
        <span className="agent-model">{agent.model}</span>
        <span className={cx("check", picked && "on")}>{picked ? "✓" : ""}</span>
      </div>
      <div className="agent-blurb">{agent.blurb}</div>
      <div className="agent-meta">
        {loading && <span className="muted shimmer">checking kit &amp; credentials…</span>}
        {readiness && (
          <>
            <span className="kit">
              {agent.kit.replace("docker.io/", "").replace(":latest", "")}
              {readiness.kitVersion && <b> v{readiness.kitVersion}</b>}
            </span>
            {(readiness.credentials ?? []).map((c) => (
              <span key={c.service} className={cx("cred", c.bound && "bound")} title={c.bound ? "default secret found" : "no default secret"}>
                {c.bound ? "●" : "○"} {c.service}
              </span>
            ))}
          </>
        )}
      </div>
      {readiness?.problem && <div className="agent-problem">{readiness.problem}</div>}
    </button>
  );
}
