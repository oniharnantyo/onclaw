/**
 * The desktop workspace switcher (add-server-switcher tasks 1.2/1.3,
 * design D7): a compact picker at the top of the shell's nav rail listing
 * the Local workspace first — the backend synthesizes it and refuses to
 * remove it, so no remove affordance is rendered for it (spec: "Local
 * entry cannot be removed") — followed by the stored remote gateways.
 *
 * Browsers render nothing: the registry is a desktop-shell feature (a
 * remote workspace's bundle can only ever reach its own origin's bindings,
 * design D7.1, so a picker on a remote page could not list anyway).
 *
 * Activation is pure navigation (design D7.4): every row — Local included —
 * calls client.servers.open; the webview navigates, the page reloads, and
 * the store re-initializes on the destination workspace. The panel is a
 * minimal fixed-position surface (the kit has no Popover), so the rail's
 * overflow-hidden width-transition clip can never cut it off.
 */
import { Monitor, Plus, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import type { MouseEvent as ReactMouseEvent, ReactElement } from "react";

import type { GatewayEntry } from "../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import { cn } from "../../lib/cn";
import { usePlatformStore } from "../../stores/platform";
import { Toggle } from "../../components/ui/Toggle";
import { ConnectForm } from "./ConnectForm";
import { LOCAL_ID, useServersStore } from "./store";

/**
 * The rail rows' active grammar (App.tsx RAIL_ROW_ACTIVE — accent tint +
 * weight, both themes via tokens; not exported, so mirrored verbatim).
 */
const RAIL_ROW_ACTIVE =
  "bg-[color-mix(in_oklab,var(--accent)_16%,transparent)] font-semibold text-accenttext";

const ROW_IDLE =
  "text-fg2 hover:bg-[color-mix(in_oklab,var(--fg)_6%,transparent)] hover:text-fg";

/** The row's host subtitle: "This machine" for Local, the URL's host for a
 * gateway (the raw URL as a fallback when it does not parse). */
function hostFor(entry: GatewayEntry): string {
  if (entry.url === "") {
    return "This machine";
  }

  try {
    return new URL(entry.url).host;
  } catch {
    return entry.url;
  }
}

export function ServerPicker(): ReactElement | null {
  const isDesktopApp = usePlatformStore(
    (s: ReturnType<typeof usePlatformStore.getState>) => s.isDesktopApp
  );

  const entries = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.entries
  );

  const activeId = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.activeId
  );

  const formOpen = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.formOpen
  );

  const formUrl = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.formUrl
  );

  const formName = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.formName
  );

  const openGateway = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.openGateway
  );

  const removeGateway = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.removeGateway
  );

  const setClientActions = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.setClientActions
  );

  const rowError = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.rowError
  );

  const connect = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.connect
  );

  const init = useServersStore(
    (s: ReturnType<typeof useServersStore.getState>) => s.init
  );

  const [open, setOpen] = useState(false);
  const [panelTop, setPanelTop] = useState(0);
  const [panelLeft, setPanelLeft] = useState(0);
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const panelRef = useRef<HTMLDivElement | null>(null);

  // Boot once per mount (init self-gates on desktop): list, pending
  // deep-link prefill, and the servers:connect subscription.
  useEffect((): void => {
    void init();
  }, [init]);

  // A connect request (deep-link prefill or the native menu's Add
  // Gateway… item) opens the panel too — the form lives inside it, so a
  // closed panel would otherwise swallow the request.
  useEffect((): void => {
    if (formOpen) {
      setOpen(true);
    }
  }, [formOpen]);

  // Click-outside and Escape close the panel (minimal Popover stand-in).
  useEffect((): (() => void) | undefined => {
    if (!open) {
      return undefined;
    }

    const onPointerDown = (event: MouseEvent): void => {
      // SAFETY: contains() accepts any Node; a non-Node target is
      // impossible for a document-level mousedown.
      const target = event.target as Node | null;

      if (
        target !== null &&
        (panelRef.current?.contains(target) ||
          triggerRef.current?.contains(target))
      ) {
        return;
      }

      setOpen(false);
    };

    const onKeyDown = (event: KeyboardEvent): void => {
      if (event.key === "Escape") {
        setOpen(false);
      }
    };

    document.addEventListener("mousedown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);

    return (): void => {
      document.removeEventListener("mousedown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  if (!isDesktopApp) {
    return null;
  }

  const currentName =
    entries.find((entry: GatewayEntry): boolean => entry.id === activeId)
      ?.name ?? "Local";

  const toggle = (): void => {
    if (!open && triggerRef.current !== null) {
      const rect = triggerRef.current.getBoundingClientRect();

      setPanelTop(rect.bottom + 6);
      setPanelLeft(rect.left);
    }

    setOpen(!open);
  };

  return (
    <div className="px-2 pb-1">
      <button
        ref={triggerRef}
        type="button"
        data-testid="server-picker"
        aria-label="Switch workspace"
        aria-expanded={open}
        title={currentName}
        onClick={toggle}
        className={cn(
          // Icon-only — the rail's permanent grammar (compact-nav-rail
          // design D1); the workspace's name rides the title tooltip.
          "flex h-8 w-full items-center justify-center gap-1.5 rounded-[12px] transition-colors",
          ROW_IDLE
        )}
      >
        <Monitor aria-hidden="true" className="size-4 shrink-0" />
      </button>

      {open && (
        <div
          ref={panelRef}
          data-testid="server-picker-panel"
          style={{
            top: panelTop,
            left: panelLeft,
            // At least the trigger's width; wide enough for a row name and
            // its host subtitle even in the narrow icon rail.
            width: Math.max(
              triggerRef.current?.getBoundingClientRect().width ?? 0,
              220
            ),
          }}
          className="fixed z-30 flex max-h-80 flex-col overflow-auto rounded-lg border border-line bg-surface p-1.5 text-fg shadow-sm"
        >
          {entries.map((entry: GatewayEntry): ReactElement => {
            const active = entry.id === activeId;
            const local = entry.id === LOCAL_ID;

            return (
              // Row shell: activate button + (non-Local only) the
              // client-actions switch and the remove affordance as SIBLINGS
              // — a button may not nest a button.
              <div key={entry.id} className="group flex items-center">
                <button
                  type="button"
                  data-testid={
                    local
                      ? "server-picker-entry-local"
                      : `server-picker-entry-${entry.id}`
                  }
                  aria-current={active ? "true" : undefined}
                  onClick={() => {
                    setOpen(false);
                    void openGateway(entry.id);
                  }}
                  className={cn(
                    "flex min-w-0 flex-1 items-center gap-2 rounded-md px-2.5 py-1.5 text-left transition-colors",
                    active ? RAIL_ROW_ACTIVE : ROW_IDLE
                  )}
                >
                  <span className="flex min-w-0 flex-1 flex-col">
                    <span className="truncate text-[13px] leading-tight">
                      {entry.name}
                    </span>
                    <span className="truncate text-[11px] leading-tight text-muted">
                      {hostFor(entry)}
                    </span>
                  </span>
                </button>
                {!local && (
                  // The per-gateway client-actions master switch
                  // (add-client-takeover task 3.3): default off, absent
                  // reads off. Local has none — it is never a bridge caller.
                  <Toggle
                    on={entry.clientActions ?? false}
                    onChange={(next: boolean): void => {
                      void setClientActions(entry.id, next);
                    }}
                    label={`Client actions for ${entry.name}`}
                    testId={`server-entry-client-actions-${entry.id}`}
                  />
                )}
                {!local && (
                  <button
                    type="button"
                    aria-label={`Remove ${entry.name}`}
                    title="Remove"
                    data-testid={`server-entry-remove-${entry.id}`}
                    // Hover-reveal (keyboard focus reveals too); removal is
                    // local-only (design D5) — the remote gateway keeps
                    // running for its other devices.
                    className="mr-1 flex size-6 shrink-0 items-center justify-center rounded-md text-muted opacity-0 transition-opacity hover:text-fg focus-visible:opacity-100 group-hover:opacity-100"
                    onClick={(
                      event: ReactMouseEvent<HTMLButtonElement>
                    ): void => {
                      event.stopPropagation();
                      void removeGateway(entry.id);
                    }}
                  >
                    <X aria-hidden="true" className="size-3.5" />
                  </button>
                )}
              </div>
            );
          })}

          {rowError !== null ? (
            <p
              role="alert"
              data-testid="server-row-error"
              className="text-dangertext px-2.5 pt-1 text-xs"
            >
              {rowError}
            </p>
          ) : null}

          {formOpen ? (
            <ConnectForm
              key={`${formUrl}\n${formName}`}
              onSaved={(): void => setOpen(false)}
            />
          ) : (
            <button
              type="button"
              data-testid="server-picker-add"
              onClick={() => connect("", "")}
              className={cn(
                "mt-1 flex h-8 items-center gap-1.5 rounded-md px-2.5 text-[13px] transition-colors",
                ROW_IDLE
              )}
            >
              <Plus aria-hidden="true" className="size-3.5 shrink-0" />
              Add gateway…
            </button>
          )}
        </div>
      )}
    </div>
  );
}
