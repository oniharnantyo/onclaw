/**
 * Takeover stream lane helpers (add-remote-takeover-viewer tasks 3.1/3.2,
 * design D2/D3): the pinned WS route the card's canvas mode rides, the
 * binary frame framing the backend pumps, the canvas→frame coordinate
 * mapping input dispatch needs, and the DOM→CDP key mapping.
 *
 * URL construction (pinned to the machine-screen panel's pattern —
 * features/panel/MachineScreen.tsx `machineDisplayWSURL`): same-origin
 * ws/wss against the page host, the pinned gateway proxy path
 * `/v1/takeover/<sessionID>/stream`, and — when a device session token is
 * held (a paired browser page) — the token as the `?token=` query parameter
 * BearerGate accepts for WS handshakes (browsers cannot set headers on a
 * WebSocket handshake). The desktop webview holds no token and connects
 * bare (files.ts's /v1/* auth discipline).
 */
import { getSessionToken } from "./deviceSession";

/** The pinned gateway proxy path (design D3) for one takeover's stream. */
export function takeoverStreamPath(sessionID: string): string {
  return `/v1/takeover/${encodeURIComponent(sessionID)}/stream`;
}

/**
 * The absolute same-origin WebSocket URL for one takeover session's stream
 * lane — the page's scheme/host rewritten to ws/wss, the pinned proxy path,
 * and the device session token as `?token=` when one is held.
 */
export function takeoverStreamWSURL(sessionID: string): string {
  const scheme = window.location.protocol === "https:" ? "wss:" : "ws:";
  const base = `${scheme}//${window.location.host}${takeoverStreamPath(sessionID)}`;
  const token = getSessionToken();

  return token === null ? base : `${base}?token=${encodeURIComponent(token)}`;
}

/** One frame's device viewport bounds — the metadata input mapping rides. */
export interface TakeoverFrameMeta {
  deviceWidth: number;
  deviceHeight: number;
}

/** One parsed server→client frame: the bounds plus the JPEG bytes. */
export interface ParsedStreamFrame {
  meta: TakeoverFrameMeta;
  jpeg: Uint8Array;
}

/**
 * Parses one server→client binary frame (pinned wire contract):
 * `[0x01][uint32 deviceWidth BE][uint32 deviceHeight BE][JPEG bytes]`.
 * Anything else — truncated or zero-dimensioned headers — parses as null
 * and the caller drops it. Textual payloads never reach here (the card
 * drops them before parsing).
 */
export function parseStreamFrame(
  data: ArrayBuffer | ArrayBufferView
): ParsedStreamFrame | null {
  let bytes: Uint8Array;

  if (data instanceof ArrayBuffer) {
    bytes = new Uint8Array(data);
  } else {
    // SAFETY: every ArrayBufferView exposes buffer/byteOffset/byteLength.
    bytes = new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  }

  if (bytes.length < 9 || bytes[0] !== 0x01) return null;

  const header = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const deviceWidth = header.getUint32(1, false);
  const deviceHeight = header.getUint32(5, false);

  if (deviceWidth === 0 || deviceHeight === 0) return null;

  return {
    meta: { deviceWidth, deviceHeight },
    jpeg: bytes.subarray(9),
  };
}

/** The rect one frame occupies inside the card's fit box: the frame's TRUE
 * bounds (design D2) — aspect preserved, scaled to fit, centered. */
export interface FrameDrawRect {
  x: number;
  y: number;
  width: number;
  height: number;
  /** CSS display px per device px. */
  scale: number;
}

/**
 * Computes where a frame of `meta` draws inside a display box: the largest
 * true-aspect rect that fits, centered (letterboxed when the box's aspect
 * differs). Zero dimensions collapse to an empty rect.
 */
export function frameDrawRect(
  meta: TakeoverFrameMeta,
  displayWidth: number,
  displayHeight: number
): FrameDrawRect {
  if (
    meta.deviceWidth <= 0 ||
    meta.deviceHeight <= 0 ||
    displayWidth <= 0 ||
    displayHeight <= 0
  ) {
    return { x: 0, y: 0, width: 0, height: 0, scale: 0 };
  }

  const scale = Math.min(
    displayWidth / meta.deviceWidth,
    displayHeight / meta.deviceHeight
  );

  const width = meta.deviceWidth * scale;
  const height = meta.deviceHeight * scale;

  return {
    x: (displayWidth - width) / 2,
    y: (displayHeight - height) / 2,
    width,
    height,
    scale,
  };
}

function clamp01(value: number): number {
  return Math.min(1, Math.max(0, value));
}

/** The wire fractions one input dispatch carries (pinned contract). */
export interface PointerFractions {
  xf: number;
  yf: number;
}

/**
 * Maps one canvas-relative pointer position to the wire fractions
 * (design D2): xf/yf are fractions of the LAST received frame's
 * deviceWidth/deviceHeight, so the canvas pixel rides the frame's drawn
 * rect — computed from the frame's metadata against the canvas display
 * size — before dividing out the device bounds. Out-of-frame positions
 * clamp to the frame edge.
 */
export function pointerFractions(
  x: number,
  y: number,
  meta: TakeoverFrameMeta,
  displayWidth: number,
  displayHeight: number
): PointerFractions {
  const rect = frameDrawRect(meta, displayWidth, displayHeight);

  if (rect.width <= 0 || rect.height <= 0) {
    return { xf: 0, yf: 0 };
  }

  return {
    xf: clamp01((x - rect.x) / rect.width),
    yf: clamp01((y - rect.y) / rect.height),
  };
}

/** What one keyboard event dispatches to the lane. */
export interface KeyDispatch {
  /** The CDP key name (cdproto's `key` field: the DOM key name). */
  key: string;
  /** The character the key inserts, when it inserts one (cdproto `text`). */
  text?: string;
  /** CDP Input.Modifier bitmask: Alt=1, Ctrl=2, Meta=4, Shift=8. */
  modifiers: number;
}

/** Legacy DOM key names that normalize to their CDP/DOM-standard name. */
const KEY_NAME_FIXUPS = new Map<string, string>([
  ["Esc", "Escape"],
  ["OS", "Meta"],
  ["Spacebar", " "],
]);

/** Non-printable keys whose CDP text is still defined. */
const KEY_TEXT_FIXUPS = new Map<string, string>([["Enter", "\r"]]);

/**
 * Maps one DOM keyboard event to the CDP dispatch the wire contract pins:
 * the DOM key name (with legacy names normalized) as the CDP key, the
 * inserted character as `text` when the key produces one (single-character
 * keys, space, Enter's "\r"), and the modifier bitmask in CDP's
 * Alt/Ctrl/Meta/Shift order.
 */
export function keyDispatch(evt: {
  key: string;
  altKey?: boolean;
  ctrlKey?: boolean;
  metaKey?: boolean;
  shiftKey?: boolean;
}): KeyDispatch {
  const key = KEY_NAME_FIXUPS.get(evt.key) ?? evt.key;
  let text: string | undefined;

  if (key.length === 1) {
    text = key;
  } else {
    text = KEY_TEXT_FIXUPS.get(key);
  }

  const modifiers =
    (evt.altKey === true ? 1 : 0) |
    (evt.ctrlKey === true ? 2 : 0) |
    (evt.metaKey === true ? 4 : 0) |
    (evt.shiftKey === true ? 8 : 0);

  return text === undefined ? { key, modifiers } : { key, text, modifiers };
}
