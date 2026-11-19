import { useEffect, useState } from "react";
import type { ReactElement } from "react";
import { Trash2 } from "lucide-react";

import type { DeviceView } from "../../../../bindings/github.com/oniharnantyo/buddies/internal/services/models";
import {
  ConfirmDialog,
  EmptyState,
  IconButton,
  LoadingHint,
  SettingsList,
  SettingsRow,
} from "../../../components";
import { Alert } from "../../../components/ui/Alert";
import { Chip } from "../../../components/ui/Chip";
import { Icon } from "../../../components/ui/Icon";
import { client } from "../../../lib/client";
import { relativeTime } from "../../../lib/relativeTime";
import type { SettingsPaneConfig } from "../types";

/**
 * Human last-seen for a row: the compact relative label, falling back to the
 * raw stamp when the timestamp does not parse (the hooks audit trail's
 * pattern). A device that never authenticated arrives with a null stamp and
 * renders "never".
 */
function lastSeenLabel(stamp: string | null): string {
  if (stamp === null) return "never";

  return relativeTime(stamp) || stamp;
}

/** Human enrollment date for a row (the Browser Use pane's date pattern). */
function enrolledLabel(stamp: string): string {
  return new Date(stamp).toLocaleDateString();
}

/**
 * DevicesPane: the paired-devices management surface (add-device-pairing
 * tasks 3.2, spec settings "Devices pane"). Lists every enrolled device —
 * name, key curve, enrollment date, last-seen ("never" until the device's
 * first authenticated action) — with a per-row revoke behind the shared
 * ConfirmDialog: revoking deletes the device and its sessions die with it,
 * other devices untouched. The bound view carries no secret material by
 * construction (no public key, session token, or pairing code), so nothing
 * secret can render here. Kit components and tokens only, so both themes
 * re-skin the pane.
 */
export default function DevicesPane(_props: {
  pane: SettingsPaneConfig;
}): ReactElement {
  const [devices, setDevices] = useState<DeviceView[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [revoking, setRevoking] = useState<DeviceView | null>(null);
  const [revokeError, setRevokeError] = useState<string | null>(null);

  const load = async (): Promise<void> => {
    setLoading(true);
    setLoadError(null);

    try {
      setDevices(await client.devices.list());
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void load();
  }, []);

  const confirmRevoke = async (): Promise<void> => {
    if (!revoking) return;
    setRevokeError(null);

    try {
      await client.devices.revoke(revoking.id);
      setRevoking(null);
      await load();
    } catch (err) {
      // The service's message is the only precise explanation; show it
      // verbatim and keep the row (mirrors the hooks pane's remove flow).
      setRevokeError(err instanceof Error ? err.message : String(err));
      setRevoking(null);
    }
  };

  return (
    <div data-testid="devices-pane">
      {loading ? (
        <LoadingHint testId="devices-loading" />
      ) : loadError ? (
        <div role="alert">
          <Alert tone="danger" testId="devices-error">
            {loadError}
          </Alert>
        </div>
      ) : devices.length === 0 ? (
        <EmptyState
          title="No devices paired."
          description="Devices pair once through a one-time code — after that they connect with just the gateway's address. Run buddies pair on the server to enroll one."
          icon={<Icon name="shield" size={18} />}
          variant="boxed"
          testId="devices-empty"
        />
      ) : (
        <SettingsList testId="devices-list">
          {devices.map((device: DeviceView) => (
            <SettingsRow
              key={device.id}
              title={device.name}
              testId={`device-${device.id}`}
              badges={<Chip>{device.curve}</Chip>}
              detail={`Enrolled ${enrolledLabel(device.createdAt)} · Last seen ${lastSeenLabel(device.lastSeenAt)}`}
              actions={
                <IconButton
                  label={`Revoke ${device.name}`}
                  size="sm"
                  testId={`device-revoke-${device.id}`}
                  icon={<Trash2 aria-hidden="true" className="size-4" />}
                  onClick={() => setRevoking(device)}
                />
              }
            />
          ))}
        </SettingsList>
      )}

      {revokeError && (
        <div role="alert" className="mt-2">
          <Alert tone="danger" testId="devices-revoke-error">
            {revokeError}
          </Alert>
        </div>
      )}

      {revoking && (
        <ConfirmDialog
          title={`Revoke ${revoking.name}?`}
          testId="devices-revoke-dialog"
          confirmLabel="Revoke"
          confirmTestId="devices-revoke-confirm"
          cancelTestId="devices-revoke-cancel"
          onConfirm={() => void confirmRevoke()}
          onClose={() => setRevoking(null)}
        >
          <p className="text-[13px] text-muted">
            The device loses access and its sessions end immediately. Other
            devices are unaffected. This cannot be undone.
          </p>
        </ConfirmDialog>
      )}
    </div>
  );
}
