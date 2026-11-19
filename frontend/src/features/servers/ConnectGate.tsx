/**
 * ConnectGate (add-device-pairing tasks 4.2/4.3, boot flow): the boot
 * orchestrator that wraps the app shell. It probes the host through the
 * app's early binding call (AppInfo.Get — the first metadata read) and only
 * ever BLOCKS on a confirmed 401 from the runtime path, which is the
 * gateway's bearer gate being active:
 *
 * - no stored device → the enrollment form: origin (read-only), device
 *   name, pairing code. Any 401 from /v1/pair is the contract's
 *   indistinguishable failure, so the form says "Pairing failed — check the
 *   code." and nothing more.
 * - stored device → re-mint (challenge, PIN VERIFICATION, sign) → attach →
 *   re-probe → boot proceeds. AuthFailedError means the pinned server no
 *   longer knows this device (revoked): the local record clears and the
 *   enrollment form takes over.
 * - FingerprintMismatchError → the refusal surface: the server's identity
 *   changed, nothing was sent, and re-pairing waits for the explicit
 *   "Pair again" choice — never an automatic resend to a mismatched server.
 *
 * After an in-page enrollment succeeds, the gate pauses on a "paired"
 * step that reads the gateway's HostCapabilities and shows the set before
 * the shell takes over; a failed read renders "unknown" and never blocks —
 * pairing already established usability (add-server-switcher design D7.3,
 * tasks 2.3). The re-mint path skips that step: reconnection is not first
 * contact.
 *
 * Everything else FAILS OPEN: a probe that cannot classify (desktop native
 * bridge, dev server, network down) renders the shell as before — the gate
 * is a UX surface, the server's gate is the enforcement, so rendering the
 * shell only risks failing calls, never bypasses auth. The desktop app
 * therefore never sees the gate: its probe succeeds and no 401 ever arrives.
 *
 * While ready, the gate keeps listening on the wrapper's 401 feed: when the
 * session token expires mid-session, the re-mint path runs again without
 * re-pairing (task 4.3).
 */
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ChangeEvent, FormEvent, ReactElement, ReactNode } from "react";

import { FormField } from "../../components/FormField";
import { Alert } from "../../components/ui/Alert";
import { Button } from "../../components/ui/Button";
import { Input } from "../../components/ui/Input";
import { client } from "../../lib/client";
import {
  clearDeviceRecord,
  clearSessionToken,
  defaultSessionDeps,
  enroll,
  loadDeviceRecord,
  onWailsFailure,
  remint,
  type SessionDeps,
  type WailsFailure,
} from "../../lib/deviceSession";
import {
  AuthFailedError,
  FingerprintMismatchError,
  PairingFailedError,
} from "../../lib/pairingClient";
import { defaultDeviceName } from "./deviceName";

/** How the early binding call fared: authorized, gate-401, or unclassifiable. */
export type BootProbeOutcome = "ok" | "unauthorized" | "unreachable";

/** The boot-probe seam; tests inject canned outcomes. */
export interface BootProbe {
  run(): Promise<BootProbeOutcome>;
}

/**
 * The default probe: the app's real early call through the client seam, with
 * the outcome classified via the attach wrapper's 401 feed (the thrown
 * binding error does not carry the HTTP status; the wrapper does).
 */
const defaultBootProbe: BootProbe = {
  run: async (): Promise<BootProbeOutcome> => {
    const statuses: number[] = [];

    const off = onWailsFailure((failure: WailsFailure): void => {
      statuses.push(failure.status);
    });

    try {
      await client.appInfo.get();

      return "ok";
    } catch {
      return statuses.includes(401) ? "unauthorized" : "unreachable";
    } finally {
      off();
    }
  },
};

type GatePhase =
  | "probing"
  | "ready"
  | "paired"
  | "pairing"
  | "refused"
  | "failed";

export interface ConnectGateProps {
  children: ReactNode;
  /** The boot probe; defaults to the real AppInfo read. */
  probe?: BootProbe;
  /** Session deps (origin/storage/fetch); defaults to the real host's. */
  deps?: SessionDeps;
}

/** The centered card surface every gate phase shares (token-only colors). */
function GateSurface({
  testId,
  children,
}: {
  testId: string;
  children: ReactNode;
}): ReactElement {
  return (
    <div
      data-testid={testId}
      className="flex h-dvh w-full items-center justify-center bg-[var(--bg)] p-4"
    >
      <div className="w-full max-w-sm rounded-lg border border-line bg-surface p-6 shadow-sm">
        <div className="font-display text-lg font-bold tracking-tight text-fg">
          buddies
        </div>
        {children}
      </div>
    </div>
  );
}

/** The brief splash shown while probing or re-minting. */
function ConnectingSplash(): ReactElement {
  return (
    <GateSurface testId="connect-gate-splash">
      <p className="mt-4 text-sm text-muted">Connecting…</p>
    </GateSurface>
  );
}

