/**
 * Clipboard writer for the copy-message action (task 8.1, design D12).
 * `navigator.clipboard.writeText` is the primary path and is invoked
 * synchronously on the click gesture — user activation only covers the
 * handler's first ticks, so nothing may await before it. When the webview
 * refuses (permission denied, unfocused document, insecure context), D12
 * wants the Wails clipboard binding as the fallback: `bindingCopy` routes
 * the write through the ClipboardService backend, whose OS write does not
 * depend on the webview's permission surface. When the backend refuses too,
 * the caller surfaces the danger toast.
 *
 * The fallback is capability-gated (add-host-capabilities task 3.4): the
 * write goes through only where the host advertises `clipboard`. On server
 * hosts the bound ClipboardService refuses immediately
 * (internal/services/clipboard_server.go), so a doomed binding round-trip
 * buys nothing but the 1.5 s timeout stall — the gate skips it and the
 * copy resolves false, the caller's danger toast remaining the outcome.
 * The primary path stays un-gated: the webview API is host-shape-
 * independent and works on every host. The gate reads the module-level
 * capability snapshot (lib/capabilities) because this module cannot use
 * hooks.
 */
import * as clipboardBindings from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/clipboardservice";

import { hasCapability } from "../../../lib/capabilities";

/**
 * How long the binding fallback may take before it counts as refused. A bound
 * call that never settles — a host whose clipboard has no run loop to dispatch
 * to — must still end in the refusal toast, never an inert button.
 */
export const BINDING_COPY_TIMEOUT_MS = 1500;

/** The fallback writer: the bound ClipboardService by default, injectable so
 * tests can drive refusals and stalls without mocking the binding module. */
export type ClipboardSetter = (text: string) => Promise<void>;

export interface CopyTextOptions {
  setText?: ClipboardSetter;
  timeoutMs?: number;
}

/**
 * The Wails clipboard fallback: writes through the bound ClipboardService
 * and reports whether the OS write succeeded within the timeout.
 */
async function bindingCopy(
  text: string,
  setText: ClipboardSetter,
  timeoutMs: number
): Promise<boolean> {
  let timer: ReturnType<typeof setTimeout> | undefined;

  const timeout = new Promise<false>(
    (resolve: (value: false) => void): void => {
      timer = setTimeout((): void => {
        resolve(false);
      }, timeoutMs);
    }
  );

  try {
    return await Promise.race([setText(text).then((): true => true), timeout]);
  } catch {
    return false;
  } finally {
    clearTimeout(timer);
  }
}

/**
 * Copies `text` to the clipboard. Resolves `true` on success, `false` when
 * the primary write is refused and the fallback fails too — the caller
 * announces the refusal (danger toast), never a silent no-op.
 */
export async function copyText(
  text: string,
  options: CopyTextOptions = {}
): Promise<boolean> {
  const setText: ClipboardSetter =
    options.setText ??
    ((t: string): Promise<void> => clipboardBindings.SetText(t));

  try {
    await navigator.clipboard.writeText(text);

    return true;
  } catch {
    // The clipboard capability gate (add-host-capabilities task 3.4): on a
    // host without `clipboard` the bound service refuses immediately, so
    // skip the doomed round-trip — with its 1.5 s timeout stall — and
    // resolve false; the caller's danger toast stays the outcome. The
    // snapshot's null default reads false too, so a copy made before the
    // provider's probe settles also skips the binding (the safe default).
    if (!hasCapability("clipboard")) return false;

    return bindingCopy(
      text,
      setText,
      options.timeoutMs ?? BINDING_COPY_TIMEOUT_MS
    );
  }
}
