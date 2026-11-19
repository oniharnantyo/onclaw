/**
 * Client-bridge client tests (add-client-takeover): the envelope
 * serialization pins the exact wire shape the shell's Go parser drops
 * anything outside of (bridge name, version, type, request id, session
 * token, launch url), the platform send paths are feature-detected with
 * WebKit first and Chrome WebView second, absence of a channel or of the
 * held session token sends nothing, and the announce/result subscriptions
 * ride the Wails event channels with typed payloads and working
 * unsubscribe.
 */
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

// The runtime seam is mocked wholesale: vi.mock hoists above the imports,
// so the factory keeps its listener registry on itself for the tests to
// drive and inspect.
vi.mock("@wailsio/runtime", () => {
  const listeners = new Map<string, Set<(ev: { data: unknown }) => void>>();

  return {
    Events: {
      On: (name: string, handler: (ev: { data: unknown }) => void) => {
        let set = listeners.get(name);

        if (!set) {
          set = new Set();
          listeners.set(name, set);
        }

        set.add(handler);

        return (): void => {
          set.delete(handler);
        };
      },
    },
    __listeners: listeners,
  };
});

import * as runtimeModule from "@wailsio/runtime";

import {
  CLIENT_BRIDGE_ANNOUNCE_EVENT,
  CLIENT_BRIDGE_NAME,
  CLIENT_BRIDGE_RESULT_EVENT,
  CLIENT_BRIDGE_VERSION,
  hasClientBridge,
  onClientBridgeAnnounce,
  onClientBridgeResult,
  sendClientBridgeMessage,
} from "../bridgeClient";
import { clearSessionToken, setSessionToken } from "../deviceSession";

// SAFETY: the mock module carries the listener registry beside Events.
const runtime = runtimeModule as typeof runtimeModule & {
  __listeners: Map<string, Set<(ev: { data: unknown }) => void>>;
};

/** Installs the WebKit send path (darwin/Linux) and returns the spy. */
function stubWebKit(): ReturnType<typeof vi.fn> {
  const postMessage = vi.fn();
  (window as unknown as Record<string, unknown>).webkit = {
    messageHandlers: { external: { postMessage } },
  };

  return postMessage;
}

/** Installs the Chrome WebView send path (Windows) and returns the spy. */
function stubChrome(): ReturnType<typeof vi.fn> {
  const postMessage = vi.fn();
  (window as unknown as Record<string, unknown>).chrome = {
    webview: { postMessage },
  };

  return postMessage;
}

/** Removes both platform seams. */
function clearSends(): void {
  delete (window as unknown as Record<string, unknown>).webkit;
  delete (window as unknown as Record<string, unknown>).chrome;
}

beforeEach(() => {
  clearSends();
  clearSessionToken();
});

afterEach(() => {
  clearSends();
  clearSessionToken();
});

describe("sendClientBridgeMessage", () => {
  it("serializes the exact envelope over the WebKit path", () => {
    const postMessage = stubWebKit();
    setSessionToken("tok-1");

    const sent = sendClientBridgeMessage({
      type: "takeover-launch",
      requestId: "r-1",
      url: "https://gw.example.com/signin",
    });

    expect(sent).toBe(true);
    expect(postMessage).toHaveBeenCalledTimes(1);

    const envelope = JSON.parse(
      postMessage.mock.calls[0][0] as string
    ) as Record<string, unknown>;

    expect(envelope).toEqual({
      bridge: CLIENT_BRIDGE_NAME,
      v: CLIENT_BRIDGE_VERSION,
      type: "takeover-launch",
      requestId: "r-1",
      url: "https://gw.example.com/signin",
      sessionToken: "tok-1",
    });
  });

  it("omits the url field when the message carries none", () => {
    const postMessage = stubWebKit();
    setSessionToken("tok-1");

    const sent = sendClientBridgeMessage({
      type: "takeover-done",
      requestId: "r-2",
    });

    expect(sent).toBe(true);

    const envelope = JSON.parse(
      postMessage.mock.calls[0][0] as string
    ) as Record<string, unknown>;

    expect("url" in envelope).toBe(false);
    expect(envelope.type).toBe("takeover-done");
  });

  it("uses the Chrome WebView path when WebKit is absent", () => {
    const postMessage = stubChrome();
    setSessionToken("tok-1");

    const sent = sendClientBridgeMessage({
      type: "takeover-cancel",
      requestId: "r-3",
    });

    expect(sent).toBe(true);
    expect(postMessage).toHaveBeenCalledTimes(1);

    const envelope = JSON.parse(
      postMessage.mock.calls[0][0] as string
    ) as Record<string, unknown>;

    expect(envelope.type).toBe("takeover-cancel");
  });

  it("sends nothing when no platform channel exists", () => {
    const sent = sendClientBridgeMessage({
      type: "takeover-launch",
      requestId: "r-4",
    });

    expect(sent).toBe(false);
  });

  it("sends nothing when the page holds no session token", () => {
    const postMessage = stubWebKit();
    // No setSessionToken: the shell drops token-less envelopes.

    const sent = sendClientBridgeMessage({
      type: "takeover-launch",
      requestId: "r-5",
    });

    expect(sent).toBe(false);
    expect(postMessage).not.toHaveBeenCalled();
  });
});

describe("hasClientBridge", () => {
  it("detects the WebKit channel", () => {
    stubWebKit();
    expect(hasClientBridge()).toBe(true);
  });

  it("detects the Chrome WebView channel", () => {
    stubChrome();
    expect(hasClientBridge()).toBe(true);
  });

  it("reads false when no channel exists", () => {
    expect(hasClientBridge()).toBe(false);
  });
});

describe("event subscriptions", () => {
  it("subscribes to the announce channel and passes the typed payload", () => {
    const got: unknown[] = [];

    const off = onClientBridgeAnnounce((event) => {
      got.push(event);
    });

    const set = runtime.__listeners.get(CLIENT_BRIDGE_ANNOUNCE_EVENT);
    expect(set).toBeDefined();
    expect(set!.size).toBe(1);

    for (const handler of set!) {
      handler({
        data: { available: true, actions: ["takeover-client"] },
      });
    }

    expect(got).toEqual([{ available: true, actions: ["takeover-client"] }]);

    off();
    expect(runtime.__listeners.get(CLIENT_BRIDGE_ANNOUNCE_EVENT)!.size).toBe(0);
  });

  it("subscribes to the result channel with the refusal code intact", () => {
    const got: unknown[] = [];

    const off = onClientBridgeResult((event) => {
      got.push(event);
    });

    const set = runtime.__listeners.get(CLIENT_BRIDGE_RESULT_EVENT);
    expect(set).toBeDefined();

    for (const handler of set!) {
      handler({ data: { requestId: "r-1", ok: false, reasonCode: "busy" } });
    }

    expect(got).toEqual([{ requestId: "r-1", ok: false, reasonCode: "busy" }]);

    off();
    expect(runtime.__listeners.get(CLIENT_BRIDGE_RESULT_EVENT)!.size).toBe(0);
  });
});
