// A button that opens a menu: of a card, and of the viewer's toolbar. Copied
// from ccviewer/frontend/src/app/artifacts.

import { useEffect, useRef, useState } from "react";
import { wrapIndex } from "../../../../ccviewer/frontend/src/lib/keys.ts";
import { trapTab, useDismissOutside, useOverlay } from "./context.ts";

export type MenuItems = [string, () => void][];

export function MoreMenu({ items, className }: { items: MenuItems; className: string }) {
  const [open, setOpen] = useState(false);
  const host = useRef<HTMLSpanElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  // Closes, giving the button the focus back, which what follows returns to.
  const close = () => {
    setOpen(false);
    button.current?.focus();
  };
  return (
    <span className={`menu-host art-menu-host ${className}`} ref={host}>
      <button
        ref={button}
        type="button"
        className="icon-button"
        aria-label="More actions"
        title="More actions"
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        …
      </button>
      {open && (
        <Menu
          items={items}
          host={host}
          onClose={close}
          onDismiss={() => setOpen(false)}
          onChoose={(run) => {
            close();
            run();
          }}
        />
      )}
    </span>
  );
}

function Menu({
  items,
  host,
  onClose,
  onDismiss,
  onChoose,
}: {
  items: MenuItems;
  host: { current: HTMLElement | null };
  onClose(): void;
  /** Closes for a click elsewhere, which keeps the focus. */
  onDismiss(): void;
  onChoose(run: () => void): void;
}) {
  const menu = useRef<HTMLDivElement>(null);
  useOverlay(onClose);
  useDismissOutside(host, onDismiss);

  useEffect(() => {
    menu.current?.querySelector("button")?.focus();
  }, []);

  return (
    <div
      ref={menu}
      className="menu art-menu"
      role="menu"
      tabIndex={-1}
      onKeyDown={(event) => {
        trapTab(event);
        if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
        event.preventDefault();
        const buttons = [...event.currentTarget.querySelectorAll("button")];
        const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
        const step = event.key === "ArrowDown" ? 1 : -1;
        buttons[at < 0 ? 0 : wrapIndex(at + step, buttons.length)]?.focus();
      }}
    >
      {items.map(([label, run]) => (
        <button key={label} type="button" className="menu-item" role="menuitem" onClick={() => onChoose(run)}>
          {label}
        </button>
      ))}
    </div>
  );
}
