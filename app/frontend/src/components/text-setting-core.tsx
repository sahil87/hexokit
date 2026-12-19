import { ScopeRow } from "@/components/settings-scope-mark";
import type { SettingScope } from "@/lib/settings-scope";
import { settingsAnchorPath, type SettingsAddress } from "@/lib/settings-address";
import { useEffect, useRef, useState } from "react";
import { INPUT_FOCUS } from "@/components/controls";
import { SETTINGS_CONTROL_H } from "@/components/settings-controls";

/**
 * The shared text-setting core: the draft/commit/Escape state machine behind
 * every text setting in the dialog (curated `TextSetting` rows and the
 * All-settings table's string/path control). Enter/blur commit, Escape
 * cancels the edit only (a second Escape closes the dialog), a commit
 * rejection provides an inline error and keeps the typed value by default.
 * With `followSavedValue`, the draft displays the latest saved value after
 * success and restores the saved value on rejection. `commit` receives the
 * trimmed value ("" = clear).
 */
export function useTextSettingDraft(
  value: string,
  commit: (trimmed: string) => Promise<void>,
  { followSavedValue = false } = {},
) {
  const [draft, setDraft] = useState(value);
  const [error, setError] = useState("");
  // Follow external updates (fetch landing, another surface editing) unless
  // the user has diverged the draft. The mount run is a no-op, and the
  // divergence test reads the queued draft through the updater: passive
  // effects can flush after an edit, so the closure's draft may be stale and
  // replacing it would drop the edit.
  const lastValueRef = useRef(value);
  useEffect(() => {
    const previous = lastValueRef.current;
    if (value === previous) return;
    lastValueRef.current = value;
    setDraft((current) => (current === previous ? value : current));
  }, [value]);

  const handleCommit = () => {
    const trimmed = draft.trim();
    if (trimmed === value.trim()) {
      setDraft(value);
      setError("");
      return;
    }
    commit(trimmed)
      .then(() => {
        setError("");
        setDraft(followSavedValue ? lastValueRef.current : trimmed);
      })
      .catch((err: unknown) => {
        if (followSavedValue) setDraft(lastValueRef.current);
        setError(err instanceof Error && err.message ? err.message : "Failed to save");
      });
  };

  const onChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    setDraft(e.target.value);
    setError("");
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter") {
      e.preventDefault();
      handleCommit();
    } else if (e.key === "Escape") {
      // Cancel the edit only — a second Escape closes the dialog.
      if (draft !== value) {
        e.stopPropagation();
        setDraft(value);
        setError("");
      }
    }
  };

  return { draft, error, handleCommit, onChange, onKeyDown };
}

export const textSettingInputClass =
  `w-full max-w-[420px] ${SETTINGS_CONTROL_H} bg-transparent text-text-primary px-2 border border-border rounded text-xs ${INPUT_FOCUS} placeholder:text-text-secondary`;

export function TextSettingError({ error }: { error: string }) {
  if (!error) return null;
  return (
    <p className="text-xs text-signal-red mt-1" role="alert">
      {error}
    </p>
  );
}

export function ScopeHeading({
  label,
  hint,
  headerAction,
}: {
  label: string;
  hint: string;
  headerAction?: React.ReactNode;
}) {
  return (
    <div className="flex items-baseline justify-between gap-3 border-b border-border pb-1.5 mb-1">
      <span
        className={`text-[10px] uppercase tracking-wider text-text-primary font-medium min-w-0 [overflow-wrap:anywhere] ${
          hint !== "" || headerAction ? "shrink-0" : ""
        }`}
      >
        {label}
      </span>
      {(hint !== "" || headerAction) && (
        <div className="flex items-center gap-2 min-w-0">
          {hint !== "" && (
            <span className="text-[10px] text-text-secondary text-right">{hint}</span>
          )}
          {headerAction}
        </div>
      )}
    </div>
  );
}

export function SettingsTopic({
  label,
  hint = "",
  anchor,
  headerAction,
  children,
}: {
  label: string;
  hint?: string;
  anchor?: SettingsAddress;
  headerAction?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <section aria-label={label} data-settings-anchor={anchor && settingsAnchorPath(anchor)}>
      <ScopeHeading label={label} hint={hint} headerAction={headerAction} />
      <div className="divide-y divide-border/40">{children}</div>
    </section>
  );
}

/**
 * A labeled text setting committed on Enter/blur (the window-rename
 * vocabulary: Enter/blur commit, Escape cancels the edit without closing the
 * dialog). `commit` receives the trimmed value ("" = clear) and may reject —
 * the rejection message renders inline and the input keeps the typed value.
 */
export function TextSetting({
  id,
  label,
  value,
  placeholder,
  hint,
  meta,
  anchor,
  commit,
}: {
  id: string;
  label: string;
  value: string;
  placeholder: string;
  hint?: string;
  meta: string;
  anchor?: SettingsAddress;
  commit: (trimmed: string) => Promise<void>;
}) {
  const { draft, error, handleCommit, onChange, onKeyDown } = useTextSettingDraft(value, commit);

  return (
    <PreferenceRow label={label} sublabel={hint} meta={meta} scope="host" htmlFor={id} anchor={anchor}>
      <input
        id={id}
        type="text"
        value={draft}
        onChange={onChange}
        onBlur={handleCommit}
        onKeyDown={onKeyDown}
        placeholder={placeholder}
        className={textSettingInputClass}
      />
      <TextSettingError error={error} />
    </PreferenceRow>
  );
}

/**
 * One preference row: label column left (label + optional small
 * sublabel hint underneath), control column right. `min-[480px]:` gates the
 * two-column grid. Below it the row stacks label above control. `htmlFor` renders the label as a real
 * `<label>` bound to the row's input; rows whose control has its own labeled
 * elements (theme selects, steppers) pass none. `meta` is a small monospace
 * line under the sublabel (a config key).
 */
export function PreferenceRow({
  label,
  sublabel,
  meta,
  htmlFor,
  anchor,
  scope,
  children,
}: {
  label: string;
  sublabel?: string;
  meta?: string;
  htmlFor?: string;
  anchor?: SettingsAddress;
  scope?: SettingScope;
  children: React.ReactNode;
}) {
  return (
    <ScopeRow scope={scope} data-settings-anchor={anchor && settingsAnchorPath(anchor)} className="grid grid-cols-1 min-[480px]:grid-cols-[190px_1fr] gap-x-6 gap-y-1.5 py-2.5 items-start">
      <div className="min-[480px]:pt-1">
        {htmlFor ? (
          <label htmlFor={htmlFor} className="block text-xs text-text-primary">
            {label}
          </label>
        ) : (
          <p className="text-xs text-text-primary">{label}</p>
        )}
        {sublabel && (
          <p className="text-[10px] text-text-secondary mt-0.5 leading-relaxed">{sublabel}</p>
        )}
        {meta && <p className="text-[10px] font-mono text-text-secondary/70 mt-0.5 break-words">{meta}</p>}
      </div>
      <div className="min-w-0">{children}</div>
    </ScopeRow>
  );
}
