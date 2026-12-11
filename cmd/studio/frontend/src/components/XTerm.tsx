// XTerm wraps xterm.js: an interactive terminal fed by the terminal bus,
// or a read-only one the caller writes to (process output).
import { useEffect, useRef } from "react";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";

const theme = {
  background: "#0d1117",
  foreground: "#e6edf3",
  cursor: "#2f81f7",
  selectionBackground: "#264f78",
  black: "#484f58",
  red: "#ff7b72",
  green: "#3fb950",
  yellow: "#d29922",
  blue: "#58a6ff",
  magenta: "#bc8cff",
  cyan: "#39c5cf",
  white: "#b1bac4",
};

export interface XTermHandle {
  write(data: Uint8Array | string): void;
  reset(): void;
}

type Props = {
  visible: boolean;
  readOnly?: boolean;
  onReady?: (t: XTermHandle, size: { rows: number; cols: number }) => void;
  onData?: (data: string) => void;
  onResize?: (rows: number, cols: number) => void;
};

export function XTerm({ visible, readOnly, onReady, onData, onResize }: Props) {
  const el = useRef<HTMLDivElement>(null);
  const term = useRef<Terminal>();
  const fit = useRef<FitAddon>();
  const handlers = useRef({ onData, onResize });
  handlers.current = { onData, onResize };

  useEffect(() => {
    const t = new Terminal({
      theme,
      fontFamily: '"SF Mono", Menlo, ui-monospace, monospace',
      fontSize: 13,
      cursorBlink: !readOnly,
      disableStdin: readOnly,
      convertEol: readOnly, // process output has bare \n
      scrollback: 10000,
      allowProposedApi: true,
    });
    const f = new FitAddon();
    t.loadAddon(f);
    t.open(el.current!);
    term.current = t;
    fit.current = f;
    safeFit(f, el.current!);
    const subs = [
      t.onData((d) => handlers.current.onData?.(d)),
      t.onResize(({ rows, cols }) => handlers.current.onResize?.(rows, cols)),
    ];
    onReady?.({ write: (d) => t.write(d), reset: () => t.reset() }, { rows: t.rows, cols: t.cols });
    const ro = new ResizeObserver(() => safeFit(f, el.current));
    ro.observe(el.current!);
    return () => {
      ro.disconnect();
      subs.forEach((s) => s.dispose());
      t.dispose();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!visible) return;
    // A hidden terminal has no size and paints nothing: fit it and repaint
    // what was written while it was hidden, once it is shown.
    requestAnimationFrame(() => {
      if (fit.current) safeFit(fit.current, el.current);
      const t = term.current;
      if (t) t.refresh(0, t.rows - 1);
      if (!readOnly) t?.focus();
    });
  }, [visible, readOnly]);

  return <div className="xterm-host" ref={el} style={{ display: visible ? "block" : "none" }} />;
}

// safeFit fits the terminal to its element, unless the element is hidden:
// a hidden element measures 0x0, and fitting to that would shrink the
// terminal, and the remote pty with it, to nothing, which makes the shell
// redraw for a tiny screen and lose what was on it.
function safeFit(f: FitAddon, host: HTMLElement | null) {
  if (!host || host.offsetWidth === 0 || host.offsetHeight === 0) return;
  try {
    f.fit();
  } catch {
    /* not laid out yet */
  }
}
