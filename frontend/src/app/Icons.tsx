// The line icons of the app's compact buttons. A button with one has a title and
// an accessible label of its own.

const PATHS = {
  plus: "M8 3.5v9M3.5 8h9",
  folder: "M2 4.5a1 1 0 0 1 1-1h3l1.5 1.5H13a1 1 0 0 1 1 1v5.5a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1z",
  up: "M8 12.5v-9M4.5 7 8 3.5 11.5 7",
  down: "M8 3.5v9M4.5 9 8 12.5 11.5 9",
  previous: "M10 3.5 5.5 8l4.5 4.5",
  next: "M6 3.5 10.5 8 6 12.5",
  close: "M4 4l8 8M12 4l-8 8",
  edit: "M3 13l.5-2.5 7-7 2 2-7 7z",
  trash: "M3 4.5h10M6.5 4.5v-2h3v2M4.5 4.5l.5 9h6l.5-9",
} as const;

export type IconName = keyof typeof PATHS;

export function Icon({ name }: { name: IconName }) {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true">
      <path d={PATHS[name]} />
    </svg>
  );
}

export function IconButton({
  name,
  label,
  disabled,
  onClick,
}: {
  name: IconName;
  /** The tooltip, and what a screen reader says. */
  label: string;
  disabled?: boolean;
  onClick(): void;
}) {
  return (
    <button
      type="button"
      className="icon-button icon-only"
      title={label}
      aria-label={label}
      disabled={disabled}
      onClick={(event) => {
        // WebKit gives a clicked button no focus; a dialog returns it here.
        event.currentTarget.focus();
        onClick();
      }}
    >
      <Icon name={name} />
    </button>
  );
}