export function ConnectGate({
  children,
  probe = defaultBootProbe,
  deps,
}: ConnectGateProps): ReactElement {
  const sessionDeps = useMemo<SessionDeps>(
    () => deps ?? defaultSessionDeps(),
    [deps]
  );

  const [phase, setPhase] = useState<GatePhase>("probing");
  const [code, setCode] = useState("");
  const [name, setName] = useState<string>(() => defaultDeviceName());
  const [pairingBusy, setPairingBusy] = useState(false);
  const [pairingError, setPairingError] = useState<string | null>(null);
  const [failureMessage, setFailureMessage] = useState("Could not connect.");

  const [refusedFingerprint, setRefusedFingerprint] = useState<string | null>(
    null
  );

  // The paired step's capability readout (add-server-switcher design D7.3):
  // the sorted HostCapabilities, or null when the read failed — the surface
  // renders "unknown" for null.
  const [pairedCaps, setPairedCaps] = useState<string[] | null>(null);

  // One re-mint/refusal sequence at a time: StrictMode's double mount and
  // the expiry listener must not stack concurrent enroll attempts.
  const authenticatingRef = useRef<Promise<void> | null>(null);

  const authenticate = useCallback((): Promise<void> => {
    if (authenticatingRef.current !== null) {
      return authenticatingRef.current;
    }

    const run = (async (): Promise<void> => {
      const outcome = await probe.run();

      if (outcome !== "unauthorized") {
        // Fail-open on unclassifiable outcomes (see the module doc): the
        // shell renders as it always has outside the gateway gate.
        setPhase("ready");

        return;
      }

      const record = loadDeviceRecord(sessionDeps.storage);

      if (record === null) {
        clearDeviceRecordOnGate(sessionDeps);
        setPhase("pairing");

        return;
      }

      setPhase("probing");

      try {
        await remint(sessionDeps);
      } catch (error) {
        if (error instanceof FingerprintMismatchError) {
          // Nothing was sent to the mismatched server; the record stays
          // until the user chooses "Pair again".
          setRefusedFingerprint(record.pinnedFingerprint);
          setPhase("refused");

          return;
        }

        if (error instanceof AuthFailedError) {
          // The pin verified, so this is the pinned server refusing the
          // device itself (revoked or wiped): the stored credential is dead.
          clearDeviceRecordOnGate(sessionDeps);
          setPhase("pairing");

          return;
        }

        setFailureMessage("Could not reach the gateway. Try again.");
        setPhase("failed");

        return;
      }

      const retry = await probe.run();

      if (retry === "unauthorized") {
        // The minted token did not unlock the runtime path — a backend
        // inconsistency worth a retry, not a credential reset.
        setFailureMessage("Could not connect. Try again.");
        setPhase("failed");

        return;
      }

      // Straight to "ready": the capability readout is an enrollment-time
      // step only (add-server-switcher design D7.3 — it follows in-page
      // pairing), and reconnection is not first contact.
      setPhase("ready");
    })();

    authenticatingRef.current = run;
    void run.finally((): void => {
      if (authenticatingRef.current === run) {
        authenticatingRef.current = null;
      }
    });

    return run;
  }, [probe, sessionDeps]);

  // Boot probe: runs once per gate mount.
  useEffect((): void => {
    void authenticate();
    // The probe and deps are stable per mount; the gate probes once.
  }, [authenticate]);

  // Session-expiry recovery (task 4.3): a 401 while the shell runs re-mints
  // and re-probes without re-pairing. Guarded by phase so the boot probe's
  // own 401s cannot re-enter.
  useEffect((): (() => void) => {
    if (phase !== "ready") {
      return (): void => undefined;
    }

    const off = onWailsFailure((failure: WailsFailure): void => {
      if (failure.status === 401) {
        void authenticate();
      }
    });

    return off;
  }, [phase, authenticate]);

  const submitPairing = useCallback(async (): Promise<void> => {
    if (pairingBusy || code.trim().length === 0) {
      return;
    }

    setPairingBusy(true);
    setPairingError(null);

    try {
      await enroll(sessionDeps, { code: code.trim(), name: name.trim() });
    } catch (error) {
      if (error instanceof PairingFailedError) {
        // The contract's indistinguishable failure: no cause is revealed.
        setPairingError("Pairing failed — check the code.");
      } else if (error instanceof FingerprintMismatchError) {
        setPairingError(
          "The server's identity could not be verified — pairing stopped."
        );
      } else {
        setPairingError("Could not reach the gateway. Try again.");
      }

      return;
    } finally {
      setPairingBusy(false);
    }

    const outcome = await probe.run();

    if (outcome === "unauthorized") {
      setPairingError("Pairing failed — check the code.");

      return;
    }

    // Capability readout (add-server-switcher design D7.3, tasks 2.3):
    // before the shell takes over, read the gateway's HostCapabilities and
    // show the set on the "paired" step. A failed read never blocks —
    // pairing already established usability — it just renders "unknown".
    let caps: string[] | null;

    try {
      // The backend ships the set sorted; the defensive sort keeps the
      // contract local (mirrors CapabilitiesProvider).
      caps = [...(await client.appInfo.capabilities())].sort();
    } catch {
      caps = null;
    }

    setPairedCaps(caps);
    setPhase("paired");
  }, [code, name, pairingBusy, probe, sessionDeps]);

  const pairAgain = useCallback((): void => {
    clearDeviceRecordOnGate(sessionDeps);
    setRefusedFingerprint(null);
    setPairingError(null);
    setPhase("pairing");
  }, [sessionDeps]);

  if (phase === "ready") {
    return <>{children}</>;
  }

  if (phase === "probing") {
    return <ConnectingSplash />;
  }

  // The paired step (add-server-switcher design D7.3, tasks 2.3): the
  // gateway's capability set — or "unknown" when the read failed, which is
  // informational only and never blocks — and the explicit Continue into
  // the shell.
  if (phase === "paired") {
    return (
      <GateSurface testId="connect-paired">
        <h1 className="mt-4 font-display text-base font-semibold text-fg">
          Connected
        </h1>
        {pairedCaps === null ? (
          <p
            data-testid="connect-caps-unknown"
            className="mt-3 text-sm text-muted"
          >
            This gateway did not report its capabilities.
          </p>
        ) : (
          <div
            data-testid="connect-caps"
            className="mt-3 flex flex-wrap gap-1.5"
          >
            {pairedCaps.map((cap: string): ReactElement => (
              <span
                key={cap}
                data-testid={`connect-cap-${cap}`}
                className="rounded-full border border-line bg-[var(--bg)] px-2 py-0.5 font-mono text-xs text-fg2"
              >
                {cap}
              </span>
            ))}
          </div>
        )}
        <div className="mt-4 flex justify-end">
          <Button
            data-testid="connect-caps-continue"
            onClick={(): void => setPhase("ready")}
          >
            Continue
          </Button>
        </div>
      </GateSurface>
    );
  }

  if (phase === "refused") {
    return (
      <GateSurface testId="connect-refused">
        <h1 className="mt-4 font-display text-base font-semibold text-fg">
          Server identity changed
        </h1>
        <Alert tone="danger" className="mt-3" testId="connect-refused-alert">
          The gateway at {sessionDeps.origin} no longer matches the server this
          device paired with. Nothing was sent — your device key was not used.
          If this server was replaced intentionally, pair again; otherwise
          contact your server operator.
        </Alert>
        {refusedFingerprint !== null && (
          <p className="mt-3 font-mono text-xs text-muted">
            Pinned identity: {refusedFingerprint}
          </p>
        )}
        <div className="mt-4 flex justify-end">
          <Button data-testid="connect-pair-again" onClick={pairAgain}>
            Pair again
          </Button>
        </div>
      </GateSurface>
    );
  }

  if (phase === "failed") {
    return (
      <GateSurface testId="connect-failed">
        <p className="mt-4 text-sm text-fg2">{failureMessage}</p>
        <div className="mt-4 flex justify-end">
          <Button
            data-testid="connect-retry"
            onClick={() => void authenticate()}
          >
            Try again
          </Button>
        </div>
      </GateSurface>
    );
  }

  return (
    <GateSurface testId="connect-gate">
      <p className="mt-4 text-sm text-muted">
        Enter the pairing code shown by your server to connect this device.
      </p>
      <form
        className="mt-4 flex flex-col gap-3"
        data-testid="connect-gate-form"
        onSubmit={(event: FormEvent<HTMLFormElement>): void => {
          event.preventDefault();
          void submitPairing();
        }}
      >
        <FormField id="connect-domain" label="Server">
          <Input
            id="connect-domain"
            value={sessionDeps.origin}
            readOnly
            data-testid="connect-domain"
          />
        </FormField>
        <FormField id="connect-device-name" label="Device name">
          <Input
            id="connect-device-name"
            value={name}
            onChange={(event: ChangeEvent<HTMLInputElement>): void =>
              setName(event.target.value)
            }
            data-testid="connect-device-name"
          />
        </FormField>
        <FormField
          id="connect-code"
          label="Pairing code"
          invalid={pairingError !== null}
          message={pairingError ?? undefined}
          messageTestId="connect-gate-error"
        >
          <Input
            id="connect-code"
            value={code}
            onChange={(event: ChangeEvent<HTMLInputElement>): void =>
              setCode(event.target.value)
            }
            autoComplete="one-time-code"
            invalid={pairingError !== null}
            data-testid="connect-code"
          />
        </FormField>
        <div className="mt-1 flex justify-end">
          <Button
            type="submit"
            data-testid="connect-submit"
            loading={pairingBusy}
            disabled={code.trim().length === 0}
          >
            Connect
          </Button>
        </div>
      </form>
    </GateSurface>
  );
}

/** Clears both local credential halves when the gate resets a device: the
 * stored record AND any held session token (a reset device's token is
 * worthless and must not ride the attach wrappers). */
function clearDeviceRecordOnGate(deps: SessionDeps): void {
  clearDeviceRecord(deps.storage);
  clearSessionToken();
}
