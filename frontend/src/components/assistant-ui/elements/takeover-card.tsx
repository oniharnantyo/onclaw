"use client";

/**
 * TakeoverCard (add-browser-login-handover task 4.2, design D8; client path
 * add-client-takeover task 3.2): the browser takeover card a parked
 * `request_takeover` renders. States: pending → active → resolved.
 *
 * Host path (unchanged): Approve — shown only where the page's gateway
 * advertises the `takeover` capability — calls
 * `client.chat.beginBrowserTakeover` and flips a LIVE-ONLY local state to
 * active (Done/Cancel); Done calls `client.chat.resolveTakeover(outcome
 * "completed")`, Cancel — from either state — outcome "cancelled".
 *
 * Client path: while the shell's bridge offers the takeover-client action
 * AND the page's gateway reports a capable connected client (the
 * clientTakeover store's dual gate), a second primary button "Use this
 * computer" launches the sign-in on THIS machine through the shell's
 * bridge; on the shell's ok the card calls
 * `client.chat.beginBrowserTakeoverViaClient` and flips active with a
 * `viaClient` marker. Done in that mode posts `takeover-done` over the
 * bridge and waits: a successful delivery makes the GATEWAY resolve the
 * attention itself (the receipt arrives through the normal session event
 * flow), so the card never calls resolveTakeover for that completion;
 * a refusal re-enables Done/Cancel for a retry. Cancel in that mode posts
 * a fire-and-forget `takeover-cancel` BEFORE resolving "cancelled".
 * Either gate flipping false while pending withdraws the client button
 * immediately (an in-flight launch wait reverts too); while active-via-
 * client the flow continues — the session is held.
 *
 * A resolved entry (input_resolved receipt on the part) renders the receipt
 * line instead of any controls: "Handed over — take a fresh snapshot" /
 * "Cancelled" / "Expired — the agent can re-request".
 *
 * Canvas mode (add-remote-takeover-viewer tasks 3.1–3.3, design D2/D4/D5):
 * when the host advertises `takeover-remote` AND the begin result carries a
 * stream session id, the active card additionally renders the held
 * session's live stream — a canvas over the lane's JPEG frames, pointer +
 * keyboard input mapped to the last frame's device bounds and dispatched
 * over the same lane, suppressed outside the live state. Protection holds
 * tear the stream down (D4): one automatic reconnect per teardown — back to
 * live when the session resumed, ended when the session is gone. Desktop
 * headed relaunch renders byte-identical: the canvas block mounts only in
 * canvas mode.
 *
 * Like SecretGate, the card renders only because the mapping set
 * `approval.display === "decision"` with `attention: "takeover"` on an input
 * part — the shell-gate approval decision (no attention marker) keeps
 * rendering the vendored ApprovalGate.
 */
import { useEffect, useRef, useState, type ReactElement } from "react";
import { HandIcon, Loader2Icon } from "lucide-react";

import type { InputApproval } from "@/features/chat/runtime/mapping";
import { useChatStore, type ExtendedChatStore } from "@/features/chat/store";
import {
  onClientBridgeResult,
  sendClientBridgeMessage,
  type ClientBridgeResultEvent,
} from "@/lib/bridgeClient";
import { useCapabilities } from "@/lib/capabilities";
import {
  client,
  type BeginBrowserTakeoverResult,
} from "@/lib/client";
import {
  frameDrawRect,
  keyDispatch,
  parseStreamFrame,
  pointerFractions,
  takeoverStreamWSURL,
  type TakeoverFrameMeta,
} from "@/lib/takeoverStream";
import { useClientTakeoverAvailable } from "@/stores/clientTakeover";
import { cn } from "@/lib/utils";
import { ghostButton, inkButton, paper } from "./surfaces";

export type TakeoverState = "pending" | "active" | "resolved";
export type TakeoverOutcome = "completed" | "cancelled" | "expired" | "failed";

/** The receipt wording for one resolution (design D8). */
export function takeoverReceiptLine(outcome: TakeoverOutcome): string {
  if (outcome === "completed") return "Handed over — take a fresh snapshot";

  if (outcome === "cancelled") return "Cancelled";

  if (outcome === "expired") return "Expired — the agent can re-request";

  return "Takeover failed";
}

