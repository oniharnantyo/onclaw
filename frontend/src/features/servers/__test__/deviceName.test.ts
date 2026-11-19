/**
 * Default device-name tests (add-device-pairing task 4.2): the pairing
 * form's pre-filled name reads "<Browser> on <OS>" from the user agent,
 * browser tokens are matched so Edge/Opera/Chrome are distinguished (their
 * tokens nest inside each other's agents), iPadOS/Android names win over
 * their Linux/Mac masquerades, and an unparseable agent still yields a
 * non-empty name.
 */
import { describe, expect, it } from "vite-plus/test";

import { defaultDeviceName } from "../deviceName";

describe("defaultDeviceName", () => {
  it("names Chrome on macOS", () => {
    expect(
      defaultDeviceName(
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
      )
    ).toBe("Chrome on macOS");
  });

  it("names Edge on Windows ahead of its Chrome token", () => {
    expect(
      defaultDeviceName(
        "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36 Edg/126.0.0.0"
      )
    ).toBe("Edge on Windows");
  });

  it("names Firefox on Linux", () => {
    expect(
      defaultDeviceName(
        "Mozilla/5.0 (X11; Linux x86_64; rv:130.0) Gecko/20100101 Firefox/130.0"
      )
    ).toBe("Firefox on Linux");
  });

  it("names Safari on iPhone ahead of the desktop-Safari token", () => {
    expect(
      defaultDeviceName(
        "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1"
      )
    ).toBe("Safari on iPhone");
  });

  it("names Opera ahead of its Chrome token", () => {
    expect(
      defaultDeviceName(
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36 OPR/112.0.0.0"
      )
    ).toBe("Opera on macOS");
  });

  it("names Android ahead of its Linux token", () => {
    expect(
      defaultDeviceName(
        "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36"
      )
    ).toBe("Chrome on Android");
  });

  it("never returns an empty name for an unparseable agent", () => {
    expect(defaultDeviceName("")).toBe("Browser device");
    expect(defaultDeviceName("some-embedded-webview/1.0")).toBe(
      "Browser device"
    );
  });
});
