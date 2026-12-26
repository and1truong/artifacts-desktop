// What the shell shares with its screens. Copied, in part, from
// ccviewer/frontend/src/app/context.ts.

import { createContext, type KeyboardEvent as ReactKeyboardEvent, useContext, useEffect, useLayoutEffect, useRef } from "react";
import { createOverlayStack, trappedIndex } from "../../../../ccviewer/frontend/src/lib/keys.ts";
import type { Router } from "../lib/router.ts";

export interface App {
  router: Router;
}

export const AppContext = createContext<App | null>(null);

export function useApp(): App {
  const app = useContext(AppContext);
  if (!app) throw new Error("no app context");
  return app;
}

// ---- Overlays ----

/** Esc closes the topmost of these first. */
export const overlays = createOverlayStack();

/** Registers a dialog, popover or menu for as long as it is open. */
export function useOverlay(close: () => void, open = true): void {
  const latest = useRef(close);
  latest.current = close;
  useLayoutEffect(() => (open ? overlays.push(() => latest.current()) : undefined), [open]);
}

/**
 * Keeps Tab among the controls of the overlay whose keydown this is. The overlay
 * itself must be able to take the focus, or a click on its text would let Tab
 * start outside.
 */
export function trapTab(event: ReactKeyboardEvent<HTMLElement>): void {
  if (event.key !== "Tab") return;
  event.preventDefault();
  const controls = [...event.currentTarget.querySelectorAll<HTMLElement>("input, textarea, select, button:not(:disabled), a[href]")];
  const at = controls.indexOf(document.activeElement as HTMLElement);
  controls[trappedIndex(at, controls.length, event.shiftKey)]?.focus();
}

/**
 * Calls dismiss for a click outside host while open. A click inside a frame
 * gives this page no pointer event: that the window lost the focus to a frame
 * tells of it.
 */
export function useDismissOutside(host: { current: HTMLElement | null }, dismiss: () => void, open = true): void {
  const latest = useRef(dismiss);
  latest.current = dismiss;
  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      if (event.target instanceof Node && !host.current?.contains(event.target)) latest.current();
    };
    const onBlur = () => {
      if (document.activeElement instanceof HTMLIFrameElement) latest.current();
    };
    document.addEventListener("pointerdown", onPointerDown);
    window.addEventListener("blur", onBlur);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      window.removeEventListener("blur", onBlur);
    };
  }, [host, open]);
}

/** The text of anything thrown, as the UI shows it verbatim. */
export function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

/** True for a key press that an input method is still using. */
export function isComposing(event: KeyboardEvent): boolean {
  // WebKit ends the composition before the keydown of the key that ended it,
  // which then only tells by its key code.
  return event.isComposing || event.keyCode === 229;
}
