import { ReactNode, useEffect } from "react";

export function Modal({ title, subtitle, onClose, children, actions, wide }: { title: ReactNode; subtitle?: ReactNode; onClose: () => void; children: ReactNode; actions?: ReactNode; wide?: boolean }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  return (
    <div className="modal-overlay" onMouseDown={onClose}>
      <div className={wide ? "modal wide" : "modal"} onMouseDown={(e) => e.stopPropagation()}>
        <header className="modal-head">
          <div>
            <div className="modal-title">{title}</div>
            {subtitle && <div className="muted small">{subtitle}</div>}
          </div>
          <span className="spacer" />
          {actions}
          <button className="icon" onClick={onClose} title="Close">
            ✕
          </button>
        </header>
        <div className="modal-body">{children}</div>
      </div>
    </div>
  );
}
