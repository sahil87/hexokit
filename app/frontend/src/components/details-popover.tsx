import { useState } from "react";
import {
  autoUpdate, FloatingPortal, offset, shift, useClick, useDismiss,
  useFloating, useInteractions, useRole,
} from "@floating-ui/react";
import { useOccludes } from "@/hooks/use-occludes";

export function DetailsPopover({
  label,
  name,
  trigger,
  triggerClassName,
  triggerAriaLabel,
  children,
}: {
  label: string;
  name: string;
  trigger: React.ReactNode;
  triggerClassName?: string;
  triggerAriaLabel?: string;
  children: React.ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const { refs, floatingStyles, context } = useFloating({
    open,
    onOpenChange: setOpen,
    placement: "bottom-start",
    strategy: "fixed",
    middleware: [offset(8), shift({ padding: 8 })],
    whileElementsMounted: autoUpdate,
  });
  const { getReferenceProps, getFloatingProps } = useInteractions([
    useClick(context), useDismiss(context), useRole(context),
  ]);
  useOccludes("transient", open);
  return (
    <>
      <button
        ref={refs.setReference}
        type="button"
        className={
          triggerClassName ??
          "rk-shell-no-drag inline-flex min-w-0 max-w-full shrink-0 items-center gap-1.5 rounded hover:bg-bg-card"
        }
        aria-label={triggerAriaLabel ?? `${label}: ${name}`}
        {...getReferenceProps()}
      >
        {trigger}
      </button>
      {open && (
        <FloatingPortal>
          <div
            ref={refs.setFloating}
            style={floatingStyles}
            {...getFloatingProps()}
            aria-label={label}
            className="rk-shell-no-drag z-50 max-h-[80vh] w-[268px] overflow-y-auto rounded-md border border-border bg-bg-primary p-3 font-mono text-xs text-text-primary shadow-lg"
          >
            {children}
          </div>
        </FloatingPortal>
      )}
    </>
  );
}
