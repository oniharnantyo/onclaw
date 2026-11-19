/**
 * Client-takeover availability (add-client-takeover tasks 3.1/4.1): the
 * AND-gate a takeover card needs before offering "Use this computer" on a
 * remote workspace page. Both halves arrive as events and are per-page-load
 * state — the shell announces which client actions its bridge supports
 * (client-bridge:announce, delivered into EVERY window including remote
 * origins), and the gateway announces whether a capable client is currently
 * connected to it (client:presence, gateway → its workspaces). The page
 * offers the client path only while BOTH say yes; either flipping false
 * withdraws the offer immediately.
 *
 * The `client-bridge:result` handling does NOT live here — that stream is
 * per-request protocol traffic and belongs to the takeover card.
 *
 * Subscriptions are registered exactly once per page load (a module flag
 * guards them): the card and any future consumer mount and unmount without
 * stacking duplicate listeners on the two channels.
 */
import { create } from "zustand";

import {
  onClientBridgeAnnounce,
  TAKEOVER_CLIENT_ACTION,
} from "../lib/bridgeClient";
import { client } from "../lib/client";
import type { ClientBridgeAnnounceEvent } from "../lib/events";

/** The gateway capability string that marks a client takeover path. */
const CLIENT_TAKEOVER_CAPABILITY = "client-takeover";

interface ClientTakeoverState {
  /**
   * True while the SHELL's bridge is enabled and enumerates the
   * takeover-client action (the announce's available && actions check).
   */
  clientBridgeActions: boolean;
  /**
   * True while the page's GATEWAY reports a capable connected client whose
   * capabilities include client-takeover (the presence event's check).
   */
  gatewayClientTakeover: boolean;
}

/** Folds one announce payload into the shell half of the gate: the action
 * vocabulary rides even a withdrawal, and the bridge maps an empty Go
 * slice to null, so the membership test normalizes it first. */
function applyAnnounce(event: ClientBridgeAnnounceEvent): void {
  const actions = Array.isArray(event.actions) ? event.actions : [];

  useClientTakeoverStore.setState({
    clientBridgeActions:
      event.available && actions.includes(TAKEOVER_CLIENT_ACTION),
  });
}

/** Subscribes both availability channels exactly once per page load. The
 * announce rides the bridge client's listener (the shell's raw-message
 * seam — the same @wailsio/runtime channel surface transport.onEvent
 * wraps); the presence rides the client's events group like every other
 * gateway → workspace event. */
let subscribed = false;

function subscribeOnce(): void {
  if (subscribed) {
    return;
  }

  subscribed = true;

  onClientBridgeAnnounce(applyAnnounce);

  client.events.onClientPresence((event): void => {
    // The capabilities list can arrive null (empty Go slice); the
    // membership test normalizes it first.
    const capabilities = Array.isArray(event.capabilities)
      ? event.capabilities
      : [];

    useClientTakeoverStore.setState({
      gatewayClientTakeover:
        event.available && capabilities.includes(CLIENT_TAKEOVER_CAPABILITY),
    });
  });
}

export const useClientTakeoverStore = create<ClientTakeoverState>()(() => ({
  clientBridgeActions: false,
  gatewayClientTakeover: false,
}));

// Register the listeners once, at module init: every consumer of this
// module — and therefore of the store — needs the live flags from the
// first render on, and the guard keeps remounts from re-subscribing.
subscribeOnce();

/** The dual gate the takeover card renders on: true only while the shell
 * offers the takeover-client action AND the page's gateway reports a
 * capable connected client. */
export function useClientTakeoverAvailable(): boolean {
  return useClientTakeoverStore(
    (s: ClientTakeoverState): boolean =>
      s.clientBridgeActions && s.gatewayClientTakeover
  );
}

/** Test seam: restores the not-yet-subscribed default so a suite driving a
 * fresh module registry re-runs the subscription exactly like a fresh page
 * load would. Production code never calls it. */
export function resetClientTakeoverSubscription(): void {
  subscribed = false;
}
