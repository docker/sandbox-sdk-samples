import { useEffect, useMemo, useRef, useState } from "react";
import { ArenaService, LaneView } from "../api";
import { cx, errorText } from "../format";
import { Modal } from "./Modal";

type FilePatch = { path: string; lines: string[] };

/** Splits a unified diff into its files. */
function splitPatch(patch: string): FilePatch[] {
  const files: FilePatch[] = [];
  for (const line of patch.split("\n")) {
    if (line.startsWith("diff --git ")) {
      const m = line.match(/ b\/(.+)$/);
      files.push({ path: m ? m[1] : line, lines: [] });
      continue;
    }
    if (!files.length) continue;
    if (/^(index |--- |\+\+\+ |new file mode|deleted file mode|similarity index|rename (from|to))/.test(line)) continue;
    files[files.length - 1].lines.push(line);
  }
  return files;
}

export function DiffViewer({ lane, onClose }: { lane: LaneView; onClose: () => void }) {
  const [patch, setPatch] = useState<string | null>(null);
  const [note, setNote] = useState("");
  const refs = useRef<Record<string, HTMLDivElement | null>>({});

  useEffect(() => {
    ArenaService.Patch(lane.id).then(setPatch, (e) => setNote(errorText(e)));
  }, [lane.id]);

  const files = useMemo(() => (patch ? splitPatch(patch) : []), [patch]);
  const stat = new Map((lane.diff?.files ?? []).map((f) => [f.path, f]));

  const copy = async () => {
    try {
      await ArenaService.CopyPatch(lane.id);
      setNote("Copied to the clipboard.");
    } catch (e) {
      setNote(errorText(e));
    }
  };
  const save = async () => {
    try {
      const path = await ArenaService.SavePatch(lane.id);
      if (path) setNote(`Saved to ${path}. Apply it with git apply.`);
    } catch (e) {
      setNote(errorText(e));
    }
  };

  return (
    <Modal
      wide
      onClose={onClose}
      title={
        <span style={{ color: lane.agent.color }}>
          {lane.agent.name} <span className="muted">· diff</span>
        </span>
      }
      subtitle={lane.diff ? `${lane.diff.files?.length ?? 0} files · +${lane.diff.added} −${lane.diff.removed}` : "collecting…"}
      actions={
        <>
          {note && <span className="note">{note}</span>}
          <button className="ghost" onClick={copy} disabled={!patch}>
            Copy
          </button>
          <button className="ghost" onClick={save} disabled={!patch}>
            Save .patch
          </button>
        </>
      }
    >
      <div className="diff">
        <nav className="diff-files">
          {files.map((f) => {
            const s = stat.get(f.path);
            return (
              <button key={f.path} onClick={() => refs.current[f.path]?.scrollIntoView({ behavior: "smooth", block: "start" })}>
                <span className="path">{f.path}</span>
                {s && !s.binary && (
                  <span className="counts">
                    <span className="add">+{s.added}</span> <span className="del">−{s.removed}</span>
                  </span>
                )}
              </button>
            );
          })}
          {patch !== null && !files.length && <div className="muted">No changes.</div>}
        </nav>
        <div className="diff-body">
          {patch === null && !note && <div className="muted">Loading…</div>}
          {files.map((f) => (
            <div key={f.path} className="diff-file" ref={(el) => (refs.current[f.path] = el)}>
              <div className="diff-file-head">{f.path}</div>
              <pre>
                {f.lines.map((l, i) => (
                  <div key={i} className={cx("dl", l.startsWith("+") && "add", l.startsWith("-") && "del", l.startsWith("@@") && "hunk")}>
                    {l || " "}
                  </div>
                ))}
              </pre>
            </div>
          ))}
        </div>
      </div>
    </Modal>
  );
}

export function RawLog({ lane, onClose }: { lane: LaneView; onClose: () => void }) {
  const [text, setText] = useState("Loading…");
  useEffect(() => {
    const load = () => ArenaService.RawLog(lane.id).then((t) => setText(t || "Nothing besides events so far."), (e) => setText(errorText(e)));
    load();
    const t = setInterval(load, 2000);
    return () => clearInterval(t);
  }, [lane.id]);
  return (
    <Modal wide onClose={onClose} title={`${lane.agent.name} · raw log`} subtitle={`process ${lane.processId}`}>
      <pre className="rawlog">{text}</pre>
    </Modal>
  );
}
