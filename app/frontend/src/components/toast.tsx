import { createContext, useContext, useState, useCallback, useEffect, useLayoutEffect, useRef } from "react";
import { useIsMobile } from "@/hooks/use-is-mobile";

type ToastVariant = "error" | "info";

/** Optional actionable button rendered inside a toast (e.g. "View board" on a
 *  successful pin). Selecting it dismisses the toast, then runs `onSelect`. */
type ToastAction = {
  label: string;
  onSelect: () => void;
};

type ToastEntry = {
  id: string;
  message: string;
  variant: ToastVariant;
  action?: ToastAction;
  /** Runs when the toast TIMES OUT without its action being selected. The
   *  action path never fires it — a selected action owns its own follow-up. */
  onDismiss?: () => void;
};

type ToastContextType = {
  addToast: (message: string, variant?: ToastVariant, action?: ToastAction, onDismiss?: () => void) => void;
};

const ToastContext = createContext<ToastContextType | null>(null);

let nextId = 0;

const TOAST_DURATION = 4000;

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [toasts, setToasts] = useState<ToastEntry[]>([]);

  const addToast = useCallback(
    (message: string, variant: ToastVariant = "error", action?: ToastAction, onDismiss?: () => void) => {
      const id = String(++nextId);
      setToasts((prev) => [...prev, { id, message, variant, action, onDismiss }]);
    },
    [],
  );

  const removeToast = useCallback((id: string) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  return (
    <ToastContext.Provider value={{ addToast }}>
      {children}
      <ToastContainer toasts={toasts} onRemove={removeToast} />
    </ToastContext.Provider>
  );
}

export function useToast(): ToastContextType {
  const ctx = useContext(ToastContext);
  if (!ctx) throw new Error("useToast must be used within ToastProvider");
  return ctx;
}

/** Provider-optional toast access: null outside a ToastProvider (isolated
 *  component mounts degrade to no toast instead of throwing). */
export function useOptionalToast(): ToastContextType | null {
  return useContext(ToastContext);
}

function ToastContainer({ toasts, onRemove }: { toasts: ToastEntry[]; onRemove: (id: string) => void }) {
  const isMobile = useIsMobile();
  const stackRef = useRef<HTMLDivElement>(null);
  const hasToasts = toasts.length > 0;
  useLayoutEffect(() => {
    const stack = stackRef.current;
    if (!hasToasts || isMobile || !stack) return;

    const root = document.documentElement;
    const property = "--rk-toast-stack-clearance";
    const measure = () => {
      const bottom = Number.parseFloat(getComputedStyle(stack).bottom) || 0;
      root.style.setProperty(property, `${stack.getBoundingClientRect().height + bottom}px`);
    };
    // The stack can gain rows or wrap without remounting.
    measure();
    const observer = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(measure);
    observer?.observe(stack, { box: "border-box" });
    return () => {
      observer?.disconnect();
      root.style.removeProperty(property);
    };
  }, [hasToasts, isMobile]);
  if (!hasToasts) return null;

  // Desktop: anchored over the status bar's right end, the least interactive
  // chrome — a native web view in the desktop shell paints above the SPA, so
  // a toast on the stage would be hidden behind a web tile, and a toast over
  // the top bar blocks its controls. Mobile has no status bar and no native
  // view, so the stage corner stays.
  const anchor = isMobile ? "bottom-4 right-4" : "bottom-1 right-2";
  return (
    <div
      ref={stackRef}
      data-testid="toast-stack"
      className={`fixed ${anchor} z-50 flex flex-col gap-2 pointer-events-none`}
      aria-live="polite"
    >
      {toasts.map((toast) => (
        <Toast key={toast.id} entry={toast} onDismiss={() => onRemove(toast.id)} />
      ))}
    </div>
  );
}

function Toast({ entry, onDismiss }: { entry: ToastEntry; onDismiss: () => void }) {
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const onDismissRef = useRef(onDismiss);
  onDismissRef.current = onDismiss;

  useEffect(() => {
    timerRef.current = setTimeout(() => {
      entry.onDismiss?.();
      onDismissRef.current();
    }, TOAST_DURATION);
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    };
    // entry is immutable for a toast's lifetime (created once by addToast).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const accentColor = entry.variant === "error" ? "var(--color-ansi-1)" : "var(--color-ansi-4)";

  return (
    <div
      role="alert"
      className="pointer-events-auto bg-bg-card border border-border text-text-primary font-mono text-xs px-3 py-2 rounded shadow-lg max-w-xs flex items-center justify-between gap-3"
      style={{ borderLeftWidth: 3, borderLeftColor: accentColor }}
    >
      <span>{entry.message}</span>
      {entry.action && (
        <button
          type="button"
          onClick={() => {
            onDismiss();
            entry.action?.onSelect();
          }}
          className="shrink-0 text-accent underline underline-offset-2 hover:text-text-primary transition-colors"
        >
          {entry.action.label}
        </button>
      )}
    </div>
  );
}
