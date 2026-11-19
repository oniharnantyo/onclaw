/**
 * Client-action bridge client (add-client-takeover): the paired remote
 * workspace page's half of the shell's raw-message protocol. The page
 * posts one envelope per request through the platform's raw postMessage
 * seam — the WebKit message handler on darwin/Linux, the Chrome WebView on
 * Windows, feature-detected here — and listens for the shell's announce
 * and result events, which reach every window including this remote origin.
 *
 * The envelope's sessionToken is the paired page's own device-session
 * token: it rides every message (the shell's presence heartbeat reuses it)
 * and is never logged shell-side. The URL field is only ever a launch
 * target; the shell resolves every delivery destination from its own
 * registry, never from this envelope.
 */
import { Events } from "@wailsio/runtime";

import { getSessionToken } from "./deviceSession";
// The channel names and payload types are the generated bindings' constants
// and models, surfaced through lib/events.ts (the wave-3 consolidation the
// TODO below pointed at): one import surface beside every other event
// constant, byte-identical to the Go constants in
// internal/services/events.go either way.
import {
  CLIENT_BRIDGE_ANNOUNCE_EVENT,
  CLIENT_BRIDGE_RESULT_EVENT,
  type ClientBridgeAnnounceEvent,
  type ClientBridgeResultEvent,
} from "./events";

export {
  CLIENT_BRIDGE_ANNOUNCE_EVENT,
  CLIENT_BRIDGE_RESULT_EVENT,
  type ClientBridgeAnnounceEvent,
  type ClientBridgeResultEvent,
};

/** The one client action v1 enumerates (Go: bridge ActionTakeoverClient). */
export const TAKEOVER_CLIENT_ACTION = "takeover-client";

/** The envelope's bridge identity; anything else is dropped shell-side. */
export const CLIENT_BRIDGE_NAME = "buddies-client";

/** The envelope's protocol version; anything else is dropped shell-side. */
export const CLIENT_BRIDGE_VERSION = 1;

/** The message types the shell's bridge accepts in v1. */
export type ClientBridgeMessageType =
  | "takeover-launch"
  | "takeover-done"
  | "takeover-cancel";

/** The caller-side message: the envelope's token is attached from the held
 * device-session token, and url is only meaningful for takeover-launch. */
export interface ClientBridgeMessage {
  type: ClientBridgeMessageType;
  requestId: string;
  /** The page the shell's sign-in window should land on (launch only). */
  url?: string;
}

/** A host object exposing the platform's raw postMessage. */
interface PostMessageHost {
  postMessage: (message: string) => void;
}

/** The platform raw-message seams, as they appear on window. */
interface BridgeSends {
  webkit?: { messageHandlers?: { external?: PostMessageHost } };
  chrome?: { webview?: PostMessageHost };
}

/** Resolves the platform's postMessage host, WebKit first (darwin/Linux),
 * then Chrome WebView (Windows); null when neither exists. */
function bridgeTarget(): PostMessageHost | null {
  const w = window as unknown as BridgeSends;
  const external = w.webkit?.messageHandlers?.external;

  if (external && typeof external.postMessage === "function") {
    return external;
  }

  const webview = w.chrome?.webview;

  if (webview && typeof webview.postMessage === "function") {
    return webview;
  }

  return null;
}

/** Reports whether the shell's raw channel is detectable: the takeover card
 * only offers the client path when it is. */
export function hasClientBridge(): boolean {
  return bridgeTarget() !== null;
}

/** Sends one bridge message to the shell over the raw channel. Returns
 * false — sending nothing — when the channel is absent, or when the page
 * holds no device-session token: the shell drops token-less envelopes, so
 * they are never sent in the first place. */
export function sendClientBridgeMessage(msg: ClientBridgeMessage): boolean {
  const target = bridgeTarget();

  if (target === null) {
    return false;
  }

  const token = getSessionToken();

  if (token === null) {
    return false;
  }

  const envelope: Record<string, unknown> = {
    bridge: CLIENT_BRIDGE_NAME,
    v: CLIENT_BRIDGE_VERSION,
    type: msg.type,
    requestId: msg.requestId,
    sessionToken: token,
  };

  if (msg.url !== undefined) {
    envelope.url = msg.url;
  }

  target.postMessage(JSON.stringify(envelope));

  return true;
}

/** Handler receiving the announce payload. */
export type ClientBridgeAnnounceHandler = (
  event: ClientBridgeAnnounceEvent
) => void;

/** Handler receiving one request's result payload. */
export type ClientBridgeResultHandler = (
  event: ClientBridgeResultEvent
) => void;

/** Unsubscribe function returned by the event subscriptions. */
export type ClientBridgeUnsubscribe = () => void;

/** Subscribes to the shell's client-action announce (which actions the
 * shell supports, and whether they are currently offered). Returns an
 * unsubscribe function. */
export function onClientBridgeAnnounce(
  handler: ClientBridgeAnnounceHandler
): ClientBridgeUnsubscribe {
  return Events.On(
    CLIENT_BRIDGE_ANNOUNCE_EVENT,
    (ev: Events.WailsEvent): void => {
      // SAFETY: the announce channel only carries ClientBridgeAnnounceEvents.
      handler(ev.data as ClientBridgeAnnounceEvent);
    }
  );
}

/** Subscribes to the shell's results for this page's bridge requests
 * (launch accepted, or the fixed reason it was refused). Returns an
 * unsubscribe function. */
export function onClientBridgeResult(
  handler: ClientBridgeResultHandler
): ClientBridgeUnsubscribe {
  return Events.On(
    CLIENT_BRIDGE_RESULT_EVENT,
    (ev: Events.WailsEvent): void => {
      // SAFETY: the result channel only carries ClientBridgeResultEvents.
      handler(ev.data as ClientBridgeResultEvent);
    }
  );
}
