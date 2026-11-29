/**
 * FilesComputerSection (refine-right-bar-agent-home tasks 5.1–5.3, design
 * D2 — move, not rewrite): the retired buddy panel's Computer section moved
 * into the agent home's section stack — the workspace browser, live computer
 * peek, and take-control door with every seam unchanged.
 *
 * Workspace browser: in-place directory navigation over the agent's
 * workspace through the client seam's listWorkspace wrapper (transport D1
 * keeps UI off the generated binding modules) — the same jailed read the
 * workspace-dir tab drives, with its Up-navigation grammar. A file entry
 * previews through the EXISTING preview-source component (design D2): the
 * panel registry's registered "workspace-file" view — the same
 * WorkspaceFilePreview the workspace-dir tab opens — looked up with
 * lookupPanelView (registration happens at panelRenderers' module init,
 * which the chat graph always loads before any tab renders), so its own
 * component picks the text vs PDF reader exactly as the panel's previews
 * do. Importing the renderer module directly from here would drag the tool
 * card graph (and its import-time takeover subscription) into every
 * importer of this section — the home shell's among them — so the lookup
 * rides the registry instead; a graph without the registration degrades to
 * the quiet unavailable line (the registry's own not-registered trust
 * model, never a crash).
 *
 * Live peek: the agent's latest session (the chat store lists every
 * agent's sessions, latest activity first) polled through its transcript
 * for the latest computer-use observation — the SAME source-discovery the
 * trajectory card's backdrop uses (the result marker's file NAME only; the
 * bound computerScreenshot read is name-addressed) — and the named capture
 * fetched through client.chat.computerScreenshot into a blob URL. The poll
 * re-reads the transcript each tick: a new observation's marker names a
 * NEW capture, an unchanged name skips the byte read. The poll stops the
 * moment the home is not the active surface (a tab — any kind — is active;
 * design D2's adapted gate, below). No session for the agent, or none with
 * computer observations, renders the quiet empty state.
 *
 * Take control (design D3 — a door, not a reimplementation): the finding
 * is that the shipped takeover flow has NO proactive entry.
 * BeginBrowserTakeover keys on a PENDING approval's sessionID +
 * interruptID, and TakeoverCard renders only because the transcript
 * mapping parks a request_takeover input part (attention takeover) — there
 * is no other surface to raise. So the affordance renders ONLY while the
 * peek's transcript scan finds a live pending takeover (an input_required
 * event with attention_kind "takeover" and no input_resolved receipt for
 * its interrupt id), and activating it deep-links through the nav store's
 * openChat — the same cross-menu deep-link it has always been — raising
 * the agent's session, where the shipped card renders with its own
 * Approve. No new backend call, no new control channel.
 *
 * Error isolation (design D4): the browser and the peek fetch
 * independently — a failed listing renders the section's error line and
 * never blanks the peek (or the sibling sections the home stacks).
 */
import { createElement, useEffect, useMemo, useRef, useState } from "react";
import type { ComponentType, ReactElement } from "react";
import { File as FileIcon, Folder, HandIcon } from "lucide-react";

import { Kind } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import type { Event as SessionEvent } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/sessions/models";
import type { WorkspaceEntry } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import type { Session } from "../../../../../bindings/github.com/oniharnantyo/buddies/internal/store/models";

import { lookupPanelView } from "../../../panel/registry";
import { usePanelStore, type PanelStoreState } from "../../../panel/store";
import type { PanelTab } from "../../../panel/types";
import { client, type BrowserScreenshotContent } from "../../../../lib/client";
import { useNavStore } from "../../../../stores/nav";
import { useChatStore } from "../../store";
import type { ChatStore, WorkspaceFileTabData } from "../../types";

/** How often the live peek re-reads the transcript (design risk: poll only
 * while the section's surface is active). Modest — the trajectory tab's
 * 500ms poll streams appended text, while a screenshot cadence only needs
 * to notice a new capture, and each tick is one transcript read. */
const COMPUTER_PEEK_POLL_MS = 2000;

/** The MCP namespace prefix the Computer Use server surfaces its tools
 * under (ComputerTool exports the same constant; importing the tool module
 * from here would drag its graph into this section, so the literal is
 * mirrored instead). */
const COMPUTER_USE_PREFIX = "mcp__computer-use__";

/** The exact name shape the observation lane writes (ComputerTool's
 * SCREENSHOT_NAME grammar — the bound read is name-addressed). */
