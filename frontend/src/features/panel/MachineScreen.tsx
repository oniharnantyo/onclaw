/**
 * Machine-screen panel (add-machine-sandbox tasks 3.3): renders one agent's
 * machine display through the gateway's AUTHENTICATED proxy — never the
 * display's raw port (design D3's hard rule). The route is pinned:
 * `/v1/machines/<agentID>/display/websockify`, forwarded behind BearerGate.
 *
 * Transport (spike.md §1.2 verdict): the display server speaks raw RFB 3.8
 * passthrough over WebSocket at `/websockify` with negotiated subprotocol
 * `binary`, so noVNC (@novnc/novnc) works AS-IS — no shim. The panel attaches
 * RFB to the gateway route, same-origin, with the device session token riding
 * `?token=` when one is held: browsers cannot set headers on a WebSocket
 * handshake, BearerGate's documented query fallback serves exactly this
 * (internal/cli/server_gate.go), and it is the same attachment deviceSession's
 * /wails/* WS wrapper makes. The desktop webview holds no token and sends
 * none (the /v1/files/* fetch discipline in lib/files.ts). The subprotocol is
 * requested explicitly to match the display server's negotiation.
 *
 * Modes (spec "Machine display panel"): the panel opens VIEW-ONLY by default
 * — RFB attaches with viewOnly, so this client dispatches no input events at
 * all — and a mode indicator names the active mode. Interactive input is
 * gated through the approval flow the takeover feature renders: the
 * approval-card gate, the shared pending → approved/denied receipt
 * presentation the takeover card and the shell's ApprovalGate mount
 * (components/assistant-ui/elements/approval-card.tsx — the takeover card
 * shares its paper/ink/ghost grammar and receipt states). The takeover card's
 * session-interrupt plumbing (beginBrowserTakeover/resolveTakeover) is keyed
 * to a parked agent interrupt and lives in chat + gateway, neither of which a
 * panel may reach (features/panel D1: panel imports components/ and lib/
 * only); a machine display has no session interrupt, so the panel reuses the
 * same approval presentation and receipt grammar — the user's decision flips
 * the attach to non-viewOnly. A denial (or a re-request after one) leaves the
 * panel view-only with the honest receipt; control releases back to view-only
 * explicitly, and implicitly when the panel closes.
 *
 * Multiple viewers may watch simultaneously (spec: input remains exclusive to
 * the approved interactive session): RFB attaches `shared: true` so the
 * server never evicts other viewers for this connection, and only an approved
 * interactive attachment can dispatch input. Server-side input filtering for
 * non-interactive connections is the proxy's job (design D3); the client's
 * contribution is view-only-by-default, the gate, and nothing sent before
 * approval.
 *
 * Rendering: scaleViewport fits the machine's 1280x800 display into the panel
 * column; resizeSession stays off — the panel never resizes the guest's
 * screen. Disconnect/cleanup rides the panel-host mount contract (renderers
 * key by tab id, so an unmount is a close): the owning effect disconnects RFB
 * and drops every listener; noVNC removes its own screen DOM on disconnect,
 * so a mode re-attach into the same host starts clean.
 */
import { useEffect, useRef, useState } from "react";
import type { ReactElement } from "react";
import { MonitorIcon } from "lucide-react";
import RFB from "@novnc/novnc";

import { ApprovalCard } from "../../components/assistant-ui/elements/approval-card";
import { cn } from "../../lib/cn";
import { getSessionToken } from "../../lib/deviceSession";
import { registerPanelView } from "./registry";
import type { PanelTab, PanelTabInput } from "./types";

/** The registered panel kind (registry.ts): an agent's machine display. */
export const MACHINE_SCREEN_KIND = "machine-screen";

/** The subprotocol the display server negotiates (spike.md §1.2). */
export const DISPLAY_WS_PROTOCOL = "binary";

/** The pinned gateway proxy path (design D3) for one agent's display. */
export function machineDisplayPath(agentID: string): string {
  return `/v1/machines/${encodeURIComponent(agentID)}/display/websockify`;
}

/**
 * The absolute same-origin WebSocket URL for one agent's display stream:
 * the page's scheme/host rewritten to ws/wss, the pinned proxy path, and —
 * when a device session token is held (a paired browser page) — the token as
 * the `?token=` query parameter BearerGate accepts for WS handshakes. The
 * desktop webview holds no token and connects bare (files.ts's /v1/* auth
 * discipline).
 */
export function machineDisplayWSURL(agentID: string): string {
  const scheme = window.location.protocol === "https:" ? "wss:" : "ws:";
  const base = `${scheme}//${window.location.host}${machineDisplayPath(agentID)}`;
  const token = getSessionToken();

  return token === null ? base : `${base}?token=${encodeURIComponent(token)}`;
}

