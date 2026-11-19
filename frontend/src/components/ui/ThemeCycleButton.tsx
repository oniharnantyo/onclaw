/**
 * ThemeCycleButton: the three-state theme cycle control (onclaw-v2 parity,
 * tasks 2.1/2.5). The icon mirrors the CURRENT preference (sun/moon/monitor —
 * monitor for system regardless of which scheme the OS currently renders),
 * and the accessible name + tooltip carry the exact contract text
 * `Theme: <current> (click for <next>)` — the control is icon-only (design
 * D9's label/aria agreement survives as tooltip = aria-label; compact-nav-
 * rail design D1 retired the labeled rail row variant).
 *
 * Rewired for buddies: onclaw drove lib/theme directly from local state;
 * here the zustand store (stores/theme.ts) owns the preference and applies
 * it through the same lib/theme engine.
 */
import type { ReactElement } from "react";

import { cyclePreference, type ThemePreference } from "../../lib/theme";
import { useThemeStore } from "../../stores/theme";

import { Icon, type IconName } from "./Icon";
import { Tooltip } from "./Tooltip";

const ICON_FOR: Record<ThemePreference, IconName> = {
  light: "sun",
  dark: "moon",
  system: "monitor",
};

const contractText = (pref: ThemePreference): string =>
  `Theme: ${pref} (click for ${cyclePreference(pref)})`;

export function ThemeCycleButton({
  testId = "theme-cycle",
  odId,
}: {
  testId?: string;
  odId?: string;
}): ReactElement {
  const preference = useThemeStore(
    (s: ReturnType<typeof useThemeStore.getState>) => s.preference
  );

  const setPreference = useThemeStore(
    (s: ReturnType<typeof useThemeStore.getState>) => s.setPreference
  );

  const text = contractText(preference);

  const cycle = (): void => {
    setPreference(cyclePreference(preference));
  };

  // Icon-only (compact-nav-rail design D1 retired the labeled rail row):
  // the contract text rides the aria-label + tooltip pair.
  return (
    <Tooltip content={text} placement="bottom">
      <button
        type="button"
        onClick={cycle}
        data-testid={testId}
        data-od-id={odId ?? testId}
        aria-label={text}
        className="flex h-9 w-9 items-center justify-center rounded-md text-muted transition-colors hover:bg-[color-mix(in_oklab,var(--fg)_7%,transparent)] hover:text-fg"
      >
        <Icon
          name={ICON_FOR[preference]}
          size={17}
          sw={1.7}
          className="shrink-0"
        />
      </button>
    </Tooltip>
  );
}
