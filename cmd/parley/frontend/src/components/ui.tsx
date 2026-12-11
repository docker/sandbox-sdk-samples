import { ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { marked } from "marked";
import DOMPurify from "dompurify";
import { CheckCircle2, Loader2, XCircle } from "lucide-react";
import { useStore } from "../store";

export function Spinner({ size = 14 }: { size?: number }) {
  return <Loader2 size={size} className="spin" />;
}

type ButtonProps = {
  children?: ReactNode;
  onClick?: () => unknown | Promise<unknown>;
  variant?: "primary" | "ghost" | "danger" | "default";
  icon?: ReactNode;
  disabled?: boolean;
  title?: string;
  type?: "button" | "submit";
};

/** A button that shows a spinner while its async action runs. */
export function Button({ children, onClick, variant = "default", icon, disabled, title, type = "button" }: ButtonProps) {
  const [busy, setBusy] = useState(false);
  const mounted = useRef(true);
  useEffect(() => () => void (mounted.current = false), []);
  return (
    <button
      type={type}
      title={title}
      className={`btn btn-${variant}`}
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

export function Markdown({ text }: { text: string }) {
  const html = useMemo(() => DOMPurify.sanitize(marked.parse(text, { async: false })), [text]);
  return <div className="markdown" dangerouslySetInnerHTML={{ __html: html }} />;
}

export function Toasts() {
  const toasts = useStore((s) => s.toasts);
  return (
    <div className="toasts">
      {toasts.map((t) => (
        <div key={t.id} className={`toast toast-${t.kind}`}>
          {t.kind === "ok" ? <CheckCircle2 size={15} /> : <XCircle size={15} />}
          <span>{t.text}</span>
        </div>
      ))}
    </div>
  );
}

export function clock(iso: string | number): string {
  return new Date(iso).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}
