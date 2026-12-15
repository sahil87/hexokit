import { useEffect, useId, useMemo, useRef, useState } from "react";
import {
  getHopRepos,
  getWorktrees,
  scanHopRepos,
  type HopReposResponse,
  type WorktreesResponse,
} from "@/api/client";
import { Control, controlClass } from "@/components/control";
import { Dialog } from "@/components/dialog";
import { INPUT_COARSE, INPUT_FOCUS } from "@/components/controls";
import { tabFolders, useDirectorySuggestions } from "@/components/folder-path-input";
import { useOptionalToast } from "@/components/toast";
import { useKeybindings } from "@/hooks/use-keybindings";
import { chordHintFor, formatCombo } from "@/lib/keybindings";
import { finalizeSafeName, isValidServerName, toSafeServerName, toSafeSessionName } from "@/lib/names";
import {
  LEVEL_LABEL,
  NEW_LEVELS,
  buildFolderSections,
  countTabsByFolder,
  cycleLevel,
  deriveSheetName,
  isListMatch,
  matchHopRepos,
  normalizeFolder,
  previewFor,
  windowBranch,
  type FolderRow,
  type NewLevel,
} from "@/lib/new-sheet";
import type { ProjectSession } from "@/types";

/** The footer hints' keycap — the palette rows' kbd weight without the
 *  row-pinned `ml-auto`. */
const HINT_KBD_CLASS = "text-xs text-text-secondary bg-bg-card px-1.5 py-0.5 rounded border border-border";

/** The registry action whose chord labels each level's button. The group chord
 *  is the instant `create-session` binding until a dedicated one exists. */
const LEVEL_CHORD_ACTION: Record<NewLevel, string> = {
  tab: "create-window",
  group: "create-session",
  workspace: "",
};

export type NewSheetSubmit = {
  level: NewLevel;
  /** Trimmed folder as typed/picked; undefined when blank. */
  folder: string | undefined;
  /** Finalized name for group/workspace; undefined for tabs. */
  name: string | undefined;
  /** Present when the selected folder is an uncloned `hop` repo. */
  hopRepoToClone?: string;
};

type NewSheetProps = {
  initialLevel: NewLevel;
  /** Levels with a valid target here (the host page offers only `workspace`). */
  availableLevels: readonly NewLevel[];
  /** Workspace the tab/group will land in, for the preview ("" when none). */
  server: string;
  /** The group a new tab lands in ("" when none). */
  group: string;
  /** The workspace's groups: the "Open elsewhere" source and group-name dedupe. */
  sessions: ProjectSession[];
  /** Live workspace names, for workspace-name dedupe and the collision rule. */
  workspaceNames: string[];
  /** Live workspace names keyed by normalized repo path (for `N open` badges). */
  openWorkspacesByRepoPath?: ReadonlyMap<string, string[]>;
  /** The field's prefill. */
  contextFolder: string;
  contextBranch?: string;
  /** The Current row's meta (`contextMeta`); defaults to `active tab`. */
  contextMeta?: string;
  onSubmit: (submit: NewSheetSubmit) => void;
  onClose: () => void;
};

function FolderRowButton({
  row,
  id,
  selected,
  onPick,
}: {
  row: FolderRow;
  id: string;
  selected: boolean;
  onPick: (path: string) => void;
}) {
  return (
    <button
      type="button"
      id={id}
      role="option"
      aria-selected={selected}
      tabIndex={-1}
      onMouseDown={(e) => e.preventDefault()}
      onClick={() => onPick(row.path)}
      className={`${controlClass({ variant: "wide", bare: true })} w-full text-left flex items-center gap-2 px-2 py-1.5 transition-colors ${
        selected ? "bg-bg-card text-text-primary" : "text-text-secondary hover:bg-bg-card hover:text-text-primary"
      }`}
    >
      <span className="truncate">{row.path}</span>
      {row.branch && (
        <span className="shrink-0 rounded border border-border px-1 text-[10px] text-accent-green">{row.branch}</span>
      )}
      {row.group && (
        <span className="shrink-0 rounded border border-border bg-bg-inset px-1 text-[10px] text-text-secondary">
          {row.group}
        </span>
      )}
      {row.meta && (
        <span
          className={`ml-auto shrink-0 text-[10px] ${
            row.uncloned ? "text-amber-400" : "text-text-secondary"
          }`}
        >
          {row.meta}
        </span>
      )}
    </button>
  );
}

