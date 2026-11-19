import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vite-plus/test";

import { setCapabilitySnapshot } from "../../../lib/capabilities";
import { BINDING_COPY_TIMEOUT_MS, copyText } from "../lib/copyText";

function stubClipboard(writeText: (text: string) => Promise<void>): void {
  Object.defineProperty(navigator, "clipboard", {
    value: { writeText },
    configurable: true,
  });
}

const refused = (): Promise<void> => Promise.reject(new Error("denied"));

// The desktop host's set (add-host-capabilities task 3.4): the binding
// fallback is advertised, so the D12 paths below run as written.
const DESKTOP_CAPABILITIES = [
  "clipboard",
  "files-v1",
  "notifications",
  "save-dialog",
  "theme",
];

describe("copyText (design D12)", () => {
  beforeEach(() => {
    // The fallback reads the module-level capability snapshot; the D12
    // scenarios assume the host advertises clipboard. Reset between cases —
    // the snapshot is module state.
    setCapabilitySnapshot([...DESKTOP_CAPABILITIES]);
  });

  afterEach(() => {
    vi.useRealTimers();

    // Restore the not-read-yet default so no case leaks its set.
    setCapabilitySnapshot(null);
  });

  it("resolves true on the primary write without touching the fallback", async () => {
    stubClipboard((): Promise<void> => Promise.resolve());

    const setText = vi.fn<(text: string) => Promise<void>>();

    await expect(copyText("hello", { setText })).resolves.toBe(true);
    expect(setText).not.toHaveBeenCalled();
  });

  it("falls back to the binding when the webview refuses", async () => {
    stubClipboard(refused);

    const setText = vi.fn<(text: string) => Promise<void>>((): Promise<void> =>
      Promise.resolve()
    );

    await expect(copyText("hello", { setText })).resolves.toBe(true);
    expect(setText).toHaveBeenCalledWith("hello");
  });

  it("resolves false when both the webview and the binding refuse", async () => {
    stubClipboard(refused);

    const setText = (): Promise<void> =>
      Promise.reject(new Error("clipboard: unavailable in server mode"));

    await expect(copyText("hello", { setText })).resolves.toBe(false);
  });

  // The task 10.3 smoke found the server build's binding call never settling
  // (no run loop for the platform clipboard): the button stayed inert with
  // neither a check state nor a toast. The timeout turns that into a refusal.
  it("resolves false when the binding never settles", async () => {
    vi.useFakeTimers();
    stubClipboard(refused);

    const setText = (): Promise<void> => new Promise<void>((): void => {});
    const pending = copyText("hello", { setText });

    await vi.advanceTimersByTimeAsync(BINDING_COPY_TIMEOUT_MS + 1);
    await expect(pending).resolves.toBe(false);
  });

  // add-host-capabilities task 3.4: on a host without the clipboard
  // capability the bound ClipboardService refuses immediately, so the
  // binding round-trip — and its timeout stall — is skipped and the copy
  // resolves false; the caller's danger toast remains the outcome.
  it("skips the binding fallback when the snapshot lacks clipboard", async () => {
    setCapabilitySnapshot(["files-v1", "notifications"]);
    stubClipboard(refused);

    const setText = vi.fn<(text: string) => Promise<void>>((): Promise<void> =>
      Promise.resolve()
    );

    await expect(copyText("hello", { setText })).resolves.toBe(false);
    expect(setText).not.toHaveBeenCalled();
  });

  // The snapshot's not-read-yet default (null) reads false — a copy made
  // before the provider's probe settles also skips the binding, the safe
  // default.
  it("skips the binding fallback while no provider has synced (null snapshot)", async () => {
    setCapabilitySnapshot(null);
    stubClipboard(refused);

    const setText = vi.fn<(text: string) => Promise<void>>();

    await expect(copyText("hello", { setText })).resolves.toBe(false);
    expect(setText).not.toHaveBeenCalled();
  });
});