/**
 * The readable line for one shell refusal code (add-client-takeover design
 * D1/D2 — fixed strings, never free-form, never raw codes on screen). Only
 * the shell's documented vocabulary maps to specific lines; unknown and
 * missing codes share one neutral line.
 */
export function clientBridgeRefusalLine(reasonCode: string | undefined): string {
  if (reasonCode === "consent-declined") {
    return "Declined on this computer";
  }

  if (reasonCode === "client-actions-disabled") {
    return "Client actions are off";
  }

  if (reasonCode === "busy") {
    return "Another client action is in progress";
  }

  return "This computer could not complete the handover";
}

/**
 * What the card is waiting for from the shell's bridge: the launch consent,
 * the done delivery — or nothing. The subscription handler reads this
 * through a ref, so a result arriving between renders resolves against the
 * current phase.
 */
type BridgeAwaiting = "launch" | "deliver" | null;

/**
 * The canvas mode's view state (add-remote-takeover-viewer task 3.1):
 * connecting before the lane opens, live once frames arrive, protected
 * while the stream is torn down for a protection hold (D4 — the one
 * reconnect attempt rides this state), ended when the stream is over.
 */
export type TakeoverStreamState =
  | "connecting"
  | "live"
  | "protected"
  | "ended";

/** The chip line per stream state (fixed strings — never free-form). */
const streamStateLine: Record<TakeoverStreamState, string> = {
  connecting: "Connecting to the session…",
  live: "Live",
  protected: "Paused — protection hold",
  ended: "Stream ended",
};

/** The status dot per stream state, matching the card's palette. */
const streamStateDot: Record<TakeoverStreamState, string> = {
  connecting: "bg-foreground/30",
  live: "bg-success",
  protected: "bg-warn",
  ended: "bg-danger/50",
};

