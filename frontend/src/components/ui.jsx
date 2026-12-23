// Small shared primitives.
import * as Dialog from "@radix-ui/react-dialog";
import { X, AlertTriangle } from "lucide-react";
import { errorText, requestRef } from "../services/errors.js";

export function Logo({ className = "" }) {
  return (
    <span className={`inline-flex items-center gap-2 ${className}`}>
      <svg viewBox="0 0 32 32" width="28" height="28" aria-hidden="true">
        <circle cx="16" cy="18" r="11" fill="var(--tomato)" />
        <path d="M16 7c-1.5-2.5-4-3-6-2.5 1.5 1.2 3 2.2 4 3.5-2.4-.2-4.6.6-6 2 2.6.3 5 .1 8-1.4 3 1.5 5.4 1.7 8 1.4-1.4-1.4-3.6-2.2-6-2 1-1.3 2.5-2.3 4-3.5-2-.5-4.5 0-6 2.5Z" fill="var(--basil)" />
        <path d="M11 17a5 5 0 0 1 4-4.5" stroke="#fff" strokeOpacity=".55" strokeWidth="1.8" strokeLinecap="round" fill="none" />
      </svg>
      <span className="display text-[1.2rem] text-ink">Tomato Live</span>
    </span>
  );
}

export function ErrorNote({ error, className = "" }) {
  if (!error) return null;
  const ref = requestRef(error);
  return (
    <div role="alert" className={`flex gap-3 rounded-xl border border-tomato/40 bg-tomato-soft px-4 py-3 text-sm text-ink ${className}`}>
      <AlertTriangle className="mt-0.5 size-4 shrink-0 text-tomato-strong" aria-hidden="true" />
      <div>
        <p>{errorText(error)}</p>
        {ref && <p className="mt-1 text-xs text-muted">{ref}</p>}
      </div>
    </div>
  );
}

export function DemoFlag({ children = "Demo" }) {
  return <span className="demo-flag">{children}</span>;
}

// Sheet: a Radix dialog that slides from the right (focus trap, Esc, aria).
export function Sheet({ open, onOpenChange, title, description, children }) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-black/40" />
        <Dialog.Content className="fixed inset-y-0 right-0 z-50 flex w-[min(92vw,380px)] flex-col gap-4 overflow-y-auto border-l border-line bg-surface p-5 shadow-pop">
          <div className="flex items-start justify-between gap-3">
            <div>
              <Dialog.Title className="display text-xl">{title}</Dialog.Title>
              {description && <Dialog.Description className="mt-1 text-sm text-muted">{description}</Dialog.Description>}
            </div>
            <Dialog.Close className="btn btn-ghost btn-icon" aria-label="Close">
              <X className="size-4" aria-hidden="true" />
            </Dialog.Close>
          </div>
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

export function ConfirmDialog({ open, onOpenChange, title, body, confirmLabel, cancelLabel = "Not now", onConfirm, busy, tone = "danger", children }) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-black/40" />
        <Dialog.Content className="card fixed left-1/2 top-1/2 z-50 w-[min(92vw,440px)] -translate-x-1/2 -translate-y-1/2 p-6">
          <Dialog.Title className="display text-xl">{title}</Dialog.Title>
          <Dialog.Description className="mt-2 text-sm text-muted">{body}</Dialog.Description>
          {children}
          <div className="mt-6 flex justify-end gap-2">
            <Dialog.Close className="btn btn-ghost">{cancelLabel}</Dialog.Close>
            <button type="button" className={tone === "danger" ? "btn btn-primary" : "btn btn-dark"} onClick={onConfirm} disabled={busy}>
              {busy ? "Working…" : confirmLabel}
            </button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

export function PageHeader({ eyebrow, title, children }) {
  return (
    <header className="flex flex-wrap items-end justify-between gap-4">
      <div>
        {eyebrow && <p className="eyebrow">{eyebrow}</p>}
        <h1 className="display mt-1 text-3xl sm:text-4xl">{title}</h1>
      </div>
      {children}
    </header>
  );
}

export function fmtClock(iso) {
  if (!iso) return "—";
  const t = new Date(iso);
  return Number.isNaN(t.getTime()) ? "—" : t.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

export function fmtDateTime(iso) {
  if (!iso) return "—";
  const t = new Date(iso);
  return Number.isNaN(t.getTime()) ? "—" : t.toLocaleString([], { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}
