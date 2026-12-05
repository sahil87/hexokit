import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { FOCUS_OWNER_ATTR, MODAL_LAYER_SELECTOR, useFocusTrap } from "@/hooks/use-focus-trap";
import { useOccludes } from "@/hooks/use-occludes";
import { useInertOutside } from "@/hooks/use-inert-outside";
import { INPUT_FOCUS } from "@/components/controls";
import { TextSettingError, textSettingInputClass } from "@/components/text-setting-core";
import { dangerButtonClass, errorMessage, smallButtonClass } from "@/components/settings-agents-shared";
import { MSG_DESCRIPTION_REQUIRED, PRESET_NAME_MAX, presetNameError } from "@/lib/agent-presets-editor";
import { settingsAnchorPath, type SettingsAddress } from "@/lib/settings-address";

/** The inline forms of the Presets section: one name form serves New,
 *  Duplicate and Rename; the delete confirm asks before a preset goes. Escape
 *  closes either without closing the dialog. */

const NAME_PLACEHOLDER = "name, e.g. night-shift";
const DESCRIPTION_PLACEHOLDER = "one-line description (required)";

export type NameFormValues = { name: string; description: string };

export function NameForm({
  anchor,
  title,
  headerLabel,
  sourceBadge,
  scrollRequest,
  verb,
  initialName,
  askDescription = false,
  takenNames,
  sameName,
  note,
  onSubmit,
  onCancel,
}: {
  anchor?: SettingsAddress;
  title: string;
  headerLabel?: string;
  sourceBadge?: React.ReactNode;
  scrollRequest?: object;
  verb: string;
  initialName: string;
  askDescription?: boolean;
  /** Every listed preset name (built-in, repo or custom). */
  takenNames: readonly string[];
  /** Submitting this exact name just closes the form (a no-op rename). */
  sameName?: string;
  note?: string;
  onSubmit: (values: NameFormValues) => Promise<void>;
  onCancel: () => void;
}) {
  const [name, setName] = useState(initialName);
  const [description, setDescription] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const formRef = useRef<HTMLDivElement>(null);
  const nameRef = useRef<HTMLInputElement>(null);

  useLayoutEffect(() => {
    if (scrollRequest) formRef.current?.scrollIntoView?.({ block: "nearest" });
  }, [scrollRequest]);

  useEffect(() => {
    const input = nameRef.current;
    if (!input) return;
    // A higher modal (the command palette) that owns focus keeps it: the form
    // is the layer's focus owner, so the trap focuses it when that modal closes.
    const focusedLayer = document.activeElement?.closest(MODAL_LAYER_SELECTOR);
    input.setSelectionRange(0, input.value.length);
    if (focusedLayer && focusedLayer !== input.closest(MODAL_LAYER_SELECTOR)) return;
    input.focus();
  }, []);

  const submit = async () => {
    const trimmed = name.trim();
    if (sameName !== undefined && trimmed === sameName) {
      onCancel();
      return;
    }
    const nameProblem = presetNameError(trimmed, takenNames);
    if (nameProblem) return setError(nameProblem);
    if (askDescription && description.trim() === "") return setError(MSG_DESCRIPTION_REQUIRED);
    setBusy(true);
    setError("");
    try {
      await onSubmit({ name: trimmed, description: description.trim() });
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Enter") {
      e.preventDefault();
      void submit();
    } else if (!headerLabel) onEscape(e);
  };

  const onEscape = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onCancel();
    }
  };

  const inputClass = `${textSettingInputClass} flex-1 basis-[180px] min-w-0 max-w-none p-1.5 text-xs`;
  return (
    <div
      ref={formRef}
      role={headerLabel ? "group" : undefined}
      aria-label={headerLabel}
      data-testid="preset-name-form"
      {...{ [FOCUS_OWNER_ATTR]: "" }}
      data-settings-anchor={anchor && settingsAnchorPath(anchor)}
      onKeyDown={headerLabel ? onEscape : undefined}
      className={`flex flex-wrap items-center gap-x-2 gap-y-1.5 ${headerLabel ? "w-full min-w-0" : "border border-accent rounded p-2"}`}
    >
      <b className="text-xs text-text-primary">{title}</b>
      <input
        ref={nameRef}
        type="text"
        aria-label="Preset name"
        value={name}
        maxLength={PRESET_NAME_MAX}
        placeholder={NAME_PLACEHOLDER}
        disabled={busy}
        onChange={(e) => {
          setName(e.target.value);
          setError("");
        }}
        onKeyDown={onKeyDown}
        className={inputClass}
      />
      {askDescription && (
        <input
          type="text"
          aria-label="Preset description"
          value={description}
          placeholder={DESCRIPTION_PLACEHOLDER}
          disabled={busy}
          onChange={(e) => {
            setDescription(e.target.value);
            setError("");
          }}
          onKeyDown={onKeyDown}
          className={inputClass}
        />
      )}
      <button type="button" disabled={busy} onClick={() => void submit()} className={smallButtonClass}>
        {verb}
      </button>
      <button type="button" disabled={busy} onClick={onCancel} className={smallButtonClass}>
        Cancel
      </button>
      {sourceBadge}
      {error && (
        <div className="basis-full">
          <TextSettingError error={error} />
        </div>
      )}
      {note && <p className="basis-full text-[10px] text-text-secondary leading-relaxed">{note}</p>}
    </div>
  );
}

