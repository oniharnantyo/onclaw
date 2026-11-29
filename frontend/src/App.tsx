import {
  CalendarClock,
  Library,
  MessagesSquare,
  PanelLeftClose,
  PanelLeftOpen,
  Settings,
} from "lucide-react";
import {
  useEffect,
  useRef,
  type CSSProperties,
  type ReactElement,
} from "react";

import { IconButton } from "./components";
import { ThemeCycleButton } from "./components/ui/ThemeCycleButton";
import { Toasts } from "./components/ui/Toasts";
import ChatView from "./features/chat";
import { SessionRail } from "./features/chat/components/SessionRail";
import { ConnectGate } from "./features/servers/ConnectGate";
import { ServerPicker } from "./features/servers/ServerPicker";
import KnowledgeView from "./features/knowledge";
import SettingsView from "./features/settings";
import SchedulesView from "./features/scheduler";
import { subscribeFileDropGuard } from "./fileDropGuard";
import { cn } from "./lib/cn";
import { CapabilitiesProvider } from "./lib/capabilities";
import { subscribeNotificationOpen } from "./notificationOpen";
import { subscribeRemoteNotifications } from "./remoteNotifications";
import { subscribeSettingsShortcut } from "./settingsShortcut";
import { useNavStore, type Menu } from "./stores/nav";
import { usePlatformStore } from "./stores/platform";

interface MenuItem {
  key: Menu;
  label: string;
  icon: typeof MessagesSquare;
}

// refine-right-bar-agent-home design D7: no agents destination — chat,
// schedules, knowledge, and settings are the only menus; the agents view's
// configuration surfaces live behind the chat column and the agent home.
const menus: MenuItem[] = [
  { key: "chat", label: "Chat", icon: MessagesSquare },
  { key: "schedules", label: "Schedules", icon: CalendarClock },
  { key: "knowledge", label: "Knowledge", icon: Library },
];

// Settings sits below the theme toggle in the desktop rail's bottom cluster;
// the mobile top bar keeps it in the horizontal nav after the three
// workspace destinations.
const barMenus: MenuItem[] = [
  ...menus,
  { key: "settings", label: "Settings", icon: Settings },
];

// Icon-rail and below-lg bar row grammar, lifted from onclaw-v2's
// web/src/components/nav/Rail.tsx: flat rows whose active state is an accent
// tint + weight — the ink-black slab stays retired (design D1). The rail is
// narrower than onclaw's icon rail, so rows fill the width instead of fixing
// at w-11; the rail renders this grammar permanently (compact-nav-rail
// design D1 — the labeled SideRow variant is retired).
const RAIL_ROW =
  "relative flex h-11 items-center rounded-[12px] transition-colors";

const RAIL_ROW_COLLAPSED = "w-full justify-center";

const RAIL_ROW_ACTIVE =
  "bg-[color-mix(in_oklab,var(--accent)_16%,transparent)] font-semibold text-accenttext";

const RAIL_ROW_IDLE =
  "text-muted hover:bg-[color-mix(in_oklab,var(--fg)_7%,transparent)] hover:text-fg2";

function Wordmark({ className = "" }: { className?: string }): ReactElement {
  return (
    <div className={`font-display font-bold tracking-tight ${className}`}>
      buddies
    </div>
  );
}

/**
 * The hidden rail's fold (compact-nav-rail design D2, the panel kit's
 * collapsed fold verbatim): zero inline size while MOUNTED — nothing paints,
 * nothing intercepts pointers, and the restore animates from these same
 * nodes. Inline so it wins over the width classes on the shared
 * width-transition grammar.
 */
const RAIL_FOLD_STYLE: CSSProperties = {
  width: 0,
  minWidth: 0,
  padding: 0,
  margin: 0,
  borderWidth: 0,
  boxShadow: "none",
  overflow: "hidden",
  pointerEvents: "none",
};

