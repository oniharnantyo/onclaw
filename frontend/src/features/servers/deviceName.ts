/**
 * The ConnectGate form's default device name (add-device-pairing task 4.2):
 * "Browser on OS" parsed from the user agent, so the server's Devices pane
 * shows something recognizable before the user types anything. The gate only
 * renders where the pairing form renders (the gateway-gated web path), so a
 * webview/desktop quirk in the parser is harmless — the field stays editable
 * and the fallback keeps it non-empty.
 */

/** A short "<Browser> on <OS>" label from the user agent, never empty. */
export function defaultDeviceName(
  userAgent: string = navigator.userAgent
): string {
  const os = osName(userAgent);
  const browser = browserName(userAgent);

  if (os === null) {
    return browser ?? "Browser device";
  }

  if (browser === null) {
    return `${os} browser`;
  }

  return `${browser} on ${os}`;
}

function osName(userAgent: string): string | null {
  // Order matters: iPadOS 13+ masquerades as Mac OS X unless it names
  // iPhone/iPad elsewhere, Android phones carry "Linux" too.
  if (/iPhone/i.test(userAgent)) return "iPhone";

  if (/iPad/i.test(userAgent)) return "iPad";

  if (/Android/i.test(userAgent)) return "Android";

  if (/Windows/i.test(userAgent)) return "Windows";

  if (/Mac OS X/i.test(userAgent)) return "macOS";

  if (/CrOS/i.test(userAgent)) return "ChromeOS";

  if (/Linux|X11/i.test(userAgent)) return "Linux";

  return null;
}

function browserName(userAgent: string): string | null {
  // Order matters: Chrome's token appears inside Edge/Opera agents too, and
  // Safari's token appears inside Chrome's.
  if (/Edg\//i.test(userAgent)) return "Edge";

  if (/OPR\//i.test(userAgent)) return "Opera";

  if (/Firefox\//i.test(userAgent)) return "Firefox";

  if (/Chrome\//i.test(userAgent)) return "Chrome";

  if (/Safari\//i.test(userAgent)) return "Safari";

  return null;
}