/** The narrow payload the factory builds and the renderer casts back. */
export interface MachineScreenTabData {
  agentID: string;
}

/**
 * Builds a machine-screen tab for one agent (the opener side's factory, the
 * same seam the chat feature's tab factories ride): the identity pins the
 * agent, so re-opening the screen raises the existing tab instead of
 * duplicating it.
 */
export function machineScreenTab(agentID: string): PanelTabInput {
  return {
    kind: MACHINE_SCREEN_KIND,
    identity: `${MACHINE_SCREEN_KIND}:${agentID}`,
    title: "Machine",
    data: { agentID } satisfies MachineScreenTabData,
  };
}

/** Narrows a tab's opaque data to the kind's payload type (design D2) — the
 * same trust model as the chat renderers' `tabData` (the boundary is the
 * registry; the renderer narrows its own data). */
function tabData<T>(tab: PanelTab): T {
  // SAFETY: a tab of this kind was opened through machineScreenTab, which
  // shapes `data` exactly as MachineScreenTabData declares.
  return tab.data as T;
}

type StreamStatus = "connecting" | "connected" | "disconnected";

type ScreenMode = "view-only" | "interactive";

/** The interactive-input gate: closed (no request in flight), the pending
 * approval request, or the denied receipt (honest feedback — the request
 * stays available in the header). */
type ApprovalGateState = "closed" | "request" | "denied";

/** The mode chip's shared shell (the panel's chip grammar — the workspace
 * preview's mode toggle). */
const MODE_CHIP = "rounded-md border px-1.5 py-0.5 text-[11px]";

const MODE_CHIP_VIEW_ONLY = "border-line text-muted";

const MODE_CHIP_INTERACTIVE =
  "border-transparent bg-[color-mix(in_oklab,var(--accent)_18%,transparent)] text-accenttext";

/** The header's ghost action buttons (the panel's own button grammar). */
const HEADER_BUTTON =
  "shrink-0 cursor-pointer rounded-md border border-line px-1.5 py-0.5 text-[11px] text-muted hover:text-fg";

/**
 * One attach generation of the machine display stream: RFB attached
 * view-only or interactive, the mode indicator, the approval gate, and the
 * stream status. Mounted with `key={generation}` — a mode flip or reconnect
 * REMOUNTS this component, so "connecting" is the fresh initial state and
 * the effect never resets state at its entrance. An unmount is the panel
 * close (or the generation's supersede): the cleanup disconnects RFB.
 */
