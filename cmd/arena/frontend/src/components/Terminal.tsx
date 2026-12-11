import { useEffect, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Terminal as XTerm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { WebLinksAddon } from "@xterm/addon-web-links";
import "@xterm/xterm/css/xterm.css";
import { TerminalDataEvent, TerminalExitEvent, TerminalService } from "../api";
import { errorText } from "../format";
import { Modal } from "./Modal";

export type TerminalTarget = { sandboxId: string; dir: string; title: string; color: string };

function decode(b64: string): Uint8Array {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

/** A shell in a sandbox, on a pseudo-terminal, in an xterm.js emulator. */
export function Terminal({ target, onClose }: { target: TerminalTarget; onClose: () => void }) {
  const host = useRef<HTMLDivElement>(null);
  const [status, setStatus] = useState("connecting…");

  useEffect(() => {
    const term = new XTerm({
      fontFamily: '"JetBrains Mono", "SF Mono", ui-monospace, Menlo, monospace',
      fontSize: 13,
      cursorBlink: true,
      allowProposedApi: true,
      theme: { background: "#0a0b14", foreground: "#e6e8f2", cursor: target.color, selectionBackground: "#3b3f63" },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.loadAddon(new WebLinksAddon());
    term.open(host.current!);
    fit.fit();

    let id: string | null = null;
    let closed = false;
    const early: { id: string; data: string }[] = [];

    const offData = Events.On(TerminalDataEvent, (ev) => {
      const { id: from, data } = ev.data;
      if (id === null) early.push({ id: from, data });
      else if (from === id) term.write(decode(data));
    });
    const offExit = Events.On(TerminalExitEvent, (ev) => {
      if (ev.data.id !== id) return;
      setStatus(ev.data.error ? `disconnected: ${ev.data.error}` : `shell exited (${ev.data.exitCode})`);
      term.write(`\r\n\x1b[2m[shell exited]\x1b[0m\r\n`);
      id = null;
    });

    TerminalService.Open(target.sandboxId, target.dir, term.cols, term.rows).then(
      (opened) => {
        if (closed) {
          TerminalService.Close(opened);
          return;
        }
        id = opened;
        for (const e of early.splice(0)) if (e.id === opened) term.write(decode(e.data));
        setStatus("connected");
        term.focus();
        flush();
      },
      (e) => setStatus(`could not open: ${errorText(e)}`),
    );

    // Bound calls can be served concurrently, so keystrokes go one call at a time, and whatever
    // is typed meanwhile is batched into the next call: input never arrives reordered.
    let pending = "";
    let inFlight = false;
    const flush = () => {
      if (inFlight || !pending || !id) return;
      const chunk = pending;
      pending = "";
      inFlight = true;
      TerminalService.Write(id, chunk)
        .catch(() => {})
        .finally(() => {
          inFlight = false;
          flush();
        });
    };
    const input = term.onData((data) => {
      pending += data;
      flush();
    });
    const observer = new ResizeObserver(() => {
      fit.fit();
      if (id) TerminalService.Resize(id, term.cols, term.rows).catch(() => {});
    });
    observer.observe(host.current!);

    return () => {
      closed = true;
      observer.disconnect();
      input.dispose();
      offData();
      offExit();
      if (id) TerminalService.Close(id);
      term.dispose();
    };
  }, [target]);

  return (
    <Modal
      wide
      onClose={onClose}
      title={
        <span>
          <span style={{ color: target.color }}>⌨ {target.title}</span>
        </span>
      }
      subtitle={
        <span className="mono">
          {target.sandboxId} · {target.dir} · {status}
        </span>
      }
    >
      <div className="xterm-host" ref={host} />
    </Modal>
  );
}