function NavItems({
  orientation,
}: {
  orientation: "rail" | "bar";
}): ReactElement {
  const menu = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.menu
  );

  const setMenu = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.setMenu
  );

  if (orientation === "rail") {
    return (
      <div className="flex w-full flex-col gap-0.5">
        {menus.map((m: MenuItem) => {
          const active = menu === m.key;

          // Icon-only — the rail's permanent grammar (compact-nav-rail
          // design D1), so the name moves onto the button.
          return (
            <button
              key={m.key}
              type="button"
              aria-current={active ? "page" : undefined}
              aria-label={m.label}
              title={m.label}
              className={cn(
                RAIL_ROW,
                RAIL_ROW_COLLAPSED,
                active ? RAIL_ROW_ACTIVE : RAIL_ROW_IDLE
              )}
              onClick={() => setMenu(m.key)}
            >
              <m.icon
                aria-hidden="true"
                strokeWidth={1.7}
                className="size-[19px] shrink-0"
              />
            </button>
          );
        })}
      </div>
    );
  }

  return (
    <nav className="flex flex-1 items-center gap-1 px-2 lg:hidden">
      {barMenus.map((m: MenuItem) => {
        const active = menu === m.key;

        return (
          <button
            key={m.key}
            type="button"
            aria-label={m.label}
            aria-current={active ? "page" : undefined}
            className={cn(
              "flex h-8 items-center gap-1.5 rounded-md px-2 text-[12px] transition-colors",
              active
                ? RAIL_ROW_ACTIVE
                : "text-muted hover:bg-[color-mix(in_oklab,var(--fg)_7%,transparent)] hover:text-fg2"
            )}
            onClick={() => setMenu(m.key)}
          >
            <m.icon aria-hidden="true" className="size-4" />
            {/* Labels return at md; below that the bar also carries the theme
                toggle, and 375px cannot fit three labeled buttons plus it. */}
            <span className="hidden md:inline">{m.label}</span>
          </button>
        );
      })}
    </nav>
  );
}

// Bottom cluster of the desktop rail: theme cycle control with Settings
// underneath, styled like the nav rows so it reads as navigation, not a
// footer link.
function RailSettingsItem(): ReactElement {
  const menu = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.menu
  );

  const setMenu = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.setMenu
  );

  const active = menu === "settings";

  // Icon-only — the rail's permanent grammar (compact-nav-rail design D1),
  // so the name moves onto the button.
  return (
    <button
      type="button"
      aria-current={active ? "page" : undefined}
      aria-label="Settings"
      title="Settings"
      data-testid="rail-settings"
      className={cn(
        RAIL_ROW,
        RAIL_ROW_COLLAPSED,
        active ? RAIL_ROW_ACTIVE : RAIL_ROW_IDLE
      )}
      onClick={() => setMenu("settings")}
    >
      <Settings
        aria-hidden="true"
        strokeWidth={1.7}
        className="size-[19px] shrink-0"
      />
    </button>
  );
}

