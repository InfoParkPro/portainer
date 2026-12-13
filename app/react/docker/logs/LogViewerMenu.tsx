import { Check, ChevronDown } from 'lucide-react';
import { ReactNode, useEffect, useRef, useState } from 'react';
import uuid from 'uuid';
import clsx from 'clsx';

export type LogViewerMenuEntry = {
  label: string;
  onSelect: () => void;
  /** rendered as a checked toggle when defined */
  checked?: boolean;
  icon?: ReactNode;
  disabled?: boolean;
};

/**
 * A small dropdown menu: a button that toggles a list of entries, closed by
 * a click outside, Escape, or a selection. Checked entries work as toggles.
 */
export function LogViewerMenu({
  label,
  icon,
  entries,
  title,
  align = 'left',
  'data-cy': dataCy,
}: {
  label: ReactNode;
  icon?: ReactNode;
  entries: LogViewerMenuEntry[];
  title?: string;
  /** right for buttons close to the right edge of the page */
  align?: 'left' | 'right';
  'data-cy'?: string;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const [listId] = useState(() => `log-viewer-menu-${uuid()}`);

  useEffect(() => {
    if (!open) {
      return;
    }
    function onPointerDown(event: MouseEvent) {
      if (ref.current && !ref.current.contains(event.target as Node)) {
        setOpen(false);
      }
    }
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setOpen(false);
      }
    }
    document.addEventListener('mousedown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  return (
    <div
      ref={ref}
      className={clsx(
        'dropdown log-viewer-menu',
        align === 'right' && 'log-viewer-menu-right'
      )}
    >
      <button
        type="button"
        className="btn btn-default btn-sm flex items-center gap-1"
        onClick={() => setOpen((value) => !value)}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={listId}
        title={title}
        data-cy={dataCy}
      >
        {icon}
        {label}
        <ChevronDown className="ml-1 h-3 w-3" aria-hidden="true" />
      </button>
      {open && (
        <ul className="log-viewer-menu-list" role="menu" id={listId}>
          {entries.map((entry) => (
            <li key={entry.label} role="none">
              <button
                type="button"
                role="menuitem"
                disabled={entry.disabled}
                className={clsx(
                  'log-viewer-menu-item',
                  entry.checked && 'log-viewer-menu-item-checked'
                )}
                onClick={() => {
                  setOpen(false);
                  entry.onSelect();
                }}
                data-cy={`${dataCy}-${entry.label.toLowerCase().replace(/\s+/g, '-')}`}
              >
                <span className="flex h-4 w-4 shrink-0 items-center justify-center">
                  {entry.icon}
                  {entry.checked !== undefined &&
                    !entry.icon &&
                    entry.checked && (
                      <Check className="h-3.5 w-3.5" aria-hidden="true" />
                    )}
                </span>
                <span className="flex-1 text-left">{entry.label}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