/** An inline destructive confirm: the message, a danger button and Cancel,
 *  with focus on Cancel and Escape closing only the confirm. */
export function ConfirmBar({
  label,
  message,
  verb,
  onConfirm,
  onCancel,
  dismissalRef,
}: {
  label: string;
  message: React.ReactNode;
  verb: string;
  onConfirm: () => Promise<void>;
  onCancel: () => void;
  dismissalRef?: React.RefObject<HTMLElement | null>;
}) {
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const confirmRef = useRef<HTMLDivElement>(null);
  const cancelRef = useRef<HTMLButtonElement>(null);
  useOccludes("modal", true);
  useFocusTrap(confirmRef, true, onCancel, cancelRef);
  useInertOutside(confirmRef, dismissalRef);

  const confirm = async () => {
    setBusy(true);
    setError("");
    try {
      await onConfirm();
    } catch (err) {
      setError(errorMessage(err));
      setBusy(false);
    }
  };

  return (
    <div
      ref={confirmRef}
      role="alertdialog"
      aria-modal="true"
      aria-label={label}
      className={`flex flex-wrap items-center gap-x-2 gap-y-1.5 border border-signal-red rounded p-2 text-xs text-text-primary ${INPUT_FOCUS}`}
    >
      <span className="flex-1 basis-[220px] min-w-0">{message}</span>
      <button type="button" disabled={busy} onClick={() => void confirm()} className={dangerButtonClass}>
        {verb}
      </button>
      <button ref={cancelRef} type="button" disabled={busy} onClick={onCancel} className={smallButtonClass}>
        Cancel
      </button>
      {error && (
        <div className="basis-full">
          <TextSettingError error={error} />
        </div>
      )}
    </div>
  );
}

export function DeleteConfirm({
  name,
  usedBy,
  onConfirm,
  onCancel,
  dismissalRef,
}: {
  name: string;
  usedBy: string[];
  onConfirm: () => Promise<void>;
  onCancel: () => void;
  dismissalRef: React.RefObject<HTMLElement | null>;
}) {
  return (
    <ConfirmBar
      label="Delete preset"
      verb="Delete"
      message={
        <>
          Delete <b>{name}</b>?
          {usedBy.length > 0 &&
            ` It is used by ${usedBy.join(", ")}. Each is cleared and falls back to what it inherits.`}
        </>
      }
      onConfirm={onConfirm}
      onCancel={onCancel}
      dismissalRef={dismissalRef}
    />
  );
}