function MachineStream({
  agentID,
  interactive,
  gate,
  onRequest,
  onApprove,
  onDeny,
  onRelease,
  onReconnect,
}: {
  agentID: string;
  interactive: boolean;
  gate: ApprovalGateState;
  onRequest: () => void;
  onApprove: () => void;
  onDeny: () => void;
  onRelease: () => void;
  onReconnect: () => void;
}): ReactElement {
  const [status, setStatus] = useState<StreamStatus>("connecting");
  const [streamError, setStreamError] = useState<string | null>(null);

  const screenRef = useRef<HTMLDivElement | null>(null);

  // The RFB lifecycle owner for this generation. Named handlers so the
  // cleanup removes what it attached (the leaked-listener rule).
  useEffect(() => {
    const host = screenRef.current;

    if (host === null) return;

    let alive = true;
    let client: RFB | null = null;

    const onConnect = (): void => {
      if (!alive) return;

      setStatus("connected");
    };

    const onDisconnect = (ev: Event): void => {
      if (!alive) return;

      setStatus("disconnected");

      const clean =
        ev instanceof CustomEvent &&
        // SAFETY: noVNC dispatches `disconnect` as a CustomEvent whose
        // detail is its `{clean}` record; a detail of any other shape (or a
        // bare Event) reads unclean — the honest default.
        (ev.detail as { clean?: boolean } | null)?.clean === true;

      // A clean close (our own re-attach or the server's goodbye) reads
      // neutral; a dropped stream names itself.
      if (!clean) setStreamError("The display stream dropped.");
    };

    try {
      client = new RFB(host, machineDisplayWSURL(agentID), {
        shared: true,
        wsProtocols: [DISPLAY_WS_PROTOCOL],
        background: "rgb(0, 0, 0)",
      });
      client.scaleViewport = true;
      client.resizeSession = false;
      // THE default (spec "View-only by default"): view-only unless the
      // approval flow granted interactive input.
      client.viewOnly = !interactive;

      client.addEventListener("connect", onConnect);
      client.addEventListener("disconnect", onDisconnect);
    } catch (err) {
      // A synchronous construction failure reports off the effect's
      // synchronous window, through the same state the socket events drive
      // (and deterministically under act — a microtask, not a timer).
      queueMicrotask((): void => {
        if (!alive) return;

        setStatus("disconnected");
        setStreamError(
          err instanceof Error
            ? err.message
            : "The display could not be attached."
        );
      });
    }

    return (): void => {
      alive = false;
      client?.removeEventListener("connect", onConnect);
      client?.removeEventListener("disconnect", onDisconnect);
      client?.disconnect();
    };
  }, [agentID, interactive]);

  return (
    <>
      <div className="flex items-center justify-between gap-2">
        <span
          data-testid="panel-machine-mode"
          data-mode={interactive ? "interactive" : "view-only"}
          className={cn(
            MODE_CHIP,
            interactive ? MODE_CHIP_INTERACTIVE : MODE_CHIP_VIEW_ONLY
          )}
        >
          {interactive ? "Interactive" : "View-only"}
        </span>
        {!interactive && status === "connected" && gate !== "request" ? (
          <button
            type="button"
            className={HEADER_BUTTON}
            data-testid="panel-machine-request-input"
            onClick={onRequest}
          >
            Request control
          </button>
        ) : null}
        {interactive ? (
          <button
            type="button"
            className={HEADER_BUTTON}
            data-testid="panel-machine-release-input"
            onClick={onRelease}
          >
            Release control
          </button>
        ) : null}
      </div>
      {gate === "request" ? (
        <ApprovalCard
          state="request"
          title="Interactive input approval"
          subtitle="Your pointer and keyboard would act on the machine's display"
          icon={<MonitorIcon className="size-4" />}
          allowOnceLabel="Allow input"
          denyLabel="Keep view-only"
          onAllowOnce={onApprove}
          onDeny={onDeny}
          data-testid="panel-machine-approval"
        />
      ) : null}
      {gate === "denied" ? (
        <ApprovalCard
          state="denied"
          title="Interactive input approval"
          subtitle="The decision has been recorded"
          statusLabel="Denied — input stays off"
          icon={<MonitorIcon className="size-4" />}
          data-testid="panel-machine-approval"
        />
      ) : null}
      <div
        ref={screenRef}
        className="min-h-0 flex-1 rounded-md border border-line bg-black"
        data-testid="panel-machine-display"
      />
      {status !== "connected" ? (
        <div className="flex flex-col items-start gap-1.5">
          {status === "connecting" ? (
            <p
              className="text-sm text-muted"
              data-testid="panel-machine-loading"
            >
              Connecting to the machine display…
            </p>
          ) : (
            <>
              <p
                className="text-xs text-dangertext"
                role="alert"
                data-testid="panel-machine-error"
              >
                {streamError ?? "The display stream is not connected."}
              </p>
              <button
                type="button"
                className={HEADER_BUTTON}
                data-testid="panel-machine-reconnect"
                onClick={onReconnect}
              >
                Reconnect
              </button>
            </>
          )}
        </div>
      ) : null}
    </>
  );
}

/**
 * One agent's machine display stream panel: the mode/approval state owner
 * rendering the keyed stream generation below. Hooks run ahead of the
 * render's kind gate (the chat renderers' pattern) — the gate guards the JSX,
 * never the hook order.
 */
function MachineScreenView({ tab }: { tab: PanelTab }): ReactElement | null {
  const data = tabData<MachineScreenTabData>(tab);

  const [mode, setMode] = useState<ScreenMode>("view-only");
  const [gate, setGate] = useState<ApprovalGateState>("closed");
  // Bumped by the Reconnect button: a fresh attach generation mounts.
  const [attempt, setAttempt] = useState(0);

  if (tab.kind !== MACHINE_SCREEN_KIND) return null;

  // The approval decisions (the takeover card's receipt grammar): approval
  // closes the gate and flips the mode — a fresh non-viewOnly generation
  // attaches; denial keeps the stream view-only and renders the honest
  // receipt, with the request still available in the header.
  const approveControl = (): void => {
    setGate("closed");
    setMode("interactive");
  };

  const denyControl = (): void => setGate("denied");

  const releaseControl = (): void => setMode("view-only");

  return (
    <div
      data-testid="panel-machine-screen"
      className="flex min-h-0 flex-1 flex-col gap-2"
    >
      <MachineStream
        key={`${mode}:${attempt}`}
        agentID={data.agentID}
        interactive={mode === "interactive"}
        gate={gate}
        onRequest={(): void => setGate("request")}
        onApprove={approveControl}
        onDeny={denyControl}
        onRelease={releaseControl}
        onReconnect={(): void => setAttempt((a: number) => a + 1)}
      />
    </div>
  );
}

/**
 * Registers the machine-screen view into the panel kit's registry (design
 * D2): session scope — the stream belongs to the agent's session surface, so
 * a scope change (session switch, group transition) sweeps it like the chat
 * kinds' per-session content.
 */
registerPanelView({
  kind: MACHINE_SCREEN_KIND,
  component: MachineScreenView,
  scope: "session",
});