// Shell routes from the shared nav store so any menu can switch views (e.g.
// the scheduler rows' openChat flips `menu` to "chat"). No agents route:
// refine-right-bar-agent-home design D7 retired the agents menu — chat,
// schedules, knowledge, and settings are the only destinations.
// The content island runs the full work-area height (no strip row above
// it): at lg+ a quiet strip band overlays the island's top instead —
// pointer-events-none, textless on every menu (each remaining view names
// itself with a PaneHeader inside the island; no strip title can collide
// with the hidden rail's corner expand button) — because
// the window's top 25px is
// the macOS invisible titlebar (InvisibleTitleBarHeight in main.go) whose
// first click is consumed as a drag
// (nothing interactive may sit there; every island column clears the band
// with its own top padding). On the web there are no traffic lights: the
// wordmark leads the strip. Settings renders inside the content island,
// the icon-only navigation rail beside it unless hidden (compact-nav-rail
// design D1/D2).
function Shell(): ReactElement {
  const menu = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.menu
  );

  const isDesktopApp = usePlatformStore(
    (s: ReturnType<typeof usePlatformStore.getState>) => s.isDesktopApp
  );

  const railHidden = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.railHidden
  );

  const toggleRail = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.toggleRail
  );

  const syncRailPref = useNavStore(
    (s: ReturnType<typeof useNavStore.getState>) => s.syncRailPref
  );

  // The native menu's Settings… item (⌘,) navigates here through the shared
  // nav store (design D5); the shell owns the subscription's lifetime.
  useEffect(() => subscribeSettingsShortcut(), []);

  // Clicked-notification deep links (add-desktop-notifications design D5,
  // task 6.3) navigate to the session/group they concern — the same nav
  // store, so an open settings view is left for the chat layer.
  useEffect(() => subscribeNotificationOpen(), []);

  // Client-side browser notifications (add-remote-notifications tasks
  // 1.1–1.3): remote clients raise their own notifications from the events
  // they already receive; every gate (permission, toggle, suppression)
  // lives inside the module, so the desktop's native path stays untouched.
  useEffect(() => subscribeRemoteNotifications(), []);

  // Window-level file-drop navigation guard (design D4): drops outside the
  // chat column can never navigate the webview to a file; Files-gated so
  // text drops still insert.
  useEffect(() => subscribeFileDropGuard(), []);

  // The rail preference re-syncs from storage on every shell mount, so the
  // rendered rail always agrees with the stored frame.
  useEffect((): void => {
    syncRailPref();
  }, [syncRailPref]);

  const railRef = useRef<HTMLElement | null>(null);

  // The hidden fold is inert (compact-nav-rail design D2, the panel kit's
  // pattern): the rail stays mounted at zero inline size, so focus could
  // still tab into its invisible controls — `inert` drops the whole subtree
  // from the interaction tree while the same nodes keep the restore
  // animation alive (no display:none, no unmount).
  useEffect((): void => {
    railRef.current?.toggleAttribute("inert", railHidden);
  }, [railHidden]);

  return (
    <div className="flex h-dvh w-full flex-col gap-2 p-2">
      {/* Title bar (web at every width; desktop below lg). A title-bar
       * carrier: its box holds the invisible-titlebar band, so dragging it
       * moves the window and a double-click performs the system
       * double-click-title-bar action (styles.css title-bar drag). */}
      <header
        className={cn(
          "glass-chrome titlebar-drag flex h-11 shrink-0 select-none items-center gap-2 rounded-lg border border-line bg-surface",
          isDesktopApp ? "ps-20" : "ps-4",
          "lg:hidden"
        )}
      >
        {!isDesktopApp && <Wordmark className="text-lg" />}
        <NavItems orientation="bar" />
        <div className="ml-auto pr-2">
          <ThemeCycleButton testId="theme-cycle" />
        </div>
      </header>

      {/* The row's gap follows the rail's state (compact-nav-rail D2): a
       * folded rail is width-0 but still a flex child, so the static gap-2
       * would read as dead space between the window edge and the island —
       * the gap drops to 0 while the rail is hidden (animating with the
       * fold on the shared motion grammar) so every edge sits at the same
       * p-2 distance. */}
      <div
        className={cn(
          "relative flex min-h-0 flex-1 transition-[gap] duration-[var(--motion-base)] ease-[var(--ease-standard)]",
          railHidden ? "gap-0" : "gap-2"
        )}
      >
        {/* Desktop rail (compact-nav-rail design D1): icons-only is the
         * rail's PERMANENT grammar — an 80px strip wide enough that the
         * macOS traffic lights, which overlay its top-left corner, stay
         * inside the island; the labeled 224px variant is retired (the
         * stored buddies.railCollapsed key it rode is inert, never read).
         * The preference rides the nav store (buddies.railHidden).
         * Presentation (design D7, git-helper's sidebar): a flat column on
         * the window canvas — no card of its own; the content island stays
         * the carded surface. Its header clears the native invisible-
         * titlebar band (pt-6: the first 25px of the window drag) and
         * carries the hide toggle (design D3). Hidden (design D2, the
         * panel kit's fold): the aside folds to zero inline size WHILE
         * MOUNTED on the same width-transition grammar, so restore replays
         * from the same nodes; the island corner and the chat view's
         * sessions rail host the way back (design D3). */}
        <aside
          ref={railRef}
          data-testid="nav-rail"
          className={cn(
            "hidden shrink-0 flex-col overflow-hidden lg:flex",
            // Design D8: the w-20 ↔ w-0 hide animates one layout
            // property (the rail's inline width) on the shared motion
            // grammar — 200ms, standard easing; overflow-hidden keeps the
            // folding rows from smearing outside the shrinking edge.
            // Reduced motion needs no branch: the global contract collapses
            // every transition to opacity-only, which snaps this move.
            "transition-[width] duration-[var(--motion-base)] ease-[var(--ease-standard)]",
            railHidden ? "w-0" : "w-20"
          )}
          style={railHidden ? RAIL_FOLD_STYLE : undefined}
        >
          {/* Title-bar carrier (styles.css title-bar drag): the row's
           * padding holds the rail's slice of the invisible-titlebar band —
           * the traffic lights' home while the rail is visible — and the
           * hide button opts out via the controls rule. */}
          <div className="titlebar-drag flex items-center justify-end p-2 pt-6">
            <IconButton
              label="Hide navigation"
              size="sm"
              testId="btn-hide-rail"
              icon={<PanelLeftClose aria-hidden="true" className="size-4" />}
              onClick={toggleRail}
            />
          </div>
          {/* Workspace switcher (add-server-switcher tasks 1.2/1.3, design
           * D7): desktop-gated above the nav — browsers render nothing,
           * and the registry lives behind the servers bindings (D7.1). */}
          <ServerPicker />
          <nav className="flex-1 pt-2">
            <NavItems orientation="rail" />
          </nav>
          <div className="flex flex-col items-center gap-1 border-t border-linesoft p-2 px-1">
            {/* Three-state cycle control (task 2.5): the icon mirrors the
             * current preference and the tooltip/aria pair agree on it, so
             * 'system' is reachable. Icon-only — the labeled rail row
             * retired with the labeled rail (compact-nav-rail design D1). */}
            <ThemeCycleButton testId="rail-theme" />
            <RailSettingsItem />
          </div>
        </aside>

        {/* Hidden-rail restore (compact-nav-rail design D3): an island-
         * chrome button in the content island's top-left corner. On chat it
         * STANDS DOWN — the sessions column hosts the expand control above
         * its label (one control, not two); the corner button serves every
         * non-chat menu. The 100px offset clears, on the desktop app, the
         * strip's ps-20 traffic-light reserve (design D4). The button sits
         * in the window's invisible titlebar band (first 25px), so it opts
         * out of window dragging via `--wails-draggable: no-drag`; worst
         * case on a runtime without per-element opt-out, one 28px corner
         * spot stops dragging the window. lg-only, matching the rail's own
         * visibility. */}
        {railHidden && menu !== "chat" && (
          <button
            type="button"
            aria-label="Expand navigation"
            data-testid="btn-toggle-rail"
            onClick={toggleRail}
            // SAFETY: the Wails drag flag is a custom CSS property the
            // CSSProperties type does not declare; the key is exact by
            // contract (styles.css title-bar drag reads it).
            style={{ "--wails-draggable": "no-drag" } as CSSProperties}
            className="absolute left-[100px] top-[14px] z-20 hidden h-7 w-7 items-center justify-center rounded-md border border-line bg-surface text-muted shadow-sm transition-colors hover:text-fg lg:flex"
          >
            <PanelLeftOpen aria-hidden="true" className="size-3.5" />
          </button>
        )}

        {/* The content island runs the full work-area height. Chat mounts
         * the sessions rail INSIDE it as its left column — the island's
         * border separates the two (design D3's chrome-level rail is
         * retired); the rail's store keeps the selection. */}
        <main
          className="glass-surface min-h-0 min-w-0 flex-1 overflow-auto rounded-lg border border-line bg-surface"
          data-active-menu={menu}
        >
          {menu === "chat" ? (
            <div className="relative flex h-full min-w-0">
              {/* Session column reveal (ui-conventions, structural chrome):
                  the column fades in on mount through the existing od-fade
                  utility — the shared grammar (--motion-base +
                  --ease-standard); opacity only, so it never adds a
                  transition on inline-size that could fight the rail's own
                  1:1 drag resize, and it gates nothing (pointer events stay
                  live for the fade). Reduced motion needs no branch: the
                  global contract collapses the animation to a ≤150ms
                  opacity fade. */}
              <div
                className="od-fade flex shrink-0"
                data-testid="session-column-reveal"
              >
                <SessionRail />
              </div>
              <ChatView />
            </div>
          ) : menu === "schedules" ? (
            <SchedulesView />
          ) : menu === "knowledge" ? (
            <KnowledgeView />
          ) : (
            <SettingsView />
          )}
        </main>

        {/* The strip overlays the island's top band at lg+ as a read-only
         * desk copy (pointer-events-none; nothing interactive may sit in
         * the titlebar drag zone it overlays). Textless on every menu:
         * each view names itself with a PaneHeader inside the island —
         * settings included, so no strip copy can collide with the
         * hidden rail's corner expand button. Below lg the header bar
         * above takes over; on the web the wordmark leads the band.
         * compact-nav-rail design D4: with the rail hidden on the desktop
         * app the strip reserves the traffic lights' zone (the same ps-20
         * the below-lg header carries), so the system-drawn controls never
         * overlay island content; any other state keeps the ps-4 lead-in. */}
        <div
          data-testid="titlebar-strip"
          className={cn(
            "pointer-events-none absolute inset-x-0 top-0 z-10 hidden h-10 select-none items-center gap-2 lg:flex",
            railHidden && isDesktopApp ? "ps-20" : "ps-4"
          )}
        >
          {!isDesktopApp && <Wordmark className="text-lg" />}
        </div>
      </div>
    </div>
  );
}

function App(): ReactElement {
  // The ConnectGate wraps the whole tree (add-device-pairing task 4.2): on
  // the gateway's HTTP surface it renders the enrollment/refusal flows until
  // the device session authorizes the boot call, and renders the children
  // unchanged everywhere else (desktop native included — the gate only ever
  // opens on a confirmed runtime 401). The host's capability read mounts
  // once above the shell (add-host-capabilities task 3.2, design D5): every
  // capability-gated surface reads the context beneath it, and the
  // non-React readers (copyText, the theme store) take the snapshot the
  // provider syncs after the read settles.
  return (
    <ConnectGate>
      <CapabilitiesProvider>
        <Shell />
        <Toasts />
      </CapabilitiesProvider>
    </ConnectGate>
  );
}

export default App;