/**
 * The folder-first "New" sheet: one flow for a tab, a group, or a workspace.
 * The folder is the primary input; names derive from it and a live preview
 * states exactly what Create will do. Mounted only while open, so its state
 * resets on close. The caller (`NewSheetHost`) owns the create actions.
 */
export function NewSheet({
  initialLevel,
  availableLevels,
  server,
  group,
  sessions,
  workspaceNames,
  openWorkspacesByRepoPath,
  contextFolder,
  contextBranch,
  contextMeta,
  onSubmit,
  onClose,
}: NewSheetProps) {
  const toast = useOptionalToast();
  const [level, setLevel] = useState<NewLevel>(
    availableLevels.includes(initialLevel) ? initialLevel : (availableLevels[0] ?? "workspace"),
  );
  const [folder, setFolder] = useState(() => (contextFolder ? normalizeFolder(contextFolder) : ""));
  const [nameEditing, setNameEditing] = useState(false);
  const [typedName, setTypedName] = useState<string | null>(null);
  const [suggestIndex, setSuggestIndex] = useState(-1);
  const [justPicked, setJustPicked] = useState(false);
  const [worktrees, setWorktrees] = useState<WorktreesResponse>({ repo: "", worktrees: [] });
  const [hopData, setHopData] = useState<HopReposResponse>({ status: "missing", repos: [] });
  const [scanDir, setScanDir] = useState("~/code");
  const [scanning, setScanning] = useState(false);
  const [scanDismissed, setScanDismissed] = useState(false);
  const folderRef = useRef<HTMLInputElement>(null);
  const nameRef = useRef<HTMLInputElement>(null);
  const listId = useId();
  const { suggestions, loading, request, clear } = useDirectorySuggestions();
  const { bindings, host } = useKeybindings();

  useEffect(() => {
    folderRef.current?.focus();
    folderRef.current?.select();
  }, []);

  useEffect(() => {
    let cancelled = false;
    getHopRepos()
      .then((res) => {
        if (!cancelled) setHopData(res);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    if (!contextFolder) return;
    let cancelled = false;
    getWorktrees(contextFolder)
      .then((res) => {
        if (!cancelled) setWorktrees(res);
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [contextFolder]);

  // A highlight points into one suggestion list: reset it when the results
  // change, not on keystroke.
  useEffect(() => {
    setSuggestIndex(-1);
  }, [suggestions]);

  useEffect(() => {
    if (nameEditing) {
      nameRef.current?.focus();
      nameRef.current?.select();
    }
  }, [nameEditing]);

  const sections = useMemo(() => {
    const tabCounts = countTabsByFolder(sessions);
    const branchByFolder = new Map<string, string>();
    for (const s of sessions) {
      for (const w of s.windows) {
        const branch = windowBranch(w);
        if (w.worktreePath && branch) branchByFolder.set(normalizeFolder(w.worktreePath), branch);
      }
    }
    return buildFolderSections({
      contextFolder,
      contextBranch,
      contextMeta,
      repo: worktrees.repo,
      worktrees: worktrees.worktrees,
      openFolders: tabFolders(sessions),
      tabCounts,
      branchByFolder,
      hopRepos: hopData.status === "ready" ? hopData.repos : undefined,
      openWorkspacesByRepoPath,
    });
  }, [sessions, contextFolder, contextBranch, contextMeta, worktrees, hopData, openWorkspacesByRepoPath]);

  const listRows = useMemo(() => sections.flatMap((s) => s.rows), [sections]);
  const listMode = isListMatch(folder, sections);
  const selectedPath = normalizeFolder(folder);

  const matchedHopRepos = useMemo(
    () => (hopData.status === "ready" && !listMode ? matchHopRepos(folder, hopData.repos) : []),
    [hopData, listMode, folder],
  );
  const hopSearchRows = useMemo<FolderRow[]>(
    () =>
      matchedHopRepos.map((r) => {
        const path = normalizeFolder(r.path);
        const openList = openWorkspacesByRepoPath?.get(path) ?? [];
        return {
          path,
          group: r.group,
          uncloned: !r.cloned,
          meta: !r.cloned
            ? "not cloned"
            : openList.length > 0
              ? `${openList.length} open`
              : undefined,
        };
      }),
    [matchedHopRepos, openWorkspacesByRepoPath],
  );
  const combinedSearchPaths = useMemo(() => {
    const seen = new Set<string>();
    const paths: string[] = [];
    for (const row of hopSearchRows) {
      if (!seen.has(row.path)) {
        seen.add(row.path);
        paths.push(row.path);
      }
    }
    for (const dir of suggestions) {
      if (!seen.has(dir)) {
        seen.add(dir);
        paths.push(dir);
      }
    }
    return paths;
  }, [hopSearchRows, suggestions]);

  const hasName = level !== "tab";
  const existingNames = useMemo(
    () => (level === "workspace" ? workspaceNames : sessions.map((s) => s.name)),
    [level, workspaceNames, sessions],
  );
  const derivedName = hasName ? deriveSheetName(level === "group" ? "group" : "workspace", folder, existingNames) : "";
  const shownName = typedName ?? derivedName;
  const finalName = nameEditing ? finalizeSafeName(shownName.trim()) : derivedName;
  const nameTaken = nameEditing && finalName !== "" && existingNames.includes(finalName);
  const nameValid =
    !hasName || (finalName !== "" && !nameTaken && (level !== "workspace" || isValidServerName(finalName)));

  const preview = previewFor({ level, server, group, name: finalName || derivedName, folder });
  const noun = LEVEL_LABEL[level].toLowerCase();

  function chooseLevel(next: NewLevel) {
    if (next === level || !availableLevels.includes(next)) return;
    setLevel(next);
    setNameEditing(false);
    setTypedName(null);
  }

  function changeFolder(next: string) {
    setFolder(next);
    setJustPicked(false);
    if (isListMatch(next, sections)) clear();
    else request(next);
  }

  function pickRow(path: string) {
    setFolder(path);
    setJustPicked(true);
    clear();
    folderRef.current?.focus();
  }

  function submit() {
    if (!nameValid) return;
    const trimmedFolder = folder.trim() || undefined;
    const unclonedRepo =
      trimmedFolder && hopData.status === "ready"
        ? hopData.repos.find(
            (r) => !r.cloned && normalizeFolder(r.path) === normalizeFolder(trimmedFolder),
          )
        : undefined;
    const payload: NewSheetSubmit = {
      level,
      folder: trimmedFolder,
      name: hasName ? finalName : undefined,
    };
    if (unclonedRepo) payload.hopRepoToClone = unclonedRepo.name;
    onSubmit(payload);
  }

  function runScan() {
    if (scanning) return;
    const dir = scanDir.trim() || "~/code";
    setScanning(true);
    void scanHopRepos(dir)
      .then((res) => {
        setScanning(false);
        setHopData({ status: res.status, configPath: res.configPath, repos: res.repos });
        toast?.addToast(
          res.repos.length > 0
            ? `Registered ${res.repos.length} repos with hop`
            : "hop scan complete — no repositories found",
        );
      })
      .catch((err: unknown) => {
        setScanning(false);
        toast?.addToast(err instanceof Error ? err.message : "Failed to run hop scan", "error");
      });
  }

  function openNameOverride() {
    if (!hasName) return;
    setTypedName(null);
    setNameEditing(true);
  }

  function handleFolderKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Tab") {
      e.preventDefault();
      setLevel((cur) => cycleLevel(cur, e.shiftKey ? -1 : 1, availableLevels));
      setNameEditing(false);
      setTypedName(null);
      return;
    }
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      openNameOverride();
      return;
    }
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      const delta = e.key === "ArrowDown" ? 1 : -1;
      if (listMode) {
        if (listRows.length === 0) return;
        e.preventDefault();
        const at = listRows.findIndex((r) => r.path === selectedPath);
        const next = at < 0 ? (delta === 1 ? 0 : listRows.length - 1) : (at + delta + listRows.length) % listRows.length;
        setFolder(listRows[next].path);
      } else if (combinedSearchPaths.length > 0) {
        e.preventDefault();
        setSuggestIndex((i) =>
          i < 0
            ? delta === 1
              ? 0
              : combinedSearchPaths.length - 1
            : (i + delta + combinedSearchPaths.length) % combinedSearchPaths.length,
        );
      }
      return;
    }
    if (e.key === "Enter") {
      e.preventDefault();
      // A highlighted autocomplete row is navigation (fill the field); only an
      // un-highlighted Enter creates.
      if (!listMode && suggestIndex >= 0 && suggestIndex < combinedSearchPaths.length) {
        pickRow(combinedSearchPaths[suggestIndex]);
        return;
      }
      submit();
    }
  }

  function handleNameKeyDown(e: React.KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Enter") {
      e.preventDefault();
      submit();
    }
  }

  const nameChord = formatCombo({ code: "Enter", tier: "cmd" }, host.platform);
  const optionId = (i: number) => `${listId}-opt-${i}`;
  const listExpanded = listMode ? listRows.length > 0 : combinedSearchPaths.length > 0;
  const activeOptionIndex = listMode ? listRows.findIndex((r) => r.path === selectedPath) : suggestIndex;
  const activeOptionDomId = activeOptionIndex >= 0 ? optionId(activeOptionIndex) : undefined;

  // Focus stays in the field (aria-activedescendant), which never scrolls the
  // list: bring the active row into view as ↑/↓ moves it past max-h-52.
  useEffect(() => {
    if (activeOptionDomId) document.getElementById(activeOptionDomId)?.scrollIntoView({ block: "nearest" });
  }, [activeOptionDomId]);
  let flatIndex = 0;

  return (
    <Dialog title="New" size="sheet" onClose={onClose}>
      <div role="group" aria-label="What to create" className="mb-3 flex items-center gap-1">
        {NEW_LEVELS.map((l) => {
          const action = LEVEL_CHORD_ACTION[l];
          const chord = action ? chordHintFor(action, bindings, host.platform) : undefined;
          return (
            <Control
              key={l}
              variant="segment"
              pressed={level === l}
              disabled={!availableLevels.includes(l)}
              onClick={() => chooseLevel(l)}
              className="px-2 gap-1.5"
            >
              {LEVEL_LABEL[l]}
              {chord && (
                <kbd aria-hidden="true" className="text-[10px] text-text-secondary">
                  {chord}
                </kbd>
              )}
            </Control>
          );
        })}
      </div>

      <label className="mb-1 block text-[10px] uppercase tracking-wide text-text-secondary" htmlFor={`${listId}-folder`}>
        folder
      </label>
      <input
        id={`${listId}-folder`}
        ref={folderRef}
        type="text"
        role="combobox"
        aria-expanded={listExpanded}
        aria-controls={listId}
        aria-activedescendant={activeOptionDomId}
        aria-label="Folder"
        value={folder}
        onChange={(e) => changeFolder(e.target.value)}
        onKeyDown={handleFolderKeyDown}
        placeholder="~/code/..."
        className={`w-full bg-transparent text-text-primary p-2 border border-border rounded ${INPUT_FOCUS} ${INPUT_COARSE} placeholder:text-text-secondary`}
      />

      <div id={listId} role="listbox" aria-label="Folders" className="mt-1.5 max-h-52 overflow-y-auto">
        {listMode ? (
          sections.map((s) => (
            <div key={s.key} role="group" aria-label={s.title}>
              <p className="px-2 pt-1.5 pb-0.5 text-[10px] uppercase tracking-wide text-text-secondary">{s.title}</p>
              {s.rows.map((row) => {
                const i = flatIndex++;
                return (
                  <FolderRowButton
                    key={row.path}
                    row={row}
                    id={optionId(i)}
                    selected={row.path === selectedPath}
                    onPick={pickRow}
                  />
                );
              })}
            </div>
          ))
        ) : (
          <>
            {hopSearchRows.length > 0 && (
              <div role="group" aria-label="Repos (hop)">
                <p className="px-2 pt-1.5 pb-0.5 text-[10px] uppercase tracking-wide text-text-secondary">
                  Repos (hop)
                </p>
                {hopSearchRows.map((row) => {
                  const idx = combinedSearchPaths.indexOf(row.path);
                  return (
                    <FolderRowButton
                      key={`hop-${row.path}`}
                      row={row}
                      id={optionId(idx)}
                      selected={idx === suggestIndex}
                      onPick={pickRow}
                    />
                  );
                })}
              </div>
            )}
            <div role="group" aria-label="Folders">
              <p className="px-2 pt-1.5 pb-0.5 text-[10px] uppercase tracking-wide text-text-secondary">
                {loading ? "Searching…" : "Folders"}
              </p>
              {suggestions.map((dir) => {
                const idx = combinedSearchPaths.indexOf(dir);
                return (
                  <FolderRowButton
                    key={dir}
                    row={{ path: dir }}
                    id={optionId(idx)}
                    selected={idx === suggestIndex}
                    onPick={pickRow}
                  />
                );
              })}
              {!loading && combinedSearchPaths.length === 0 && (
                <p className="px-2 py-1.5 text-text-secondary">
                  {justPicked ? "Enter creates at this folder" : "No matching folders — Enter creates at the typed path"}
                </p>
              )}
            </div>
          </>
        )}
      </div>

      {hopData.status === "unconfigured" && !scanDismissed && (
        <div
          data-testid="new-sheet-hop-scan-banner"
          className="mt-2 rounded border border-dashed border-accent-green/60 bg-accent-green/10 p-2 text-xs"
        >
          <div className="mb-1.5 flex items-center justify-between gap-2">
            <span className="text-text-primary">No hop.yaml — scan ~/code to list all repos</span>
            <button
              type="button"
              aria-label="Dismiss hop scan prompt"
              onClick={() => setScanDismissed(true)}
              className="text-text-secondary hover:text-text-primary"
            >
              ✕
            </button>
          </div>
          <div className="flex items-center gap-1.5">
            <input
              type="text"
              value={scanDir}
              onChange={(e) => setScanDir(e.target.value)}
              aria-label="Scan directory"
              className={`min-w-0 flex-1 rounded border border-border bg-bg-primary px-2 py-1 text-xs text-text-primary ${INPUT_FOCUS}`}
            />
            <button
              type="button"
              disabled={scanning}
              onClick={runScan}
              className="shrink-0 rounded border border-accent-green bg-accent-green px-2.5 py-1 text-xs font-semibold text-bg-primary hover:brightness-110 disabled:opacity-60"
            >
              {scanning ? "Scanning…" : "Scan with hop"}
            </button>
          </div>
        </div>
      )}

      <div role="status" className="mt-2.5 rounded border border-border bg-bg-inset px-2 py-1.5" aria-label="Preview">
        <p className="text-text-primary">{preview.text}</p>
        <ul aria-hidden="true" className="mt-1 font-mono text-[10px] leading-tight text-text-secondary">
          {preview.tree.map((node, depth) => (
            <li key={depth} style={{ paddingLeft: `${depth * 12}px` }} className={node.isNew ? "text-accent-green" : undefined}>
              {depth > 0 ? "└ " : ""}
              {node.isNew ? "+ " : ""}
              {node.label}
            </li>
          ))}
        </ul>
      </div>

      {nameEditing && (
        <div className="mt-2.5">
          <label className="mb-1 block text-[10px] uppercase tracking-wide text-text-secondary" htmlFor={`${listId}-name`}>
            {noun} name
          </label>
          <input
            id={`${listId}-name`}
            ref={nameRef}
            type="text"
            value={shownName}
            onChange={(e) =>
              setTypedName(level === "workspace" ? toSafeServerName(e.target.value) : toSafeSessionName(e.target.value))
            }
            onKeyDown={handleNameKeyDown}
            aria-label={`${LEVEL_LABEL[level]} name`}
            aria-invalid={nameTaken}
            className={`w-full bg-transparent text-text-primary p-2 border rounded ${nameTaken ? "outline-none focus:border-red-500 border-red-500" : `border-border ${INPUT_FOCUS}`} ${INPUT_COARSE}`}
          />
        </div>
      )}
      {nameTaken && (
        <p className="mt-1.5 text-xs text-signal-red">
          A {noun} named {finalName} already exists
        </p>
      )}

      <div className="mt-3 flex flex-col gap-2 sm:flex-row sm:items-center sm:gap-3">
        <div className="hidden flex-1 flex-wrap gap-x-2.5 gap-y-1 text-[10px] text-text-secondary sm:flex" aria-hidden="true">
          <span>
            <kbd className={HINT_KBD_CLASS}>⇥</kbd> level
          </span>
          <span>
            <kbd className={HINT_KBD_CLASS}>↑↓</kbd> folder
          </span>
        </div>
        {hasName && !nameEditing && (
          <button
            type="button"
            onClick={openNameOverride}
            className={`flex items-center justify-center gap-1.5 sm:px-3 ${controlClass({ variant: "wide" })}`}
          >
            Name it…
            <kbd aria-hidden="true" className={`hidden sm:inline ${HINT_KBD_CLASS}`}>
              {nameChord}
            </kbd>
          </button>
        )}
        <button
          type="button"
          onClick={submit}
          disabled={!nameValid}
          className={`w-full sm:w-auto sm:px-4 ${controlClass({ variant: "wide", disabled: !nameValid })}`}
        >
          Create {noun} ↵
        </button>
      </div>
    </Dialog>
  );
}