export function TakeoverCard({ approval }: { approval: InputApproval }): ReactElement {
  const sessionID = useChatStore(
    (s: ExtendedChatStore) => s.activeSessionID
  );

  // The host relaunch gate (add-host-capabilities): a gateway without the
  // `takeover` capability cannot headless-relaunch a profile — the VPS
  // relaunch would fail server-side — so its Approve button never renders.
  // Desktop gateways advertise the capability, leaving them unchanged.
  const { has } = useCapabilities();
  const hostCanTakeover = has("takeover");
  // The canvas-mode gate (add-remote-takeover-viewer design D5): the host
  // must advertise the streamed-takeover capability for the card to render
  // the session's live stream; hosts without it keep the headed relaunch.
  const hostCanStream = has("takeover-remote");

  // The client path's dual gate: shell bridge announce AND gateway
  // presence, kept live by the availability store's subscriptions.
  const clientAvailable = useClientTakeoverAvailable();

  const receipt = approval.receipt;
  const [active, setActive] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  // True once beginBrowserTakeoverViaClient succeeded: Done/Cancel take the
  // bridge paths below instead of the host relaunch's direct resolves.
  const [viaClient, setViaClient] = useState(false);
  const [awaiting, setAwaiting] = useState<BridgeAwaiting>(null);
  // True after a successful takeover-done delivery, while the gateway's own
  // resolution receipt is still in flight.
  const [waitingReceipt, setWaitingReceipt] = useState(false);

  const awaitingRef = useRef<BridgeAwaiting>(null);
  awaitingRef.current = awaiting;

  // Canvas mode (add-remote-takeover-viewer tasks 3.1–3.3): the stream
  // session id the begin result issued — null keeps the card in its headed
  // presentation byte-for-byte — plus the view state machine and the
  // refs the WS handlers read between renders.
  const [streamSessionID, setStreamSessionID] = useState<string | null>(null);
  const [streamState, setStreamState] =
    useState<TakeoverStreamState>("connecting");
  const streamStateRef = useRef<TakeoverStreamState>("connecting");
  const streamRef = useRef<WebSocket | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  // The last frame's device bounds: input mapping (D2) rides it, so input
  // stays impossible until a frame has actually arrived.
  const frameRef = useRef<TakeoverFrameMeta | null>(null);
  // Latest-wins decode counter: a slow decode of an old frame never draws
  // over a newer one.
  const frameSeqRef = useRef(0);

  const setStream = (next: TakeoverStreamState): void => {
    streamStateRef.current = next;
    setStreamState(next);
  };

  const decodeJpeg = (jpeg: Uint8Array): Promise<ImageBitmap | null> => {
    // jsdom (and old webviews) lack the decoder: a null return leaves the
    // frame undrawn while the view state still advances on receipt.
    if (typeof createImageBitmap !== "function") {
      return Promise.resolve(null);
    }

    return createImageBitmap(
      // SAFETY: the subarray's buffer spans exactly the JPEG bytes parsed.
      new Blob([jpeg.buffer as ArrayBuffer], { type: "image/jpeg" })
    ).catch((): null => null);
  };

  const drawFrame = (jpeg: Uint8Array, meta: TakeoverFrameMeta): void => {
    const canvas = canvasRef.current;

    if (canvas === null) return;

    const rect = canvas.getBoundingClientRect();

    // jsdom reports zero rects (no layout); nothing to scale into yet.
    if (rect.width <= 0 || rect.height <= 0) return;

    const seq = ++frameSeqRef.current;

    void decodeJpeg(jpeg).then((bitmap: ImageBitmap | null): void => {
      if (bitmap === null || seq !== frameSeqRef.current) return;

      const ctx = canvas.getContext("2d");

      if (ctx === null) return;

      // Device-pixel handling: the backing store rides the display's DPR
      // so the downsampled frame stays crisp on HiDPI screens.
      const dpr = window.devicePixelRatio || 1;
      const backingWidth = Math.max(1, Math.round(rect.width * dpr));
      const backingHeight = Math.max(1, Math.round(rect.height * dpr));

      if (canvas.width !== backingWidth) canvas.width = backingWidth;

      if (canvas.height !== backingHeight) canvas.height = backingHeight;

      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      const drawn = frameDrawRect(meta, rect.width, rect.height);

      ctx.clearRect(0, 0, rect.width, rect.height);
      ctx.drawImage(bitmap, drawn.x, drawn.y, drawn.width, drawn.height);
      bitmap.close();
    }).catch((): void => undefined);
  };

  const resolved = receipt !== undefined;
  const state: TakeoverState = resolved ? "resolved" : active ? "active" : "pending";

  const guard = (): string | null => {
    if (submitting || resolved) return null;

    return sessionID;
  };

  const begin = (): void => {
    const sid = guard();

    if (sid === null) return;

    setSubmitting(true);
    setError(null);

    void client.chat
      .beginBrowserTakeover(sid, approval.id)
      .then((result: BeginBrowserTakeoverResult): void => {
        setActive(true);

        // The streamed takeover (add-remote-takeover-viewer): the begin
        // result's stream session id flips the active card into canvas mode.
        // The headed relaunch and the client resolution resolve the struct
        // with the EMPTY string — treated exactly like an absent field, so
        // canvas mode stays off on those paths.
        if (
          typeof result === "object" &&
          result !== null &&
          typeof result.streamSessionID === "string" &&
          result.streamSessionID !== ""
        ) {
          setStreamSessionID(result.streamSessionID);
        }
      })
      .catch((err: Error): void => setError(err.message))
      .finally((): void => setSubmitting(false));
  };

  // The client launch: hand the request to the shell's bridge and optimistically
  // wait for its result; beginBrowserTakeoverViaClient fires only on ok.
  const useComputer = (): void => {
    if (submitting || resolved || awaiting !== null) return;

    setError(null);

    const sent = sendClientBridgeMessage({
      type: "takeover-launch",
      requestId: approval.id,
      // The sign-in page the shell's window should land on; the sender
      // omits the field when the card has no origin to offer.
      url: approval.origin,
    });

    if (!sent) {
      setError(clientBridgeRefusalLine(undefined));

      return;
    }

    setAwaiting("launch");
  };

  // Done in client mode: deliver the harvested jar. The gateway resolves the
  // attention itself on success — the card never calls resolveTakeover here.
  const deliverViaClient = (): void => {
    if (submitting || resolved || awaiting !== null) return;

    setError(null);

    const sent = sendClientBridgeMessage({
      type: "takeover-done",
      requestId: approval.id,
    });

    if (!sent) {
      setError(clientBridgeRefusalLine(undefined));

      return;
    }

    setAwaiting("deliver");
  };

  const resolve = (outcome: TakeoverOutcome): void => {
    const sid = guard();

    if (sid === null) return;

    // Tell the shell to stand down first — an in-flight launch (consent
    // dialog open) or held session's window — then resolve through the
    // backend regardless of any bridge ack. The shell's cancel is
    // idempotent; the card ignores results it is not awaiting.
    if (viaClient || awaiting === "launch") {
      sendClientBridgeMessage({
        type: "takeover-cancel",
        requestId: approval.id,
      });
    }

    setSubmitting(true);
    setError(null);

    void client.chat
      .resolveTakeover(sid, approval.id, outcome)
      .catch((err: Error): void => setError(err.message))
      .finally((): void => setSubmitting(false));
  };

  // The shell's answers to this card's bridge requests. One listener per
  // mount; requests carrying another card's id are ignored.
  useEffect((): (() => void) => {
    return onClientBridgeResult((result: ClientBridgeResultEvent): void => {
      if (result.requestId !== approval.id) return;

      if (awaitingRef.current === "launch") {
        awaitingRef.current = null;
        setAwaiting(null);

        if (!result.ok) {
          setError(clientBridgeRefusalLine(result.reasonCode));

          return;
        }

        // The shell has (or is harvesting) the sign-in: hold the session
        // through the client path. Nil flips active, same as Approve.
        const sid = useChatStore.getState().activeSessionID;

        if (sid === null) return;

        void client.chat
          .beginBrowserTakeoverViaClient(sid, approval.id)
          .then((): void => {
            setViaClient(true);
            setActive(true);
          })
          .catch((err: Error): void => setError(err.message));

        return;
      }

      if (awaitingRef.current === "deliver") {
        awaitingRef.current = null;
        setAwaiting(null);

        if (result.ok) {
          // Delivery accepted: the gateway resolves the attention itself and
          // the normal session event flow brings the receipt.
          setWaitingReceipt(true);

          return;
        }

        // Refused: Done and Cancel re-enable so the person can retry or
        // release the session the ordinary way.
        setError(clientBridgeRefusalLine(result.reasonCode));
      }
    });
  }, [approval.id]);

  // Withdrawal (task 3.1): the offer exists only while the dual gate holds.
  // The store read already unmounts the button on a flip; this reverts an
  // in-flight launch wait so a stale result can never begin the session.
  useEffect((): void => {
    if (!clientAvailable && awaitingRef.current === "launch") {
      awaitingRef.current = null;
      setAwaiting(null);
    }
  }, [clientAvailable]);

  // The stream lane (add-remote-takeover-viewer tasks 3.1/3.2, design D3):
  // one WS per stream session, same-origin, opening only while the takeover
  // is active and unresolved. Teardown semantics (D4, pinned): a code-1000
  // close on an opened lane earns ONE automatic reconnect — back to live
  // when frames resume, ended when the reconnect fails (the 404 of a session
  // already gone) — every other close ends the stream. Input rides the same
  // socket and is suppressed outside the live state.
  useEffect((): (() => void) => {
    if (streamSessionID === null || resolved) {
      return (): void => undefined;
    }

    let socket: WebSocket | null = null;
    let disposed = false;
    let opened = false;
    let reconnectUsed = false;

    frameRef.current = null;
    frameSeqRef.current += 1;

    const connect = (): void => {
      if (disposed) return;

      opened = false;
      setStream(reconnectUsed ? "protected" : "connecting");

      const ws = new WebSocket(takeoverStreamWSURL(streamSessionID));

      socket = ws;
      streamRef.current = ws;
      ws.binaryType = "arraybuffer";
      ws.onopen = (): void => {
        opened = true;
      };
      ws.onmessage = (ev: MessageEvent): void => {
        // Server→client is binary-only; anything textual is not a frame.
        if (typeof ev.data === "string") return;

        const parsed = parseStreamFrame(ev.data);

        if (parsed === null) return;

        frameRef.current = parsed.meta;
        reconnectUsed = false;
        setStream("live");
        drawFrame(parsed.jpeg, parsed.meta);
      };
      ws.onclose = (ev: CloseEvent): void => {
        if (disposed) return;

        // A handshake that never opened (the lane's 404) or a second
        // teardown after the one allowed reconnect: the stream is over.
        if (!opened || reconnectUsed || ev.code !== 1000) {
          setStream("ended");

          return;
        }

        reconnectUsed = true;
        connect();
      };
    };

    connect();

    return (): void => {
      disposed = true;
      streamRef.current = null;

      if (socket !== null) {
        socket.onopen = null;
        socket.onmessage = null;
        socket.onclose = null;
        socket.onerror = null;
        socket.close();
      }
    };
  }, [streamSessionID, resolved]);

  // Pointer capture (task 3.2): move/down/up with the DOM buttons bitmask,
  // coordinates mapped canvas px → fractions of the last frame's device
  // bounds (D2). Suppressed outside the live state — connecting, protected
  // (D4's input refusal), and ended never dispatch.
  const sendPointer = (
    action: "move" | "down" | "up",
    evt: React.MouseEvent<HTMLCanvasElement>
  ): void => {
    if (streamStateRef.current !== "live") return;

    const ws = streamRef.current;

    if (ws === null || ws.readyState !== WebSocket.OPEN) return;

    const meta = frameRef.current;
    const canvas = canvasRef.current;

    if (meta === null || canvas === null) return;

    const rect = canvas.getBoundingClientRect();
    const fractions = pointerFractions(
      evt.clientX - rect.left,
      evt.clientY - rect.top,
      meta,
      rect.width,
      rect.height
    );

    // SAFETY: streamSessionID is non-null while the canvas mode renders.
    ws.send(
      JSON.stringify({
        sid: streamSessionID ?? "",
        type: "pointer",
        action,
        xf: fractions.xf,
        yf: fractions.yf,
        buttons: evt.buttons,
      })
    );
  };

  // Keyboard capture (task 3.2): down/up with the CDP key name, the
  // inserted character when there is one, and the CDP modifier bitmask.
  // Suppressed outside the live state, like pointer input.
  const sendKey = (
    action: "down" | "up",
    evt: React.KeyboardEvent<HTMLCanvasElement>
  ): void => {
    if (streamStateRef.current !== "live") return;

    const ws = streamRef.current;

    if (ws === null || ws.readyState !== WebSocket.OPEN) return;

    if (frameRef.current === null) return;

    const dispatch = keyDispatch(evt);

    // SAFETY: streamSessionID is non-null while the canvas mode renders.
    ws.send(
      JSON.stringify({
        sid: streamSessionID ?? "",
        type: "key",
        action,
        key: dispatch.key,
        ...(dispatch.text === undefined ? {} : { text: dispatch.text }),
        modifiers: dispatch.modifiers,
      })
    );
  };

  const canvasMode = hostCanStream && streamSessionID !== null;

  const clientInPlay =
    viaClient || (state === "pending" && clientAvailable);

  return (
    <div
      data-testid="takeover-card"
      data-takeover-state={state}
      role="group"
      className={cn(
        paper,
        "flex w-full max-w-sm flex-col gap-3.5 rounded-[20px] p-4"
      )}
    >
      <div className="flex items-center gap-3">
        <span
          aria-hidden
          className="bg-foreground/[0.05] text-muted-foreground flex size-9 shrink-0 items-center justify-center rounded-xl"
        >
          <HandIcon className="size-4" />
        </span>
        <div className="flex flex-col">
          <p className="text-[13.5px] font-medium">Browser takeover</p>
          <p className="text-muted-foreground text-xs">
            {approval.prompt !== ""
              ? approval.prompt
              : "The agent paused to hand you the browser"}
          </p>
        </div>
      </div>

      {resolved ? (
        <p
          role="status"
          data-testid="takeover-receipt"
          className="text-muted-foreground text-xs"
        >
          {takeoverReceiptLine(
            (receipt.outcome as TakeoverOutcome) ?? "failed"
          )}
        </p>
      ) : waitingReceipt ? (
        <p
          role="status"
          data-testid="takeover-waiting"
          className="text-muted-foreground flex items-center gap-2 px-1 text-xs"
        >
          <Loader2Icon className="size-3.5 shrink-0 animate-spin motion-reduce:animate-none" />
          Delivering sign-in to the gateway…
        </p>
      ) : (
        <>
          {error !== null ? (
            <p
              className="text-dangertext px-1 text-xs"
              role="alert"
              data-testid="takeover-error"
            >
              {error}
            </p>
          ) : null}

          {canvasMode ? (
            <div data-testid="takeover-stream" className="flex flex-col gap-2">
              <canvas
                ref={canvasRef}
                data-testid="takeover-canvas"
                aria-label="The held browser session's live stream"
                tabIndex={0}
                className="bg-foreground/[0.03] h-52 w-full touch-none rounded-xl border border-foreground/[0.08] outline-none"
                onMouseDown={(evt: React.MouseEvent<HTMLCanvasElement>): void =>
                  sendPointer("down", evt)
                }
                onMouseMove={(evt: React.MouseEvent<HTMLCanvasElement>): void =>
                  sendPointer("move", evt)
                }
                onMouseUp={(evt: React.MouseEvent<HTMLCanvasElement>): void =>
                  sendPointer("up", evt)
                }
                onContextMenu={(evt: React.MouseEvent<HTMLCanvasElement>): void => {
                  // The remote session owns the right-click while live.
                  if (streamStateRef.current === "live") evt.preventDefault();
                }}
                onKeyDown={(evt: React.KeyboardEvent<HTMLCanvasElement>): void => {
                  if (streamStateRef.current !== "live") return;

                  // Live keyboard input is captive to the remote session —
                  // Tab, space, and arrows never leak into this page.
                  evt.preventDefault();
                  sendKey("down", evt);
                }}
                onKeyUp={(evt: React.KeyboardEvent<HTMLCanvasElement>): void => {
                  if (streamStateRef.current !== "live") return;

                  evt.preventDefault();
                  sendKey("up", evt);
                }}
              />
              <p
                role="status"
                data-testid="takeover-stream-state"
                data-stream-state={streamState}
                className="text-muted-foreground flex items-center gap-1.5 px-1 text-[11px]"
              >
                <span
                  aria-hidden
                  className={cn(
                    "size-1.5 shrink-0 rounded-full",
                    streamStateDot[streamState]
                  )}
                />
                {streamStateLine[streamState]}
              </p>
            </div>
          ) : null}

          <div className="flex min-h-8 flex-wrap items-center justify-end gap-2">
            {state === "pending" ? (
              <>
                {hostCanTakeover ? (
                  <button
                    type="button"
                    data-testid="takeover-approve"
                    disabled={submitting}
                    onClick={begin}
                    className={cn(
                      inkButton,
                      "flex h-8 items-center rounded-full px-3.5 text-xs font-medium whitespace-nowrap"
                    )}
                  >
                    {submitting ? (
                      <Loader2Icon className="size-3.5 animate-spin motion-reduce:animate-none" />
                    ) : null}
                    Approve
                  </button>
                ) : null}
                {clientAvailable ? (
                  <button
                    type="button"
                    data-testid="takeover-card-use-client"
                    disabled={awaiting === "launch"}
                    onClick={useComputer}
                    className={cn(
                      inkButton,
                      "flex h-8 items-center rounded-full px-3.5 text-xs font-medium whitespace-nowrap"
                    )}
                  >
                    {awaiting === "launch" ? (
                      <Loader2Icon className="size-3.5 animate-spin motion-reduce:animate-none" />
                    ) : null}
                    {awaiting === "launch"
                      ? "Waiting for this computer…"
                      : "Use this computer"}
                  </button>
                ) : null}
              </>
            ) : (
              <button
                type="button"
                data-testid="takeover-done"
                disabled={submitting || awaiting === "deliver"}
                onClick={(): void =>
                  viaClient ? deliverViaClient() : resolve("completed")
                }
                className={cn(
                  inkButton,
                  "flex h-8 items-center rounded-full px-3.5 text-xs font-medium whitespace-nowrap"
                )}
              >
                {submitting || awaiting === "deliver" ? (
                  <Loader2Icon className="size-3.5 animate-spin motion-reduce:animate-none" />
                ) : null}
                {awaiting === "deliver" ? "Delivering sign-in…" : "Done"}
              </button>
            )}
            <button
              type="button"
              data-testid="takeover-cancel"
              disabled={submitting || awaiting === "deliver"}
              onClick={(): void => resolve("cancelled")}
              className={cn(
                ghostButton,
                "h-8 px-3.5 text-xs font-medium whitespace-nowrap"
              )}
            >
              Cancel
            </button>
          </div>

          {clientInPlay ? (
            <p className="text-muted-foreground px-1 text-[11px] leading-snug">
              Sign-in cookies return to the gateway; some sign-ins that store
              tokens outside cookies may not carry over.
            </p>
          ) : null}
        </>
      )}
    </div>
  );
}