const SCREENSHOT_NAME = /^\d+\.png$/;

/** The marker text the observation lane emits
 * (`[screenshot: sessions/<sid>/computer/<name>.png]`). */
const MARKER_TEXT = /\[screenshot:\s*([^\]]+)\]/;

/** Base name of a workspace path; the workspace root names as "/". */
function baseName(relPath: string): string {
  const parts = relPath.split("/").filter(Boolean);

  return parts.length > 0 ? (parts[parts.length - 1] ?? "") : "";
}

/** Joins a listing directory path with one child name (the workspace-dir
 * preview's join grammar). */
function joinRel(dir: string, name: string): string {
  return dir === "" ? name : `${dir.replace(/\/+$/, "")}/${name}`;
}

/** The parent of a workspace directory path; the root has none. */
function parentRel(dir: string): string {
  return dir.split("/").filter(Boolean).slice(0, -1).join("/");
}

/** The latest computer-use screenshot NAME in one transcript (the peek's
 * source discovery): the last tool event of a computer-use call whose
 * result carries the observation marker, name-only — mirroring the
 * trajectory card's observationOf (marker inner path first, a bare path
 * through, a name outside the `\d+.png` shape dropped). Null when the
 * transcript carries no computer capture. */
function latestComputerScreenshotName(
  events: readonly SessionEvent[]
): string | null {
  for (let i = events.length - 1; i >= 0; i -= 1) {
    const event = events[i];

    if (event.kind !== Kind.KindToolActivity) continue;

    const tool = event.tool;

    if (tool === undefined || tool === null) continue;

    if (!tool.name.startsWith(COMPUTER_USE_PREFIX)) continue;

    const result = tool.result ?? "";
    const path = MARKER_TEXT.exec(result)?.[1] ?? result;
    const name = path.split("/").pop() ?? "";

    if (SCREENSHOT_NAME.test(name)) return name;
  }

  return null;
}

/** A live pending browser takeover found in one transcript: the interrupt
 * id the shipped flow keys its card on. */
interface PendingTakeover {
  interruptID: string;
}

/** The still-pending takeover request in one transcript, if any: the last
 * input_required event with attention_kind "takeover" that no
 * input_resolved receipt has answered (design D3 finding — the ONLY entry
 * the shipped flow offers is such a parked request). */
function pendingTakeoverOf(
  events: readonly SessionEvent[]
): PendingTakeover | null {
  let pending: PendingTakeover | null = null;
  const resolved = new Set<string>();

  for (const event of events) {
    const input = event.input;

    if (input === undefined || input === null) continue;

    if (event.kind === Kind.KindInputResolved) {
      resolved.add(input.interrupt_id);
    } else if (
      event.kind === Kind.KindInputRequired &&
      input.attention_kind === "takeover"
    ) {
      pending = { interruptID: input.interrupt_id };
    }
  }

  return pending !== null && !resolved.has(pending.interruptID)
    ? pending
    : null;
}

/** The workspace browser: in-place directory navigation over the agent's
 * jailed workspace, and the file preview riding the panel registry's
 * registered workspace-file view (design D2). */
