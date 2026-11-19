/**
 * Client capability context (add-host-capabilities tasks 3.1, design D5):
 * the one React surface UI code reads the host's capability set through.
 * The set comes from the bound `client.appInfo.capabilities()` and is read
 * ONCE per provider mount — the backend derives it at startup and it is
 * immutable for the session, and a reconnect to a different host remounts
 * the app shell, which remounts the provider with it. The gating rule (spec
 * "Client gating rule"): an action the host does not advertise is hidden or
 * disabled BEFORE the user can invoke it, never shown and then failed — so
 * `has` answers false while the read is in flight and after a failed probe
 * (the CreateDocumentTool precedent: a failed probe hides gated
 * affordances — the safe default), and unknown strings answer false
 * without error or logging (spec "Unknown capabilities are ignored":
 * older clients keep working against newer hosts).
 *
 * Non-React call sites (the copyText module, the zustand theme store —
 * neither can use hooks) read the module-level snapshot instead:
 * `setCapabilitySnapshot`/`hasCapability`. The provider syncs the snapshot
 * after every read; the snapshot defaults to null, which answers false.
 */
import {
  createContext,
  createElement,
  useContext,
  useEffect,
  useMemo,
  useState,
} from "react";
import type { ReactElement, ReactNode } from "react";

import { client, type Client } from "./client";

/** The value useCapabilities reads: the per-string membership test and
 * whether the session's one read has settled (true also after a failed
 * probe, which stores the empty set). */
interface CapabilitiesValue {
  has: (cap: string) => boolean;
  ready: boolean;
}

/**
 * The module-level snapshot the non-React call sites read (the copyText
 * clipboard fallback and the theme store's window-appearance sync cannot
 * use hooks). Null means "not read yet" and answers false — the same safe
 * default as an in-flight context read, so a call made before the
 * provider's probe settles never reaches a host binding that may not
 * exist. Tests drive it directly to stand in for a mounted provider.
 */
let snapshot: string[] | null = null;

/**
 * Replaces the module-level capability snapshot; null restores the
 * not-read-yet default. The provider syncs it after every read; tests call
 * it to arrange the set their scenarios need.
 */
export function setCapabilitySnapshot(caps: string[] | null): void {
  snapshot = caps;
}

/**
 * The snapshot-based membership test for non-React call sites: false while
 * no provider has synced (null snapshot), false for a string the host does
 * not advertise, and false — without error or logging — for an unknown
 * string (spec "Unknown capabilities are ignored").
 */
export function hasCapability(cap: string): boolean {
  return snapshot !== null && snapshot.includes(cap);
}

// The context's out-of-provider default: everything gated off. A consumer
// mounted without the provider (a test harness, an edge mount) degrades to
// the hidden state — the safe default — instead of crashing the tree.
const CapabilitiesContext = createContext<CapabilitiesValue>({
  has: (): boolean => false,
  ready: false,
});

/**
 * The app shell's capability provider (add-host-capabilities task 3.2):
 * mounts once above the shell content and reads the host's capability set
 * exactly once — design D5's immutability contract. Resolve stores the
 * sorted list; a rejected probe stores the EMPTY list, so a failed probe
 * hides every gated affordance (the safe default) with ready=true. Children
 * render immediately in both cases — the read never blocks the shell, the
 * gated controls simply render nothing while unknown (no flash-then-hide).
 */
export function CapabilitiesProvider({
  children,
  client: injected,
}: {
  children: ReactNode;
  /** The client the read routes through; defaults to the app singleton so
   * tests can inject a mock without touching the module. */
  client?: Client;
}): ReactElement {
  const scoped = injected ?? client;

  const [caps, setCaps] = useState<string[] | null>(null);

  useEffect((): (() => void) => {
    let mounted = true;

    scoped.appInfo
      .capabilities()
      .then((list: string[]): void => {
        if (!mounted) return;

        // The backend ships the set sorted; the defensive sort keeps the
        // contract local in case a host ever answers unsorted.
        const sorted = [...list].sort();

        // Snapshot sync for the non-React readers rides the same settle.
        setCapabilitySnapshot(sorted);
        setCaps(sorted);
      })
      .catch((): void => {
        if (!mounted) return;

        // A failed probe stores the empty set: every gated affordance
        // hides — the safe default (spec "Client gating rule").
        setCapabilitySnapshot([]);
        setCaps([]);
      });

    return (): void => {
      mounted = false;
    };
  }, [scoped]);

  const value = useMemo<CapabilitiesValue>(
    (): CapabilitiesValue => ({
      // Unknown strings fall out of includes() as plain false — no error,
      // no logging (spec "Unknown capabilities are ignored").
      has: (cap: string): boolean => caps !== null && caps.includes(cap),
      ready: caps !== null,
    }),
    [caps]
  );

  // createElement rather than JSX: this module keeps the .ts extension the
  // change names, and a .ts file cannot carry JSX.
  return createElement(CapabilitiesContext.Provider, { value }, children);
}

/**
 * The React read of the host's capability set (add-host-capabilities task
 * 3.1). Outside a provider it answers the safe default — has false for
 * everything, ready false — so an edge mount hides gated affordances
 * instead of crashing.
 */
export function useCapabilities(): CapabilitiesValue {
  return useContext(CapabilitiesContext);
}
