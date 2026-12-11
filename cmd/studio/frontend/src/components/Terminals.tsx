// Terminals is the terminal tab of one sandbox: a strip of terminal tabs
// and their xterms. Every deck stays mounted while the app runs, hidden when
// not shown, so switching tabs or sandboxes never loses a session.
import { useEffect, useRef } from "react";
import { Plus, SquareTerminal, X } from "lucide-react";
import { TerminalService, errorMessage, terminalBus } from "../api";
import { Term, useStore } from "../store";
import { XTerm } from "./XTerm";
import { Button, Empty, Spinner } from "./ui";

export function TerminalDeck({ sandboxId, visible, running }: { sandboxId: string; visible: boolean; running: boolean }) {
  const terms = useStore((s) => s.terminals[sandboxId]) ?? [];
  const active = useStore((s) => s.activeTerm[sandboxId]);
  const opening = useStore((s) => !!s.openingTerm[sandboxId]);
  const { openTerminal, closeTerminal, setActiveTerm } = useStore.getState();
  const opened = useRef(false);

  // The first visit to an empty deck opens a shell; closing the last one
  // later does not open another.
  useEffect(() => {
    if (terms.length > 0) opened.current = true;
    if (visible && running && terms.length === 0 && !opened.current) {
      opened.current = true;
      void openTerminal(sandboxId, 30, 100);
    }
  }, [visible, running, terms.length, sandboxId, openTerminal]);

  return (
    <div className="deck" style={{ display: visible ? "flex" : "none" }}>
      <div className="deck-tabs">
        {terms.map((t) => (
          <div key={t.id} className={`deck-tab${t.id === active ? " active" : ""}`} onClick={() => setActiveTerm(sandboxId, t.id)}>
            <SquareTerminal size={13} />
            <span>{t.title}</span>
            {t.exited && <span className="muted">exited {t.exited.code}</span>}
            <button
              className="icon-btn"
              onClick={(e) => {
                e.stopPropagation();
                closeTerminal(sandboxId, t.id);
              }}
            >
              <X size={12} />
            </button>
          </div>
        ))}
        <button className="icon-btn deck-add" title="New terminal" disabled={!running || opening} onClick={() => openTerminal(sandboxId, 30, 100)}>
          {opening ? <Spinner size={13} /> : <Plus size={14} />}
        </button>
        {opening && terms.length > 0 && <span className="muted small">opening a shell…</span>}
      </div>
      <div className="deck-body">
        {terms.length === 0 && (
          <Empty icon={opening ? <Spinner size={24} /> : <SquareTerminal size={28} />} title={!running ? "The sandbox is not running" : opening ? "Opening a shell…" : "No terminal"}>
            {running && !opening && <Button onClick={() => openTerminal(sandboxId, 30, 100)}>Open a terminal</Button>}
          </Empty>
        )}
        {terms.map((t) => (
          <TerminalView key={t.id} term={t} visible={visible && t.id === active} />
        ))}
      </div>
    </div>
  );
}

/**
 * writer sends keystrokes one call at a time, in order: bound calls may be
 * served concurrently, so two in flight could swap. What is typed while a
 * call is in flight goes out together in the next one.
 */
function writer(id: string, onError: (e: unknown) => void) {
  let buffer = "";
  let inFlight = false;
  const flush = async () => {
    inFlight = true;
    while (buffer) {
      const data = buffer;
      buffer = "";
      try {
        await TerminalService.Write(id, data);
      } catch (e) {
        onError(e);
        buffer = "";
      }
    }
    inFlight = false;
  };
  return (data: string) => {
    buffer += data;
    if (!inFlight) void flush();
  };
}

function TerminalView({ term, visible }: { term: Term; visible: boolean }) {
  const toast = useStore((s) => s.toast);
  const detach = useRef<() => void>();
  const send = useRef(writer(term.id, (e) => toast("error", errorMessage(e))));
  useEffect(() => () => detach.current?.(), []);
  useEffect(() => {
    if (term.exited?.error) toast("error", `${term.title}: ${term.exited.error}`);
  }, [term.exited, term.title, toast]);

  return (
    <XTerm
      visible={visible}
      onReady={(x, size) => {
        detach.current = terminalBus.attach(term.id, (d) => x.write(d));
        void TerminalService.Resize(term.id, size.rows, size.cols).catch(() => {});
      }}
      onData={(d) => {
        if (!term.exited) send.current(d);
      }}
      onResize={(rows, cols) => {
        if (!term.exited) void TerminalService.Resize(term.id, rows, cols).catch(() => {});
      }}
    />
  );
}