function WorkspaceBrowser({ agentID }: { agentID: string }): ReactElement {
  // Navigating is pure local view state (the workspace-dir tab's grammar):
  // "" lists the workspace root.
  const [path, setPath] = useState("");

  // The selected file's workspace-relative path; non-null swaps the listing
  // for the preview (Back returns to the listing).
  const [selectedFile, setSelectedFile] = useState<string | null>(null);

  // A re-scoped home (another agent's row) restarts the browser at the root
  // while it renders — the adjustment lands before any paint: a carried
  // path would read the new agent's same-named directory, and a carried
  // preview would render another agent's file.
  const [scope, setScope] = useState(agentID);

  if (scope !== agentID) {
    setScope(agentID);
    setPath("");
    setSelectedFile(null);
  }

  // The latest listing read, keyed to the agent + path it was fetched for:
  // while the read for the CURRENT key is in flight the key mismatch
  // renders the loading line — a stale directory never lingers (design D4
  // keeps the failure isolated: a failed read lands its error beside a
  // null listing).
  const [listing, setListing] = useState<{
    agentID: string;
    path: string;
    entries: WorkspaceEntry[] | null;
    error: string | null;
  } | null>(null);

  const read =
    listing !== null && listing.agentID === agentID && listing.path === path
      ? listing
      : null;

  const loading = read === null;
  const entries = read?.entries ?? null;
  const error = read?.error ?? null;

  // The directory read for the current agent + path: the keyed listing
  // state derives loading while this read is in flight, so the effect only
  // commits the landed result. The async body means even a synchronous
  // failure (the seam unavailable) lands in the same catch — the section
  // degrades to its error line, never a blank panel (design D4).
  useEffect((): (() => void) => {
    let alive = true;

    void (async (): Promise<void> => {
      try {
        const list = await client.chat.listWorkspace(agentID, path);

        if (!alive) return;

        // The binding may resolve null (an empty read); an empty listing is
        // the directory's own empty state.
        setListing({
          agentID,
          path,
          entries: Array.isArray(list) ? list : [],
          error: null,
        });
      } catch (err: unknown) {
        if (!alive) return;

        setListing({
          agentID,
          path,
          entries: null,
          error:
            err instanceof Error
              ? err.message
              : "Failed to list the workspace directory",
        });
      }
    })();

    return (): void => {
      alive = false;
    };
  }, [agentID, path]);

  // The file preview IS the panel's registered workspace-file view (design
  // D2): looked up from the registry — populated at panelRenderers' module
  // init in every graph that renders panel tabs — rather than imported or
  // re-rendered. Null (no registration) degrades to the unavailable line.
  const fileView = useMemo(
    (): ComponentType<{ tab: PanelTab }> | null =>
      lookupPanelView("workspace-file")?.component ?? null,
    []
  );

  // The synthetic tab the registered renderer reads: the workspace-file
  // factory's exact payload shape, memoised so the renderer's per-tab
  // fetch effect sees a stable object while the selection stands.
  const fileTab = useMemo((): PanelTab | null => {
    if (selectedFile === null) return null;

    return {
      id: `buddy-computer-file:${selectedFile}`,
      kind: "workspace-file",
      identity: `workspace-file:${agentID}:${selectedFile}`,
      title: baseName(selectedFile),
      data: {
        agentID,
        relPath: selectedFile,
        name: baseName(selectedFile),
      } satisfies WorkspaceFileTabData,
      scope: "session",
    };
  }, [agentID, selectedFile]);

  if (selectedFile !== null) {
    return (
      <div className="mt-2" data-testid="buddy-computer-preview">
        <div className="flex items-center justify-between gap-2">
          <p
            className="min-w-0 truncate font-mono text-[11px] text-muted"
            data-testid="buddy-computer-preview-path"
          >
            {selectedFile}
          </p>
          <button
            type="button"
            className="shrink-0 cursor-pointer rounded-md border border-line px-1.5 py-0.5 text-[11px] text-muted hover:text-fg"
            data-testid="buddy-computer-preview-back"
            onClick={(): void => setSelectedFile(null)}
          >
            Back
          </button>
        </div>
        <div className="mt-2">
          {fileView !== null && fileTab !== null ? (
            // SAFETY: the lookup returns the registered workspace-file
            // renderer, whose component contract takes exactly this tab.
            // It mounts as its own component (own hook context) — never a
            // plain call, the renderer reads hooks.
            createElement(fileView, { tab: fileTab })
          ) : (
            <p
              className="text-sm text-muted"
              data-testid="buddy-computer-preview-unavailable"
            >
              File preview is not available here.
            </p>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="mt-2" data-testid="buddy-computer-browser">
      <div className="flex items-center justify-between gap-2">
        <p
          className="min-w-0 truncate font-mono text-[11px] text-muted"
          data-testid="buddy-computer-path"
        >
          {path === "" ? "/" : path}
        </p>
        {path !== "" ? (
          <button
            type="button"
            className="shrink-0 cursor-pointer rounded-md border border-line px-1.5 py-0.5 text-[11px] text-muted hover:text-fg"
            data-testid="buddy-computer-up"
            onClick={(): void => setPath(parentRel(path))}
          >
            Up
          </button>
        ) : null}
      </div>
      {loading ? (
        <p
          className="mt-2 text-sm text-muted"
          data-testid="buddy-computer-loading"
        >
          Loading…
        </p>
      ) : error !== null ? (
        <p
          className="mt-2 text-sm text-dangertext"
          data-testid="buddy-computer-error"
        >
          {error}
        </p>
      ) : entries === null || entries.length === 0 ? (
        <p
          className="mt-2 text-sm text-muted"
          data-testid="buddy-computer-empty"
        >
          Empty directory
        </p>
      ) : (
        <ul className="mt-2 space-y-0.5" data-testid="buddy-computer-listing">
          {entries.map((entry: WorkspaceEntry) => (
            <li key={entry.name}>
              <button
                type="button"
                className="flex w-full cursor-pointer items-center gap-1.5 rounded-md px-1.5 py-1 text-left text-xs text-fg2 hover:bg-[color-mix(in_oklab,var(--fg)_5%,transparent)]"
                data-testid={`buddy-computer-entry-${entry.name}`}
                onClick={(): void => {
                  const child = joinRel(path, entry.name);

                  if (entry.dir) setPath(child);
                  else setSelectedFile(child);
                }}
              >
                {entry.dir ? (
                  <Folder aria-hidden="true" className="size-3.5 shrink-0" />
                ) : (
                  <FileIcon aria-hidden="true" className="size-3.5 shrink-0" />
                )}
                <span className="truncate">{entry.name}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

/** The peek's fetch/render state. */
type PeekState = "loading" | "live" | "empty" | "error";

/** The live computer peek: the agent's latest session polled for its
 * latest computer-use capture, rendered as a blob image, with the
 * take-control door when (and only when) the shipped flow has a live
 * pending takeover to hand off to (design D3 finding). */
function ComputerPeek({ agentID }: { agentID: string }): ReactElement {
  // The agent's latest session: the chat store's sessions list is every
  // agent's sessions, latest activity first, so the first match is the
  // agent's current thread — the window into its computer work. Null (no
  // session yet, or the roster not loaded) renders the quiet empty state
  // and fetches nothing.
  const session = useChatStore((s: ChatStore) => {
    return (
      s.sessions.find(
        (candidate: Session): boolean => candidate.AgentID === agentID
      ) ?? null
    );
  });

  // The active-surface gate (design risk "Live peek polls while the tab is
  // hidden"), adapted for the home (design D2): the home IS the active
  // surface when no tab is active — `activeID === null`, the same store
  // derivation RightBar's home read — so the buddy-kind check the buddy
  // panel's gate carried is dropped entirely; any active tab (a doc
  // preview, a workspace tab) deactivates the home and stops the poll.
  const activeTab = usePanelStore((s: PanelStoreState) => {
    return (
      s.tabs.find((tab: PanelTab): boolean => tab.id === s.activeID) ?? null
    );
  });

  const isActiveSurface = activeTab === null;

  const openChat = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.openChat
  );

  const [state, setState] = useState<PeekState>("loading");
  const [url, setUrl] = useState<string | null>(null);
  const [dims, setDims] = useState<{ width?: number; height?: number }>({});
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState<PendingTakeover | null>(null);

  // The current capture's object URL: revoked on replacement and unmount
  // (the trajectory backdrop's hygiene).
  const urlRef = useRef<string | null>(null);

  // The gate as the in-flight tick reads it: a deactivation between ticks
  // must stop the loop from scheduling another read. The commit happens in
  // an effect — render never writes a ref.
  const activeRef = useRef(isActiveSurface);

  useEffect((): void => {
    activeRef.current = isActiveSurface;
  }, [isActiveSurface]);

  const sessionID = session?.ID ?? null;

  useEffect((): (() => void) => {
    if (!isActiveSurface || sessionID === null) {
      return (): void => undefined;
    }

    let alive = true;
    let timer: number | null = null;
    // The capture name the current blob was fetched for: a changed name
    // fetches new bytes; an unchanged name skips the read (a capture file
    // never rewrites under its name).
    let fetchedName: string | null = null;

    const fetchScreenshot = async (name: string): Promise<void> => {
      // SAFETY: sessionID is non-null on every path reaching this call.
      const content: BrowserScreenshotContent =
        await client.chat.computerScreenshot(sessionID, name);

      if (!alive) return;

      const binary = window.atob(content.data);
      const bytes = new Uint8Array(binary.length);

      for (let i = 0; i < binary.length; i += 1) {
        bytes[i] = binary.charCodeAt(i);
      }

      const next = URL.createObjectURL(
        new Blob([bytes], { type: "image/png" })
      );

      const previous = urlRef.current;

      urlRef.current = next;
      setUrl(next);
      setDims({ width: content.width, height: content.height });

      if (previous !== null) URL.revokeObjectURL(previous);
    };

    const tick = async (): Promise<void> => {
      try {
        // SAFETY: sessionID is non-null on every path reaching this call.
        const events = await client.chat.transcript(sessionID);

        if (!alive) return;

        setPending(pendingTakeoverOf(events));

        const name = latestComputerScreenshotName(events);

        if (name === null) {
          setState("empty");
          setError(null);
        } else if (name !== fetchedName) {
          await fetchScreenshot(name);
          fetchedName = name;
          setState("live");
          setError(null);
        }
        // name === fetchedName: the capture is current; keep rendering it.
      } catch (err: unknown) {
        if (!alive) return;

        // A failed read retries on the next tick, never wedges the peek.
        fetchedName = null;
        setState("error");
        setError(
          err instanceof Error
            ? err.message
            : "Failed to load the computer peek"
        );
      } finally {
        if (alive && activeRef.current) {
          timer = window.setTimeout((): void => {
            void tick();
          }, COMPUTER_PEEK_POLL_MS);
        }
      }
    };

    void tick();

    return (): void => {
      alive = false;

      if (timer !== null) window.clearTimeout(timer);
    };
  }, [isActiveSurface, sessionID]);

  // Unmount hygiene: the last capture's object URL dies with the section.
  useEffect((): (() => void) => {
    return (): void => {
      if (urlRef.current !== null) URL.revokeObjectURL(urlRef.current);
    };
  }, []);

  return (
    <div className="mt-3" data-testid="buddy-computer-peek">
      {sessionID === null || state === "empty" ? (
        <p
          className="text-sm text-muted"
          data-testid="buddy-computer-peek-empty"
        >
          No computer activity yet.
        </p>
      ) : state === "loading" ? (
        <p
          className="text-sm text-muted"
          data-testid="buddy-computer-peek-loading"
        >
          Loading…
        </p>
      ) : state === "error" ? (
        <p
          className="text-sm text-dangertext"
          data-testid="buddy-computer-peek-error"
        >
          {error}
        </p>
      ) : (
        <div className="overflow-hidden rounded-md border border-line">
          {url !== null && (
            <img
              src={url}
              alt="The agent's current computer screen"
              width={dims.width}
              height={dims.height}
              className="block h-auto w-full"
              data-testid="buddy-computer-peek-image"
            />
          )}
        </div>
      )}
      {state === "live" && sessionID !== null ? (
        <p
          className="mt-1 flex items-center gap-1.5 text-[11px] text-muted"
          data-testid="buddy-computer-peek-live"
        >
          <span
            aria-hidden="true"
            className="size-1.5 shrink-0 animate-pulse rounded-full bg-success motion-reduce:animate-none"
          />
          Live — refreshing while you watch
        </p>
      ) : null}
      {pending !== null && sessionID !== null ? (
        <div
          className="mt-2 flex items-center gap-2"
          data-testid="buddy-computer-takeover"
        >
          {/* The door (design D3): raise the agent's session — the surface
              the shipped takeover card renders on — through the nav store's
              openChat. The card's own Approve keys BeginBrowserTakeover on
              the parked request's interrupt id; this section never calls
              it. */}
          <button
            type="button"
            className="flex cursor-pointer items-center gap-1.5 rounded-md border border-line px-3 py-1.5 text-[12px] font-medium text-fg2 transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg"
            data-testid="buddy-computer-take-control"
            aria-label="Take control of the agent's browser"
            onClick={(): void => openChat(agentID, sessionID)}
          >
            <HandIcon aria-hidden="true" className="size-3.5" />
            Take control
          </button>
          <span className="text-[11px] text-muted">Takeover requested</span>
        </div>
      ) : null}
    </div>
  );
}

/** The agent home's Files/Computer section (refine-right-bar-agent-home
 * tasks 5.1–5.3, design D2): the workspace browser and the live peek
 * stacked under one header, each part fetching and failing on its own
 * (design D4). The `buddy-computer-*` testids ride along verbatim — they
 * are the pinned contract this move preserves. */
export function FilesComputerSection({
  agentID,
}: {
  agentID: string;
}): ReactElement {
  return (
    <section data-agent={agentID} data-testid="buddy-computer">
      <h3 className="text-[13px] font-semibold text-fg">Files/Computer</h3>
      <WorkspaceBrowser agentID={agentID} />
      <ComputerPeek agentID={agentID} />
    </section>
  );
}
