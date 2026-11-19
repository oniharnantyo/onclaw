/**
 * The noVNC module's surface the machine-screen panel uses (add-machine-sandbox
 * task 3.3): upstream ships plain ES modules without type declarations, so
 * the panel declares exactly the slice it rides — the default RFB export
 * (the package's sole export, `exports: "./core/rfb.js"`), its constructor
 * options, and the view/scale properties plus lifecycle methods and events
 * the panel drives. Anything beyond this slice is not part of the panel's
 * contract and must be added here explicitly.
 */
declare module "@novnc/novnc" {
  /** The constructor options the machine panel passes (docs/LIBRARY.md). */
  export interface RFBOptions {
    /** Ask the server to keep other clients connected — simultaneous
     * viewers stay attached (spec "Multiple viewers MAY watch"). */
    shared?: boolean;
    credentials?: { password?: string; username?: string; target?: string };
    /** Subprotocols requested on the WebSocket handshake; the display
     * server negotiates `binary` (spike.md §1.2). */
    wsProtocols?: string[];
    repeaterID?: string;
    /** CSS background the screen letterboxes onto. */
    background?: string;
  }

  /** One RFB session (noVNC's client). Events are CustomEvents: `connect`
   * carries nothing, `disconnect` carries `detail.clean`. */
  export default class RFB {
    constructor(
      target: HTMLElement,
      urlOrChannel: string | WebSocket | RTCDataChannel,
      options?: RFBOptions
    );
    /** True suppresses ALL input dispatch from this client (view-only). */
    viewOnly: boolean;
    /** Scale the remote framebuffer to fit the target element. */
    scaleViewport: boolean;
    /** Request the server resize its screen to the client's viewport. */
    resizeSession: boolean;
    background: string;
    disconnect(): void;
    addEventListener(
      type: string,
      listener: EventListenerOrEventListenerObject | null,
      options?: boolean | AddEventListenerOptions
    ): void;
    removeEventListener(
      type: string,
      listener: EventListenerOrEventListenerObject | null,
      options?: boolean | EventListenerOptions
    ): void;
  }
}
