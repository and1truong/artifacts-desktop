// A dialog with fields of its own. Esc and a press outside close it.

import { type FormEvent, type ReactNode, useEffect, useRef } from "react";
import { isComposing, trapTab, useOverlay } from "./context.ts";

export function Modal({
  label,
  onClose,
  onSubmit,
  children,
}: {
  label: string;
  onClose(): void;
  onSubmit(): void;
  children: ReactNode;
}) {
  const form = useRef<HTMLFormElement>(null);
  useOverlay(onClose);

  useEffect(() => {
    const before = document.activeElement;
    form.current?.querySelector<HTMLElement>("input, select, textarea, button")?.focus();
    return () => {
      if (before instanceof HTMLElement && before.isConnected) before.focus();
    };
  }, []);

  return (
    <div
      className="backdrop"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <form
        ref={form}
        className="dialog"
        role="dialog"
        aria-modal="true"
        aria-label={label}
        tabIndex={-1}
        onKeyDown={(event) => {
          if (event.key === "Enter" && isComposing(event.nativeEvent)) event.preventDefault();
          trapTab(event);
        }}
        onSubmit={(event: FormEvent) => {
          event.preventDefault();
          onSubmit();
        }}
      >
        <p className="dialog-message">{label}</p>
        {children}
      </form>
    </div>
  );
}
