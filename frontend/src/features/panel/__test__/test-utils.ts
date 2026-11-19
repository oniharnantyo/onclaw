import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import {
  getQueriesForElement,
  queries,
  type BoundFunctions,
} from "@testing-library/dom";
import { afterEach, vi } from "vite-plus/test";

// Panel kit test helpers (add-panel-host, task 1.4): the render helper and
// the localStorage stub the panel suites share, copied from the chat
// feature's suite conventions — the kit's tests must not import
// features/chat (design D1's one-way rule), so the needed helpers live
// here.

// React 18 requires this flag for act() to flush synchronously outside
// react-dom/test-utils.
// SAFETY: globalThis always exists and the flag is an optional boolean.
(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

// Rendered roots, auto-unmounted after each test so screen queries never see
// a previous test's DOM.
const roots: Root[] = [];

const containers: HTMLElement[] = [];

type RootRef = { current: Root | null };

type Bound = BoundFunctions<typeof queries>;

type RenderResult = { [K in keyof Bound]: Bound[K] } & {
  container: HTMLElement;
  unmount: () => Promise<void>;
  rerender: (ui: React.ReactElement) => Promise<void>;
};

afterEach(() => {
  while (roots.length) {
    const root = roots.pop()!;
    act(() => {
      root.unmount();
    });
  }

  while (containers.length) {
    containers.pop()!.remove();
  }

  document.body.innerHTML = "";
});

/**
 * Minimal render helper over react-dom so panel tests avoid a hard
 * dependency on @testing-library/react (not installed); queries come from
 * @testing-library/dom bound to the rendered container. Mirrors the chat
 * feature's test-utils.ts (copied, not imported — D1).
 */
export async function renderUI(ui: React.ReactElement): Promise<RenderResult> {
  const container = document.createElement("div");
  document.body.appendChild(container);
  containers.push(container);
  const root: RootRef = { current: null };
  await act(async () => {
    root.current = createRoot(container);
    root.current!.render(ui);
  });
  roots.push(root.current!);

  return {
    container,
    ...getQueriesForElement(container),
    unmount: async (): Promise<void> => {
      await act(async () => {
        root.current!.unmount();
      });
      container.remove();
    },
    rerender: async (ui: React.ReactElement): Promise<void> => {
      await act(async () => {
        root.current!.render(ui);
      });
    },
  };
}

/**
 * jsdom's localStorage would leak state between tests; every suite stubs it
 * against a Map instead (the same fake the chat suites use).
 */
export function stubLocalStorage(initial: Record<string, string> = {}): void {
  const map = new Map(Object.entries(initial));

  vi.stubGlobal("localStorage", {
    getItem: (key: string): string | null => map.get(key) ?? null,
    setItem: (key: string, value: string): void => {
      map.set(key, String(value));
    },
    removeItem: (key: string): void => {
      map.delete(key);
    },
  });
}
