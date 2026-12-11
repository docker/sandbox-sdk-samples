// ui.tsx holds the small building blocks every screen uses.
import { ReactNode, useEffect, useRef, useState } from "react";
import { CheckCircle2, Loader2, X, XCircle } from "lucide-react";
import { useStore } from "../store";

export function Spinner({ size = 14 }: { size?: number }) {
  return <Loader2 size={size} className="spin" />;
}

type ButtonProps = {
  children: ReactNode;
  onClick?: () => unknown | Promise<unknown>;
  variant?: "primary" | "ghost" | "danger" | "default";
  icon?: ReactNode;
  disabled?: boolean;
  title?: string;
  small?: boolean;
  type?: "button" | "submit";
};

/** A button that shows a spinner while its async action runs. */
export function Button({ children, onClick, variant = "default", icon, disabled, title, small, type = "button" }: ButtonProps) {
  const [busy, setBusy] = useState(false);
  const mounted = useRef(true);
  useEffect(() => () => void (mounted.current = false), []);
  return (
    <button
      type={type}
      title={title}
      className={`btn btn-${variant}${small ? " btn-small" : ""}`}
      disabled={disabled || busy}
      onClick={async () => {
        if (!onClick) return;
        setBusy(true);
        try {
          await onClick();
        } finally {
          if (mounted.current) setBusy(false);
        }
      }}
    >
      {busy ? <Spinner /> : icon}
      {children}
    </button>
  );
}

export function StatusDot({ status }: { status: string }) {
  return <span className={`dot dot-${status}`} title={status} />;
}

export function StatusBadge({ status }: { status: string }) {
  return (
    <span className={`badge badge-${status}`}>
      <StatusDot status={status} />
      {status}
    </span>
  );
}

export function Empty({ icon, title, children }: { icon: ReactNode; title: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <div className="empty-icon">{icon}</div>
      <h3>{title}</h3>
      {children}
    </div>
  );
}

export function Modal({ title, onClose, children, wide }: { title: string; onClose: () => void; children: ReactNode; wide?: boolean }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className={`modal${wide ? " modal-wide" : ""}`}>
        <div className="modal-head">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose}>
            <X size={16} />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

/** Renders the confirm and prompt dialogs requested through `dialogs`. */
export function Dialogs() {
  const dialog = useStore((s) => s.dialog);
  const [value, setValue] = useState("");
  useEffect(() => {
    if (dialog?.kind === "prompt") setValue(dialog.value);
  }, [dialog]);
  if (!dialog) return null;
  const close = (result: boolean) => {
    useStore.setState({ dialog: null });
    if (dialog.kind === "confirm") dialog.resolve(result);
    else dialog.resolve(result ? value : null);
  };
  return (
    <Modal title={dialog.title} onClose={() => close(false)}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          close(true);
        }}
      >
        {dialog.kind === "confirm" ? (
          <p className="muted">{dialog.message}</p>
        ) : (
          <label className="field">
            <span>{dialog.label}</span>
            <input autoFocus value={value} onChange={(e) => setValue(e.target.value)} />
          </label>
        )}
        <div className="modal-actions">
          <Button variant="ghost" onClick={() => close(false)}>
            Cancel
          </Button>
          <Button type="submit" variant={dialog.kind === "confirm" && dialog.danger ? "danger" : "primary"}>
            {dialog.kind === "confirm" ? "Confirm" : "OK"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}

export function Toasts() {
  const toasts = useStore((s) => s.toasts);
  const dismiss = useStore((s) => s.dismiss);
  return (
    <div className="toasts">
      {toasts.map((t) => (
        <div key={t.id} className={`toast toast-${t.kind}`} onClick={() => dismiss(t.id)}>
          {t.kind === "ok" ? <CheckCircle2 size={16} /> : <XCircle size={16} />}
          <span>{t.text}</span>
        </div>
      ))}
    </div>
  );
}

export function timeAgo(iso: string): string {
  const t = Date.parse(iso);
  if (!t || t < 0) return "—";
  const s = Math.max(0, Math.round((Date.now() - t) / 1000));
  if (s < 60) return `${s}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

/** Re-renders every interval, for relative times. */
export function useTick(ms = 15000) {
  const [, set] = useState(0);
  useEffect(() => {
    const t = setInterval(() => set((n) => n + 1), ms);
    return () => clearInterval(t);
  }, [ms]);
}

/** Calls fn every ms while enabled, and once at once. */
export function usePoll(fn: () => void, ms: number, enabled = true) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    if (!enabled) return;
    ref.current();
    const t = setInterval(() => ref.current(), ms);
    return () => clearInterval(t);
  }, [ms, enabled]);
}
