// CreateDialog creates a sandbox from kits, previewing what the kits compose
// into (and which credentials will be bound) as you type.
import { useEffect, useState } from "react";
import { AlertTriangle, CheckCircle2, CircleDashed, Plus, Trash2, XCircle } from "lucide-react";
import { KitPreview, KitService, KitSpec, SandboxService, errorMessage } from "../api";
import { useStore } from "../store";
import { Button, Modal, Spinner } from "./ui";

const knownKits = [
  "docker.io/sbx/shell:latest",
  "docker.io/sbx/github-clone:latest",
  "docker.io/sbx/vibe-mixin:latest",
];

interface KitRow {
  ref: string;
  args: string; // key=value, comma separated
}

function toSpecs(rows: KitRow[]): KitSpec[] {
  return rows
    .filter((r) => r.ref.trim())
    .map((r) => ({
      ref: r.ref.trim(),
      args: Object.fromEntries(
        r.args
          .split(",")
          .map((kv) => kv.trim())
          .filter(Boolean)
          .map((kv) => {
            const i = kv.indexOf("=");
            return i < 0 ? [kv, ""] : [kv.slice(0, i), kv.slice(i + 1)];
          }),
      ),
    }));
}

function parseEnv(text: string): Record<string, string> {
  const env: Record<string, string> = {};
  for (const line of text.split("\n")) {
    const i = line.indexOf("=");
    if (i > 0) env[line.slice(0, i).trim()] = line.slice(i + 1);
  }
  return env;
}

export function CreateDialog() {
  const { setCreating, select, toast } = useStore.getState();
  const [name, setName] = useState("");
  const [kits, setKits] = useState<KitRow[]>([{ ref: knownKits[0], args: "" }]);
  const [timeout, setTimeoutMin] = useState(60);
  const [env, setEnv] = useState("");
  const [preview, setPreview] = useState<KitPreview | null>(null);
  const [previewError, setPreviewError] = useState("");
  const [previewing, setPreviewing] = useState(false);

  // Preview, debounced, whenever the kits change.
  const specKey = JSON.stringify(toSpecs(kits));
  useEffect(() => {
    let live = true;
    setPreviewing(true);
    const t = setTimeout(async () => {
      try {
        const p = await KitService.Preview(JSON.parse(specKey));
        if (live) {
          setPreview(p);
          setPreviewError("");
        }
      } catch (e) {
        if (live) setPreviewError(errorMessage(e));
      } finally {
        if (live) setPreviewing(false);
      }
    }, 500);
    return () => {
      live = false;
      clearTimeout(t);
    };
  }, [specKey]);

  const create = async () => {
    try {
      const box = await SandboxService.Create({ name: name.trim(), kits: toSpecs(kits), timeout_minutes: timeout, environment: parseEnv(env) });
      toast("ok", `${box.name} is ${box.status}`);
      setCreating(false);
      select(box.id);
    } catch (e) {
      toast("error", errorMessage(e));
    }
  };

  const setKit = (i: number, patch: Partial<KitRow>) => setKits(kits.map((k, j) => (j === i ? { ...k, ...patch } : k)));

  return (
    <Modal title="New sandbox" onClose={() => setCreating(false)} wide>
      <div className="create">
        <div className="create-form">
          <label className="field">
            <span>Name</span>
            <input autoFocus placeholder="my-sandbox (optional)" value={name} onChange={(e) => setName(e.target.value)} />
          </label>
          <div className="field">
            <span>Kits</span>
            <datalist id="known-kits">
              {knownKits.map((k) => (
                <option key={k} value={k} />
              ))}
            </datalist>
            {kits.map((k, i) => (
              <div key={i} className="kit-row">
                <input className="mono grow" list="known-kits" placeholder="docker.io/sbx/shell:latest" value={k.ref} onChange={(e) => setKit(i, { ref: e.target.value })} />
                <input className="mono kit-args" placeholder="args: repo=owner/name" value={k.args} onChange={(e) => setKit(i, { args: e.target.value })} />
                <button className="icon-btn" title="Remove" onClick={() => setKits(kits.filter((_, j) => j !== i))}>
                  <Trash2 size={13} />
                </button>
              </div>
            ))}
            <button className="link-btn" onClick={() => setKits([...kits, { ref: "", args: "" }])}>
              <Plus size={12} /> Add a kit
            </button>
          </div>
          <label className="field">
            <span>Timeout (minutes)</span>
            <input type="number" min={1} value={timeout} onChange={(e) => setTimeoutMin(Number(e.target.value))} />
          </label>
          <label className="field">
            <span>Environment</span>
            <textarea className="mono" rows={3} placeholder={"KEY=value\nOTHER=value"} value={env} onChange={(e) => setEnv(e.target.value)} />
          </label>
        </div>
        <div className="create-preview">
          <div className="card-title">
            Preview {previewing && <Spinner size={12} />}
          </div>
          {previewError && <div className="error-box">{previewError}</div>}
          {preview && !previewError && <Preview p={preview} />}
        </div>
      </div>
      <div className="modal-actions">
        <Button variant="ghost" onClick={() => setCreating(false)}>
          Cancel
        </Button>
        <Button variant="primary" onClick={create} disabled={!!previewError}>
          Create sandbox
        </Button>
      </div>
    </Modal>
  );
}

function Preview({ p }: { p: KitPreview }) {
  const creds = (p.capabilities ?? []).filter((c) => c.service);
  const others = (p.capabilities ?? []).filter((c) => !c.service);
  return (
    <div className="preview">
      {(p.kits ?? []).map((k) => (
        <div key={k.ref} className="row">
          <span className="row-k">{k.kind}</span>
          <span className="row-v">
            <b>{k.name}</b> <span className="muted mono small">{k.ref}</span>
          </span>
        </div>
      ))}
      {creds.length > 0 && <div className="preview-title">Credentials</div>}
      {creds.map((c) => (
        <div key={c.declared_by + c.service} className="cap">
          {c.default_secret ? <CheckCircle2 size={13} className="ok" /> : c.optional ? <CircleDashed size={13} className="muted" /> : <XCircle size={13} className="danger" />}
          <span>
            <b>{c.service}</b>{" "}
            {c.default_secret ? (
              <span className="muted">bound to {c.default_secret}</span>
            ) : (
              <span className="muted">no default secret{c.optional ? " (optional)" : ""}; add one under Secrets</span>
            )}
          </span>
        </div>
      ))}
      <div className="preview-title">Capabilities</div>
      <div className="chips">
        {others.map((c, i) => (
          <span key={i} className={`chip${c.needs_binding ? " chip-warn" : ""}`} title={c.declared_by}>
            {c.type.replace("com.docker.sandbox/", "")}
          </span>
        ))}
      </div>
      {(p.warnings ?? []).map((w) => (
        <div key={w} className="cap">
          <AlertTriangle size={13} className="warn" /> <span>{w}</span>
        </div>
      ))}
      <div className="preview-title">Launch</div>
      <pre className="mono small">{(p.launch ?? []).join(" ")}</pre>
      <div className="muted small">
        as user {p.user || "?"} in {p.working_dir || "?"}
      </div>
    </div>
  );
}
